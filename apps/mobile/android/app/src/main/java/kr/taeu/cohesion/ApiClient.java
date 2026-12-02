package kr.taeu.cohesion;

import android.net.Network;
import android.net.Uri;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;
import org.json.JSONTokener;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.InterruptedIOException;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;

import static kr.taeu.cohesion.AccountStore.SESSION_LOCK;

final class ApiClient {
    private static final Object REFRESH_LOCK = new Object();
    private static final String ACCESS = "cohesion_access_token";
    private static final String REFRESH = "cohesion_refresh_token";

    record Space(long id, String name) {}
    record Folder(String path, String name) {}
    record Session(String id, long offset, String status, String filename) {}
    private record Response(int code, Object body, Map<String, List<String>> headers) {}
    private record Body(byte[] data, int size, String type, long offset) {}

    static final class ApiError extends Exception {
        final int code;
        private final String reason;

        ApiError(int code, String message) {
            this(code, message, "");
        }

        ApiError(int code, String message, String reason) {
            super(message);
            this.code = code;
            this.reason = reason;
        }

        boolean retryable() {
            return code == 408 || code == 429 || (code >= 500 && code != 507) ||
                    (code == 409 && (reason.equals("Upload offset mismatch") || reason.equals("File already exists"))) ||
                    (code == 400 && reason.equals("Incomplete upload chunk"));
        }
    }

    private final AccountStore accounts;
    private final Network network;
    private volatile HttpURLConnection active;
    private volatile boolean cancelled;

    ApiClient(AccountStore accounts, Network network) {
        this.accounts = accounts;
        this.network = network;
    }

    void cancel() {
        cancelled = true;
    }

    AccountStore.Account login(String origin, String username, String password)
            throws IOException, ApiError, JSONException {
        Response response = request(origin, "POST", "/api/auth/login",
                json(new JSONObject().put("username", username).put("password", password)), null);
        check(response);
        AccountStore.Account account = account(origin, response);
        accounts.write(account);
        return account;
    }

    List<Space> writableSpaces(AccountStore.Account account) throws IOException, ApiError, JSONException {
        JSONArray rows = (JSONArray) authenticated(account.origin(), account.userId(), "GET", "/api/spaces", null);
        List<Space> spaces = new ArrayList<>();
        for (int i = 0; i < rows.length(); i++) {
            JSONObject row = rows.getJSONObject(i);
            if (row.optBoolean("can_write_files")) {
                spaces.add(new Space(row.getLong("id"), row.getString("space_name")));
            }
        }
        return spaces;
    }

    List<Folder> folders(AccountStore.Account account, long space, String path)
            throws IOException, ApiError, JSONException {
        Object response = authenticated(account.origin(), account.userId(), "GET",
                "/api/spaces/" + space + "/browse?path=" + Uri.encode(path), null);
        List<Folder> folders = new ArrayList<>();
        if (response == JSONObject.NULL) return folders;
        JSONArray rows = (JSONArray) response;
        for (int i = 0; i < rows.length(); i++) {
            JSONObject row = rows.getJSONObject(i);
            if (row.getBoolean("isDir")) {
                folders.add(new Folder(row.getString("path"), row.getString("name")));
            }
        }
        return folders;
    }

    Session create(TransferStore.Batch batch, TransferStore.Entry file)
            throws IOException, ApiError, JSONException {
        return session(batch, "POST", "", json(new JSONObject()
                .put("path", batch.path()).put("filename", file.name()).put("size", file.size())
                .put("conflictPolicy", "rename")));
    }

    Session inspect(TransferStore.Batch batch, String id) throws IOException, ApiError, JSONException {
        return session(batch, "GET", id, null);
    }

    Session append(TransferStore.Batch batch, String id, long offset, byte[] bytes, int length)
            throws IOException, ApiError, JSONException {
        return session(batch, "PATCH", id, new Body(bytes, length, "application/octet-stream", offset));
    }

    Session finish(TransferStore.Batch batch, String id) throws IOException, ApiError, JSONException {
        return session(batch, "POST", id, null);
    }

    private Session session(TransferStore.Batch batch, String method, String id, Body body)
            throws IOException, ApiError, JSONException {
        String route = "/api/spaces/" + batch.spaceId() + "/files/upload-sessions";
        if (!id.isEmpty()) route += "?id=" + Uri.encode(id);
        Object result = authenticated(batch.origin(), batch.userId(), method, route, body);
        if (!(result instanceof JSONObject reply)) throw new JSONException("Invalid upload response");
        String responseId = reply.getString("id");
        if (responseId.isEmpty() || (!id.isEmpty() && !id.equals(responseId))) {
            throw new JSONException("Upload session ID mismatch");
        }
        return new Session(responseId, reply.getLong("offset"), reply.getString("status"),
                reply.optString("filename"));
    }

    private Object authenticated(String origin, long user, String method, String path, Body body)
            throws IOException, ApiError, JSONException {
        AccountStore.Account account = bound(origin, user);
        Response response = request(origin, method, path, body, ACCESS + "=" + account.access());
        if (response.code == 401) {
            synchronized (REFRESH_LOCK) {
                AccountStore.Account current = bound(origin, user);
                if (current.access().equals(account.access())) {
                    Response refreshed = request(origin, "POST", "/api/auth/refresh", null,
                            REFRESH + "=" + current.refresh());
                    synchronized (SESSION_LOCK) {
                        AccountStore.Account stillCurrent = bound(origin, user);
                        if (!stillCurrent.equals(current)) {
                            current = stillCurrent;
                        } else {
                            if (refreshed.code == 401) {
                                accounts.clear();
                                throw signInAgain();
                            }
                            check(refreshed);
                            current = account(origin, refreshed);
                            if (!current.matches(origin, user)) throw signInAgain();
                            accounts.write(current);
                        }
                    }
                }
                account = current;
            }
            response = request(origin, method, path, body, ACCESS + "=" + account.access());
        }
        check(response);
        return response.body;
    }

