package kr.taeu.cohesion;

import android.content.Context;
import android.content.SharedPreferences;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.Base64;

import org.json.JSONException;
import org.json.JSONObject;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.security.KeyStore;
import java.util.Arrays;

import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

final class AccountStore {
    static final Object SESSION_LOCK = new Object();
    private static final String ALIAS = "cohesion-native-session";
    private final SharedPreferences prefs;

    record Account(String origin, long userId, String username, String access, String refresh) {
        boolean matches(String server, long user) {
            return origin.equals(server) && userId == user;
        }
    }

    AccountStore(Context context) {
        prefs = context.getSharedPreferences("native-session", Context.MODE_PRIVATE);
    }

    Account read() {
        synchronized (SESSION_LOCK) {
            try {
                String blob = prefs.getString("credentials", null);
                if (blob == null) return null;
                byte[] bytes = Base64.decode(blob, Base64.NO_WRAP);
                if (bytes.length < 12 + 16) throw new IllegalArgumentException("Invalid credential length");
                Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
                cipher.init(Cipher.DECRYPT_MODE, key(), new GCMParameterSpec(128, bytes, 0, 12));
                JSONObject data = new JSONObject(new String(
                        cipher.doFinal(bytes, 12, bytes.length - 12), StandardCharsets.UTF_8));
                return new Account(data.getString("origin"), data.getLong("user"),
                        data.getString("name"), data.getString("access"), data.getString("refresh"));
            } catch (GeneralSecurityException | JSONException | IllegalArgumentException exception) {
                clear();
                return null;
            } catch (IOException | RuntimeException exception) {
                return null;
            }
        }
    }

    void write(Account account) throws ApiClient.ApiError {
        synchronized (SESSION_LOCK) {
            try {
                JSONObject data = new JSONObject()
                        .put("origin", account.origin()).put("user", account.userId())
                        .put("name", account.username()).put("access", account.access())
                        .put("refresh", account.refresh());
                Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
                cipher.init(Cipher.ENCRYPT_MODE, key());
                byte[] encrypted = cipher.doFinal(data.toString().getBytes(StandardCharsets.UTF_8));
                byte[] iv = cipher.getIV();
                byte[] bytes = Arrays.copyOf(iv, iv.length + encrypted.length);
                System.arraycopy(encrypted, 0, bytes, iv.length, encrypted.length);
                boolean saved = prefs.edit().putString("credentials", Base64.encodeToString(bytes, Base64.NO_WRAP))
                        .putString("last_origin", account.origin()).commit();
                if (!saved) throw new IllegalStateException();
            } catch (Exception exception) {
                throw new ApiClient.ApiError(0, "로그인 정보를 기기에 저장할 수 없습니다.");
            }
        }
    }

    void clear() {
        synchronized (SESSION_LOCK) {
            prefs.edit().remove("credentials").apply();
        }
    }

    String lastOrigin() {
        return prefs.getString("last_origin", "");
    }

    private SecretKey key() throws GeneralSecurityException, IOException {
        KeyStore store = KeyStore.getInstance("AndroidKeyStore");
        store.load(null);
        if (store.containsAlias(ALIAS)) return (SecretKey) store.getKey(ALIAS, null);
        KeyGenerator generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore");
        generator.init(new KeyGenParameterSpec.Builder(ALIAS,
                KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                .setKeySize(256)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .build());
        return generator.generateKey();
    }
}
