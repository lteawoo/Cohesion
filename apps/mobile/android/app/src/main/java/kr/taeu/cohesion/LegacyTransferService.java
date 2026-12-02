package kr.taeu.cohesion;

import android.app.NotificationManager;
import android.app.Service;
import android.content.Intent;
import android.os.IBinder;
import android.os.PowerManager;
import android.os.SystemClock;

import java.util.HashMap;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

public final class LegacyTransferService extends Service {
    private static final int NOTIFICATION = Integer.MAX_VALUE;
    private static final Set<Integer> BATCHES = ConcurrentHashMap.newKeySet();
    private final Map<Integer, UploadRunner> active = new HashMap<>();
    private final ExecutorService executor = Executors.newSingleThreadExecutor();
    private int latestStart;

    static boolean isActive(int batch) {
        return BATCHES.contains(batch);
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        startForeground(NOTIFICATION, Transfers.notification(this, 0, 0, -1));
        latestStart = startId;
        int batch = intent == null ? -1 : intent.getIntExtra(Transfers.BATCH, -1);
        if (batch < 0 || active.containsKey(batch)) {
            if (active.isEmpty()) stopSelf(startId);
            return START_NOT_STICKY;
        }
        UploadRunner runner = new UploadRunner(this, batch, null);
        active.put(batch, runner);
        BATCHES.add(batch);
        executor.execute(() -> run(batch, runner));
        return START_REDELIVER_INTENT;
    }

    private void run(int batch, UploadRunner runner) {
        PowerManager.WakeLock lock = getSystemService(PowerManager.class)
                .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "Cohesion:upload");
        lock.acquire(6 * 60 * 60 * 1000L);
        boolean retry = true;
        int delay = 2000;
        long[] lastUpdate = {0};
        try {
            while (retry && !Thread.currentThread().isInterrupted()) {
                retry = runner.run((completed, total, percent) -> {
                    long now = SystemClock.elapsedRealtime();
                    if (now - lastUpdate[0] < 750) return;
                    lastUpdate[0] = now;
                    getSystemService(NotificationManager.class).notify(NOTIFICATION,
                            Transfers.notification(this, completed, total, percent));
                });
                if (retry) {
                    Thread.sleep(delay);
                    delay = Math.min(delay * 2, 30_000);
                }
            }
        } catch (InterruptedException exception) {
            Thread.currentThread().interrupt();
        } finally {
            if (lock.isHeld()) lock.release();
            new android.os.Handler(getMainLooper()).post(() -> {
                active.remove(batch);
                BATCHES.remove(batch);
                if (active.isEmpty()) stopSelf(latestStart);
            });
        }
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }

    @Override
    public void onDestroy() {
        for (UploadRunner runner : active.values()) runner.stop();
        BATCHES.removeAll(active.keySet());
        executor.shutdownNow();
        super.onDestroy();
    }
}
