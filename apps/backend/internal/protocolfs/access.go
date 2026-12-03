package protocolfs

import (
	"context"
	"slices"

	"github.com/rs/zerolog/log"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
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