    private AccountStore.Account bound(String origin, long user) throws ApiError {
        AccountStore.Account account = accounts.read();
        if (account == null || !account.matches(origin, user)) throw signInAgain();
        return account;
    }

    private static ApiError signInAgain() {
        return new ApiError(401, "전송을 계속하려면 처음에 사용한 서버와 계정으로 로그인하세요.");
    }

    private static AccountStore.Account account(String origin, Response response) throws JSONException {
        if (!(response.body instanceof JSONObject data)) throw new JSONException("Invalid login response");
        JSONObject user = data.getJSONObject("user");
        long id = user.getLong("id");
        String name = user.getString("username");
        String access = "";
        String refresh = "";
        for (Map.Entry<String, List<String>> header : response.headers.entrySet()) {
            if (!"Set-Cookie".equalsIgnoreCase(header.getKey())) continue;
            for (String value : header.getValue()) {
                String pair = value.split(";", 2)[0].trim();
                if (origin.startsWith("http://") && value.matches("(?is).*;\\s*Secure\\s*(?:;.*)?$")) continue;
                if (pair.startsWith(ACCESS + "=")) access = pair.substring(ACCESS.length() + 1);
                if (pair.startsWith(REFRESH + "=")) refresh = pair.substring(REFRESH.length() + 1);
            }
        }
        if (id <= 0 || !access.matches("[A-Za-z0-9._~-]+") || !refresh.matches("[A-Za-z0-9._~-]+")) {
            throw new JSONException("Invalid login cookies");
        }
        return new AccountStore.Account(origin, id, name, access, refresh);
    }

    private static Body json(JSONObject data) {
        byte[] bytes = data.toString().getBytes(StandardCharsets.UTF_8);
        return new Body(bytes, bytes.length, "application/json", -1);
    }

    private Response request(String origin, String method, String path, Body body, String cookie)
            throws IOException {
        if (cancelled || Thread.currentThread().isInterrupted()) throw new InterruptedIOException();
        URL url = new URL(origin + path);
        HttpURLConnection connection = (HttpURLConnection) (network == null ?
                url.openConnection() : network.openConnection(url));
        active = connection;
        try {
            if (cancelled) throw new InterruptedIOException();
            connection.setConnectTimeout(15_000);
            connection.setReadTimeout(45_000);
            connection.setInstanceFollowRedirects(false);
            connection.setRequestMethod(method);
            connection.setRequestProperty("Accept", "application/json");
            if (cookie != null) connection.setRequestProperty("Cookie", cookie);
            if (body != null) {
                connection.setDoOutput(true);
                connection.setRequestProperty("Content-Type", body.type);
                if (body.offset >= 0) connection.setRequestProperty("Upload-Offset", Long.toString(body.offset));
                connection.setFixedLengthStreamingMode(body.size);
                try (OutputStream output = connection.getOutputStream()) {
                    output.write(body.data, 0, body.size);
                }
            }
            int code = connection.getResponseCode();
            InputStream stream = code >= 400 ? connection.getErrorStream() : connection.getInputStream();
            Object payload = null;
            if (stream != null) {
                try (InputStream input = stream; ByteArrayOutputStream buffer = new ByteArrayOutputStream()) {
                    byte[] block = new byte[8192];
                    int count;
                    while ((count = input.read(block)) != -1) {
                        if (buffer.size() + count > 16 * 1024 * 1024) throw new IOException("Response too large");
                        buffer.write(block, 0, count);
                    }
                    if (buffer.size() > 0) {
                        try {
                            payload = new JSONTokener(new String(buffer.toByteArray(), StandardCharsets.UTF_8)).nextValue();
                        } catch (JSONException ignored) {
                            // Keep the status code when a proxy returns a non-JSON response.
                        }
                    }
                }
            }
            return new Response(code, payload, connection.getHeaderFields());
        } finally {
            active = null;
            connection.disconnect();
        }
    }

    void disconnectAsync() {
        cancel();
        HttpURLConnection connection = active;
        if (connection != null) new Thread(connection::disconnect, "cohesion-http-cancel").start();
    }

    private static void check(Response response) throws ApiError {
        if (response.code >= 200 && response.code < 300) {
            if (response.body == null) throw new ApiError(0, "서버에서 올바른 응답을 받지 못했습니다.");
            return;
        }
        String message = switch (response.code) {
            case 401 -> "로그인 정보를 확인하세요.";
            case 403 -> "서버에서 이 작업에 대한 권한을 허용하지 않았습니다.";
            case 404 -> "업로드 세션이나 폴더를 찾을 수 없습니다.";
            case 428 -> "서버의 초기 설정을 웹에서 완료하세요.";
            case 507 -> "대상 스페이스의 저장 공간이 부족합니다.";
            default -> "서버 오류 (HTTP " + response.code + ")";
        };
        if (response.code >= 300 && response.code < 400) {
            message = "웹 브라우저의 최종 서버 주소를 입력하세요.";
        }
        String reason = response.body instanceof JSONObject object ? object.optString("error") : "";
        throw new ApiError(response.code, message, reason);
    }
}
