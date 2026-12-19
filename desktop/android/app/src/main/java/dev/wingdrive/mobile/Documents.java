package dev.wingdrive.mobile;

import android.app.Activity;
import android.content.Intent;
import android.net.Uri;
import io.flutter.plugin.common.MethodCall;
import io.flutter.plugin.common.MethodChannel;
import java.io.File;
import java.io.IOException;
import java.util.Map;
import java.util.concurrent.Executor;
import java.util.concurrent.atomic.AtomicInteger;

final class Documents implements MethodChannel.MethodCallHandler {
    // Non-reused within this process, including Flutter engine/Activity recreation.
    private static final int FIRST_REQUEST = 0x4000, LAST_REQUEST = 0x7fff;
    private static final AtomicInteger NEXT_REQUEST = new AtomicInteger(FIRST_REQUEST);
    private final Activity activity;
    private final Executor io;
    private final DocumentSaveState<MethodChannel.Result> state = new DocumentSaveState<>();
    private final UploadDocuments uploads;
    private File source;
    private long sourceSize;

    Documents(Activity activity, Executor io) {
        this.activity = activity;
        this.io = io;
        this.uploads = new UploadDocuments(activity, io);
    }

    static int nextRequest() throws IOException {
        int code = NEXT_REQUEST.getAndUpdate(value -> value <= LAST_REQUEST ? value + 1 : value);
        if (code > LAST_REQUEST) throw new IOException();
        return code;
    }

    private OwnedTransferFiles files() throws IOException {
        return new OwnedTransferFiles(activity.getNoBackupFilesDir());
    }

    @Override public void onMethodCall(MethodCall call, MethodChannel.Result result) {
        if (UploadDocuments.handles(call.method)) {
            uploads.call(call, result, state.busy());
            return;
        }
        boolean reserve = call.method.equals("reserve");
        if (!reserve && !call.method.equals("save")) { result.notImplemented(); return; }
        if (state.closed()) { result.error("closed", "The document picker is no longer available.", null); return; }
        if (state.busy() || (!reserve && uploads.busy())) { result.error("busy", "Another document save is already in progress.", null); return; }
        int code = 0;
        try {
            if (reserve) {
                if (!(call.arguments instanceof String argument)) throw new IOException();
                result.success(files().reserve(argument));
                return;
            }
            if (!(call.arguments instanceof Map<?, ?> args) || !(args.get("path") instanceof String path))
                throw new IOException();
            Object size = args.get("expectedSize");
            if (!(size instanceof Integer) && !(size instanceof Long)) throw new IOException();
            sourceSize = ((Number)size).longValue();
            source = files().existingWithSize(path, sourceSize);
            code = NEXT_REQUEST.getAndUpdate(value -> value <= LAST_REQUEST ? value + 1 : value);
            if (code > LAST_REQUEST) throw new IOException();
            state.begin(code, result);
            Intent picker = new Intent(Intent.ACTION_CREATE_DOCUMENT)
                .addCategory(Intent.CATEGORY_OPENABLE).setType("application/octet-stream")
                .putExtra(Intent.EXTRA_TITLE, source.getName());
            activity.startActivityForResult(picker, code);
        } catch (Exception e) {
            state.finish(code);
            source = null;
            result.error("document", "Could not access the download or open the document picker.", null);
        }
    }

    boolean complete(int code, int status, Intent data) {
        if (uploads.complete(code, status, data)) return true;
        if (code < FIRST_REQUEST || code >= NEXT_REQUEST.get()) return false;
        if (state.acceptPicker(code) == null) return true;
        if (status == Activity.RESULT_CANCELED) {
            finish(code, null, false);
            return true;
        }
        Uri uri = data == null ? null : data.getData();
        if (status != Activity.RESULT_OK || uri == null || !"content".equals(uri.getScheme())) {
            finish(code, null, true);
            return true;
        }

        File pendingSource = source;
        long pendingSize = sourceSize;
        try {
            io.execute(() -> {
                if (state.closed()) return;
                try {
                    files().copyTo(pendingSource.getPath(), pendingSize,
                        () -> activity.getContentResolver().openOutputStream(uri, "wt"));
                    activity.runOnUiThread(() -> finish(code, true, false));
                } catch (Exception e) {
                    activity.runOnUiThread(() -> finish(code, null, true));
                }
            });
        } catch (RuntimeException e) {
            finish(code, null, true);
        }
        return true;
    }

    private void finish(int code, Boolean value, boolean failed) {
        MethodChannel.Result result = state.finish(code);
        if (result == null) return;
        source = null;
        if (failed) result.error("document", "Save failed. The destination may be incomplete; the private download was kept.", null);
        else result.success(value);
    }

    void close() {
        uploads.close();
        MethodChannel.Result result = state.close();
        source = null;
        if (result != null) result.error("closed", "Save interrupted. The private download was kept.", null);
    }
}
