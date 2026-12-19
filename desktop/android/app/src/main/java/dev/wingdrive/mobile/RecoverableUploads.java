package dev.wingdrive.mobile;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.ByteBuffer;
import java.nio.channels.FileChannel;
import java.nio.charset.StandardCharsets;
import java.nio.file.DirectoryStream;
import java.nio.file.FileAlreadyExistsException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.BasicFileAttributes;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.function.Function;
import java.util.regex.Pattern;
import static java.nio.file.LinkOption.NOFOLLOW_LINKS;
import static java.nio.file.StandardCopyOption.ATOMIC_MOVE;
import static java.nio.file.StandardOpenOption.CREATE_NEW;
import static java.nio.file.StandardOpenOption.WRITE;

/** A local-only SAF staging journal; presence of a submission marker prevents replay. */
final class RecoverableUploads {
    static final long MAX_BYTES = 8L << 30;
    private static final int MAGIC = 0x57445531, MAX_METADATA = 16_384, DIGEST_BYTES = 32;
    private static final String RECORD = "intent", STARTED = "started", QUEUED = "queued";
    private static final byte[] START = {1}, DISCARD = {2};
    private static final Pattern TOKEN = Pattern.compile("[0-9a-f]{32}");
    private static final Pattern ID = Pattern.compile("[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}");
    private final Path base, journal;
    private final long maxBytes;
    private final SpaceProbe space;

    interface SpaceProbe { long available(Path base) throws IOException; }

    enum Phase {
        METADATA("upload_metadata"), SIZE("upload_size"), SPACE("upload_space"),
        STORAGE("upload_storage"), COPY("upload_copy"), SYNC("upload_sync"), PUBLISH("upload_publish");

        final String code;
        Phase(String code) { this.code = code; }
    }

    static final class StageFailure extends IOException {
        final Phase phase;
        StageFailure(Phase phase) { super(phase.code); this.phase = phase; }
    }
    private final DirectorySync sync;
    private final Function<BasicFileAttributes, Object> fileIdentity;

    interface DirectorySync { void force(Path directory) throws IOException; }
    interface Source { InputStream open() throws IOException; }

    RecoverableUploads(Path privateRoot, DirectorySync sync) throws IOException {
        this(privateRoot, sync, MAX_BYTES);
    }

    RecoverableUploads(Path privateRoot, DirectorySync sync, long maxBytes) throws IOException {
        this(privateRoot, sync, maxBytes, BasicFileAttributes::fileKey);
    }

    RecoverableUploads(Path privateRoot, DirectorySync sync, long maxBytes,
                       Function<BasicFileAttributes, Object> fileIdentity) throws IOException {
        this(privateRoot, sync, maxBytes, fileIdentity, base -> Files.getFileStore(base).getUsableSpace());
    }

    RecoverableUploads(Path privateRoot, DirectorySync sync, long maxBytes,
                       Function<BasicFileAttributes, Object> fileIdentity, SpaceProbe space) throws IOException {
        if (maxBytes < 0 || maxBytes > MAX_BYTES) throw new IOException("Invalid size bound");
        this.space = space;
        this.fileIdentity = fileIdentity;
        this.maxBytes = maxBytes;
        this.base = privateRoot.toRealPath();
        this.journal = base.resolve("recoverable-uploads-v1");
        this.sync = sync;
    }

    static void validateAccount(String account) throws IOException {
        if (account == null || !TOKEN.matcher(account).matches()) throw new IOException("Invalid upload account");
    }

    static void validateTarget(String family, String directory) throws IOException {
        if (family == null || family.length() > 256 || unsafe(family) || directory == null ||
            directory.length() > 4096 || !StandardCharsets.UTF_8.newEncoder().canEncode(directory))
            throw new IOException("Invalid upload destination");
        if (!directory.equals(".")) {
            for (String component : directory.split("/", -1)) validateName(component);
        }
    }

    private static boolean unsafe(String text) {
        return text.chars().anyMatch(ch -> ch == '/' || ch == '\\' || ch < 32 || ch == 127)
            || !StandardCharsets.UTF_8.newEncoder().canEncode(text);
    }

