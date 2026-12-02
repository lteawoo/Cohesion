package kr.taeu.cohesion;

import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.database.sqlite.SQLiteDatabase;
import android.database.sqlite.SQLiteOpenHelper;

import java.io.File;
import java.util.ArrayList;
import java.util.List;

final class TransferStore extends SQLiteOpenHelper {
    static final String PREPARING = "preparing";
    static final String DRAFT = "draft";
    static final String QUEUED = "queued";
    static final String READY = "ready";
    static final String COPYING = "copying";
    static final String COPY_ERROR = "copy_error";
    static final String UPLOADING = "uploading";
    static final String WAITING = "waiting";
    static final String FAILED = "failed";
    static final String COMPLETE = "complete";

    record Batch(int id, String phase, String origin, long userId, long spaceId,
                 String spaceName, String path) {}
    record Entry(long id, int batchId, String name, long size, long offset, String state,
                 String session, boolean publishing, String detail, String result) {
        boolean pending() {
            return state.equals(READY) || state.equals(UPLOADING) || state.equals(WAITING);
        }
    }

    private static TransferStore instance;
    private final File spool;

    static synchronized TransferStore get(Context context) {
        if (instance == null) {
            instance = new TransferStore(context.getApplicationContext());
            instance.recoverStaging();
        }
        return instance;
    }

    private TransferStore(Context context) {
        super(context, "native-transfers.db", null, 1);
        spool = new File(context.getFilesDir(), "transfer-spool");
    }

    @Override
    public void onCreate(SQLiteDatabase db) {
        db.execSQL("CREATE TABLE batch (id INTEGER PRIMARY KEY AUTOINCREMENT, phase TEXT NOT NULL," +
                " origin TEXT NOT NULL DEFAULT '', user_id INTEGER NOT NULL DEFAULT 0," +
                " space_id INTEGER NOT NULL DEFAULT 0, space_name TEXT NOT NULL DEFAULT ''," +
                " path TEXT NOT NULL DEFAULT '')");
        db.execSQL("CREATE TABLE file (id INTEGER PRIMARY KEY AUTOINCREMENT, batch_id INTEGER NOT NULL," +
                " name TEXT NOT NULL DEFAULT '', bytes INTEGER NOT NULL DEFAULT 0," +
                " offset INTEGER NOT NULL DEFAULT 0, state TEXT NOT NULL, session TEXT NOT NULL DEFAULT ''," +
                " publishing INTEGER NOT NULL DEFAULT 0, detail TEXT NOT NULL DEFAULT ''," +
                " result TEXT NOT NULL DEFAULT '')");
        db.execSQL("CREATE INDEX file_batch ON file (batch_id)");
    }

    @Override
    public void onUpgrade(SQLiteDatabase db, int oldVersion, int newVersion) {
        throw new IllegalStateException("Unsupported database version " + oldVersion);
    }

    record Draft(int id, List<Long> entryIds) {}

    Draft newDraft(int count) {
        SQLiteDatabase db = getWritableDatabase();
        db.beginTransaction();
        try {
            int batch = (int) db.insertOrThrow("batch", null, values("phase", PREPARING));
            List<Long> ids = new ArrayList<>(count);
            for (int i = 0; i < count; i++) {
                ContentValues row = values("name", "공유 파일 " + (i + 1));
                row.put("batch_id", batch);
                row.put("state", COPYING);
                ids.add(db.insertOrThrow("file", null, row));
            }
            db.setTransactionSuccessful();
            return new Draft(batch, ids);
        } finally {
            db.endTransaction();
        }
    }

    void setName(long id, String name) {
        updateFile(id, values("name", name));
    }

    void prepared(long id, long size) {
        ContentValues row = values("state", READY);
        row.put("bytes", size);
        updateFile(id, row);
    }

    void draftReady(int batch) {
        updateBatch(batch, values("phase", DRAFT));
    }

    boolean enqueue(int id, AccountStore.Account account, ApiClient.Space space, String path) {
        ContentValues row = values("phase", QUEUED);
        row.put("origin", account.origin());
        row.put("user_id", account.userId());
        row.put("space_id", space.id());
        row.put("space_name", space.name());
        row.put("path", path);
        return getWritableDatabase().update("batch", row, "id = ? AND phase = ?",
                new String[]{Integer.toString(id), DRAFT}) == 1;
    }

    void discardDraft(int id) {
        List<Entry> files = entries(id);
        SQLiteDatabase db = getWritableDatabase();
        db.beginTransaction();
        try {
            int removed = db.delete("batch", "id = ? AND phase = ?", new String[]{Integer.toString(id), DRAFT});
            if (removed == 0) return;
            db.delete("file", "batch_id = ?", new String[]{Integer.toString(id)});
            db.setTransactionSuccessful();
        } finally {
            db.endTransaction();
        }
        for (Entry entry : files) {
            staged(entry.id()).delete();
            partial(entry.id()).delete();
        }
    }

