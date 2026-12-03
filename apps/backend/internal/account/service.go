package account

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

type Storer interface {
	ListUsers(ctx context.Context) ([]*User, error)
	GetUserByID(ctx context.Context, id int64) (*User, error)
	GetUserByUsername(ctx context.Context, username string) (*User, error)
	CreateUser(ctx context.Context, req *CreateUserRequest, passwordHash string) (*User, error)
	CreateInitialAdmin(ctx context.Context, req *CreateUserRequest, passwordHash string) (*User, error)
	UpdateUser(ctx context.Context, id int64, req *UpdateUserRequest, passwordHash *string) (*User, error)
	RevokeSessions(ctx context.Context, id, tokenVersion int64) error
	DeleteUser(ctx context.Context, id int64) error
	UpdateAdminPassword(ctx context.Context, target *User, passwordHash string) error
	CountAdmins(ctx context.Context) (int, error)
	GetUserPermissions(ctx context.Context, userID int64) ([]*UserSpacePermission, error)
	ReplaceUserPermissions(ctx context.Context, userID int64, permissions []*UserSpacePermission) error
	ListSpaceMembers(ctx context.Context, spaceID int64) ([]*SpaceMember, error)
	ReplaceSpacePermissions(ctx context.Context, spaceID int64, permissions []*UserSpacePermission) error
	ListRoles(ctx context.Context) ([]*RoleDefinition, error)
	GetRoleByName(ctx context.Context, name string) (*RoleDefinition, error)
	CreateRole(ctx context.Context, name, description string) (*RoleDefinition, error)
	DeleteRole(ctx context.Context, name string) error
	CountUsersByRole(ctx context.Context, roleName string) (int, error)
	ListPermissionDefinitions(ctx context.Context) ([]*PermissionDefinition, error)
	GetRolePermissionKeys(ctx context.Context, roleName string) ([]string, error)
	ReplaceRolePermissionKeys(ctx context.Context, roleName string, permissionKeys []string) error
}

type Service struct {
	store        Storer
	managementMu sync.Mutex
}

var (
	ErrInitialSetupCompleted = errors.New("initial setup already completed")
	ErrLastAdministrator     = errors.New("at least one admin user must remain")
	ErrSessionRevoked        = errors.New("session revoked")
	ErrUserNotFound          = errors.New("user not found")
)

// Precomputed with bcrypt.DefaultCost, matching the cost of a stored password.
const dummyPasswordHash = "$2y$10$cYmPPXF697c/BklnN/RlB.6lR527mZ65W21uSq9Cer44Uza2B2C/u"

func NewService(store Storer) *Service {
	return &Service{store: store}
}

func (s *Service) EnsureDefaultAdmin(ctx context.Context) error {
	needsBootstrap, err := s.NeedsBootstrap(ctx)
	if err != nil {
		return err
	}
	if !needsBootstrap {
		return nil
	}

	username := strings.TrimSpace(os.Getenv("COHESION_ADMIN_USER"))
	password := strings.TrimSpace(os.Getenv("COHESION_ADMIN_PASSWORD"))
	nickname := strings.TrimSpace(os.Getenv("COHESION_ADMIN_NICKNAME"))

	// For consumer UX, do not create weak default credentials automatically.
	// Bootstrap remains possible via one-time setup API or explicit env vars.
	if username == "" && password == "" {
		return nil
	}
	if username == "" || password == "" {
		return errors.New("COHESION_ADMIN_USER and COHESION_ADMIN_PASSWORD must be set together")
	}

	_, err = s.BootstrapInitialAdmin(ctx, &CreateUserRequest{
		Username: username,
		Password: password,
		Nickname: nickname,
	})
	if errors.Is(err, ErrInitialSetupCompleted) {
		return nil
	}
	return err
}

func (s *Service) NeedsBootstrap(ctx context.Context) (bool, error) {
	adminCount, err := s.store.CountAdmins(ctx)
	if err != nil {
		return false, err
	}
	return adminCount == 0, nil
}

func (s *Service) BootstrapInitialAdmin(ctx context.Context, req *CreateUserRequest) (*User, error) {
	if req == nil {
		return nil, errors.New("request is required")
	}

	needsBootstrap, err := s.NeedsBootstrap(ctx)
	if err != nil {
		return nil, err
	}
	if !needsBootstrap {
		return nil, ErrInitialSetupCompleted
	}

	nickname := strings.TrimSpace(req.Nickname)
	if nickname == "" {
		nickname = "Administrator"
	}

	initial := &CreateUserRequest{
		Username: strings.TrimSpace(req.Username),
		Password: strings.TrimSpace(req.Password),
		Nickname: nickname,
		Role:     RoleAdmin,
	}
	if err := validateCreateUser(initial); err != nil {
		return nil, err
	}
	hash, err := hashPassword(initial.Password)
	if err != nil {
		return nil, err
	}
	return s.store.CreateInitialAdmin(ctx, initial, hash)
}

