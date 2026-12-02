package kr.taeu.cohesion;

import android.content.Context;
import android.net.Network;

import org.json.JSONException;

import java.io.File;
import java.io.IOException;
import java.io.RandomAccessFile;
import java.net.ProtocolException;
import java.util.List;
import java.util.concurrent.locks.ReentrantLock;
import java.util.function.IntConsumer;

import javax.net.ssl.SSLException;

final class UploadRunner {
    private static final int CHUNK = 4 * 1024 * 1024;

    interface Progress {
        void update(int completed, int total, int percent);
    }

    record Attempt(boolean reschedule, long delayMillis) {
        private static final Attempt DONE = new Attempt(false, 0);
    }

    private final Context context;
    private final int batchId;
    private final ApiClient api;
    private volatile boolean stopped;

    UploadRunner(Context context, int batchId, Network network) {
        this.context = context.getApplicationContext();
        this.batchId = batchId;
        api = new ApiClient(new AccountStore(context), network);
    }

    void stop() {
        stopped = true;
        api.disconnectAsync();
    }

    Attempt run(Progress progress) {
        ReentrantLock lock = TransferStore.batchLock(batchId);
        lock.lock();
        try {
            if (stopped) return Attempt.DONE;
            TransferStore store = TransferStore.get(context);
            TransferStore.Batch batch = store.batch(batchId);
            if (batch == null || !batch.phase().equals(TransferStore.QUEUED)) return Attempt.DONE;
            long remaining = batch.retryAt() - System.currentTimeMillis();
            if (remaining > 0) return new Attempt(false, remaining);
            return uploadBatch(store, batch, progress);
        } finally {
            lock.unlock();
        }
    }

    private Attempt uploadBatch(TransferStore store, TransferStore.Batch batch, Progress progress) {
        List<TransferStore.Entry> entries = store.entries(batchId);
        int completed = (int) entries.stream().filter(e -> e.state().equals(TransferStore.COMPLETE)).count();
        int total = entries.size();
        for (TransferStore.Entry entry : entries) {
            if (stopped) break;
            if (!entry.pending()) continue;
            final int previous = completed;
            IntConsumer fileProgress = percent -> progress.update(previous, total, percent);
            try {
                if (upload(store, batch, entry, fileProgress)) {
                    completed++;
                    progress.update(completed, total, 100);
                }
            } catch (ApiClient.ApiError error) {
                if (stopped) break;
                if (error.code == 401) {
                    store.pauseForSignIn(batchId, error.getMessage());
                    Transfers.notifySignIn(context, error.getMessage());
                    break;
                }
                if (error.retryable()) {
                    return retry(store, batch, entry, error.retryAfterMillis, error.getMessage());
                }
                store.mark(entry.id(), TransferStore.FAILED, error.getMessage());
            } catch (SSLException error) {
                if (!stopped) store.mark(entry.id(), TransferStore.FAILED, "서버의 TLS 인증서를 확인하세요.");
            } catch (JSONException | ClassCastException | ProtocolException error) {
                if (!stopped) store.mark(entry.id(), TransferStore.FAILED, "서버의 업로드 응답을 이해할 수 없습니다.");
            } catch (IOException error) {
                if (stopped) break;
                return retry(store, batch, entry, 0, "서버에 연결할 수 없습니다. 네트워크를 확인하세요.");
            }
        }
        return Attempt.DONE;
    }

    private Attempt retry(TransferStore store, TransferStore.Batch batch, TransferStore.Entry entry,
                          long retryAfterMillis, String detail) {
        long now = System.currentTimeMillis();
        TransferRetry retry = store.failedAttempt(batch, entry.id(), retryAfterMillis, detail, now);
        return retry.paused() ? Attempt.DONE : new Attempt(true, retry.at() - now);
    }

    private boolean upload(TransferStore store, TransferStore.Batch batch, TransferStore.Entry entry, IntConsumer progress)
            throws IOException, ApiClient.ApiError, JSONException {
        ApiClient.Session session;
        if (entry.session().isEmpty()) {
            session = api.create(batch, entry);
        } else {
            try {
                session = api.inspect(batch, entry.session());
            } catch (ApiClient.ApiError error) {
                if (error.code != 404) throw error;
                if (entry.publishing()) {
                    throw new ApiClient.ApiError(404, "서버에서 완료 결과를 확인할 수 없습니다. 대상 폴더를 확인하세요.");
                }
                session = api.create(batch, entry);
            }
        }
        if (finished(store, entry, session)) return true;
        long offset = activeOffset(session, entry);
        store.progress(entry.id(), session.id(), offset);
        File file = store.staged(entry.id());
        if (offset < entry.size()) {
            if (!file.isFile() || file.length() != entry.size()) {
                throw new ApiClient.ApiError(0, "기기에 저장한 파일을 찾을 수 없습니다. 원본을 다시 공유하세요.");
            }
            try (RandomAccessFile source = new RandomAccessFile(file, "r")) {
                byte[] bytes = new byte[(int) Math.min(CHUNK, entry.size() - offset)];
                source.seek(offset);
                while (offset < entry.size() && !stopped) {
                    int count = (int) Math.min(bytes.length, entry.size() - offset);
                    source.readFully(bytes, 0, count);
                    ApiClient.Session ack = api.append(batch, session.id(), offset, bytes, count);
                    if (finished(store, entry, ack)) return true;
                    long next = activeOffset(ack, entry);
                    if (next != offset + count) throw new JSONException("Invalid acknowledged offset");
                    offset = next;
                    store.progress(entry.id(), session.id(), offset);
                    progress.accept((int) (100.0 * offset / entry.size()));
                }
            }
        }
        if (stopped) return false;
        store.publishing(entry.id());
        if (!finished(store, entry, api.finish(batch, session.id()))) {
            throw new JSONException("Missing completion receipt");
        }
        return true;
    }

    private long activeOffset(ApiClient.Session session, TransferStore.Entry entry) throws JSONException {
        if (!session.status().equals("active") || session.offset() < 0 || session.offset() > entry.size()) {
            throw new JSONException("Invalid session state");
        }
        return session.offset();
    }

    private boolean finished(TransferStore store, TransferStore.Entry entry, ApiClient.Session session)
            throws JSONException {
        if (!session.status().equals("uploaded")) return false;
        if (session.filename().isEmpty()) throw new JSONException("Missing receipt filename");
        store.complete(entry, session.filename());
        return true;
    }
}
