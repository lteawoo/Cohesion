package kr.taeu.cohesion;

import android.content.Context;
import android.database.sqlite.SQLiteDatabase;

import org.junit.After;
import org.junit.Before;
import org.junit.Test;
import org.junit.runner.RunWith;
import org.robolectric.RobolectricTestRunner;
import org.robolectric.RuntimeEnvironment;
import org.robolectric.annotation.Config;
import org.robolectric.annotation.SQLiteMode;

import java.io.IOException;
import java.nio.file.Files;
import java.util.List;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

@RunWith(RobolectricTestRunner.class)
@Config(sdk = 34, manifest = Config.NONE)
@SQLiteMode(SQLiteMode.Mode.NATIVE)
public final class TransferStoreTest {
    private static final String DB = "native-transfers.db";
    private static final AccountStore.Account ACCOUNT =
            new AccountStore.Account("https://nas.example", 7, "test", "access", "refresh");
    private static final ApiClient.Space SPACE = new ApiClient.Space(3, "space");
    private Context context;
    private TransferStore store;

    @Before
    public void openStore() {
        context = RuntimeEnvironment.getApplication();
        store = new TransferStore(context);
    }

    @After
    public void closeStore() {
        store.close();
    }

    @Test
    public void pausesAfterSixFailuresAcrossDatabaseReopensAndResumesManually() {
        TransferStore.Draft draft = queue(1);
        long file = draft.entryIds().get(0);
        store.progress(file, "session", 2);
        long now = System.currentTimeMillis() - 120_000;
        for (int failure = 1; failure <= 6; failure++) {
            TransferRetry retry = store.failedAttempt(store.batch(draft.id()), file, 0, "오프라인", now);
            assertEquals(failure, retry.failures());
            assertEquals(failure == 6, retry.paused());
            store.close();
            store = new TransferStore(context);
            assertEquals(failure, store.batch(draft.id()).retryFailures());
            now = retry.at();
        }
        assertEquals(TransferStore.PAUSED, store.batch(draft.id()).phase());
        assertTrue(store.entries(draft.id()).get(0).detail().contains("6회 연속 실패"));
        assertTrue(store.retry(draft.id()));
        assertEquals(TransferStore.QUEUED, store.batch(draft.id()).phase());
        assertEquals(0, store.batch(draft.id()).retryFailures());
        TransferStore.Entry entry = store.entries(draft.id()).get(0);
        assertEquals(TransferStore.READY, entry.state());
        assertEquals("session", entry.session());
        assertEquals(2, entry.offset());
    }

    @Test
    public void honorsRetryAfterAndPausesForLongCooldowns() {
        TransferStore.Draft draft = queue(1);
        long file = draft.entryIds().get(0);
        long now = System.currentTimeMillis();
        TransferRetry retry = store.failedAttempt(store.batch(draft.id()), file, 45_000, "429", now);
        assertFalse(retry.paused());
        assertEquals(now + 45_000, retry.at());
        assertEquals(retry.at(), store.batch(draft.id()).retryAt());
        retry = store.failedAttempt(store.batch(draft.id()), file, 300_000, "429", now);
        assertTrue(retry.paused());
        assertEquals(TransferStore.PAUSED, store.batch(draft.id()).phase());
        assertEquals(now + 300_000, store.batch(draft.id()).retryAt());
        assertFalse(store.retry(draft.id()));
    }

    @Test
    public void failedBatchDeletionReclaimsStagedAndPartialFiles() throws IOException {
        TransferStore.Draft failed = queue(2);
        long file = failed.entryIds().get(0);
        long otherFile = failed.entryIds().get(1);
        store.mark(file, TransferStore.FAILED, "실패");
        writeStaged(file);
        writeStaged(otherFile);
        Files.write(store.partial(file).toPath(), new byte[2]);
        TransferStore.Draft completed = queue(1);
        store.complete(store.entries(completed.id()).get(0), "sent.jpg");

        assertFalse(store.deleteIncompleteBatch(completed.id()));
        assertTrue(store.deleteIncompleteBatch(failed.id()));
        assertFalse(store.deleteIncompleteBatch(failed.id()));
        assertNull(store.batch(failed.id()));
        assertTrue(store.entries(failed.id()).isEmpty());
        assertFalse(store.staged(file).exists());
        assertFalse(store.staged(otherFile).exists());
        assertFalse(store.partial(file).exists());
        assertEquals(TransferStore.COMPLETE, store.entries(completed.id()).get(0).state());
    }

    @Test
    public void signInPausePreservesCheckpointsAndCanBeDismissed() throws IOException {
        TransferStore.Draft draft = queue(2);
        long file = draft.entryIds().get(0);
        long otherFile = draft.entryIds().get(1);
        writeStaged(file);
        writeStaged(otherFile);
        store.progress(file, "session", 2);
        store.publishing(file);

        store.pauseForSignIn(draft.id(), ApiClient.SESSION_EXPIRED);
        assertEquals(List.of(store.batch(draft.id())), store.incompleteBatches());
        assertTrue(store.hasExpiredTransfers());
        assertEquals(TransferStore.PAUSED, store.batch(draft.id()).phase());
        List<TransferStore.Entry> files = store.entries(draft.id());
        assertEquals("session", files.get(0).session());
        assertEquals(2, files.get(0).offset());
        assertTrue(files.get(0).publishing());
        for (TransferStore.Entry entry : files) {
            assertEquals(TransferStore.WAITING, entry.state());
            assertEquals(ApiClient.SESSION_EXPIRED, entry.detail());
            assertTrue(store.staged(entry.id()).isFile());
        }
        assertTrue(store.deleteIncompleteBatch(draft.id()));
        assertTrue(store.incompleteBatches().isEmpty());
        assertFalse(store.hasExpiredTransfers());
        assertFalse(store.staged(file).exists());
        assertFalse(store.staged(otherFile).exists());
    }

    @Test
    public void upgradesV1BatchWithoutLosingDestinationAndEnablesWal() {
        try (SQLiteDatabase old = context.openOrCreateDatabase(DB, Context.MODE_PRIVATE, null)) {
            old.execSQL("CREATE TABLE batch (id INTEGER PRIMARY KEY AUTOINCREMENT, phase TEXT NOT NULL," +
                    " origin TEXT NOT NULL, user_id INTEGER NOT NULL, space_id INTEGER NOT NULL," +
                    " space_name TEXT NOT NULL, path TEXT NOT NULL)");
            old.execSQL("INSERT INTO batch VALUES (1, 'queued', 'https://nas.example', 7, 3, 'space', 'folder')");
            old.setVersion(1);
        }
        assertTrue(store.getWritableDatabase().isWriteAheadLoggingEnabled());
        TransferStore.Batch batch = store.batch(1);
        assertEquals(TransferStore.QUEUED, batch.phase());
        assertEquals("folder", batch.path());
        assertTrue(ACCOUNT.matches(batch.origin(), batch.userId()));
        assertEquals(0, batch.retryFailures());
        assertEquals(0, batch.retryAt());
    }

    private TransferStore.Draft queue(int fileCount) {
        TransferStore.Draft draft = store.newDraft(fileCount);
        for (long id : draft.entryIds()) store.prepared(id, 5);
        store.draftReady(draft.id());
        assertTrue(store.enqueue(draft.id(), ACCOUNT, SPACE, "folder"));
        return draft;
    }

    private void writeStaged(long file) throws IOException {
        assertTrue(store.spoolExists());
        Files.write(store.staged(file).toPath(), new byte[5]);
    }
}