    private static void validateName(String name) throws IOException {
        if (name == null || name.trim().isEmpty() || name.equals(".") || name.equals("..")
            || unsafe(name) || name.getBytes(StandardCharsets.UTF_8).length > 255)
            throw new IOException("Invalid upload name");
    }

    Map<String, Object> stage(String account, String family, String directory, String name,
                             long expected, Source source) throws IOException {
        Attempt attempt = null;
        Phase phase = Phase.METADATA;
        try {
            validateAccount(account);
            validateTarget(family, directory);
            validateName(name);
            if (expected < -1 || expected > maxBytes) throw new StageFailure(Phase.SIZE);
            phase = Phase.SPACE;
            long usable = space.available(base);
            // Keep room for app/database writes; this is a check, not a reservation.
            long margin = 32L << 20;
            if (usable < margin) throw new StageFailure(Phase.SPACE);
            long budget = Math.min(maxBytes, usable - margin);
            if (expected > budget) throw new StageFailure(Phase.SPACE);
            phase = Phase.STORAGE;
            createOwnedDirectory(journal);
            Path accountFolder = journal.resolve(account);
            createOwnedDirectory(accountFolder);
            String id = UUID.randomUUID().toString();
            attempt = new Attempt(fileIdentity, base, journal, accountFolder);
            Path slot = attempt.directory(accountFolder.resolve(id));
            Path data = attempt.directory(slot.resolve("data"));
            Path local = data.resolve(name);
            long size;
            phase = Phase.COPY;
            try (InputStream in = source.open(); FileChannel out = attempt.file(local)) {
                if (in == null) throw new IOException("Missing upload data");
                size = copy(in, out, expected, budget);
                phase = Phase.SYNC;
                out.force(true);
            }
            sync.force(data);
            sync.force(slot);
            sync.force(accountFolder);
            sync.force(journal);
            sync.force(base);
            phase = Phase.PUBLISH;
            ByteArrayOutputStream buf = new ByteArrayOutputStream();
            try (DataOutputStream out = new DataOutputStream(buf)) {
                out.writeInt(MAGIC);
                out.writeUTF(account);
                out.writeUTF(id);
                out.writeUTF(family);
                out.writeUTF(directory);
                out.writeUTF(name);
                out.writeLong(size);
                String identity = copyIdentity(Files.readAttributes(local, BasicFileAttributes.class, NOFOLLOW_LINKS));
                if (identity != null) out.writeUTF(identity);
            }
            byte[] payload = buf.toByteArray();
            buf.write(digest(payload));
            Path pending = slot.resolve("intent-pending");
            try (FileChannel file = attempt.file(pending)) {
                write(file, ByteBuffer.wrap(buf.toByteArray()));
                file.force(true);
            }
            // An interrupted/failed rename is not proof that publication did not happen.
            attempt.mayBePublished = true;
            Files.move(pending, slot.resolve(RECORD), ATOMIC_MOVE);
            phase = Phase.SYNC;
            sync.force(slot);
            return read(account, id);
        } catch (IOException | RuntimeException e) {
            if (attempt != null) attempt.removeUnpublished();
            if (e instanceof StageFailure failure) throw failure;
            throw new StageFailure(phase);
        }
    }

    private static final class Attempt {
        private final class Owned {
            final Path path;
            final Object key;
            final boolean directory;

            Owned(Path path, boolean directory) throws IOException {
                this.path = path;
                this.directory = directory;
                BasicFileAttributes attrs = Files.readAttributes(path, BasicFileAttributes.class, NOFOLLOW_LINKS);
                if (directory ? !attrs.isDirectory() : !attrs.isRegularFile())
                    throw new IOException("Invalid private upload path");
                key = fileIdentity.apply(attrs);
            }

            boolean stillOwned() throws IOException {
                BasicFileAttributes attrs = Files.readAttributes(path, BasicFileAttributes.class, NOFOLLOW_LINKS);
                return key != null && key.equals(fileIdentity.apply(attrs))
                    && (directory ? attrs.isDirectory() : attrs.isRegularFile());
            }
        }

