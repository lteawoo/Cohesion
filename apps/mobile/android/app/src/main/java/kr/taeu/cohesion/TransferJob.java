package kr.taeu.cohesion;

import android.app.job.JobParameters;
import android.app.job.JobService;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;

import java.util.HashMap;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

@android.annotation.TargetApi(34)
public final class TransferJob extends JobService {
    private final ExecutorService executor = Executors.newFixedThreadPool(2);
    private final Map<Integer, UploadRunner> active = new HashMap<>();
    private final Handler handler = new Handler(Looper.getMainLooper());

    @Override
    public boolean onStartJob(JobParameters parameters) {
        int id = parameters.getJobId();
        setNotification(parameters, id, Transfers.notification(this, 0, 0, -1), JOB_END_NOTIFICATION_POLICY_REMOVE);
        UploadRunner runner = new UploadRunner(this, id, parameters.getNetwork());
        active.put(id, runner);
        executor.execute(() -> run(parameters, runner));
        return true;
    }

    private void run(JobParameters parameters, UploadRunner runner) {
        int id = parameters.getJobId();
        long[] lastUpdate = {0};
        UploadRunner.Attempt attempt = null;
        try {
            attempt = runner.run((completed, total, percent) -> {
                long now = SystemClock.elapsedRealtime();
                if (now - lastUpdate[0] < 750) return;
                lastUpdate[0] = now;
                getMainExecutor().execute(() -> {
                    if (active.get(id) == runner) {
                        setNotification(parameters, id, Transfers.notification(this, completed, total, percent),
                                JOB_END_NOTIFICATION_POLICY_REMOVE);
                    }
                });
            });
        } finally {
            UploadRunner.Attempt result = attempt;
            getMainExecutor().execute(() -> {
                if (active.get(id) != runner) return;
                if (result != null && !result.reschedule() && result.delayMillis() > 0) {
                    // JobScheduler's backoff can be shorter than Retry-After.
                    handler.postDelayed(() -> {
                        if (active.get(id) == runner) executor.execute(() -> run(parameters, runner));
                    }, result.delayMillis());
                } else {
                    active.remove(id);
                    jobFinished(parameters, result != null && result.reschedule());
                }
            });
        }
    }

    @Override
    public boolean onStopJob(JobParameters parameters) {
        UploadRunner runner = active.remove(parameters.getJobId());
        if (runner != null) runner.stop();
        return parameters.getStopReason() != JobParameters.STOP_REASON_CANCELLED_BY_APP &&
                parameters.getStopReason() != JobParameters.STOP_REASON_USER;
    }

    @Override
    public void onDestroy() {
        handler.removeCallbacksAndMessages(null);
        for (UploadRunner runner : active.values()) runner.stop();
        active.clear();
        executor.shutdownNow();
        super.onDestroy();
    }
}
