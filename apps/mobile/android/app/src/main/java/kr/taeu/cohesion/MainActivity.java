package kr.taeu.cohesion;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.res.ColorStateList;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.InputType;
import android.text.format.Formatter;
import android.view.Gravity;
import android.view.View;
import android.view.WindowInsets;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.ScrollView;
import android.widget.TextView;

import org.json.JSONException;

import java.io.IOException;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

public final class MainActivity extends Activity {
    static final String ACTION_HISTORY = "kr.taeu.cohesion.HISTORY";
    private static final int INK = 0xFF19233A;
    private static final int MUTED = 0xFF485771;
    private static final int BLUE = 0xFF214ECF;
    private static final int PALE = 0xFFF6F7FA;
    private static final int LINE = 0xFFDDE3EF;
    private static final int ERROR = 0xFFA42126;

    private enum Screen { HOME, LOGIN, SPACES, FOLDERS, HISTORY }
    private Screen screen = Screen.HOME;
    private final Handler handler = new Handler(Looper.getMainLooper());
    private final ExecutorService network = Executors.newSingleThreadExecutor();
    private final ExecutorService storage = Executors.newSingleThreadExecutor();
    private final Runnable pulse = this::refresh;
    private AccountStore accounts;
    private int draft;
    private String message = "";
    private boolean busy;
    private int generation;
    private List<ApiClient.Space> spaces = Collections.emptyList();
    private List<ApiClient.Folder> folders = Collections.emptyList();
    private AccountStore.Account pickerAccount;
    private ApiClient.Space space;
    private boolean locationLoaded;
    private String path = "";
    private boolean refreshing;
    private TransferView transfers;
    private TextView loginNotice;
    private EditText loginOrigin;
    private LinearLayout page;
    private LinearLayout chrome;
    private ScrollView scroll;

    private record BatchStatus(TransferStore.Batch batch, List<TransferStore.Entry> files, boolean active) {}
    private record TransferView(Screen screen, int draftId, AccountStore.Account account, String lastOrigin,
                                String signInNotice, List<BatchStatus> batches, BatchStatus draft) {}