        private final List<Owned> parents = new ArrayList<>(), created = new ArrayList<>();
        private boolean mayBePublished;

        private final Function<BasicFileAttributes, Object> fileIdentity;

        Attempt(Function<BasicFileAttributes, Object> fileIdentity, Path... ancestors) throws IOException {
            this.fileIdentity = fileIdentity;
            for (Path path : ancestors) parents.add(new Owned(path, true));
        }

        Path directory(Path path) throws IOException {
            Files.createDirectory(path);
            created.add(new Owned(path, true));
            return path;
        }

        FileChannel file(Path path) throws IOException {
            FileChannel file = FileChannel.open(path, CREATE_NEW, WRITE);
            try {
                created.add(new Owned(path, false));
                return file;
            } catch (IOException | RuntimeException e) {
                try { file.close(); }
                catch (IOException close) { e.addSuppressed(close); }
                throw e;
            }
        }

        boolean ownsParents() throws IOException {
            for (Owned parent : parents) if (!parent.stillOwned()) return false;
            return true;
        }

        void removeUnpublished() {
            if (mayBePublished || created.isEmpty()) return;
            try {
                for (Owned parent : parents) if (!parent.stillOwned()) return;
                Path slot = created.get(0).path;
                if (!created.get(0).stillOwned() ||
                    !Files.notExists(slot.resolve(RECORD), NOFOLLOW_LINKS) ||
                    !Files.notExists(slot.resolve(STARTED), NOFOLLOW_LINKS) ||
                    !Files.notExists(slot.resolve(QUEUED), NOFOLLOW_LINKS)) return;
                for (Owned file : created) if (!file.stillOwned()) return;
                // No scans or recursion: unlink only exact files owned by this attempt.
                // Nonempty directories are never forcibly removed.
                for (int i = created.size() - 1; i >= 0; i--) {
                    Owned file = created.get(i);
                    for (Owned parent : parents) if (!parent.stillOwned()) return;
                    for (int j = 0; j <= i; j++) if (!created.get(j).stillOwned()) return;
                    Files.delete(file.path);
                }
            } catch (IOException | RuntimeException ignored) {
                // Unable to prove ownership or remove an entry. Keep the original failure.
            }
        }
    }

    List<Map<String, Object>> list(String account) throws IOException {
        validateAccount(account);
        List<Map<String, Object>> result = new ArrayList<>();
        if (Files.notExists(journal, NOFOLLOW_LINKS)) return result;
        requireDirectory(journal);
        Path accountFolder = journal.resolve(account);
        if (Files.notExists(accountFolder, NOFOLLOW_LINKS)) return result;
        requireDirectory(accountFolder);
        try (DirectoryStream<Path> paths = Files.newDirectoryStream(accountFolder)) {
            for (Path path : paths) {
                try {
                    Map<String, Object> row = read(account, path.getFileName().toString());
                    // A failed fence after rename was not an acknowledged READY.
                    // Before exposing a visible recovered READY, retry its directory fence.
                    if ("ready".equals(row.get("state"))) sync.force(path);
                    result.add(row);
                }
                catch (IOException | IllegalArgumentException ignored) {
                    // Never expose, adopt, replay or delete an invalid or incomplete slot.
                }
            }
        }
        return result;
    }

    Map<String, Object> begin(String account, String id) throws IOException {
        Map<String, Object> row = read(account, id);
        if (!"ready".equals(row.get("state"))) throw new IOException("Upload is not ready");
        Path slot = slot(account, id);
        // CREATE_NEW exclusively claims the attempt, across instances and Activity recreation.
        // Even an empty/partial marker makes the attempt uncertain. Never remove it.
        writeNew(slot.resolve(STARTED), START);
        sync.force(slot);
        row.put("state", "uncertain");
        row.put("discardable", false);
        return row;
    }

