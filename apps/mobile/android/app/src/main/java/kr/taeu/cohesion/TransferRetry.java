package kr.taeu.cohesion;

record TransferRetry(int failures, long at, boolean paused) {
    static final int MAX_FAILURES = 6;
    private static final long MAX_AUTOMATIC_DELAY = 60_000;

    static TransferRetry afterFailure(int previousFailures, long retryAfterMillis, long now) {
        int failures = Math.min(previousFailures + 1, MAX_FAILURES);
        long delay = Math.max(Math.min(2_000L << (failures - 1), 30_000), retryAfterMillis);
        boolean paused = failures >= MAX_FAILURES || delay > MAX_AUTOMATIC_DELAY;
        if (paused) delay = retryAfterMillis;
        return new TransferRetry(failures, now + Math.min(delay, Long.MAX_VALUE - now), paused);
    }
}
