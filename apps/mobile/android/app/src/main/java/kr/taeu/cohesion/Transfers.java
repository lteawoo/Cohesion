package kr.taeu.cohesion;

import android.Manifest;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.job.JobInfo;
import android.app.job.JobScheduler;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.net.NetworkRequest;
import android.os.Build;

final class Transfers {
    private static final String CHANNEL = "uploads";
    private static final String SIGN_IN_NOTIFICATION = "upload-sign-in";
    static final String BATCH = "batch";

    private Transfers() {}

    static boolean start(Context context, int batch, long bytes) {
        try {
            if (Build.VERSION.SDK_INT >= 34) {
                JobInfo job = new JobInfo.Builder(batch, new ComponentName(context, TransferJob.class))
                        .setUserInitiated(true)
                        .setRequiredNetwork(new NetworkRequest.Builder().build())
                        .setEstimatedNetworkBytes(JobInfo.NETWORK_BYTES_UNKNOWN, bytes)
                        .setBackoffCriteria(10_000, JobInfo.BACKOFF_POLICY_EXPONENTIAL)
                        .build();
                return context.getSystemService(JobScheduler.class).schedule(job) == JobScheduler.RESULT_SUCCESS;
            }
            context.startForegroundService(new Intent(context, LegacyTransferService.class).putExtra(BATCH, batch));
            return true;
        } catch (IllegalStateException | SecurityException exception) {
            return false;
        }
    }

    static boolean scheduled(Context context, int batch) {
        if (Build.VERSION.SDK_INT >= 34) {
            return context.getSystemService(JobScheduler.class).getPendingJob(batch) != null;
        }
        return LegacyTransferService.isActive(batch);
    }

    static Notification notification(Context context, int completed, int total, int percent) {
        return uploadNotification(context)
                .setContentTitle("Cohesion에 업로드 중")
                .setContentText(total == 0 ? "전송 준비 중" : completed + " / " + total + "개 완료")
                .setOnlyAlertOnce(true)
                .setOngoing(true)
                .setProgress(100, percent, percent < 0)
                .build();
    }

    static void notifySignIn(Context context, String detail) {
        NotificationManager manager = context.getSystemService(NotificationManager.class);
        if (!manager.areNotificationsEnabled() || (Build.VERSION.SDK_INT >= 33 &&
                context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED)) {
            return;
        }
        try {
            manager.notify(SIGN_IN_NOTIFICATION, 0, uploadNotification(context)
                    .setContentTitle("Cohesion 전송 일시 중지")
                    .setContentText(detail)
                    .setAutoCancel(true)
                    .setOnlyAlertOnce(true)
                    .build());
        } catch (SecurityException ignored) {
            // The user can revoke notification permission while an upload is running.
        }
    }

    static void clearSignInNotification(Context context) {
        context.getSystemService(NotificationManager.class).cancel(SIGN_IN_NOTIFICATION, 0);
    }

    private static Notification.Builder uploadNotification(Context context) {
        NotificationManager manager = context.getSystemService(NotificationManager.class);
        manager.createNotificationChannel(new NotificationChannel(CHANNEL, "파일 전송", NotificationManager.IMPORTANCE_LOW));
        Intent target = new Intent(context, MainActivity.class).setAction(MainActivity.ACTION_HISTORY)
                .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        PendingIntent open = PendingIntent.getActivity(context, 0, target,
                PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        return new Notification.Builder(context, CHANNEL)
                .setSmallIcon(R.drawable.ic_upload)
                .setContentIntent(open);
    }
}
