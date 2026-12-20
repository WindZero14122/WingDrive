package dev.wingdrive.mobile;

import android.app.Activity;
import android.content.Intent;
import android.net.Uri;
import android.os.Build;
import android.os.StatFs;
import android.provider.OpenableColumns;
import android.system.Os;
import android.system.OsConstants;
import io.flutter.plugin.common.MethodCall;
import io.flutter.plugin.common.MethodChannel;
import java.io.FileDescriptor;
import java.io.IOException;
import java.nio.file.Path;
import java.nio.file.attribute.BasicFileAttributes;
import java.util.Map;
import java.util.concurrent.Executor;

/** Upload-only entries in the existing documents channel. The export state is separate. */
final class UploadDocuments {
    private final Activity activity;
    private final Executor io;
    private final DocumentSaveState<MethodChannel.Result> state = new DocumentSaveState<>();
    private int pendingCode;
    private Target pending;

    private static final class Target {
        final String account, family, directory;
        Target(String account, String family, String directory) {
            this.account = account;
            this.family = family;
            this.directory = directory;
        }
    }

    UploadDocuments(Activity activity, Executor io) {
        this.activity = activity;
        this.io = io;
    }

    static boolean handles(String method) {
        return method.equals("pickRecoverableUpload") || method.equals("listRecoverableUploads")
            || method.equals("beginRecoverableUpload") || method.equals("markRecoverableUploadQueued")
            || method.equals("discardRecoverableUpload") || method.equals("releaseCompletedRecoverableUpload")
            || method.equals("acknowledgeRecoverableUploadRelease");
    }

    boolean busy() { return state.busy(); }

