package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"taeu.kr/cohesion/internal/account"
)

type Store struct {
	db *sql.DB
	qb sq.StatementBuilderType
}

const userColumns = "id, username, password_hash, nickname, role, created_at, updated_at, token_version"

func NewStore(db *sql.DB) *Store {
	return &Store{
		db: db,
		qb: sq.StatementBuilder.PlaceholderFormat(sq.Question),
	}
}

func (s *Store) ListUsers(ctx context.Context) ([]*account.User, error) {
	query, args, err := s.qb.
		Select(userColumns).
		From("users").
		OrderBy("id ASC").
		ToSql()
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	users := []*account.User{}
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (s *Store) GetUserByID(ctx context.Context, id int64) (*account.User, error) {
	query, args, err := s.qb.
		Select(userColumns).
		From("users").
		Where(sq.Eq{"id": id}).
		ToSql()
	if err != nil {
		return nil, err
	}

	user, err := scanUser(s.db.QueryRowContext(ctx, query, args...))
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("user with id %d not found: %w", id, account.ErrUserNotFound)
	}
	return user, err
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (*account.User, error) {
	query, args, err := s.qb.
		Select(userColumns).
		From("users").
		Where(sq.Eq{"username": username}).
		ToSql()
	if err != nil {
		return nil, err
	}

	user, err := scanUser(s.db.QueryRowContext(ctx, query, args...))
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("user with username %q not found: %w", username, err)
	}
	return user, err
}

func scanUser(row interface{ Scan(...any) error }) (*account.User, error) {
	var user account.User
	if err := row.Scan(&user.ID, &user.Username, &user.PasswordHash, &user.Nickname, &user.Role, &user.CreatedAt, &user.UpdatedAt, &user.TokenVersion); err != nil {
		return nil, err
	}
	return &user, nil
}

func (s *Store) CreateUser(ctx context.Context, req *account.CreateUserRequest, passwordHash string) (*account.User, error) {
	now := time.Now()
	query, args, err := s.qb.
		Insert("users").
		Columns("username", "password_hash", "nickname", "role", "created_at", "updated_at").
		Values(req.Username, passwordHash, req.Nickname, string(req.Role), now, now).
		ToSql()
	if err != nil {
		return nil, err
	}

	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return nil, fmt.Errorf("username already exists")
		}
		return nil, err
	}

	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.GetUserByID(ctx, id)
}

