package dev.wingdrive.mobile;

import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.channels.Channels;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.LinkOption;
import java.nio.file.Path;
import java.nio.file.StandardOpenOption;
import java.nio.file.attribute.BasicFileAttributes;
import java.util.UUID;

final class OwnedTransferFiles {
    private static final LinkOption NOFOLLOW = LinkOption.NOFOLLOW_LINKS;
    private final File originalRoot;
    private final File root;

    OwnedTransferFiles(File privateRoot) throws IOException {
        originalRoot = new File(privateRoot.getAbsoluteFile(), "transfers");
        // Android may alias the trusted no-backup parent (e.g. /data/user/0 to /data/data).
        // Do not canonicalize away links in the transfers root or any of its children.
        root = new File(privateRoot.toPath().toRealPath().toFile(), "transfers");
    }

    private static boolean validName(String name) {
        return name != null && !name.trim().isEmpty() && !name.equals(".") && !name.equals("..")
            && name.getBytes(StandardCharsets.UTF_8).length <= 255
            && name.chars().noneMatch(ch -> ch == '/' || ch == '\\' || ch < 32 || ch == 127);
    }

    private static BasicFileAttributes checked(File file) throws IOException {
        if (!file.equals(file.toPath().toRealPath().toFile())) throw new IOException();
        return Files.readAttributes(file.toPath(), BasicFileAttributes.class, NOFOLLOW);
    }

    String reserve(String name) throws IOException {
        if (!validName(name)) throw new IOException();
        try { Files.createDirectory(root.toPath()); }
        catch (java.nio.file.FileAlreadyExistsException ignored) { /* Validate existing root below. */ }
        if (!checked(root).isDirectory()) throw new IOException();
        Path directory = Files.createDirectory(new File(root, UUID.randomUUID().toString()).toPath());
        return directory.resolve(name).toString();
    }

    File existing(String path) throws IOException {
        if (path == null) throw new IOException();
        File file = new File(path);
        // File may normalize repeated separators; require its original spelling to match.
        if (!file.isAbsolute() || !file.getPath().equals(path) || !validName(file.getName())) throw new IOException();
        File directory = file.getParentFile();
        if (directory == null ||
            (!originalRoot.equals(directory.getParentFile()) && !root.equals(directory.getParentFile())))
            throw new IOException();
        try {
            if (!UUID.fromString(directory.getName()).toString().equals(directory.getName())) throw new IOException();
        } catch (IllegalArgumentException e) {
            throw new IOException();
        }
        File canonicalDirectory = new File(root, directory.getName());
        File canonicalFile = new File(canonicalDirectory, file.getName());
        if (!checked(root).isDirectory() || !checked(canonicalDirectory).isDirectory()
            || !checked(canonicalFile).isRegularFile()) throw new IOException();
        return canonicalFile;
    }

    File existingWithSize(String path, long expected) throws IOException {
        File file = existing(path);
        if (expected < 0 || checked(file).size() != expected) throw new IOException();
        return file;
    }

    void copyTo(String path, long expected, Destination destination) throws IOException {
        File file = existingWithSize(path, expected);
        try (var channel = Files.newByteChannel(file.toPath(), StandardOpenOption.READ, NOFOLLOW)) {
            if (channel.size() != expected) throw new IOException();
            // Never create/overwrite a destination when the source fails validation.
            try (OutputStream out = destination.open()) {
                copy(Channels.newInputStream(channel), out, expected);
            }
        }
    }

    interface Destination {
        OutputStream open() throws IOException;
    }

    static void copy(InputStream in, OutputStream out, long expected) throws IOException {
        if (in == null || out == null || expected < 0) throw new IOException();
        byte[] buffer = new byte[128 * 1024];
        long remaining = expected;
        for (int read; (read = in.read(buffer)) != -1;) {
            if (read == 0) {
                int first = in.read();
                if (first == -1) break;
                buffer[0] = (byte)first;
                read = 1;
            }
            if (read > remaining) throw new IOException();
            out.write(buffer, 0, read);
            remaining -= read;
        }
        if (remaining != 0) throw new IOException();
        out.flush();
    }
}
