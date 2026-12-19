package dev.wingdrive.mobile;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Arrays;
import java.util.Comparator;
import java.util.UUID;

/** Standalone host-Java checks; no device, account, Android runtime or networking. */
public final class DocumentsCheck {
    public static void main(String[] args) throws Exception {
        Path temporary = Files.createTempDirectory(Path.of(args[0]), "documents-test-");
        try {
            files(temporary);
            copies();
            lifecycle();
            System.out.println("Documents host checks passed");
        } finally {
            try (var paths = Files.walk(temporary)) {
                for (Path path : paths.sorted(Comparator.reverseOrder()).toList()) Files.delete(path);
            }
        }
    }

    private static void files(Path temp) throws Exception {
        Path trusted = Files.createDirectory(temp.resolve("private"));
        // Model the only accepted alias: the specifically trusted parent supplied by the OS.
        Path alias = Files.createDirectory(temp.resolve("child")).resolve("..").resolve("private");
        OwnedTransferFiles files = new OwnedTransferFiles(alias.toFile());
        Path first = Path.of(files.reserve("sample.bin"));
        Path second = Path.of(files.reserve("sample.bin"));
        check(!first.equals(second));
        check(Files.isDirectory(first.getParent()) && !Files.exists(first));
        check(UUID.fromString(first.getParent().getFileName().toString()) != null);
        bad(() -> files.existing(first.toString()));
        Files.write(first, new byte[]{42});
        check(first.equals(files.existing(first.toString()).toPath()));
        bad(() -> files.existingWithSize(first.toString(), 2));
        bad(() -> files.existingWithSize(first.toString(), -1));
        check(first.equals(files.existingWithSize(first.toString(), 1).toPath()));
        bad(() -> files.copyTo(first.toString(), 2, () -> {
            throw new AssertionError("Wrong source size opened the destination");
        }));
        var exported = new ByteArrayOutputStream();
        files.copyTo(first.toString(), 1, () -> exported);
        check(Arrays.equals(new byte[]{42}, exported.toByteArray()));
        bad(() -> files.copyTo(first.toString(), 1, () -> new ByteArrayOutputStream() {
            @Override public void close() throws IOException { throw new IOException(); }
        }));
        Path aliasFile = alias.resolve(trusted.relativize(first));
        check(first.equals(files.existing(aliasFile.toString()).toPath()));
        bad(() -> files.existing(first.getParent().resolve("..").resolve(first.getParent().getFileName())
            .resolve(first.getFileName()).toString()));
        Path unowned = Files.write(temp.resolve("not-owned"), new byte[]{43});
        bad(() -> files.existing(unowned.toString()));
        bad(() -> files.existing("relative"));
        for (String name : new String[]{"", "..", ".", "a/b", "a\\b", "a\0b", "a".repeat(256)})
            bad(() -> files.reserve(name));
        check(Arrays.equals(new byte[]{42}, Files.readAllBytes(first)));

        try {
            Files.createSymbolicLink(second, unowned);
        } catch (IOException | UnsupportedOperationException unavailable) {
            System.out.println("Host symlink API unavailable; skipping actual symlink fixture");
            return;
        }
        bad(() -> files.existing(second.toString()));
        Path linkedDirectory = trusted.resolve("transfers").resolve(UUID.randomUUID().toString());
        Files.createSymbolicLink(linkedDirectory, first.getParent());
        bad(() -> files.existing(linkedDirectory.resolve(first.getFileName()).toString()));
        Path alternative = Files.createDirectory(temp.resolve("other-private"));
        Files.createSymbolicLink(alternative.resolve("transfers"), trusted.resolve("transfers"));
        OwnedTransferFiles linkedRoot = new OwnedTransferFiles(alternative.toFile());
        bad(() -> linkedRoot.existing(alternative.resolve(trusted.relativize(first)).toString()));
        bad(() -> linkedRoot.reserve("should-not-write"));
    }

    private static void copies() throws Exception {
        byte[] payload = new byte[512 * 1024 + 10];
        new java.util.Random(5).nextBytes(payload);
        var out = new ByteArrayOutputStream();
        OwnedTransferFiles.copy(new ByteArrayInputStream(payload) {
            @Override public synchronized int read(byte[] b, int off, int len) {
                check(len <= 128 * 1024);
                return super.read(b, off, len);
            }
        }, out, payload.length);
        check(Arrays.equals(payload, out.toByteArray()));
        OwnedTransferFiles.copy(new ByteArrayInputStream(new byte[0]), out, 0);
        bad(() -> OwnedTransferFiles.copy(new ByteArrayInputStream(payload), out, payload.length + 1));
        bad(() -> OwnedTransferFiles.copy(new ByteArrayInputStream(payload), out, payload.length - 1));
        bad(() -> OwnedTransferFiles.copy(new ByteArrayInputStream(payload), null, payload.length));
        bad(() -> OwnedTransferFiles.copy(new ByteArrayInputStream(payload), new OutputStream() {
            @Override public void write(int b) throws IOException { throw new IOException(); }
        }, payload.length));
        bad(() -> OwnedTransferFiles.copy(new ByteArrayInputStream(payload), new ByteArrayOutputStream() {
            @Override public void flush() throws IOException { throw new IOException(); }
        }, payload.length));
    }

    private static void lifecycle() {
        DocumentSaveState<String> state = new DocumentSaveState<>();
        state.begin(12, "cancelled");
        check(state.busy() && state.acceptPicker(11) == null);
        check("cancelled".equals(state.acceptPicker(12)));
        check("cancelled".equals(state.finish(12)) && !state.busy()); // picker cancel
        state.begin(13, "writing");
        check(state.acceptPicker(12) == null && "writing".equals(state.acceptPicker(13)));
        check(state.busy() && state.acceptPicker(13) == null); // callback may be repeated
        try { state.begin(14, "duplicate"); throw new AssertionError(); }
        catch (IllegalStateException expected) { /* Pending until write+close completes. */ }
        check("writing".equals(state.close()) && state.closed());
        check(!state.busy() && state.finish(13) == null && state.close() == null);
    }

    private static void check(boolean condition) {
        if (!condition) throw new AssertionError();
    }

    private static void bad(IoAction action) throws Exception {
        try { action.run(); throw new AssertionError("expected IOException"); }
        catch (IOException expected) { /* rejected */ }
    }

    private interface IoAction { void run() throws Exception; }
}