    boolean discardReady(String account, String id) throws IOException {
        Map<String, Object> row = read(account, id);
        if (!"ready".equals(row.get("state")) || !Boolean.TRUE.equals(row.get("discardable")))
            throw new IOException("Upload is not eligible for discard");
        Path slot = slot(account, id), owner = slot.getParent(), data = slot.resolve("data");
        Path local = data.resolve((String)row.get("name"));
        Attempt watch = new Attempt(fileIdentity, base, journal, owner, slot, data);
        var original = watch.new Owned(local, false);
        if (!watch.ownsParents() || !original.stillOwned()) throw new IOException("Private file changed");
        // Share the one exclusive claim with begin(). A partial, failed or
        // persisted discard marker never makes the row eligible to enqueue again.
        writeNew(slot.resolve(STARTED), DISCARD);
        sync.force(slot);
        if (!watch.ownsParents() || !original.stillOwned() ||
            !"uncertain".equals(read(account, id).get("state")))
            throw new IOException("Private file changed");
        Files.delete(local);
        sync.force(data);
        return true;
    }

    boolean markQueued(String account, String id, String key) throws IOException {
        if (key == null || !TOKEN.matcher(key).matches()) throw new IOException("Invalid upload key");
        Map<String, Object> row = read(account, id);
        Path slot = slot(account, id);
        if ("queued".equals(row.get("state"))) {
            if (!key.equals(row.get("key"))) throw new IOException("Upload key changed");
            sync.force(slot);
            return true;
        }
        if (!"uncertain".equals(row.get("state")) ||
            !Arrays.equals(bounded(slot.resolve(STARTED), START.length), START))
            throw new IOException("Upload was not submitted");
        // Caller has externally verified exact immutable job identity. Native has no queue access.
        writeNew(slot.resolve(QUEUED), key.getBytes(StandardCharsets.US_ASCII));
        sync.force(slot);
        return true;
    }

    private Map<String, Object> read(String account, String id) throws IOException {
        Path slot = slot(account, id);
        byte[] bytes = bounded(slot.resolve(RECORD), MAX_METADATA);
        if (bytes.length <= DIGEST_BYTES) throw new IOException("Invalid upload record");
        byte[] payload = Arrays.copyOf(bytes, bytes.length - DIGEST_BYTES);
        if (!MessageDigest.isEqual(digest(payload), Arrays.copyOfRange(bytes, payload.length, bytes.length)))
            throw new IOException("Invalid upload record");
        try (DataInputStream in = new DataInputStream(new ByteArrayInputStream(payload))) {
            if (in.readInt() != MAGIC || !account.equals(in.readUTF()) || !id.equals(in.readUTF()))
                throw new IOException("Invalid upload record");
            String family = in.readUTF(), directory = in.readUTF(), name = in.readUTF();
            validateTarget(family, directory);
            validateName(name);
            long size = in.readLong();
            String originalIdentity = in.available() == 0 ? null : in.readUTF();
            if (size < 0 || size > MAX_BYTES ||
                (originalIdentity != null && originalIdentity.length() != 64) || in.read() != -1)
                throw new IOException("Invalid upload record");
            Path data = slot.resolve("data");
            requireDirectory(data);
            Path local = data.resolve(name);
            BasicFileAttributes attrs = Files.readAttributes(local, BasicFileAttributes.class, NOFOLLOW_LINKS);
            if (!attrs.isRegularFile() || attrs.size() != size) throw new IOException("Invalid staged upload");
            if (originalIdentity != null && !originalIdentity.equals(copyIdentity(attrs)))
                throw new IOException("Private file changed");
            Path started = slot.resolve(STARTED), queued = slot.resolve(QUEUED);
            if (Files.notExists(started, NOFOLLOW_LINKS) && Files.notExists(queued, NOFOLLOW_LINKS))
                return row(id, local, name, size, family, directory, "ready", null, originalIdentity != null);
            try {
                if (Arrays.equals(bounded(started, START.length), START)) {
                    String key = new String(bounded(queued, 32), StandardCharsets.US_ASCII);
                    if (TOKEN.matcher(key).matches())
                        return row(id, local, name, size, family, directory, "queued", key, false);
                }
            } catch (IOException ignored) { /* Missing/partial/unsafe marker cannot be replayed. */ }
            return row(id, local, name, size, family, directory, "uncertain", null, false);
        }
    }

