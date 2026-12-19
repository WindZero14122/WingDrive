package dev.wingdrive.mobile;

import android.content.Intent;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.AtomicFile;
import java.io.File;
import java.io.FileOutputStream;
import java.security.KeyStore;
import java.security.SecureRandom;
import java.util.Arrays;
import java.util.HashMap;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;
import io.flutter.embedding.android.FlutterActivity;
import io.flutter.embedding.engine.FlutterEngine;
import io.flutter.plugin.common.MethodChannel;

public final class MainActivity extends FlutterActivity {
    private static final String ALIAS = "wingdrive.v1";
    private static final ExecutorService IO = Executors.newSingleThreadExecutor();

    private Documents documents;
    private MethodChannel documentsChannel;

    @Override public void configureFlutterEngine(FlutterEngine engine) {
        super.configureFlutterEngine(engine);
        documents = new Documents(this, IO);
        documentsChannel = new MethodChannel(engine.getDartExecutor().getBinaryMessenger(), "wingdrive/documents");
        documentsChannel.setMethodCallHandler(documents);
        new MethodChannel(engine.getDartExecutor().getBinaryMessenger(), "wingdrive/mobile")
            .setMethodCallHandler((call, result) -> {
                if (!call.method.equals("bootstrap")) { result.notImplemented(); return; }
                IO.execute(() -> {
                    try {
                        File root = getNoBackupFilesDir();
                        HashMap<String,Object> config = new HashMap<>();
                        config.put("root", root.getAbsolutePath());
                        config.put("exe", new File(getApplicationInfo().nativeLibraryDir, "libwingcore.so").getAbsolutePath());
                        byte[] key = dataKey(root);
                        try {
                            config.put("key", key);
                            result.success(config);
                        } finally { Arrays.fill(key, (byte)0); }
                    } catch (Exception e) { result.error("storage", "无法解锁本机存储", null); }
                });
            });
    }

    @Override public void cleanUpFlutterEngine(FlutterEngine engine) {
        if (documents != null) documents.close();
        if (documentsChannel != null) documentsChannel.setMethodCallHandler(null);
        documents = null;
        documentsChannel = null;
        super.cleanUpFlutterEngine(engine);
    }

    @Override protected void onActivityResult(int code, int status, Intent data) {
        if (documents != null && documents.complete(code, status, data)) return;
        super.onActivityResult(code, status, data);
    }

    private static byte[] dataKey(File root) throws Exception {
        KeyStore store = KeyStore.getInstance("AndroidKeyStore");
        store.load(null);
        AtomicFile wrapped = new AtomicFile(new File(root, "vault.key"));
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        SecretKey key = (SecretKey)store.getKey(ALIAS, null);
        if (wrapped.getBaseFile().exists()) {
            byte[] blob = wrapped.readFully();
            if (key == null || blob.length != 60) throw new IllegalStateException();
            cipher.init(Cipher.DECRYPT_MODE, key, new GCMParameterSpec(128, blob, 0, 12));
            return cipher.doFinal(blob, 12, 48);
        }
        if (new File(root, "WingDrive/session.v1.dpapi").exists()) throw new IllegalStateException();
        if (key == null) {
            KeyGenerator generator = KeyGenerator.getInstance("AES", "AndroidKeyStore");
            generator.init(new KeyGenParameterSpec.Builder(ALIAS,
                KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                .setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build());
            key = generator.generateKey();
        }
        cipher.init(Cipher.ENCRYPT_MODE, key);
        byte[] data = new byte[32];
        new SecureRandom().nextBytes(data);
        FileOutputStream out = wrapped.startWrite();
        try {
            out.write(cipher.getIV());
            out.write(cipher.doFinal(data));
            wrapped.finishWrite(out);
            return data;
        } catch (Exception e) {
            wrapped.failWrite(out);
            Arrays.fill(data, (byte)0);
            throw e;
        }
    }
}