// CreateInitialAdmin makes the first-run check part of the write itself.
func (s *Store) CreateInitialAdmin(ctx context.Context, req *account.CreateUserRequest, passwordHash string) (*account.User, error) {
	now := time.Now()
	var id int64
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO users(username, password_hash, nickname, role, created_at, updated_at)
		SELECT ?, ?, ?, ?, ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM users WHERE role = ?)
		RETURNING id`, req.Username, passwordHash, req.Nickname, account.RoleAdmin, now, now, account.RoleAdmin).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, account.ErrInitialSetupCompleted
	}
	if err != nil {
		return nil, err
	}
	return s.GetUserByID(ctx, id)
}

func (s *Store) UpdateUser(ctx context.Context, id int64, req *account.UpdateUserRequest, passwordHash *string) (*account.User, error) {
	builder := s.qb.Update("users").Set("updated_at", time.Now()).Where(sq.Eq{"id": id})
	if req.Nickname != nil {
		builder = builder.Set("nickname", *req.Nickname)
	}
	if req.Role != nil {
		builder = builder.Set("role", string(*req.Role))
		if *req.Role != account.RoleAdmin {
			builder = builder.Where(canRemoveAdminRole(id))
		}
	}
	if passwordHash != nil {
		builder = builder.Set("password_hash", *passwordHash).Set("token_version", sq.Expr("token_version + 1"))
	}
	if req.ExpectedTokenVersion != nil {
		builder = builder.Where(sq.Eq{"token_version": *req.ExpectedTokenVersion})
	}

	query, args, err := builder.Suffix("RETURNING " + userColumns).ToSql()
	if err != nil {
		return nil, err
	}
	user, err := scanUser(s.db.QueryRowContext(ctx, query, args...))
	if err != sql.ErrNoRows {
		return user, err
	}
	if req.ExpectedTokenVersion != nil {
		return nil, account.ErrSessionRevoked
	}
	if _, err := s.GetUserByID(ctx, id); err != nil {
		return nil, err
	}
	return nil, account.ErrLastAdministrator
}

func (s *Store) RevokeSessions(ctx context.Context, id, tokenVersion int64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE users SET token_version = token_version + 1 WHERE id = ? AND token_version = ?", id, tokenVersion)
	return err
}

// GetRecoveryUser also works on databases that have yet to run server migrations.
func (s *Store) GetRecoveryUser(ctx context.Context, username string) (*account.User, error) {
	var user account.User
	err := s.db.QueryRowContext(ctx, "SELECT id, username, password_hash, role FROM users WHERE username = ?", username).
		Scan(&user.ID, &user.Username, &user.PasswordHash, &user.Role)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("user with username %q not found", username)
	}
	return &user, err
}

func (s *Store) UpdateAdminPassword(ctx context.Context, target *account.User, passwordHash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var hasTokenVersion bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('users') WHERE name = 'token_version')").Scan(&hasTokenVersion); err != nil {
		return err
	}
	update := "UPDATE users SET password_hash = ?, updated_at = ?"
	if hasTokenVersion {
		update += ", token_version = token_version + 1"
	}
	result, err := tx.ExecContext(ctx, update+`
		WHERE id = ? AND username = ? AND role = ? AND password_hash = ?
	`, passwordHash, time.Now(), target.ID, target.Username, account.RoleAdmin, target.PasswordHash)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return fmt.Errorf("administrator %q changed during recovery; run the command again", target.Username)
	}
	return tx.Commit()
}

func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	query, args, err := s.qb.Delete("users").Where(sq.Eq{"id": id}).Where(canRemoveAdminRole(id)).ToSql()
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	return s.checkUserMutation(ctx, id, res)
}

// Evaluate the guard in the write statement so concurrent account changes see
// the administrator set left by the preceding writer.
func canRemoveAdminRole(id int64) sq.Sqlizer {
	return sq.Expr("(role <> ? OR EXISTS (SELECT 1 FROM users WHERE role = ? AND id <> ?))",
		account.RoleAdmin, account.RoleAdmin, id)
}

func (s *Store) checkUserMutation(ctx context.Context, id int64, res sql.Result) error {
	affected, err := res.RowsAffected()
	if err != nil || affected > 0 {
		return err
	}
	if _, err := s.GetUserByID(ctx, id); err != nil {
		return err
	}
	return account.ErrLastAdministrator
}

// ListAdministratorUsernames exposes account discovery to the local recovery command.
func (s *Store) ListAdministratorUsernames(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT username FROM users WHERE role = ? ORDER BY username", account.RoleAdmin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var usernames []string
	for rows.Next() {
		var username string
		if err := rows.Scan(&username); err != nil {
			return nil, err
		}
		usernames = append(usernames, username)
	}
	return usernames, rows.Err()
}

func (s *Store) CountAdmins(ctx context.Context) (int, error) {
	query, args, err := s.qb.Select("COUNT(*)").From("users").Where(sq.Eq{"role": string(account.RoleAdmin)}).ToSql()
	if err != nil {
		return 0, err
	}
	var count int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Store) CountUsersByRole(ctx context.Context, roleName string) (int, error) {
	query, args, err := s.qb.Select("COUNT(*)").From("users").Where(sq.Eq{"role": roleName}).ToSql()
	if err != nil {
		return 0, err
	}
	var count int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Store) GetUserPermissions(ctx context.Context, userID int64) ([]*account.UserSpacePermission, error) {
	query, args, err := s.qb.
		Select("user_id", "space_id", "permission").
		From("user_space_permissions").
		Where(sq.Eq{"user_id": userID}).
		ToSql()
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	permissions := []*account.UserSpacePermission{}
	for rows.Next() {
		var permission account.UserSpacePermission
		var rawPermission string
		if err := rows.Scan(&permission.UserID, &permission.SpaceID, &rawPermission); err != nil {
			return nil, err
		}
		permission.Permission = account.Permission(rawPermission)
		permissions = append(permissions, &permission)
	}
	return permissions, rows.Err()
}

func (s *Store) ListSpaceMembers(ctx context.Context, spaceID int64) ([]*account.SpaceMember, error) {
	query, args, err := s.qb.
		Select(
			"u.id",
			"u.username",
			"u.nickname",
			"u.role",
			"usp.permission",
		).
		From("user_space_permissions usp").
		Join("users u ON u.id = usp.user_id").
		Where(sq.Eq{"usp.space_id": spaceID}).
		OrderBy("u.username ASC", "u.id ASC").
		ToSql()
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	members := []*account.SpaceMember{}
	for rows.Next() {
		var member account.SpaceMember
		var rawRole string
		var rawPermission string
		if err := rows.Scan(&member.UserID, &member.Username, &member.Nickname, &rawRole, &rawPermission); err != nil {
			return nil, err
		}
		member.Role = account.Role(rawRole)
		member.Permission = account.Permission(rawPermission)
		members = append(members, &member)
	}
	return members, rows.Err()
}

func (s *Store) ReplaceUserPermissions(ctx context.Context, userID int64, permissions []*account.UserSpacePermission) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	deleteQuery, deleteArgs, err := s.qb.Delete("user_space_permissions").Where(sq.Eq{"user_id": userID}).ToSql()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, deleteQuery, deleteArgs...); err != nil {
		return err
	}

	for _, permission := range permissions {
		insertQuery, insertArgs, err := s.qb.
			Insert("user_space_permissions").
			Columns("user_id", "space_id", "permission", "created_at", "updated_at").
			Values(permission.UserID, permission.SpaceID, string(permission.Permission), time.Now(), time.Now()).
			ToSql()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, insertQuery, insertArgs...); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) ReplaceSpacePermissions(ctx context.Context, spaceID int64, permissions []*account.UserSpacePermission) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	deleteQuery, deleteArgs, err := s.qb.Delete("user_space_permissions").Where(sq.Eq{"space_id": spaceID}).ToSql()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, deleteQuery, deleteArgs...); err != nil {
		return err
	}

	for _, permission := range permissions {
		insertQuery, insertArgs, err := s.qb.
			Insert("user_space_permissions").
			Columns("user_id", "space_id", "permission", "created_at", "updated_at").
			Values(permission.UserID, permission.SpaceID, string(permission.Permission), time.Now(), time.Now()).
			ToSql()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, insertQuery, insertArgs...); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) ListRoles(ctx context.Context) ([]*account.RoleDefinition, error) {
	query, args, err := s.qb.
		Select("name", "description", "is_system", "created_at", "updated_at").
		From("roles").
		OrderBy("is_system DESC", "name ASC").
		ToSql()
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []*account.RoleDefinition{}
	for rows.Next() {
		var role account.RoleDefinition
		var isSystem int
		if err := rows.Scan(&role.Name, &role.Description, &isSystem, &role.CreatedAt, &role.UpdatedAt); err != nil {
			return nil, err
		}
		role.IsSystem = isSystem == 1
		result = append(result, &role)
	}
	return result, rows.Err()
}

func (s *Store) GetRoleByName(ctx context.Context, name string) (*account.RoleDefinition, error) {
	query, args, err := s.qb.
		Select("name", "description", "is_system", "created_at", "updated_at").
		From("roles").
		Where(sq.Eq{"name": name}).
		ToSql()
	if err != nil {
		return nil, err
	}

	var role account.RoleDefinition
	var isSystem int
	if err := s.db.QueryRowContext(ctx, query, args...).
		Scan(&role.Name, &role.Description, &isSystem, &role.CreatedAt, &role.UpdatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("role %q not found", name)
		}
		return nil, err
	}
	role.IsSystem = isSystem == 1
	return &role, nil
}

func (s *Store) CreateRole(ctx context.Context, name, description string) (*account.RoleDefinition, error) {
	now := time.Now()
	query, args, err := s.qb.
		Insert("roles").
		Columns("name", "description", "is_system", "created_at", "updated_at").
		Values(name, description, 0, now, now).
		ToSql()
	if err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return nil, fmt.Errorf("Role already exists")
		}
		return nil, err
	}
	return s.GetRoleByName(ctx, name)
}

func (s *Store) DeleteRole(ctx context.Context, name string) error {
	query, args, err := s.qb.Delete("roles").Where(sq.Eq{"name": name}).ToSql()
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("role %q not found", name)
	}
	return nil
}

func (s *Store) ListPermissionDefinitions(ctx context.Context) ([]*account.PermissionDefinition, error) {
	query, args, err := s.qb.
		Select("key", "description", "created_at", "updated_at").
		From("permissions").
		OrderBy("key ASC").
		ToSql()
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []*account.PermissionDefinition{}
	for rows.Next() {
		var item account.PermissionDefinition
		if err := rows.Scan(&item.Key, &item.Description, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		result = append(result, &item)
	}
	return result, rows.Err()
}

func (s *Store) GetRolePermissionKeys(ctx context.Context, roleName string) ([]string, error) {
	query, args, err := s.qb.
		Select("permission_key").
		From("role_permissions").
		Where(sq.Eq{"role_name": roleName}).
		OrderBy("permission_key ASC").
		ToSql()
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []string{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		result = append(result, key)
	}
	return result, rows.Err()
}

func (s *Store) ReplaceRolePermissionKeys(ctx context.Context, roleName string, permissionKeys []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	deleteQuery, deleteArgs, err := s.qb.Delete("role_permissions").Where(sq.Eq{"role_name": roleName}).ToSql()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, deleteQuery, deleteArgs...); err != nil {
		return err
	}

	for _, key := range permissionKeys {
		insertQuery, insertArgs, err := s.qb.
			Insert("role_permissions").
			Columns("role_name", "permission_key", "created_at", "updated_at").
			Values(roleName, key, time.Now(), time.Now()).
			ToSql()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, insertQuery, insertArgs...); err != nil {
			return err
		}
	}

	return tx.Commit()
}