    private Path slot(String account, String id) throws IOException {
        validateAccount(account);
        if (id == null || !ID.matcher(id).matches()) throw new IOException("Invalid upload identifier");
        requireDirectory(journal);
        Path owner = journal.resolve(account);
        requireDirectory(owner);
        Path slot = owner.resolve(id);
        requireDirectory(slot);
        return slot;
    }

    private static Map<String, Object> row(String id, Path file, String name, long size, String family,
                                            String directory, String state, String key, boolean sameCopy) {
        Map<String, Object> row = new HashMap<>();
        row.put("id", id);
        row.put("local", file.toString());
        row.put("name", name);
        row.put("size", size);
        row.put("family", family);
        row.put("directory", directory);
        row.put("state", state);
        if (key != null) row.put("key", key);
        row.put("discardable", "ready".equals(state) && sameCopy);
        return row;
    }

    private static long copy(InputStream in, FileChannel out, long expected, long budget) throws IOException {
        byte[] buf = new byte[128 * 1024];
        long total = 0, limit = expected >= 0 ? expected : budget;
        for (int count; (count = in.read(buf)) != -1;) {
            if (count == 0) {
                int one = in.read();
                if (one == -1) break;
                buf[0] = (byte)one;
                count = 1;
            }
            if (count > limit - total) throw new StageFailure(Phase.SIZE);
            total += count;
            write(out, ByteBuffer.wrap(buf, 0, count));
        }
        if (expected >= 0 && total != expected) throw new StageFailure(Phase.SIZE);
        return total;
    }

    private static void createOwnedDirectory(Path path) throws IOException {
        try { Files.createDirectory(path); }
        catch (FileAlreadyExistsException ignored) { /* Validate existing directory without following links. */ }
        requireDirectory(path);
    }

    private static void requireDirectory(Path path) throws IOException {
        if (!Files.isDirectory(path, NOFOLLOW_LINKS)) throw new IOException("Invalid recovery directory");
    }

    private static byte[] bounded(Path path, int limit) throws IOException {
        if (!Files.isRegularFile(path, NOFOLLOW_LINKS)) throw new IOException("Invalid upload record");
        try (InputStream input = Files.newInputStream(path, NOFOLLOW_LINKS)) {
            byte[] bytes = new byte[limit + 1];
            int size = 0;
            for (int n; size < bytes.length && (n = input.read(bytes, size, bytes.length - size)) > 0;) size += n;
            if (size > limit) throw new IOException("Upload record too large");
            return Arrays.copyOf(bytes, size);
        }
    }

    private String copyIdentity(BasicFileAttributes attrs) {
        Object key = fileIdentity.apply(attrs);
        if (key == null || !attrs.isRegularFile()) return null;
        String value = key + "\n" + attrs.size() + "\n" + attrs.lastModifiedTime() + "\n" + attrs.creationTime();
        StringBuilder hex = new StringBuilder(64);
        for (byte b : digest(value.getBytes(StandardCharsets.UTF_8))) {
            hex.append(Character.forDigit((b >>> 4) & 15, 16));
            hex.append(Character.forDigit(b & 15, 16));
        }
        return hex.toString();
    }

    private static byte[] digest(byte[] data) {
        try { return MessageDigest.getInstance("SHA-256").digest(data); }
        catch (NoSuchAlgorithmException e) { throw new IllegalStateException(e); }
    }

    private static void writeNew(Path file, byte[] data) throws IOException {
        try (FileChannel out = FileChannel.open(file, CREATE_NEW, WRITE)) {
            write(out, ByteBuffer.wrap(data));
            out.force(true);
        }
    }

    private static void write(FileChannel out, ByteBuffer data) throws IOException {
        while (data.hasRemaining()) out.write(data);
    }
}
