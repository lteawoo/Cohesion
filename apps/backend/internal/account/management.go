package account

import (
	"context"
	"errors"
	"slices"
)

var (
	ErrManagementForbidden      = errors.New("Forbidden")
	ErrRequiredAdminPermissions = errors.New("System Role must keep all required administrative permissions")
)

var requiredAdminPermissions = [...]string{
	"account.read", "account.write", "server.config.read", "server.config.write",
	"space.read", "space.write", "profile.read", "profile.write", "file.read", "file.write",
}

type managementActorKey struct{}

// WithManagementActor supplies the authenticated caller for account management requests.
func WithManagementActor(ctx context.Context, userID int64) context.Context {
	return context.WithValue(ctx, managementActorKey{}, userID)
}

func managementActorID(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(managementActorKey{}).(int64)
	return id, ok
}

// Call while holding managementMu so that permission checks and writes use the
// same account, role, and membership state. Internal service callers can omit the actor.
func (s *Service) restrictedActor(ctx context.Context) (*User, []string, error) {
	id, ok := managementActorID(ctx)
	if !ok {
		return nil, nil, nil
	}
	actor, err := s.store.GetUserByID(ctx, id)
	if err != nil {
		return nil, nil, ErrManagementForbidden
	}
	if actor.Role == RoleAdmin {
		return nil, nil, nil
	}
	keys, err := s.store.GetRolePermissionKeys(ctx, string(actor.Role))
	if err != nil {
		return nil, nil, err
	}
	if !slices.Contains(keys, "account.write") {
		return nil, nil, ErrManagementForbidden
	}
	return actor, keys, nil
}

func (s *Service) checkManagedRole(ctx context.Context, owned []string, role Role) error {
	if role == RoleAdmin {
		return ErrManagementForbidden
	}
	keys, err := s.store.GetRolePermissionKeys(ctx, string(role))
	if err != nil {
		return err
	}
	return checkPermissionSubset(owned, keys)
}

func checkPermissionSubset(owned, requested []string) error {
	for _, key := range requested {
		if !slices.Contains(owned, key) {
			return ErrManagementForbidden
		}
	}
	return nil
}

func (s *Service) checkManagedUser(ctx context.Context, owned []string, targetID int64) error {
	target, err := s.store.GetUserByID(ctx, targetID)
	if err != nil {
		return err
	}
	return s.checkManagedRole(ctx, owned, target.Role)
}

func (s *Service) checkMembershipChanges(ctx context.Context, actorID int64, current, requested []*UserSpacePermission, bySpace bool) error {
	actorPermissions, err := s.store.GetUserPermissions(ctx, actorID)
	if err != nil {
		return err
	}
	owned := make(map[int64]Permission, len(actorPermissions))
	for _, p := range actorPermissions {
		owned[p.SpaceID] = p.Permission
	}

	type membership struct{ userID, spaceID int64 }
	remaining := make(map[membership]Permission, len(current))
	for _, p := range current {
		remaining[membership{p.UserID, p.SpaceID}] = p.Permission
	}
	for _, p := range requested {
		key := membership{p.UserID, p.SpaceID}
		before := remaining[key]
		delete(remaining, key)
		if before == p.Permission {
			continue
		}
		if err := s.checkMembershipChange(ctx, owned[p.SpaceID], p.UserID, before, p.Permission, bySpace); err != nil {
			return err
		}
	}
	for key, before := range remaining {
		if err := s.checkMembershipChange(ctx, owned[key.spaceID], key.userID, before, "", bySpace); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) checkMembershipChange(ctx context.Context, owned Permission, targetID int64, before, after Permission, bySpace bool) error {
	if !owned.Allows(PermissionWrite) || !owned.Allows(before) || !owned.Allows(after) {
		return ErrManagementForbidden
	}
	if bySpace {
		target, err := s.store.GetUserByID(ctx, targetID)
		if err != nil {
			return err
		}
		if target.Role == RoleAdmin {
			return ErrManagementForbidden
		}
	}
	return nil
}

// A credential reset also delegates the target's existing space access.
func (s *Service) checkPasswordReset(ctx context.Context, actorID, targetID int64) error {
	owned, err := s.store.GetUserPermissions(ctx, actorID)
	if err != nil {
		return err
	}
	current, err := s.store.GetUserPermissions(ctx, targetID)
	if err != nil {
		return err
	}
	for _, target := range current {
		if !slices.ContainsFunc(owned, func(p *UserSpacePermission) bool {
			return p.SpaceID == target.SpaceID && p.Permission.Allows(target.Permission)
		}) {
			return ErrManagementForbidden
		}
	}
	return nil
}
