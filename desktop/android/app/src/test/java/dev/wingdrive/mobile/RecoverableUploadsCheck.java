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

    private static void stageFailure(RecoverableUploads.Phase phase, Checked action) throws Exception {
        try { action.run(); }
        catch (RecoverableUploads.StageFailure e) {
            check(e.phase == phase && phase.code.equals(e.getMessage()) && e.getCause() == null);
            return;
        }
        throw new AssertionError("Expected sanitized stage failure");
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

        Path diagnostics = root(parent, "diagnostics");
        var low = new RecoverableUploads(diagnostics, sync, BYTES.length, a -> a.fileKey(), p -> (32L << 20) + BYTES.length - 1);
        stageFailure(RecoverableUploads.Phase.SPACE, () -> stage(low, BYTES.length));
        var noProbe = new RecoverableUploads(diagnostics, sync, BYTES.length, a -> a.fileKey(),
            p -> { throw new IOException("private-path example"); });
        stageFailure(RecoverableUploads.Phase.SPACE, () -> stage(noProbe, BYTES.length));
        check(Files.notExists(diagnostics.resolve("recoverable-uploads-v1")));
        stageFailure(RecoverableUploads.Phase.SIZE, () -> stage(r, BYTES.length + 1));
        stageFailure(RecoverableUploads.Phase.METADATA,
            () -> r.stage(A, "", ".", "..", 0, () -> new ByteArrayInputStream(new byte[0])));
        stageFailure(RecoverableUploads.Phase.COPY,
            () -> r.stage(A, "", ".", "read-fault", -1, () -> { throw new IOException("private-provider"); }));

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
        var bigger = cleanupFixture(truncated, sync, BYTES.length + 1);
        rejected(() -> stage(bigger, BYTES.length + 1));
        check(bigger.list(A).isEmpty());
        var interrupted = cleanupFixture(truncated, p -> { throw new IOException("synthetic"); }, BYTES.length);
        stageFailure(RecoverableUploads.Phase.SYNC, () -> stage(interrupted, BYTES.length));
        check(bigger.list(A).isEmpty());

        check(slotCount(truncated) == 0);
        rejected(() -> bigger.stage(A, "", ".", "not-open", -1, () -> { throw new IOException("open"); }));
        check(slotCount(truncated) == 0);
        rejected(() -> bigger.stage(A, "", ".", "not-closed", -1, () -> new ByteArrayInputStream(BYTES) {
            @Override public void close() throws IOException { throw new IOException("close"); }
        }));
        check(slotCount(truncated) == 0);
        // Failed first copy must not touch an older ready attempt or its bytes.
        var survivor = stage(bigger, BYTES.length);
        stageFailure(RecoverableUploads.Phase.SYNC, () -> stage(interrupted, BYTES.length));
        check(slotCount(truncated) == 1 && bigger.list(A).equals(List.of(survivor)));
        Path afterPublish = root(parent, "publication-fault");
        AtomicInteger publicationFences = new AtomicInteger();
        var lastFence = new RecoverableUploads(afterPublish, path -> {
            if (publicationFences.incrementAndGet() == 6) throw new IOException("post-rename");
        }, BYTES.length);
        rejected(() -> stage(lastFence, BYTES.length));
        check(slotCount(afterPublish) == 1);
        var recovered = new RecoverableUploads(afterPublish, sync, BYTES.length).list(A);
        check(recovered.size() == 1 && "ready".equals(recovered.get(0).get("state")));
        check(java.util.Arrays.equals(BYTES, Files.readAllBytes(Path.of((String)recovered.get(0).get("local")))));

        Path blocked = root(parent, "unexpected-marker");
        var blockedCleanup = cleanupFixture(blocked, path -> {
            if (path.getFileName().toString().equals("data")) {
                Files.createFile(path.getParent().resolve("started"));
                throw new IOException("unexpected marker");
            }
        }, BYTES.length);
        rejected(() -> stage(blockedCleanup, BYTES.length));
        check(slotCount(blocked) == 1);
        try (var slots = Files.list(blocked.resolve("recoverable-uploads-v1").resolve(A))) {
            Path preserved = slots.findFirst().orElseThrow().resolve("data").resolve("文件.txt");
            check(java.util.Arrays.equals(BYTES, Files.readAllBytes(preserved)));
        }

        Path deletion = root(parent, "ready-delete");
        var disposals = cleanupFixture(deletion, sync, BYTES.length);
        var removable = stage(disposals, BYTES.length);
        String removeId = (String)removable.get("id");
        Path removeLocal = Path.of((String)removable.get("local"));
        check(Boolean.TRUE.equals(removable.get("discardable")));
        rejected(() -> disposals.discardReady(B, removeId));
        check(Files.exists(removeLocal));
        check(disposals.discardReady(A, removeId));
        check(Files.notExists(removeLocal) && disposals.list(A).isEmpty());
        check(Files.isRegularFile(removeLocal.getParent().getParent().resolve("started")));
        rejected(() -> disposals.begin(A, removeId));

        var claimed = stage(disposals, BYTES.length);
        String claimedId = (String)claimed.get("id");
        disposals.begin(A, claimedId);
        rejected(() -> disposals.discardReady(A, claimedId));
        disposals.markQueued(A, claimedId, KEY);
        rejected(() -> disposals.discardReady(A, claimedId));
        check(Files.exists(Path.of((String)claimed.get("local"))));

        var changed = stage(disposals, BYTES.length);
        String changedId = (String)changed.get("id");
        Path changedLocal = Path.of((String)changed.get("local"));
        Files.setLastModifiedTime(changedLocal, java.nio.file.attribute.FileTime.fromMillis(1000));
        rejected(() -> disposals.discardReady(A, changedId));
        check(Files.exists(changedLocal));

        var staged = stage(disposals, BYTES.length);
        String stagedId = (String)staged.get("id");
        Path stagedLocal = Path.of((String)staged.get("local"));
        var failTombstone = cleanupFixture(deletion, p -> { throw new IOException("fence"); }, BYTES.length);
        rejected(() -> failTombstone.discardReady(A, stagedId));
        check(Files.exists(stagedLocal));
        rejected(() -> disposals.begin(A, stagedId));

        // A legacy record without a verifiable inode identity remains readable
        // but must never be used to delete an existing file.
        Path legacyFolder = root(parent, "legacy-delete");
        var legacy = new RecoverableUploads(legacyFolder, sync, BYTES.length, a -> null);
        var old = stage(legacy, BYTES.length);
        check(Boolean.FALSE.equals(old.get("discardable")));
        rejected(() -> legacy.discardReady(A, (String)old.get("id")));
        check(Files.exists(Path.of((String)old.get("local"))));

        Path dual = root(parent, "submit-or-delete");
        var competing = cleanupFixture(dual, sync, BYTES.length);
        var other = cleanupFixture(dual, sync, BYTES.length);
        String shared = (String)stage(competing, BYTES.length).get("id");
        CountDownLatch sharedStart = new CountDownLatch(1);
        AtomicInteger victories = new AtomicInteger();
        Thread discard = new Thread(() -> {
            try { sharedStart.await(); if (other.discardReady(A, shared)) victories.incrementAndGet(); }
            catch (IOException ignored) { /* the submit claim may win */ }
            catch (InterruptedException e) { throw new AssertionError(e); }
        });
        Thread submit = new Thread(() -> claim(competing, shared, sharedStart, victories));
        discard.start(); submit.start(); sharedStart.countDown(); discard.join(); submit.join();
        check(victories.get() == 1);

        check(RecoverableUploads.stageIdentity(-1L, 42, 3, 10, 2, 11)
            .equals("555396479b30c812fdf35d90f8bfd245167159ed838a3f433705a4bbf05326ac"));
        Path completed = root(parent, "completed");
        var release = completionFixture(completed, sync);
        var waiting = stage(release, BYTES.length);
        String completionId = (String)waiting.get("id");
        Path completedFile = Path.of((String)waiting.get("local"));
        String stamp = (String)waiting.get("stagedIdentity"), sha = (String)waiting.get("contentSha256");
        check(stamp.equals("a".repeat(64)) && sha.matches("[a-f0-9]{64}"));
        String proofId = "b".repeat(32);
        rejected(() -> release.releaseCompleted(A, completionId, KEY, proofId, stamp, sha));
        release.begin(A, completionId);
        rejected(() -> release.releaseCompleted(A, completionId, KEY, proofId, stamp, sha));
        release.markQueued(A, completionId, KEY);
        rejected(() -> release.releaseCompleted(B, completionId, KEY, proofId, stamp, sha));
        rejected(() -> release.releaseCompleted(A, completionId, B, proofId, stamp, sha));
        rejected(() -> release.releaseCompleted(A, completionId, KEY, proofId, stamp, "c".repeat(64)));
        check(Files.exists(completedFile));
        var badFence = completionFixture(completed, directory -> {
            if (directory.endsWith("data")) throw new IOException("synthetic post-unlink fence failure");
        });
        rejected(() -> badFence.releaseCompleted(A, completionId, KEY, proofId, stamp, sha));
        check(Files.notExists(completedFile));
        var released = release.list(A).stream().filter(x -> completionId.equals(x.get("id"))).findFirst().orElseThrow();
        check("released".equals(released.get("state")) && proofId.equals(released.get("proofId")));
        rejected(() -> release.releaseCompleted(A, completionId, KEY, "c".repeat(32), stamp, sha));
        check(release.releaseCompleted(A, completionId, KEY, proofId, stamp, sha));
        check(release.acknowledgeRelease(A, completionId, KEY, proofId, stamp, sha));
        check(release.acknowledgeRelease(A, completionId, KEY, proofId, stamp, sha));
        check(release.list(A).isEmpty());

        var tampered = stage(release, BYTES.length);
        String tamperedId = (String)tampered.get("id");
        Path tamperedFile = Path.of((String)tampered.get("local"));
        release.begin(A, tamperedId);
        release.markQueued(A, tamperedId, KEY);
        var mtime = Files.getLastModifiedTime(tamperedFile);
        Files.write(tamperedFile, new byte[BYTES.length]);
        Files.setLastModifiedTime(tamperedFile, mtime);
        rejected(() -> release.releaseCompleted(A, tamperedId, KEY, proofId, stamp, sha));
        check(Files.exists(tamperedFile));
        check(Files.notExists(tamperedFile.getParent().getParent().resolve("completed-release")));

        var absent = stage(release, BYTES.length);
        String absentId = (String)absent.get("id");
        release.begin(A, absentId);
        release.markQueued(A, absentId, KEY);
        Files.delete(Path.of((String)absent.get("local"))); // synthetic unproven absence
        rejected(() -> release.releaseCompleted(A, absentId, KEY, proofId, stamp, sha));
        rejected(() -> release.acknowledgeRelease(A, absentId, KEY, proofId, stamp, sha));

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

    private static RecoverableUploads completionFixture(Path root, RecoverableUploads.DirectorySync sync)
        throws IOException {
        return new RecoverableUploads(root, sync, BYTES.length,
            a -> a.fileKey() != null ? a.fileKey() : a.creationTime(), p -> 1L << 30,
            (local, attrs) -> "a".repeat(64));
    }

    private static RecoverableUploads cleanupFixture(Path root, RecoverableUploads.DirectorySync sync, long bytes)
        throws IOException {
        // The Windows JDK may expose no fileKey through NOFOLLOW attributes. Only this
        // synthetic stable-files fixture supplies fallback identity, never production.
        return new RecoverableUploads(root, sync, bytes, a -> a.fileKey() != null ? a.fileKey() : a.creationTime());
    }

    private static long slotCount(Path root) throws IOException {
        try (var entries = Files.list(root.resolve("recoverable-uploads-v1").resolve(A))) {
            return entries.count();
        }
    }

    private static void claim(RecoverableUploads uploads, String id, CountDownLatch go, AtomicInteger count) {
        try { go.await(); uploads.begin(A, id); count.incrementAndGet(); }
        catch (IOException ignored) { /* Exactly one CREATE_NEW wins. */ }
        catch (InterruptedException e) { throw new AssertionError(e); }
    }
}