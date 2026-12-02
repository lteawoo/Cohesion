package kr.taeu.cohesion;

import org.json.JSONException;
import org.json.JSONObject;
import org.junit.Test;
import org.junit.runner.RunWith;
import org.robolectric.RobolectricTestRunner;
import org.robolectric.annotation.Config;

import java.time.ZoneOffset;
import java.time.ZonedDateTime;
import java.time.format.DateTimeFormatter;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Map;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertThrows;
import static org.junit.Assert.assertTrue;

@RunWith(RobolectricTestRunner.class)
@Config(sdk = 34, manifest = Config.NONE)
public final class ApiClientTest {
    private static final String ORIGIN = "https://nas.example";
    private static final String ACCESS = "eyJhbGciOiJIUzI1NiJ9.eyJ0eXAiOiJhY2Nlc3MifQ.access";
    private static final String REFRESH = "eyJhbGciOiJIUzI1NiJ9.eyJ0eXAiOiJyZWZyZXNoIn0.refresh";
    private static final String ACCESS_COOKIE = "cohesion_access_token=" + ACCESS + "; Path=/";
    private static final String REFRESH_COOKIE = "cohesion_refresh_token=" + REFRESH + "; Path=/api/auth";
    private static final String CLEARED_REFRESH = "cohesion_refresh_token=; Path=/api/auth/refresh; " +
            "Expires=Thu, 01 Jan 1970 00:00:00 GMT; Max-Age=0; HttpOnly; Secure; SameSite=Lax";

    @Test
    public void acceptsV0152CookiesInServerOrder() throws JSONException {
        assertTokens(serverCookies());
    }

    @Test
    public void acceptsV0152CookiesInReverseOrder() throws JSONException {
        List<String> cookies = new ArrayList<>(serverCookies());
        Collections.reverse(cookies);
        assertTokens(cookies);
    }

    @Test
    public void rejectsMissingAndEmptyTokens() {
        for (List<String> cookies : List.of(List.<String>of(), List.of(REFRESH_COOKIE),
                List.of(ACCESS_COOKIE), List.of(ACCESS_COOKIE, CLEARED_REFRESH),
                List.of("cohesion_access_token=; Path=/", REFRESH_COOKIE))) {
            assertEquals("Invalid login cookies",
                    assertThrows(JSONException.class, () -> parse(cookies)).getMessage());
        }
    }

    @Test
    public void ignoresInvalidOrExpiredCookiesWithNonEmptyValues() throws JSONException {
        for (String unusable : List.of(
                "cohesion_refresh_token=retired; Max-Age=0; Path=/api/auth/refresh",
                "cohesion_refresh_token=retired; Max-Age=-1",
                "cohesion_refresh_token=retired; Expires=Thu, 01 Jan 1970 00:00:00 GMT",
                "cohesion_refresh_token=not a token")) {
            assertTokens(List.of(ACCESS_COOKIE, REFRESH_COOKIE, unusable));
            assertThrows(JSONException.class, () -> parse(List.of(ACCESS_COOKIE, unusable)));
        }
    }

    @Test
    public void rateLimitUsesRetryAfterSeconds() {
        ApiClient.ApiError error = rateLimit(Map.of("rEtRy-AfTeR", List.of(" 45 ")));
        assertEquals(429, error.code);
        assertTrue(error.retryable());
        assertEquals(45_000, error.retryAfterMillis);
        assertEquals("요청이 너무 많습니다. 45초 후 다시 시도하세요.", error.getMessage());
        assertEquals(0, rateLimit(Map.of("Retry-After", List.of("0"))).retryAfterMillis);
        assertEquals(Long.MAX_VALUE, rateLimit(Map.of("Retry-After", List.of("9223372036854775808")))
                .retryAfterMillis);
    }

    @Test
    public void rateLimitWithMissingOrInvalidRetryAfterRemainsRetryable() {
        for (Map<String, List<String>> headers : List.of(Map.<String, List<String>>of(),
                Map.of("Retry-After", List.of("-1")), Map.of("Retry-After", List.of("invalid")))) {
            ApiClient.ApiError error = rateLimit(headers);
            assertTrue(error.retryable());
            assertEquals(0, error.retryAfterMillis);
            assertEquals("요청이 너무 많습니다. 잠시 후 다시 시도하세요.", error.getMessage());
        }
    }

    private static List<String> serverCookies() {
        ZonedDateTime now = ZonedDateTime.now(ZoneOffset.UTC);
        DateTimeFormatter format = DateTimeFormatter.ofPattern("EEE, dd MMM uuuu HH:mm:ss 'GMT'", java.util.Locale.US);
        return List.of(
                ACCESS_COOKIE + "; Expires=" + now.plusMinutes(15).format(format) + "; HttpOnly; Secure; SameSite=Lax",
                REFRESH_COOKIE + "; Expires=" + now.plusDays(7).format(format) + "; HttpOnly; Secure; SameSite=Lax",
                CLEARED_REFRESH);
    }

    private static AccountStore.Account parse(List<String> cookies) throws JSONException {
        JSONObject body = new JSONObject().put("user", new JSONObject().put("id", 42).put("username", "test"));
        return ApiClient.account(ORIGIN, new ApiClient.Response(200, body, Map.of("Set-Cookie", cookies)));
    }

    private static void assertTokens(List<String> cookies) throws JSONException {
        assertEquals(new AccountStore.Account(ORIGIN, 42, "test", ACCESS, REFRESH), parse(cookies));
    }

    private static ApiClient.ApiError rateLimit(Map<String, List<String>> headers) {
        return assertThrows(ApiClient.ApiError.class,
                () -> ApiClient.check(new ApiClient.Response(429, null, headers)));
    }
}
