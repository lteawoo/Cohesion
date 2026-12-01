package handler

import (
	"context"
	"database/sql"
	"errors"
	"os"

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
		// Preserve requests while the entire space is offline.
		if errors.Is(err, os.ErrNotExist) {
			if _, rootErr := os.Stat(request.Root); rootErr == nil {
				return false, rt.retireRequestFolder(ctx, request)
			}
		}
		return false, nil
	}
	defer dir.Close()
	id, err := requestDirectoryID(dir)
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
	if id != request.FolderID {
		return false, rt.retireRequestFolder(ctx, request)
	}
	return true, nil
}

// The janitor may already have removed a request closed by another reader.
func (rt *TransferRuntime) retireRequestFolder(ctx context.Context, request *store.FileRequest) error {
	err := rt.store.CloseFileRequest(ctx, request.ID, request.Owner, request.SpaceID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}
