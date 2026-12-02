package kr.taeu.cohesion;

import android.app.NotificationManager;
import android.app.Service;
import android.content.Intent;
import android.os.Handler;
import android.os.IBinder;
import android.os.PowerManager;
import android.os.SystemClock;

import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.Executors;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.TimeUnit;

public final class LegacyTransferService extends Service {
    private static final int NOTIFICATION = Integer.MAX_VALUE;
    private static final long ATTEMPT_WAKE_LOCK_MS = 5 * 60_000L;
    private static volatile LegacyTransferService running;
    private final Map<Integer, UploadRunner> active = new ConcurrentHashMap<>();
    private final ScheduledExecutorService executor = Executors.newSingleThreadScheduledExecutor();
    private boolean foreground;
    private int latestStart;

    static boolean isActive(int batch) {
        LegacyTransferService service = running;
        return service != null && service.active.containsKey(batch);
    }

    @Override
    public void onCreate() {
        super.onCreate();
        running = this;
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        latestStart = startId;
        if (!foreground) {
            try {
                startForeground(NOTIFICATION, Transfers.notification(this, 0, 0, -1));
                foreground = true;
            } catch (IllegalStateException | SecurityException exception) {
                // Android 12+ can deny promotion when the app goes into the background.
                stopSelf(startId);
                return START_NOT_STICKY;
            }
        }
        int batch = intent == null ? -1 : intent.getIntExtra(Transfers.BATCH, -1);
        if (batch < 0 || active.containsKey(batch)) {
            if (active.isEmpty()) stopSelf(startId);
            return START_NOT_STICKY;
        }
        UploadRunner runner = new UploadRunner(this, batch, null);
        active.put(batch, runner);
        long[] lastUpdate = {0};
        executor.execute(() -> run(batch, runner, lastUpdate));
        return START_NOT_STICKY;
    }

    private void run(int batch, UploadRunner runner, long[] lastUpdate) {
        boolean retryScheduled = false;
        try {
            UploadRunner.Attempt attempt = runWithWakeLock(runner, lastUpdate);
            if (attempt.delayMillis() > 0 && active.get(batch) == runner) {
                executor.schedule(() -> run(batch, runner, lastUpdate), attempt.delayMillis(), TimeUnit.MILLISECONDS);
                retryScheduled = true;
            }
        } finally {
            if (!retryScheduled) {
                active.remove(batch, runner);
                new Handler(getMainLooper()).post(() -> {
                    if (active.isEmpty()) stopSelf(latestStart);
                });
            }
        }
    }

    private UploadRunner.Attempt runWithWakeLock(UploadRunner runner, long[] lastUpdate) {
        PowerManager.WakeLock lock = getSystemService(PowerManager.class)
                .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "Cohesion:upload");
        lock.setReferenceCounted(false);
        lock.acquire(ATTEMPT_WAKE_LOCK_MS);
        try {
            return runner.run((completed, total, percent) -> {
                long now = SystemClock.elapsedRealtime();
                if (now - lastUpdate[0] < 750) return;
                lastUpdate[0] = now;
                getSystemService(NotificationManager.class).notify(NOTIFICATION,
                        Transfers.notification(this, completed, total, percent));
            });
        } finally {
            if (lock.isHeld()) lock.release();
        }
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }

    @Override
    public void onDestroy() {
        running = null;
        for (UploadRunner runner : active.values()) runner.stop();
        active.clear();
        executor.shutdownNow();
        super.onDestroy();
    }
}