    void call(MethodCall call, MethodChannel.Result result, boolean exportBusy) {
        if (state.closed()) { result.error("closed", "文件选择器已关闭。", null); return; }
        int code = 0;
        try {
            if (!(call.arguments instanceof Map<?, ?> args)) throw new IOException();
            String account = text(args, "account");
            RecoverableUploads.validateAccount(account);
            if (call.method.equals("pickRecoverableUpload")) {
                if (state.busy() || exportBusy) {
                    result.error("busy", "已有文件操作正在处理。", null);
                    return;
                }
                String family = text(args, "family"), directory = text(args, "directory");
                RecoverableUploads.validateTarget(family, directory);
                code = Documents.nextRequest();
                state.begin(code, result);
                pendingCode = code;
                pending = new Target(account, family, directory);
                activity.startActivityForResult(new Intent(Intent.ACTION_OPEN_DOCUMENT)
                    .addCategory(Intent.CATEGORY_OPENABLE)
                    .setType("*/*")
                    .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION), code);
                return;
            }
            String id = call.method.equals("listRecoverableUploads") ? null : text(args, "id");
            boolean completion = call.method.equals("releaseCompletedRecoverableUpload") ||
                call.method.equals("acknowledgeRecoverableUploadRelease");
            String key = completion || call.method.equals("markRecoverableUploadQueued") ? text(args, "key") : null;
            String proof = completion ? text(args, "proofId") : null;
            String identity = completion ? text(args, "stagedIdentity") : null;
            String sha = completion ? text(args, "contentSha256") : null;
            io.execute(() -> {
                if (state.closed()) { result.error("closed", "文件选择器已关闭。", null); return; }
                try {
                    RecoverableUploads uploads = journal();
                    switch (call.method) {
                        case "listRecoverableUploads": result.success(uploads.list(account)); break;
                        case "beginRecoverableUpload": result.success(uploads.begin(account, id)); break;
                        case "markRecoverableUploadQueued": result.success(uploads.markQueued(account, id, key)); break;
                        case "discardRecoverableUpload": result.success(uploads.discardReady(account, id)); break;
                        case "releaseCompletedRecoverableUpload":
                            result.success(uploads.releaseCompleted(account, id, key, proof, identity, sha)); break;
                        case "acknowledgeRecoverableUploadRelease":
                            result.success(uploads.acknowledgeRelease(account, id, key, proof, identity, sha)); break;
                        default: result.notImplemented();
                    }
                } catch (Exception e) { recoveryError(result); }
            });
        } catch (Exception e) {
            if (code != 0 && pendingCode == code) {
                state.finish(code);
                pendingCode = 0;
                pending = null;
            }
            recoveryError(result);
        }
    }

    boolean complete(int code, int status, Intent data) {
        if (pendingCode == 0 || pendingCode != code) return false;
        if (state.acceptPicker(code) == null) return true;
        if (status == Activity.RESULT_CANCELED) {
            finish(code, null, null);
            return true;
        }
        Uri uri = data == null ? null : data.getData();
        if (status != Activity.RESULT_OK || uri == null || !"content".equals(uri.getScheme())
            || uri.getAuthority() == null || uri.getAuthority().isEmpty()) {
            finish(code, null, RecoverableUploads.Phase.METADATA);
            return true;
        }
        Target target = pending;
        try {
            io.execute(() -> {
                if (state.closed()) return;
                try {
                    Map<String, Object> row = copy(uri, target);
                    activity.runOnUiThread(() -> finish(code, row, null));
                } catch (RecoverableUploads.StageFailure e) {
                    activity.runOnUiThread(() -> finish(code, null, e.phase));
                } catch (Exception e) {
                    activity.runOnUiThread(() -> finish(code, null, RecoverableUploads.Phase.STORAGE));
                }
            });
        } catch (RuntimeException e) {
            finish(code, null, RecoverableUploads.Phase.STORAGE);
        }
        return true;
    }

    private Map<String, Object> copy(Uri uri, Target target) throws IOException {
        var resolver = activity.getContentResolver();
        String name;
        long size = -1;
        try (var data = resolver.query(uri, new String[]{OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE},
                                      null, null, null)) {
            if (data == null || !data.moveToFirst()) throw new IOException();
            int column = data.getColumnIndex(OpenableColumns.DISPLAY_NAME);
            if (column < 0 || data.isNull(column)) throw new IOException();
            name = data.getString(column);
            column = data.getColumnIndex(OpenableColumns.SIZE);
            if (column >= 0 && !data.isNull(column)) {
                size = data.getLong(column);
                if (size < 0) throw new IOException();
            }
        } catch (IOException | RuntimeException e) {
            throw new RecoverableUploads.StageFailure(RecoverableUploads.Phase.METADATA);
        }
        return journal().stage(target.account, target.family, target.directory, name, size,
            () -> resolver.openInputStream(uri));
    }

    private RecoverableUploads journal() throws IOException {
        // Query the private filesystem directly; Android NIO's FileStore lookup
        // also needs a matching mount table entry, which is not needed here.
        return new RecoverableUploads(activity.getNoBackupFilesDir().toPath(), UploadDocuments::syncDirectory,
            RecoverableUploads.MAX_BYTES, BasicFileAttributes::fileKey,
            directory -> new StatFs(directory.toString()).getAvailableBytes(), UPLOAD_STAGE_IDENTITY);
    }


    private static final RecoverableUploads.StableIdentity UPLOAD_STAGE_IDENTITY =
        new RecoverableUploads.StableIdentity() {
            @Override
            public String read(Path local, BasicFileAttributes attrs) throws IOException {
                return stagedIdentities(local, attrs)[0];
            }

            @Override
            public boolean matches(Path local, BasicFileAttributes attrs, String expected) throws IOException {
                String[] current = stagedIdentities(local, attrs);
                return expected.equals(current[0]) || expected.equals(current[1]);
            }
        };

    private static String[] stagedIdentities(Path local, BasicFileAttributes attrs) throws IOException {
        try {
            var one = Os.lstat(local.toString());
            var instant = attrs.lastModifiedTime().toInstant();
            var two = Os.lstat(local.toString());
            if (!attrs.isRegularFile() || !OsConstants.S_ISREG(one.st_mode) ||
                one.st_mode != two.st_mode || one.st_dev != two.st_dev || one.st_ino != two.st_ino ||
                one.st_nlink != 1 || two.st_nlink != 1 || one.st_size != attrs.size() ||
                one.st_size != two.st_size || one.st_mtime != instant.getEpochSecond() ||
                one.st_mtime != two.st_mtime || one.st_ctime != two.st_ctime)
                throw new IOException("Private file changed");
            // Native nanosecond timestamps are public on API 27+. Java NIO can
            // truncate mtime to microseconds; old records keep their identity.
            int nanos = instant.getNano();
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O_MR1) {
                long nativeNanos = one.st_mtim.tv_nsec;
                if (nativeNanos < 0 || nativeNanos >= 1_000_000_000L ||
                    one.st_mtim.tv_sec != two.st_mtim.tv_sec || nativeNanos != two.st_mtim.tv_nsec ||
                    (nanos != nativeNanos && nanos != nativeNanos / 1000 * 1000))
                    throw new IOException("Private file changed");
                nanos = (int)nativeNanos;
            }
            String exact = RecoverableUploads.stageIdentity(one.st_dev, one.st_ino, one.st_size,
                instant.getEpochSecond(), nanos, one.st_ctime);
            String legacy = RecoverableUploads.stageIdentity(one.st_dev, one.st_ino, one.st_size,
                instant.getEpochSecond(), nanos / 1000 * 1000, one.st_ctime);
            return new String[] { exact, legacy };
        } catch (android.system.ErrnoException e) {
            throw new IOException("Cannot attest private upload file");
        }
    }

    private static void syncDirectory(Path directory) throws IOException {
        try {
            FileDescriptor fd = Os.open(directory.toString(),
                OsConstants.O_RDONLY | OsConstants.O_NOFOLLOW | OsConstants.O_CLOEXEC, 0);
            try {
                if (!OsConstants.S_ISDIR(Os.fstat(fd).st_mode))
                    throw new IOException("Private upload storage is not a directory");
                Os.fsync(fd);
            }
            finally { Os.close(fd); }
        } catch (android.system.ErrnoException e) {
            throw new IOException("Cannot sync private upload storage", e);
        }
    }

    private void finish(int code, Map<String, Object> row, RecoverableUploads.Phase failure) {
        MethodChannel.Result result = state.finish(code);
        if (result == null) return;
        pendingCode = 0;
        pending = null;
        if (failure != null) result.error(failure.code, null, null);
        else result.success(row);
    }

    void close() {
        MethodChannel.Result result = state.close();
        pendingCode = 0;
        pending = null;
        if (result != null) result.error("closed", "选择已中断。", null);
    }

    private static String text(Map<?, ?> args, String field) throws IOException {
        if (args.get(field) instanceof String value) return value;
        throw new IOException();
    }

    private static void recoveryError(MethodChannel.Result result) {
        result.error("upload_document", "无法处理本机上传副本。请检查本机空间和上传状态。", null);
    }
}
