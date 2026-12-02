package kr.taeu.cohesion;

import android.content.ClipData;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.database.Cursor;
import android.net.Uri;
import android.os.Build;
import android.provider.OpenableColumns;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

final class SharedFiles {
    private static final ExecutorService COPY = Executors.newSingleThreadExecutor();

    private SharedFiles() {}

    static boolean isShare(Intent intent) {
        return Intent.ACTION_SEND.equals(intent.getAction()) || Intent.ACTION_SEND_MULTIPLE.equals(intent.getAction());
    }

    static List<Uri> read(Intent intent) {
        LinkedHashSet<Uri> uris = new LinkedHashSet<>();
        if (!isShare(intent)) return Collections.emptyList();
        if (Intent.ACTION_SEND_MULTIPLE.equals(intent.getAction())) {
            ArrayList<Uri> files = Build.VERSION.SDK_INT >= 33 ?
                    intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri.class) :
                    intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM);
            if (files != null) uris.addAll(files);
        } else {
            Uri uri = Build.VERSION.SDK_INT >= 33 ?
                    intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri.class) :
                    intent.getParcelableExtra(Intent.EXTRA_STREAM);
            if (uri != null) uris.add(uri);
        }
        ClipData clip = intent.getClipData();
        if (clip != null) {
            for (int i = 0; i < clip.getItemCount(); i++) uris.add(clip.getItemAt(i).getUri());
        }
        uris.removeIf(uri -> uri == null || !ContentResolver.SCHEME_CONTENT.equals(uri.getScheme()));
        return new ArrayList<>(uris);
    }

    static int stage(Context context, List<Uri> uris) {
        TransferStore store = TransferStore.get(context);
        TransferStore.Draft draft = store.newDraft(uris.size());
        ContentResolver resolver = context.getContentResolver();
        COPY.execute(() -> {
            for (int index = 0; index < uris.size(); index++) {
                Uri uri = uris.get(index);
                long id = draft.entryIds().get(index);
                store.setName(id, displayName(resolver, uri, index + 1));
                File partial = store.partial(id);
                try {
                    if (!store.spoolExists()) throw new IOException();
                    copy(resolver, uri, partial);
                    long size = partial.length();
                    if (!partial.renameTo(store.staged(id))) throw new IOException();
                    store.prepared(id, size);
                } catch (IOException | RuntimeException exception) {
                    partial.delete();
                    store.staged(id).delete();
                    store.mark(id, TransferStore.COPY_ERROR, "원본을 읽거나 기기에 저장할 수 없습니다.");
                }
            }
            store.draftReady(draft.id());
        });
        return draft.id();
    }

    static String safeFilename(String name, int index) {
        if (name == null || name.trim().isEmpty()) return "공유 파일 " + index;
        name = name.replace('/', '_').replace('\\', '_').replace('\0', '_');
        if (name.equals(".") || name.equals("..") || name.equalsIgnoreCase(".cohesion_trash") ||
                name.startsWith(".cohesion-upload-")) {
            return "공유 파일 " + index;
        }
        return name;
    }

    private static String displayName(ContentResolver resolver, Uri uri, int index) {
        try (Cursor cursor = resolver.query(uri, new String[]{OpenableColumns.DISPLAY_NAME},
                null, null, null)) {
            if (cursor != null && cursor.moveToFirst()) return safeFilename(cursor.getString(0), index);
        } catch (RuntimeException ignored) {
            // Some providers grant the stream without exposing metadata.
        }
        return safeFilename(null, index);
    }

    private static void copy(ContentResolver resolver, Uri uri, File destination) throws IOException {
        try (InputStream input = resolver.openInputStream(uri);
             FileOutputStream output = new FileOutputStream(destination)) {
            if (input == null) throw new IOException("Shared URI did not open");
            byte[] block = new byte[128 * 1024];
            int read;
            while ((read = input.read(block)) != -1) output.write(block, 0, read);
            output.getFD().sync();
        }
    }
}