func (s *Service) ListUsers(ctx context.Context) ([]*User, error) {
	return s.store.ListUsers(ctx)
}

func (s *Service) GetUserByID(ctx context.Context, id int64) (*User, error) {
	user, err := s.store.GetUserByID(ctx, id)
	if err != nil {
		return nil, err
	}
	user.PasswordHash = ""
	return user, nil
}

func (s *Service) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	user, err := s.store.GetUserByUsername(ctx, username)
	if err != nil {
		return nil, err
	}
	user.PasswordHash = ""
	return user, nil
}

func (s *Service) CreateUser(ctx context.Context, req *CreateUserRequest) (*User, error) {
	if err := validateCreateUser(req); err != nil {
		return nil, err
	}
	s.managementMu.Lock()
	defer s.managementMu.Unlock()
	actor, keys, err := s.restrictedActor(ctx)
	if err != nil {
		return nil, err
	}
	if actor != nil {
		if err := s.checkManagedRole(ctx, keys, req.Role); err != nil {
			return nil, err
		}
	}
	if _, err := s.store.GetRoleByName(ctx, string(req.Role)); err != nil {
		return nil, errors.New("Role does not exist")
	}

	hash, err := hashPassword(req.Password)
	if err != nil {
		return nil, err
	}
	return s.store.CreateUser(ctx, req, hash)
}

func (s *Service) UpdateUser(ctx context.Context, id int64, req *UpdateUserRequest) (*User, error) {
	if id <= 0 {
		return nil, errors.New("invalid user id")
	}
	if req == nil {
		return nil, errors.New("request is required")
	}

	s.managementMu.Lock()
	defer s.managementMu.Unlock()
	actor, keys, err := s.restrictedActor(ctx)
	if err != nil {
		return nil, err
	}
	if actor != nil {
		if err := s.checkManagedUser(ctx, keys, id); err != nil {
			return nil, err
		}
		if req.Role != nil {
			if err := s.checkManagedRole(ctx, keys, *req.Role); err != nil {
				return nil, err
			}
		}
		if req.Password != nil && id != actor.ID {
			if err := s.checkPasswordReset(ctx, actor.ID, id); err != nil {
				return nil, err
			}
		}
	}
	if req.Role != nil {
		if _, err := s.store.GetRoleByName(ctx, string(*req.Role)); err != nil {
			return nil, errors.New("Role does not exist")
		}
	}
	if req.Nickname != nil {
		trimmed := strings.TrimSpace(*req.Nickname)
		if trimmed == "" {
			return nil, errors.New("nickname is required")
		}
		req.Nickname = &trimmed
	}

	var passwordHash *string
	if req.Password != nil {
		raw := *req.Password
		if len(strings.TrimSpace(raw)) < 6 {
			return nil, errors.New("password must be at least 6 characters")
		}
		hash, err := hashPassword(raw)
		if err != nil {
			return nil, err
		}
		passwordHash = &hash
	}

	return s.store.UpdateUser(ctx, id, req, passwordHash)
}

// ResetAdminPassword changes credentials for the administrator confirmed by a local operator.
func (s *Service) ResetAdminPassword(ctx context.Context, target *User, password string) error {
	if target.Role != RoleAdmin {
		return errors.New("password recovery requires an administrator account")
	}
	if err := ValidateNewPassword(password); err != nil {
		return err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	return s.store.UpdateAdminPassword(ctx, target, hash)
}

// ValidateNewPassword checks the minimum length for an account's own new password.
func ValidateNewPassword(password string) error {
	if len(strings.TrimSpace(password)) < 8 {
		return errors.New("password must be at least 8 characters")
	}
	return nil
}

func (s *Service) DeleteUser(ctx context.Context, id int64) error {
	s.managementMu.Lock()
	defer s.managementMu.Unlock()
	actor, keys, err := s.restrictedActor(ctx)
	if err != nil {
		return err
	}
	if actor != nil {
		if err := s.checkManagedUser(ctx, keys, id); err != nil {
			return err
		}
	}
	return s.store.DeleteUser(ctx, id)
}

func (s *Service) Authenticate(ctx context.Context, username, password string) (bool, error) {
	user, err := s.AuthenticateUser(ctx, username, password)
	return user != nil, err
}

// AuthenticateUser returns the same account snapshot whose password was checked.
func (s *Service) AuthenticateUser(ctx context.Context, username, password string) (*User, error) {
	user, err := s.store.GetUserByUsername(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(password))
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return nil, nil
	}
	user.PasswordHash = ""
	return user, nil
}

