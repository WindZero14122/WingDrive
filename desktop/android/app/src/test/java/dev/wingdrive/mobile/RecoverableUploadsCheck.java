package dev.wingdrive.mobile;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import java.util.Map;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.atomic.AtomicInteger;
import static java.nio.charset.StandardCharsets.UTF_8;

public final class RecoverableUploadsCheck {
    private static final String A = "0123456789abcdef0123456789abcdef";
    private static final String B = "0123456789abcdef0123456789abcdee";
    private static final String KEY = "abcdef0123456789abcdef0123456789";
    private static final byte[] BYTES = "你好".getBytes(UTF_8);

    private interface Checked { void run() throws Exception; }
    private static void check(boolean value) {
        if (!value) throw new AssertionError();
    }
    private static void rejected(Checked action) throws Exception {
        try { action.run(); }
        catch (IOException expected) { return; }
        throw new AssertionError("Operation accepted");
    }

    private static Path root(Path parent, String name) throws IOException {
        return Files.createDirectory(parent.resolve(name));
    }

    private static Map<String, Object> stage(RecoverableUploads r, long size) throws IOException {
        return r.stage(A, "", "测试/目标", "文件.txt", size, () -> new ByteArrayInputStream(BYTES));
    }

    public static void main(String[] args) throws Exception {
        Path parent = Files.createTempDirectory(Path.of(args[0]), "upload-native-").toRealPath();
        Path first = root(parent, "copy");
        AtomicInteger fences = new AtomicInteger();
        RecoverableUploads.DirectorySync sync = p -> fences.incrementAndGet();
        RecoverableUploads r = new RecoverableUploads(first, sync, BYTES.length);
        var ready = stage(r, BYTES.length);
        String id = (String) ready.get("id");
        Path local = Path.of((String) ready.get("local"));
        check(fences.get() == 6 && "ready".equals(ready.get("state")) && Long.valueOf(BYTES.length).equals(ready.get("size")));
        check(java.util.Arrays.equals(BYTES, Files.readAllBytes(local)));
        var restarted = new RecoverableUploads(first, sync, BYTES.length);
        check(restarted.list(A).equals(List.of(ready)));
        check(restarted.list(B).isEmpty());
        rejected(() -> restarted.begin(B, id));
        rejected(() -> restarted.list("../" + A));
        rejected(() -> restarted.list(A.toUpperCase(java.util.Locale.ROOT)));
        rejected(() -> restarted.begin(A, "../" + id));
        rejected(() -> restarted.markQueued(A, id, KEY));
        for (String target : new String[]{"", "/top", "one/../two", "one//two", "one/.", "one\\two", "one" + (char)0}) {
            rejected(() -> restarted.stage(A, "", target, "a", 0, () -> new ByteArrayInputStream(new byte[0])));
        }
        rejected(() -> restarted.stage(A, "", ".", "../a", 0, () -> new ByteArrayInputStream(new byte[0])));
        rejected(() -> restarted.stage(A, "wrong/group", ".", "a", 0, () -> new ByteArrayInputStream(new byte[0])));
        rejected(() -> stage(restarted, BYTES.length + 1)); // reject known over limit before opening
        rejected(() -> stage(restarted, BYTES.length - 1)); // dishonest advertised length
        var unknown = stage(restarted, -1);
        check(Long.valueOf(BYTES.length).equals(unknown.get("size")));
        rejected(() -> restarted.stage(A, "", ".", "oversize", -1, () -> new ByteArrayInputStream(new byte[BYTES.length + 1])));
        var empty = restarted.stage(A, "", ".", "zero", 0, () -> new ByteArrayInputStream(new byte[0]));
        check(Long.valueOf(0).equals(empty.get("size")));
        check(restarted.list(A).size() == 3);

        var attempted = restarted.begin(A, id);
        check("uncertain".equals(attempted.get("state")));
        var afterSubmit = new RecoverableUploads(first, sync, BYTES.length);
        rejected(() -> afterSubmit.begin(A, id));
        rejected(() -> afterSubmit.markQueued(A, id, "../" + KEY));
        check(afterSubmit.markQueued(A, id, KEY));
        check(afterSubmit.markQueued(A, id, KEY));
        rejected(() -> afterSubmit.markQueued(A, id, B));
        var confirmed = new RecoverableUploads(first, sync, BYTES.length).list(A).stream()
            .filter(row -> id.equals(row.get("id"))).findFirst().orElseThrow();
        check("queued".equals(confirmed.get("state")) && KEY.equals(confirmed.get("key")));
        check(Files.isRegularFile(local));

        Path fault = root(parent, "fault");
        var full = new RecoverableUploads(fault, sync, BYTES.length);
        var target = stage(full, BYTES.length);
        String faultId = (String)target.get("id");
        var brokenFence = new RecoverableUploads(fault, p -> { throw new IOException("synthetic"); }, BYTES.length);
        rejected(() -> brokenFence.begin(A, faultId));
        check("uncertain".equals(full.list(A).get(0).get("state")));
        rejected(() -> full.begin(A, faultId));
        Path badSlot = Path.of((String)target.get("local")).getParent().getParent();
        Files.write(badSlot.resolve("intent"), new byte[32]);
        check(full.list(A).isEmpty());
        rejected(() -> full.begin(A, faultId));
        check(Files.isRegularFile(Path.of((String)target.get("local"))));

        Path truncated = root(parent, "truncated");
        var bigger = new RecoverableUploads(truncated, sync, BYTES.length + 1);
        rejected(() -> stage(bigger, BYTES.length + 1));
        check(bigger.list(A).isEmpty());
        var interrupted = new RecoverableUploads(truncated, p -> { throw new IOException("synthetic"); }, BYTES.length);
        rejected(() -> stage(interrupted, BYTES.length));
        check(bigger.list(A).isEmpty());

        Path race = root(parent, "race");
        var left = new RecoverableUploads(race, sync, BYTES.length);
        var right = new RecoverableUploads(race, sync, BYTES.length);
        String raceId = (String)stage(left, BYTES.length).get("id");
        CountDownLatch go = new CountDownLatch(1);
        AtomicInteger claims = new AtomicInteger();
        Thread one = new Thread(() -> claim(left, raceId, go, claims));
        Thread two = new Thread(() -> claim(right, raceId, go, claims));
        one.start(); two.start(); go.countDown(); one.join(); two.join();
        check(claims.get() == 1);

        Path linkRoot = root(parent, "links");
        var links = new RecoverableUploads(linkRoot, sync, BYTES.length);
        Path out = root(parent, "outside");
        Path link = linkRoot.resolve("recoverable-uploads-v1");
        try {
            Files.createSymbolicLink(link, out);
        } catch (IOException | UnsupportedOperationException unavailable) {
            System.out.println("Host cannot create symbolic links; link fixture skipped.");
            System.out.println("RecoverableUploadsCheck passed");
            return;
        }
        rejected(() -> stage(links, BYTES.length));
        rejected(() -> links.list(A));
        try (var files = Files.list(out)) { check(files.findAny().isEmpty()); }
        Files.delete(link);
        var entry = stage(links, BYTES.length);
        Path path = Path.of((String)entry.get("local"));
        Path outsideFile = Files.write(out.resolve("external"), BYTES);
        Files.move(path, path.resolveSibling("saved-fixture"));
        Files.createSymbolicLink(path, outsideFile);
        check(links.list(A).isEmpty());
        rejected(() -> links.begin(A, (String)entry.get("id")));
        System.out.println("RecoverableUploadsCheck passed (including links)");
    }

    private static void claim(RecoverableUploads uploads, String id, CountDownLatch go, AtomicInteger count) {
        try { go.await(); uploads.begin(A, id); count.incrementAndGet(); }
        catch (IOException ignored) { /* Exactly one CREATE_NEW wins. */ }
        catch (InterruptedException e) { throw new AssertionError(e); }
    }
}