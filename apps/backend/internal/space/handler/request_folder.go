package handler

import (
	"context"
	"database/sql"
	"errors"

	"taeu.kr/cohesion/internal/platform/fsops"
	store "taeu.kr/cohesion/internal/space/store"
)

// Existing installations have paths but no directory IDs. Bind accessible
// folders before serving requests. A disconnected volume can be bound later.
func (rt *TransferRuntime) bindLegacyRequestFolders(ctx context.Context) error {
	requests, err := rt.store.UnboundFileRequests(ctx)
	if err != nil {
		return err
	}
	for i := range requests {
		if _, err := rt.checkRequestFolder(ctx, &requests[i]); err != nil {
			return err
		}
	}
	return nil
}

func (rt *TransferRuntime) checkRequestFolder(ctx context.Context, request *store.FileRequest) (bool, error) {
	dir, err := openUploadDir(&store.UploadSession{Root: request.Root, Path: request.Folder})
	if err != nil {
		// An empty mount point looks like any other missing directory. Keep
		// the binding so reconnecting the original folder can resume uploads.
		return false, nil
	}
	defer dir.Close()
	id, err := fsops.DirectoryID(dir)
	if err != nil {
		return false, nil
	}
	if request.FolderID == "" {
		request.FolderID, err = rt.store.BindFileRequestFolder(ctx, request.ID, id)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	return id == request.FolderID, nil
}