func (s *Service) RevokeSessions(ctx context.Context, id, tokenVersion int64) error {
	return s.store.RevokeSessions(ctx, id, tokenVersion)
}

func (s *Service) GetUserPermissions(ctx context.Context, userID int64) ([]*UserSpacePermission, error) {
	if userID <= 0 {
		return nil, errors.New("invalid user id")
	}
	return s.store.GetUserPermissions(ctx, userID)
}

func (s *Service) ReplaceUserPermissions(ctx context.Context, userID int64, permissions []*UserSpacePermission) error {
	if userID <= 0 {
		return errors.New("invalid user id")
	}
	s.managementMu.Lock()
	defer s.managementMu.Unlock()
	actor, keys, err := s.restrictedActor(ctx)
	if err != nil {
		return err
	}
	if actor != nil {
		if err := s.checkManagedUser(ctx, keys, userID); err != nil {
			return err
		}
	} else if _, err := s.store.GetUserByID(ctx, userID); err != nil {
		return err
	}
	for _, permission := range permissions {
		if permission == nil {
			return errors.New("permission is required")
		}
		if permission.UserID != userID {
			return errors.New("userId mismatch")
		}
		switch permission.Permission {
		case PermissionRead, PermissionWrite, PermissionManage:
		default:
			return errors.New("permission must be read, write, or manage")
		}
	}
	if actor != nil {
		current, err := s.store.GetUserPermissions(ctx, userID)
		if err != nil {
			return err
		}
		if err := s.checkMembershipChanges(ctx, actor.ID, current, permissions, false); err != nil {
			return err
		}
	}
	return s.store.ReplaceUserPermissions(ctx, userID, permissions)
}

func (s *Service) ListSpaceMembers(ctx context.Context, spaceID int64) ([]*SpaceMember, error) {
	if spaceID <= 0 {
		return nil, errors.New("invalid space id")
	}
	return s.store.ListSpaceMembers(ctx, spaceID)
}

func (s *Service) ReplaceSpaceMembers(ctx context.Context, spaceID int64, permissions []*UserSpacePermission) error {
	if spaceID <= 0 {
		return errors.New("invalid space id")
	}

	s.managementMu.Lock()
	defer s.managementMu.Unlock()
	actor, _, err := s.restrictedActor(ctx)
	if err != nil {
		return err
	}

	seenUsers := make(map[int64]struct{}, len(permissions))
	for _, permission := range permissions {
		if permission == nil {
			return errors.New("permission is required")
		}
		if permission.SpaceID != spaceID {
			return errors.New("spaceId mismatch")
		}
		if permission.UserID <= 0 {
			return errors.New("invalid user id")
		}
		if _, exists := seenUsers[permission.UserID]; exists {
			return errors.New("duplicate userId")
		}
		seenUsers[permission.UserID] = struct{}{}
		if _, err := s.store.GetUserByID(ctx, permission.UserID); err != nil {
			return err
		}
		switch permission.Permission {
		case PermissionRead, PermissionWrite, PermissionManage:
		default:
			return errors.New("permission must be read, write, or manage")
		}
	}

	if actor != nil {
		members, err := s.store.ListSpaceMembers(ctx, spaceID)
		if err != nil {
			return err
		}
		current := make([]*UserSpacePermission, 0, len(members))
		for _, member := range members {
			current = append(current, &UserSpacePermission{UserID: member.UserID, SpaceID: spaceID, Permission: member.Permission})
		}
		if err := s.checkMembershipChanges(ctx, actor.ID, current, permissions, true); err != nil {
			return err
		}
	}
	return s.store.ReplaceSpacePermissions(ctx, spaceID, permissions)
}

func (s *Service) CanAccessSpaceByID(ctx context.Context, username string, spaceID int64, required Permission) (bool, error) {
	allowed, err := s.AccessibleSpaceIDs(ctx, username, []int64{spaceID}, required)
	return allowed[spaceID], err
}

