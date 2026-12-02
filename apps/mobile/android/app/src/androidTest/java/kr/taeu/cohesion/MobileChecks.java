package kr.taeu.cohesion;

import android.app.Activity;
import android.app.Instrumentation;
import android.content.ClipData;
import android.content.Intent;
import android.database.sqlite.SQLiteDatabase;
import android.net.Uri;
import android.os.Bundle;

import java.util.ArrayList;
import java.util.Arrays;

public final class MobileChecks extends Instrumentation {
    @Override
    public void onCreate(Bundle arguments) {
        super.onCreate(arguments);
        start();
    }

    @Override
    public void onStart() {
        Bundle result = new Bundle();
        try {
            originBinding();
            sharedFiles();
            durableQueue();
            result.putString("stream", "\nPASS: server origin, shared URIs, atomic destination and upload checkpoint.\n");
            finish(Activity.RESULT_OK, result);
        } catch (AssertionError | RuntimeException failure) {
            result.putString("stream", "\nFAIL: " + failure + "\n");
            finish(Activity.RESULT_CANCELED, result);
        }
    }

    private static void originBinding() {
        equal("https://host.example", ServerOrigin.parse(" HTTPS://Host.Example:443/ "));
        equal("https://[::1]:8443", ServerOrigin.parse("https://[::1]:8443"));
        for (String input : Arrays.asList("http://host.example", "http://127.0.0.2", "http://localhost",
                "https://host.example/a", "https://x@host.example", "https://host.example?x", "https://host.example#x")) {
            try {
                ServerOrigin.parse(input);
                throw new AssertionError("Accepted forbidden origin " + input);
            } catch (IllegalArgumentException expected) {
                // Origin-only input cannot reinterpret or redirect API routes.
            }
        }
        AccountStore.Account account = new AccountStore.Account("https://a.test", 4, "test", "access", "refresh");
        equal(true, account.matches("https://a.test", 4));
        equal(false, account.matches("https://a.test:8443", 4));
        equal(false, account.matches("https://a.test", 5));
    }

    private static void sharedFiles() {
        Uri first = Uri.parse("content://test/1");
        Uri second = Uri.parse("content://test/2");
        Intent single = new Intent(Intent.ACTION_SEND).putExtra(Intent.EXTRA_STREAM, first);
        equal(Arrays.asList(first), SharedFiles.read(single));
        ClipData results = ClipData.newRawUri("test", first);
        results.addItem(new ClipData.Item(second));
        Intent multiple = new Intent(Intent.ACTION_SEND_MULTIPLE)
                .putParcelableArrayListExtra(Intent.EXTRA_STREAM, new ArrayList<>(Arrays.asList(first, second)));
        multiple.setClipData(results);
        equal(Arrays.asList(first, second), SharedFiles.read(multiple));
        equal(true, SharedFiles.read(new Intent(Intent.ACTION_SEND)
                .putExtra(Intent.EXTRA_STREAM, Uri.parse("file:///tmp/one"))).isEmpty());
        equal("a_b.jpg", SharedFiles.safeFilename("a/b.jpg", 1));
        equal("공유 파일 1", SharedFiles.safeFilename("..", 1));
    }

    private void durableQueue() {
        TransferStore store = TransferStore.get(getTargetContext());
        SQLiteDatabase database = store.getWritableDatabase();
        database.beginTransaction();
        try {
            TransferStore.Draft draft = store.newDraft(2);
            equal(2, store.entries(draft.id()).size());
            long first = draft.entryIds().get(0);
            store.prepared(first, 10);
            store.mark(draft.entryIds().get(1), TransferStore.COPY_ERROR, "interrupted");
            store.draftReady(draft.id());
            AccountStore.Account account = new AccountStore.Account("https://a.test", 4, "test", "access", "refresh");
            ApiClient.Space original = new ApiClient.Space(5, "space");
            equal(true, store.enqueue(draft.id(), account, original, "first"));
            equal(false, store.enqueue(draft.id(), account, original, "second"));
            store.discardDraft(draft.id());
            equal("first", store.batch(draft.id()).path());
            store.progress(first, "abcdef", 5);
            store.publishing(first);
            store.mark(first, TransferStore.WAITING, "connection");
            store.retry(draft.id());
            TransferStore.Entry entry = store.entries(draft.id()).get(0);
            equal("abcdef", entry.session());
            equal(5L, entry.offset());
            equal(true, entry.publishing());
            equal(TransferStore.COPY_ERROR, store.entries(draft.id()).get(1).state());
            store.complete(entry, "resolved.jpg");
            equal(TransferStore.COMPLETE, store.entries(draft.id()).get(0).state());
        } finally {
            database.endTransaction();
        }
    }

    private static void equal(Object expected, Object observed) {
        if (!expected.equals(observed)) throw new AssertionError("Expected " + expected + ", saw " + observed);
    }
}