    @Override
    protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(
                    android.window.OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::navigateBack);
        }
        accounts = new AccountStore(this);
        if (saved == null) {
            handleIntent(getIntent());
        } else {
            draft = saved.getInt("draft");
            if (draft > 0) {
                show(Screen.HOME);
                openDraft(draft);
            }
            else if (saved.getBoolean("history")) show(Screen.HISTORY);
            else show(Screen.HOME);
        }
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        handleIntent(intent);
    }

    @Override
    protected void onSaveInstanceState(Bundle saved) {
        saved.putInt("draft", draft);
        saved.putBoolean("history", screen == Screen.HISTORY);
        super.onSaveInstanceState(saved);
    }

    private void handleIntent(Intent intent) {
        if (ACTION_HISTORY.equals(intent.getAction())) {
            draft = 0;
            show(Screen.HISTORY);
            return;
        }
        if (SharedFiles.isShare(intent)) {
            List<Uri> files;
            try {
                files = SharedFiles.read(intent);
            } catch (RuntimeException exception) {
                files = Collections.emptyList();
            }
            if (!files.isEmpty()) {
                List<Uri> shared = files;
                show(Screen.HOME);
                int version = generation;
                storage.execute(() -> {
                    int id = SharedFiles.stage(this, shared);
                    runOnUiThread(() -> {
                        if (visible(version)) openDraft(id);
                    });
                });
                return;
            }
            message = "공유할 파일을 찾을 수 없습니다. 사진, 동영상 또는 파일을 다시 선택하세요.";
        }
        show(Screen.HOME);
    }

    private void openDraft(int id) {
        draft = id;
        int version = ++generation;
        storage.execute(() -> {
            TransferStore.Batch batch = TransferStore.get(this).batch(id);
            AccountStore.Account account = accounts.read();
            runOnUiThread(() -> {
                if (!visible(version)) return;
                if (batch == null) {
                    draft = 0;
                    show(Screen.HOME);
                } else if (account == null) {
                    show(Screen.LOGIN);
                } else {
                    openSpaces(account);
                }
            });
        });
    }

    @Override
    protected void onResume() {
        super.onResume();
        handler.post(pulse);
    }

    @Override
    protected void onPause() {
        handler.removeCallbacks(pulse);
        super.onPause();
    }

    @Override
    protected void onDestroy() {
        network.shutdownNow();
        storage.shutdown();
        super.onDestroy();
    }

    @Override
    @android.annotation.SuppressLint("GestureBackNavigation")
    public void onBackPressed() {
        navigateBack();
    }

    private void navigateBack() {
        if (screen == Screen.FOLDERS) {
            if (!path.isEmpty()) {
                int separator = path.lastIndexOf('/');
                openFolder(separator == -1 ? "" : path.substring(0, separator));
            } else {
                openSpaces();
            }
            return;
        }
        if (screen != Screen.HOME) {
            draft = 0;
            message = "";
            show(Screen.HOME);
        } else {
            finish();
        }
    }

    private void show(Screen destination) {
        generation++;
        busy = false;
        screen = destination;
        render();
        refreshData();
    }

    private void render() {
        if (isDestroyed()) return;
        if (chrome == null) {
            chrome = new LinearLayout(this);
            chrome.setOrientation(LinearLayout.VERTICAL);
            chrome.setBackgroundColor(PALE);
            chrome.setOnApplyWindowInsetsListener((view, insets) -> {
                if (Build.VERSION.SDK_INT >= 30) {
                    android.graphics.Insets padding = insets.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.ime());
                    view.setPadding(padding.left, padding.top, padding.right, padding.bottom);
                } else {
                    view.setPadding(insets.getSystemWindowInsetLeft(), insets.getSystemWindowInsetTop(),
                            insets.getSystemWindowInsetRight(), insets.getSystemWindowInsetBottom());
                }
                return insets;
            });
            setContentView(chrome);
        }
        int position = scroll == null ? 0 : scroll.getScrollY();
        chrome.removeAllViews();
        scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        page = new LinearLayout(this);
        page.setOrientation(LinearLayout.VERTICAL);
        page.setPadding(dp(24), dp(16), dp(24), dp(32));
        scroll.addView(page);
        chrome.addView(scroll);
        if (screen != Screen.HOME) link(page, "‹  뒤로", this::navigateBack);
        switch (screen) {
            case HOME -> home();
            case LOGIN -> loginForm();
            case SPACES -> spaceList();
            case FOLDERS -> folderList();
            case HISTORY -> history();
        }
        ScrollView view = scroll;
        if (position > 0) view.post(() -> view.scrollTo(0, position));
    }

    private void home() {
        title("Cohesion");
        if (!message.isEmpty()) label(page, message, 15, ERROR, false);
        AccountStore.Account account = displayedAccount();
        if (account == null) {
            String notice = pendingSignInNotice();
            if (!notice.isEmpty()) label(page, notice, 15, ERROR, false);
            label(page, "서버를 연결하면 Android 공유 메뉴에서 파일을 보낼 수 있습니다.", 16, MUTED, false);
            button(page, "서버 연결", true, () -> show(Screen.LOGIN));
        } else {
            LinearLayout connection = card();
            label(connection, account.username(), 18, INK, true);
            label(connection, account.origin(), 14, MUTED, false);
            button(page, "웹에서 파일 탐색", true, () -> browseWeb(account.origin()));
            button(page, "전송 내역", false, () -> show(Screen.HISTORY));
            link(page, "서버 또는 계정 변경", () -> show(Screen.LOGIN));
            link(page, "로그아웃", () -> {
                storage.execute(() -> {
                    accounts.clear();
                    runOnUiThread(this::refreshData);
                });
            });
        }
        if (account == null) button(page, "전송 내역", false, () -> show(Screen.HISTORY));
        for (BatchStatus status : visibleBatches()) {
            TransferStore.Batch batch = status.batch();
            List<TransferStore.Entry> entries = status.files();
            String label = entries.isEmpty() ? "공유 파일" : entries.get(0).name();
            if (entries.size() > 1) label += " 외 " + (entries.size() - 1) + "개";
            LinearLayout pending = card();
            label(pending, label, 16, INK, true);
            button(pending, "공유 계속하기", false, () -> openDraft(batch.id()));
            if (!batch.phase().equals(TransferStore.PREPARING)) {
                link(pending, "준비한 파일 삭제", () -> discard(batch.id()));
            }
        }
    }

    private void browseWeb(String origin) {
        try {
            startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(origin + "/")));
        } catch (ActivityNotFoundException exception) {
            message = "웹 브라우저를 열 수 없습니다.";
            render();
        }
    }

    private void loginForm() {
        title("서버 연결");
        if (!message.isEmpty()) label(page, message, 15, ERROR, false);
        loginNotice = label(page, "", 15, ERROR, false);
        loginNotice.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);
        label(page, "Cohesion 서버 주소와 웹에서 사용하는 계정을 입력하세요.", 16, MUTED, false);
        LinearLayout form = card();
        EditText origin = field(form, "서버 주소", "https://cohesion.example.com", InputType.TYPE_TEXT_VARIATION_URI);
        loginOrigin = origin;
        if (transfers != null) origin.setText(transfers.lastOrigin());
        updateLoginNotice();
        EditText user = field(form, "아이디", "", InputType.TYPE_TEXT_VARIATION_NORMAL);
        user.setAutofillHints(View.AUTOFILL_HINT_USERNAME);
        EditText password = field(form, "비밀번호", "", InputType.TYPE_TEXT_VARIATION_PASSWORD);
        password.setAutofillHints(View.AUTOFILL_HINT_PASSWORD);
        TextView error = label(form, "", 14, ERROR, false);
        error.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);
        Button login = button(form, "로그인", true, null);
        login.setOnClickListener(view -> {
            String address;
            try {
                address = ServerOrigin.parse(origin.getText().toString());
            } catch (IllegalArgumentException exception) {
                error.setText(exception.getMessage());
                return;
            }
            String username = user.getText().toString().trim();
            String secret = password.getText().toString();
            if (username.isEmpty() || secret.isEmpty()) {
                error.setText("아이디와 비밀번호를 입력하세요.");
                return;
            }
            login.setEnabled(false);
            error.setText("연결 중…");
            int version = generation;
            network.execute(() -> {
                try {
                    AccountStore.Account account = new ApiClient(accounts, null).login(address, username, secret);
                    Transfers.clearSignInNotification(this);
                    runOnUiThread(() -> {
                        if (!visible(version)) return;
                        password.setText("");
                        ((android.view.inputmethod.InputMethodManager) getSystemService(INPUT_METHOD_SERVICE))
                                .hideSoftInputFromWindow(password.getWindowToken(), 0);
                        message = "";
                        if (draft > 0) openSpaces(account);
                        else show(Screen.HOME);
                    });
                } catch (IOException | ApiClient.ApiError | JSONException exception) {
                    runOnUiThread(() -> {
                        if (!visible(version)) return;
                        error.setText(problem(exception));
                        login.setEnabled(true);
                    });
                }
            });
        });
    }

    private void openSpaces() {
        AccountStore.Account account = displayedAccount();
        if (account == null) {
            sessionExpired();
            return;
        }
        openSpaces(account);
    }

    private void openSpaces(AccountStore.Account account) {
        pickerAccount = account;
        screen = Screen.SPACES;
        spaces = Collections.emptyList();
        load(() -> new ApiClient(accounts, null).writableSpaces(account), result -> spaces = result);
    }

    private void openFolder(String destination) {
        AccountStore.Account account = displayedAccount();
        if (account == null) {
            sessionExpired();
            return;
        }
        if (!pickerAccount.matches(account.origin(), account.userId())) {
            openSpaces();
            return;
        }
        path = destination;
        locationLoaded = false;
        folders = Collections.emptyList();
        screen = Screen.FOLDERS;
        long spaceId = space.id();
        load(() -> new ApiClient(accounts, null).folders(account, spaceId, destination), result -> {
            folders = result;
            locationLoaded = true;
        });
    }

    private interface Request<T> {
        T run() throws IOException, ApiClient.ApiError, JSONException;
    }

    private interface Result<T> {
        void accept(T result);
    }

    private <T> void load(Request<T> request, Result<T> display) {
        int version = ++generation;
        message = "";
        busy = true;
        render();
        refreshData();
        network.execute(() -> {
            try {
                T result = request.run();
                runOnUiThread(() -> {
                    if (!visible(version)) return;
                    busy = false;
                    display.accept(result);
                    render();
                });
            } catch (IOException | ApiClient.ApiError | JSONException | ClassCastException exception) {
                runOnUiThread(() -> {
                    if (!visible(version)) return;
                    busy = false;
                    if (exception instanceof ApiClient.ApiError error && error.code == 401) {
                        sessionExpired();
                    } else {
                        message = problem(exception);
                        render();
                    }
                });
            }
        });
    }

    private boolean visible(int version) {
        return !isDestroyed() && version == generation;
    }

    private void sessionExpired() {
        message = ApiClient.SESSION_EXPIRED;
        show(Screen.LOGIN);
    }

    private void spaceList() {
        title("보낼 스페이스");
        summary();
        if (busy) return;
        if (!message.isEmpty()) {
            button(page, "스페이스 다시 불러오기", false, this::openSpaces);
            return;
        }
        if (spaces.isEmpty()) label(page, "쓰기가 허용된 스페이스가 없습니다.", 16, MUTED, false);
        for (ApiClient.Space candidate : spaces) {
            button(page, candidate.name() + "  ›", false, () -> {
                space = candidate;
                openFolder("");
            });
        }
    }

    private void folderList() {
        title("보낼 폴더");
        label(page, space.name() + " /" + (path.isEmpty() ? "" : " " + path), 16, MUTED, true);
        summary();
        BatchStatus status = visibleDraft();
        boolean ready = status != null && status.batch().phase().equals(TransferStore.DRAFT)
                && status.files().stream().anyMatch(file -> file.state().equals(TransferStore.READY));
        if (busy) return;
        if (!locationLoaded) {
            button(page, "폴더 다시 불러오기", false, () -> openFolder(path));
            return;
        }
        Button upload = button(page, "이 폴더에 업로드", true, this::enqueue);
        upload.setEnabled(ready);
        for (ApiClient.Folder folder : folders) {
            button(page, folder.name() + "  ›", false, () -> openFolder(folder.path()));
        }
        if (folders.isEmpty()) label(page, "하위 폴더가 없습니다.", 14, MUTED, false);
    }

    private void summary() {
        BatchStatus status = visibleDraft();
        if (status == null) return;
        TransferStore.Batch batch = status.batch();
        LinearLayout card = card();
        List<TransferStore.Entry> entries = status.files();
        label(card, "공유할 파일", 15, INK, true);
        for (TransferStore.Entry entry : entries) {
            String caption = entry.name();
            if (entry.state().equals(TransferStore.READY)) {
                caption += " · " + Formatter.formatFileSize(this, entry.size());
            }
            label(card, caption, 14, MUTED, false);
            if (entry.state().equals(TransferStore.COPY_ERROR)) label(card, entry.detail(), 14, ERROR, false);
        }
        if (batch.phase().equals(TransferStore.PREPARING)) {
            label(card, "기기에 보내기용 사본을 준비하는 중…", 14, MUTED, false);
        }
        if (busy) {
            ProgressBar bar = new ProgressBar(this);
            LinearLayout.LayoutParams layout = new LinearLayout.LayoutParams(dp(24), dp(24));
            layout.gravity = Gravity.CENTER_HORIZONTAL;
            layout.topMargin = dp(8);
            page.addView(bar, layout);
        }
        if (!message.isEmpty()) label(page, message, 15, ERROR, false);
    }

    private void enqueue() {
        if (busy) return;
        busy = true;
        int id = draft;
        int version = generation;
        AccountStore.Account selected = pickerAccount;
        ApiClient.Space destination = space;
        String folder = path;
        storage.execute(() -> {
            AccountStore.Account account = accounts.read();
            if (account == null || !selected.matches(account.origin(), account.userId())) {
                runOnUiThread(() -> {
                    if (!visible(version)) return;
                    if (account == null) sessionExpired();
                    else openSpaces(account);
                });
                return;
            }
            TransferStore store = TransferStore.get(this);
            boolean queued = store.enqueue(id, account, destination, folder);
            long bytes = queued ? remainingBytes(store, id) : 0;
            runOnUiThread(() -> {
                boolean started = queued && Transfers.start(this, id, bytes);
                if (visible(version)) showEnqueued(queued, started);
            });
        });
    }

    private void showEnqueued(boolean queued, boolean started) {
        draft = 0;
        message = queued && !started ? "전송을 시작할 수 없습니다. 전송 내역에서 다시 시도하세요." : "";
        show(Screen.HISTORY);
        if (started && Build.VERSION.SDK_INT >= 33 &&
                checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED &&
                !getPreferences(MODE_PRIVATE).getBoolean("asked_notifications", false)) {
            getPreferences(MODE_PRIVATE).edit().putBoolean("asked_notifications", true).apply();
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 1);
        }
    }

    private void history() {
        title("전송 내역");
        if (!message.isEmpty()) label(page, message, 15, ERROR, false);
        if (transfers == null || transfers.screen() != Screen.HISTORY) return;
        List<BatchStatus> batches = visibleBatches();
        if (batches.isEmpty()) label(page, "아직 보낸 파일이 없습니다.", 16, MUTED, false);
        boolean signedOut = transfers.account() == null;
        if (signedOut && !batches.isEmpty()) {
            label(page, pendingSignInNotice(), 15, ERROR, false);
            button(page, "다시 로그인", true, () -> show(Screen.LOGIN));
        }
        for (BatchStatus status : batches) {
            TransferStore.Batch batch = status.batch();
            LinearLayout block = card();
            boolean active = status.active();
            if (signedOut) {
                long files = status.files().stream().filter(TransferStore.Entry::incomplete).count();
                label(block, "전송 " + batch.id() + " · 대기 중인 파일 " + files + "개", 16, INK, true);
                if (!active) deleteButton(block, batch);
                continue;
            }
            label(block, batch.spaceName() + " /" + (batch.path().isEmpty() ? "" : " " + batch.path()), 17, INK, true);
            label(block, batch.origin(), 13, MUTED, false);
            boolean canRetry = false;
            for (TransferStore.Entry entry : status.files()) {
                label(block, entry.name(), 16, INK, true);
                String state = switch (entry.state()) {
                    case TransferStore.COMPLETE -> "완료 · " + Formatter.formatFileSize(this, entry.size());
                    case TransferStore.COPY_ERROR -> entry.detail();
                    case TransferStore.FAILED -> "실패 · " + entry.detail();
                    case TransferStore.WAITING -> (active ? "재시도 대기 중" : "전송 일시 중지") +
                            (entry.detail().isEmpty() ? "" : " · " + entry.detail());
                    default -> active ? "업로드 " + percent(entry) + "%" : "전송 대기 중";
                };
                if (entry.state().equals(TransferStore.COMPLETE) && !entry.result().equals(entry.name())) {
                    state += " · " + entry.result();
                }
                int color = entry.state().equals(TransferStore.FAILED) ||
                        entry.state().equals(TransferStore.COPY_ERROR) ? ERROR : MUTED;
                label(block, state, 14, color, false);
                if (active && entry.pending()) {
                    ProgressBar bar = new ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal);
                    bar.setProgress(percent(entry));
                    block.addView(bar, new LinearLayout.LayoutParams(-1, dp(8)));
                }
                canRetry |= entry.incomplete();
            }
            if (!active && canRetry) {
                Button resume = button(block, "이어서 전송", false, () -> retry(batch));
                resume.setEnabled(!busy);
                deleteButton(block, batch);
            }
        }
    }

    private void deleteButton(LinearLayout block, TransferStore.Batch batch) {
        Button delete = button(block, "전송 삭제", false, () -> dismiss(batch));
        delete.setEnabled(!busy);
    }

    private void retry(TransferStore.Batch batch) {
        if (busy) return;
        busy = true;
        int version = generation;
        render();
        storage.execute(() -> {
            AccountStore.Account account = accounts.read();
            TransferStore store = TransferStore.get(this);
            if (account == null || !account.matches(batch.origin(), batch.userId())) {
                runOnUiThread(() -> finishHistoryAction(version, "처음에 사용한 서버와 계정으로 로그인한 뒤 이어서 전송하세요."));
                return;
            }
            if (Transfers.scheduled(this, batch.id()) || !store.retry(batch.id())) {
                long remainingMillis = batch.retryAt() - System.currentTimeMillis();
                String detail = remainingMillis > 0
                        ? "전송을 재개하려면 " + ((remainingMillis - 1) / 1000 + 1) + "초 더 기다리세요."
                        : "전송을 아직 재개할 수 없습니다. 잠시 후 다시 시도하세요.";
                runOnUiThread(() -> finishHistoryAction(version, detail));
                return;
            }
            long bytes = remainingBytes(store, batch.id());
            runOnUiThread(() -> {
                boolean started = Transfers.start(this, batch.id(), bytes);
                finishHistoryAction(version, started ? "" : "전송을 시작할 수 없습니다. 다시 시도하세요.");
            });
        });
    }

    private static long remainingBytes(TransferStore store, int batch) {
        long bytes = 0;
        for (TransferStore.Entry entry : store.entries(batch)) {
            if (entry.pending()) bytes += entry.size() - entry.offset();
        }
        return bytes;
    }

    private void dismiss(TransferStore.Batch batch) {
        new AlertDialog.Builder(this)
                .setMessage("전송 내역에서 이 전송을 삭제하고 기기에 보관한 파일 사본을 지울까요?")
                .setNegativeButton("취소", null)
                .setPositiveButton("삭제", (dialog, which) -> {
                    if (busy) return;
                    busy = true;
                    int version = generation;
                    render();
                    storage.execute(() -> {
                        AccountStore.Account account = accounts.read();
                        boolean removed = (account == null || account.matches(batch.origin(), batch.userId()))
                                && !Transfers.scheduled(this, batch.id())
                                && TransferStore.get(this).deleteIncompleteBatch(batch.id());
                        runOnUiThread(() -> finishHistoryAction(version, removed ? "" : "전송을 삭제할 수 없습니다. 다시 시도하세요."));
                    });
                })
                .show();
    }

    private void finishHistoryAction(int version, String result) {
        if (!visible(version)) return;
        busy = false;
        message = result;
        render();
        refreshData();
    }

    private void discard(int id) {
        new AlertDialog.Builder(this)
                .setMessage("기기에 준비한 공유 파일 사본을 삭제할까요?")
                .setNegativeButton("취소", null)
                .setPositiveButton("삭제", (dialog, which) -> {
                    storage.execute(() -> {
                        TransferStore.get(this).discardDraft(id);
                        runOnUiThread(this::refreshData);
                    });
                })
                .show();
    }

    private static int percent(TransferStore.Entry entry) {
        return entry.size() == 0 ? 0 : (int) (100.0 * entry.offset() / entry.size());
    }

    private void refresh() {
        refreshData();
        handler.postDelayed(pulse, 1000);
    }

    private void refreshData() {
        if (refreshing || isDestroyed()) return;
        refreshing = true;
        Screen visibleScreen = screen;
        int visibleDraftId = draft;
        storage.execute(() -> {
            TransferView next = readTransfers(visibleScreen, visibleDraftId);
            runOnUiThread(() -> {
                refreshing = false;
                if (isDestroyed()) return;
                if (screen != next.screen() || draft != next.draftId()) {
                    refreshData();
                    return;
                }
                if (next.equals(transfers)) return;
                boolean firstLoad = transfers == null;
                transfers = next;
                if (screen == Screen.LOGIN) {
                    if (firstLoad && loginOrigin.length() == 0) loginOrigin.setText(next.lastOrigin());
                    updateLoginNotice();
                } else {
                    render();
                }
            });
        });
    }

    private TransferView readTransfers(Screen screen, int draftId) {
        TransferStore store = TransferStore.get(this);
        AccountStore.Account account = accounts.read();
        List<TransferStore.Batch> incomplete = account == null &&
                (screen == Screen.HOME || screen == Screen.LOGIN || screen == Screen.HISTORY)
                ? store.incompleteBatches() : Collections.emptyList();
        List<BatchStatus> batches = new ArrayList<>();
        BatchStatus currentDraft = null;
        if (screen == Screen.HOME) {
            for (TransferStore.Batch batch : store.batches(true)) {
                batches.add(new BatchStatus(batch, store.entries(batch.id()), false));
            }
        } else if (screen == Screen.HISTORY) {
            for (TransferStore.Batch batch : account == null ? incomplete : store.batches(false)) {
                if (account == null || account.matches(batch.origin(), batch.userId())) {
                    batches.add(new BatchStatus(batch, store.entries(batch.id()), Transfers.scheduled(this, batch.id())));
                }
            }
        } else if (screen == Screen.SPACES || screen == Screen.FOLDERS) {
            TransferStore.Batch batch = store.batch(draftId);
            if (batch != null) {
                currentDraft = new BatchStatus(batch, store.entries(draftId), false);
            }
        }
        String notice = "";
        if (!incomplete.isEmpty()) {
            String reason = store.hasExpiredTransfers() ? "세션이 만료되어 대기 중인 전송 " : "로그인이 필요한 전송 ";
            notice = reason + incomplete.size() + "건이 있습니다. 같은 서버와 계정으로 다시 로그인한 뒤 이어서 전송하세요.";
        }
        return new TransferView(screen, draftId, account, accounts.lastOrigin(), notice, batches, currentDraft);
    }

    private AccountStore.Account displayedAccount() {
        return transfers == null ? null : transfers.account();
    }

    private BatchStatus visibleDraft() {
        return transfers != null && transfers.draftId() == draft ? transfers.draft() : null;
    }

    private List<BatchStatus> visibleBatches() {
        return transfers != null && transfers.screen() == screen ? transfers.batches() : Collections.emptyList();
    }

    private String pendingSignInNotice() {
        return transfers == null ? "" : transfers.signInNotice();
    }

    private void updateLoginNotice() {
        String notice = pendingSignInNotice();
        loginNotice.setText(notice);
        loginNotice.setVisibility(notice.isEmpty() ? View.GONE : View.VISIBLE);
    }

    private static String problem(Exception exception) {
        if (exception instanceof ApiClient.ApiError) return exception.getMessage();
        if (exception instanceof javax.net.ssl.SSLException) return "서버의 TLS 인증서를 확인하세요.";
        if (exception instanceof IOException) return "서버에 연결할 수 없습니다. 주소와 네트워크를 확인하세요.";
        return "Cohesion 서버의 응답을 확인할 수 없습니다.";
    }

    private void title(String text) {
        label(page, text, 32, INK, true);
    }

    private LinearLayout card() {
        LinearLayout card = new LinearLayout(this);
        card.setOrientation(LinearLayout.VERTICAL);
        card.setPadding(dp(16), dp(8), dp(16), dp(16));
        card.setBackground(surface(Color.WHITE, LINE));
        LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(-1, -2);
        params.topMargin = dp(16);
        page.addView(card, params);
        return card;
    }

    private EditText field(LinearLayout parent, String caption, String hint, int variation) {
        label(parent, caption, 14, INK, true);
        EditText field = new EditText(this);
        field.setSingleLine(true);
        field.setInputType(InputType.TYPE_CLASS_TEXT | variation);
        field.setTextColor(INK);
        field.setHintTextColor(MUTED);
        field.setHint(hint);
        field.setContentDescription(caption);
        field.setTextSize(16);
        parent.addView(field, new LinearLayout.LayoutParams(-1, dp(48)));
        return field;
    }

    private TextView label(LinearLayout parent, String text, int size, int color, boolean strong) {
        TextView view = new TextView(this);
        view.setText(text);
        view.setTextSize(size);
        view.setTextColor(color);
        if (strong) view.setTypeface(Typeface.DEFAULT, Typeface.BOLD);
        if (size >= 30 && Build.VERSION.SDK_INT >= 28) view.setAccessibilityHeading(true);
        LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(-1, -2);
        params.topMargin = dp(8);
        parent.addView(view, params);
        return view;
    }

    private Button button(LinearLayout parent, String text, boolean primary, Runnable action) {
        Button view = new Button(this);
        view.setText(text);
        view.setAllCaps(false);
        view.setTextSize(16);
        view.setTextColor(new ColorStateList(new int[][]{new int[]{android.R.attr.state_enabled}, new int[]{}},
                new int[]{primary ? Color.WHITE : INK, MUTED}));
        view.setGravity(primary ? Gravity.CENTER : Gravity.CENTER_VERTICAL | Gravity.START);
        view.setMinimumHeight(dp(48));
        view.setPadding(dp(16), dp(8), dp(16), dp(8));
        android.graphics.drawable.StateListDrawable fill = new android.graphics.drawable.StateListDrawable();
        fill.addState(new int[]{-android.R.attr.state_enabled}, surface(LINE, LINE));
        fill.addState(new int[]{}, surface(primary ? BLUE : Color.WHITE, primary ? BLUE : LINE));
        view.setBackground(new android.graphics.drawable.RippleDrawable(
                ColorStateList.valueOf(primary ? 0x33FFFFFF : 0x22214ECF), fill, null));
        LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(-1, -2);
        params.topMargin = dp(8);
        parent.addView(view, params);
        if (action != null) view.setOnClickListener(ignored -> action.run());
        return view;
    }

    private void link(LinearLayout parent, String text, Runnable action) {
        Button view = new Button(this, null, android.R.attr.borderlessButtonStyle);
        view.setText(text);
        view.setAllCaps(false);
        view.setTextColor(BLUE);
        view.setOnClickListener(ignored -> action.run());
        parent.addView(view, new LinearLayout.LayoutParams(-2, dp(48)));
    }

    private GradientDrawable surface(int color, int border) {
        GradientDrawable background = new GradientDrawable();
        background.setColor(color);
        background.setCornerRadius(dp(8));
        background.setStroke(dp(1), border);
        return background;
    }

    private int dp(int value) {
        return (int) (value * getResources().getDisplayMetrics().density + 0.5f);
    }
}
