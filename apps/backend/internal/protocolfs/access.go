package protocolfs

import (
	"context"
	"slices"

	"github.com/rs/zerolog/log"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/space"
)

func Allowed(ctx context.Context, accounts *account.Service, username string, spaceID int64, permission account.Permission) (bool, error) {
	allowed, err := accounts.CanAccessSpaceByID(ctx, username, spaceID, permission)
	if err != nil || !allowed {
		return false, err
	}
	user, err := accounts.GetUserByUsername(ctx, username)
	if err != nil {
		return false, err
	}
	keys, err := accounts.GetRolePermissionKeys(ctx, string(user.Role))
	if err != nil {
		return false, err
	}
	key := auth.PermissionFileRead
	if permission == account.PermissionWrite {
		key = auth.PermissionFileWrite
	}
	return slices.Contains(keys, key), nil
}

type Index interface {
	MarkSpaceDirty(context.Context, int64) error
}

func changed(index Index, id int64, paths ...string) {
	if idx, ok := index.(interface{ NotifyPath(int64, string) }); ok {
		for _, rel := range paths {
			idx.NotifyPath(id, rel)
		}
		return
	}
	if index != nil {
		if err := index.MarkSpaceDirty(context.Background(), id); err != nil {
			log.Error().Err(err).Int64("space_id", id).Msg("Failed to mark protocol file change for reindex")
		}
	}
}

// PrepareLibraryMove captures the source and overwritten destination names while they still exist.
// Call the result after publication, with sourceMoved false if a cross-volume copy retained its source.
func PrepareLibraryMove(ctx context.Context, index Index, from *space.Space, source string, to *space.Space, destination string) func(sourceMoved bool) {
	tracker, ok := index.(interface {
		MoveLibraryPaths(context.Context, int64, string, int64, string, string) error
	})
	if !ok {
		return func(bool) {}
	}
	source = FavoritePath(from.SpacePath, source)
	previous := FavoritePath(to.SpacePath, destination)
	return func(sourceMoved bool) {
		if !sourceMoved {
			LibraryPathsRemoved(ctx, index, to.ID, previous)
			return
		}
		actual := FavoritePath(to.SpacePath, destination)
		if err := tracker.MoveLibraryPaths(context.WithoutCancel(ctx), from.ID, source, to.ID, previous, actual); err != nil {
			log.Error().Err(err).Int64("space_id", from.ID).Int64("destination_space_id", to.ID).Msg("Failed to update personal file records after move")
		}
	}
}

func LibraryPathsRemoved(ctx context.Context, index Index, spaceID int64, path string) {
	if tracker, ok := index.(interface {
		RemoveLibraryPaths(context.Context, int64, string) error
	}); ok {
		if err := tracker.RemoveLibraryPaths(context.WithoutCancel(ctx), spaceID, path); err != nil {
			log.Error().Err(err).Int64("space_id", spaceID).Msg("Failed to remove personal records for deleted path")
		}
	}
}
