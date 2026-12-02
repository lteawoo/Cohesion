package kr.taeu.cohesion;

import java.net.URI;
import java.util.Locale;

final class ServerOrigin {
    private ServerOrigin() {}

    static String parse(String input) {
        try {
            URI uri = URI.create(input.trim());
            String scheme = uri.getScheme() == null ? "" : uri.getScheme().toLowerCase(Locale.ROOT);
            int port = uri.getPort();
            if ((!scheme.equals("http") && !scheme.equals("https")) || uri.getHost() == null ||
                    uri.getRawUserInfo() != null || uri.getRawQuery() != null ||
                    uri.getRawFragment() != null || port == 0 || port > 65535 ||
                    (!uri.getRawPath().isEmpty() && !uri.getRawPath().equals("/"))) {
                throw new IllegalArgumentException();
            }
            String host = uri.getHost().toLowerCase(Locale.ROOT);
            boolean debugLoopback = BuildConfig.DEBUG && (host.equals("127.0.0.1") || host.equals("[::1]"));
            if (scheme.equals("http") && !debugLoopback) throw new IllegalArgumentException();
            boolean defaultPort = port == -1 || (scheme.equals("http") && port == 80) ||
                    (scheme.equals("https") && port == 443);
            return scheme + "://" + host +
                    (defaultPort ? "" : ":" + port);
        } catch (IllegalArgumentException exception) {
            throw new IllegalArgumentException("https://로 시작하는 서버 주소를 입력하세요.");
        }
    }
}