    List<Batch> batches(boolean drafts) {
        String condition = drafts ? "phase IN ('preparing', 'draft')" : "phase = 'queued'";
        List<Batch> batches = new ArrayList<>();
        try (Cursor cursor = getReadableDatabase().rawQuery("SELECT * FROM batch WHERE " + condition +
                " ORDER BY id DESC", null)) {
            while (cursor.moveToNext()) batches.add(batch(cursor));
        }
        return batches;
    }

    Batch batch(int id) {
        try (Cursor cursor = getReadableDatabase().rawQuery("SELECT * FROM batch WHERE id = ?",
                new String[]{Integer.toString(id)})) {
            return cursor.moveToNext() ? batch(cursor) : null;
        }
    }

    private static Batch batch(Cursor cursor) {
        return new Batch(cursor.getInt(0), cursor.getString(1), cursor.getString(2), cursor.getLong(3),
                cursor.getLong(4), cursor.getString(5), cursor.getString(6));
    }

    List<Entry> entries(int id) {
        List<Entry> files = new ArrayList<>();
        try (Cursor cursor = getReadableDatabase().rawQuery("SELECT * FROM file WHERE batch_id = ? ORDER BY id",
                new String[]{Integer.toString(id)})) {
            while (cursor.moveToNext()) {
                files.add(new Entry(cursor.getLong(0), cursor.getInt(1), cursor.getString(2),
                        cursor.getLong(3), cursor.getLong(4), cursor.getString(5), cursor.getString(6),
                        cursor.getInt(7) != 0, cursor.getString(8), cursor.getString(9)));
            }
        }
        return files;
    }

    void progress(long id, String session, long offset) {
        ContentValues row = values("state", UPLOADING);
        row.put("session", session);
        row.put("offset", offset);
        row.put("detail", "");
        updateFile(id, row);
    }

    void publishing(long id) {
        ContentValues row = new ContentValues();
        row.put("publishing", 1);
        updateFile(id, row);
    }

    void mark(long id, String state, String detail) {
        ContentValues row = values("state", state);
        row.put("detail", detail);
        updateFile(id, row);
    }

    void complete(Entry entry, String result) {
        ContentValues row = values("state", COMPLETE);
        row.put("offset", entry.size());
        row.put("result", result);
        row.put("detail", "");
        updateFile(entry.id(), row);
        staged(entry.id()).delete();
    }

    void retry(int batch) {
        ContentValues row = values("state", READY);
        row.put("detail", "");
        getWritableDatabase().update("file", row, "batch_id = ? AND state IN ('waiting','failed')",
                new String[]{Integer.toString(batch)});
    }

    File staged(long id) {
        return new File(spool, id + ".body");
    }

    File partial(long id) {
        return new File(spool, id + ".part");
    }

    boolean spoolExists() {
        return spool.isDirectory() || spool.mkdirs();
    }

    private void updateFile(long id, ContentValues row) {
        getWritableDatabase().update("file", row, "id = ?", new String[]{Long.toString(id)});
    }

    private void updateBatch(int id, ContentValues row) {
        getWritableDatabase().update("batch", row, "id = ?", new String[]{Integer.toString(id)});
    }

    private static ContentValues values(String key, String value) {
        ContentValues row = new ContentValues();
        row.put(key, value);
        return row;
    }

    private void recoverStaging() {
        for (Batch batch : batches(true)) {
            if (!batch.phase().equals(PREPARING)) continue;
            for (Entry entry : entries(batch.id())) {
                if (entry.state().equals(COPYING)) {
                    partial(entry.id()).delete();
                    staged(entry.id()).delete();
                    mark(entry.id(), COPY_ERROR, "파일 복사가 중단되어 다시 공유해야 합니다.");
                }
            }
            draftReady(batch.id());
        }
        // Recover files left by a process stop between a durable state change and deletion.
        File[] files = spool.listFiles();
        if (files == null) return;
        for (File file : files) {
            String name = file.getName();
            if (name.endsWith(".part")) {
                file.delete();
                continue;
            }
            if (!name.endsWith(".body")) continue;
            try (Cursor row = getReadableDatabase().rawQuery("SELECT state FROM file WHERE id = ?",
                    new String[]{name.substring(0, name.length() - 5)})) {
                if (!row.moveToFirst() || COMPLETE.equals(row.getString(0))) file.delete();
            }
        }
    }
}