// AccessibleSpaceIDs reads one membership snapshot for a cross-space request.
func (s *Service) AccessibleSpaceIDs(ctx context.Context, username string, ids []int64, required Permission) (map[int64]bool, error) {
	user, err := s.store.GetUserByUsername(ctx, username)
	if err != nil {
		return nil, nil
	}
	allowed := make(map[int64]bool, len(ids))
	for _, id := range ids {
		allowed[id] = false
	}
	if user.Role == RoleAdmin {
		for _, id := range ids {
			allowed[id] = true
		}
		return allowed, nil
	}
	permissions, err := s.store.GetUserPermissions(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	for _, p := range permissions {
		if _, requested := allowed[p.SpaceID]; requested && p.Permission.Allows(required) {
			allowed[p.SpaceID] = true
		}
	}
	return allowed, nil
}

func (s *Service) IsAdmin(ctx context.Context, username string) (bool, error) {
	user, err := s.store.GetUserByUsername(ctx, username)
	if err != nil {
		return false, nil
	}
	return user.Role == RoleAdmin, nil
}

func (s *Service) ListRolesWithPermissions(ctx context.Context) ([]*RoleWithPermissions, error) {
	roles, err := s.store.ListRoles(ctx)
	if err != nil {
		return nil, err
	}

	result := make([]*RoleWithPermissions, 0, len(roles))
	for _, role := range roles {
		keys, err := s.store.GetRolePermissionKeys(ctx, role.Name)
		if err != nil {
			return nil, err
		}
		result = append(result, &RoleWithPermissions{
			Name:        role.Name,
			Description: role.Description,
			IsSystem:    role.IsSystem,
			Permissions: keys,
		})
	}
	return result, nil
}

func (s *Service) ListPermissionDefinitions(ctx context.Context) ([]*PermissionDefinition, error) {
	return s.store.ListPermissionDefinitions(ctx)
}

func (s *Service) CreateRole(ctx context.Context, name, description string) (*RoleDefinition, error) {
	normalizedName := strings.TrimSpace(strings.ToLower(name))
	if normalizedName == "" {
		return nil, errors.New("Role name is required")
	}
	if len(normalizedName) < 2 || len(normalizedName) > 32 {
		return nil, errors.New("Role name must be between 2 and 32 characters")
	}
	for _, ch := range normalizedName {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-' {
			continue
		}
		return nil, errors.New("Role name can only contain lowercase letters, numbers, '-' and '_'")
	}

	return s.store.CreateRole(ctx, normalizedName, strings.TrimSpace(description))
}

func (s *Service) DeleteRole(ctx context.Context, name string) error {
	role, err := s.store.GetRoleByName(ctx, name)
	if err != nil {
		return err
	}
	if role.IsSystem {
		return errors.New("System Role cannot be deleted")
	}
	assignedCount, err := s.store.CountUsersByRole(ctx, name)
	if err != nil {
		return err
	}
	if assignedCount > 0 {
		return errors.New("Role is assigned to users and cannot be deleted")
	}
	return s.store.DeleteRole(ctx, name)
}

func (s *Service) ReplaceRolePermissions(ctx context.Context, roleName string, permissionKeys []string) error {
	s.managementMu.Lock()
	defer s.managementMu.Unlock()
	actor, keys, err := s.restrictedActor(ctx)
	if err != nil {
		return err
	}
	if actor != nil && roleName == string(RoleAdmin) {
		return ErrManagementForbidden
	}
	role, err := s.store.GetRoleByName(ctx, roleName)
	if err != nil {
		return errors.New("Role does not exist")
	}
	permissionDefs, err := s.store.ListPermissionDefinitions(ctx)
	if err != nil {
		return err
	}
	allowed := make(map[string]struct{}, len(permissionDefs))
	for _, definition := range permissionDefs {
		allowed[definition.Key] = struct{}{}
	}

	seen := make(map[string]struct{}, len(permissionKeys))
	normalized := make([]string, 0, len(permissionKeys))
	for _, key := range permissionKeys {
		trimmed := strings.TrimSpace(key)
		if trimmed == "" {
			continue
		}
		if _, ok := allowed[trimmed]; !ok {
			return errors.New("invalid permission key")
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		normalized = append(normalized, trimmed)
	}

	if roleName == string(RoleAdmin) {
		if err := checkPermissionSubset(normalized, requiredAdminPermissions[:]); err != nil {
			return ErrRequiredAdminPermissions
		}
	}
	if actor != nil {
		if err := checkPermissionSubset(keys, normalized); err != nil {
			return err
		}
	}
	if role.IsSystem && len(normalized) == 0 {
		return errors.New("System Role must keep at least one permission")
	}

	return s.store.ReplaceRolePermissionKeys(ctx, roleName, normalized)
}

func (s *Service) GetRolePermissionKeys(ctx context.Context, roleName string) ([]string, error) {
	return s.store.GetRolePermissionKeys(ctx, roleName)
}

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("failed to hash password: %w", err)
	}
	return string(hash), nil
}

func validateCreateUser(req *CreateUserRequest) error {
	if req == nil {
		return errors.New("request is required")
	}
	req.Username = strings.TrimSpace(req.Username)
	req.Nickname = strings.TrimSpace(req.Nickname)
	if req.Username == "" {
		return errors.New("username is required")
	}
	if len(req.Username) < 3 {
		return errors.New("username must be at least 3 characters")
	}
	if req.Nickname == "" {
		return errors.New("nickname is required")
	}
	if len(strings.TrimSpace(req.Password)) < 6 {
		return errors.New("password must be at least 6 characters")
	}
	if req.Role == "" {
		req.Role = RoleUser
	}
	return nil
}
