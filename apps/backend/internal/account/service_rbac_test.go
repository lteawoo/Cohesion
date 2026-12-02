package account_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/account/store"
	"taeu.kr/cohesion/internal/platform/database"
)

func setupRBACService(t *testing.T) (*account.Service, *sql.DB) {
	t.Helper()

	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := database.Migrate(context.Background(), db); err != nil {
		t.Fatalf("migrate db: %v", err)
	}

	st := store.NewStore(db)
	return account.NewService(st), db
}

func createAdministrator(t *testing.T, svc *account.Service, username string) *account.User {
	t.Helper()
	user, err := svc.CreateUser(t.Context(), &account.CreateUserRequest{
		Username: username, Password: "password123", Nickname: username, Role: account.RoleAdmin,
	})
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func TestAccountChangesKeepLastAdministrator(t *testing.T) {
	svc, db := setupRBACService(t)
	defer db.Close()
	ctx := t.Context()
	admin := createAdministrator(t, svc, "first")
	editor := account.Role("editor")
	if _, err := svc.CreateRole(ctx, string(editor), "Editor"); err != nil {
		t.Fatal(err)
	}
	nickname := "Updated name"
	for _, role := range []account.Role{account.RoleUser, editor} {
		_, err := svc.UpdateUser(ctx, admin.ID, &account.UpdateUserRequest{Role: &role, Nickname: &nickname})
		if !errors.Is(err, account.ErrLastAdministrator) {
			t.Fatalf("demote last administrator to %s: %v", role, err)
		}
	}
	if err := svc.DeleteUser(ctx, admin.ID); !errors.Is(err, account.ErrLastAdministrator) {
		t.Fatalf("delete last administrator: %v", err)
	}
	unchanged, err := svc.GetUserByID(ctx, admin.ID)
	if err != nil || unchanged.Role != account.RoleAdmin || unchanged.Nickname != admin.Nickname {
		t.Fatalf("rejected edits changed the account: %+v, %v", unchanged, err)
	}
	updated, err := svc.UpdateUser(ctx, admin.ID, &account.UpdateUserRequest{Role: &admin.Role, Nickname: &nickname})
	if err != nil || updated.Nickname != nickname {
		t.Fatalf("edit administrator nickname: %+v, %v", updated, err)
	}
	createAdministrator(t, svc, "second")
	updated, err = svc.UpdateUser(ctx, admin.ID, &account.UpdateUserRequest{Role: &editor})
	if err != nil || updated.Role != editor {
		t.Fatalf("assign custom role with another administrator present: %+v, %v", updated, err)
	}
	if err := svc.DeleteUser(ctx, admin.ID); err != nil {
		t.Fatalf("delete non-administrator: %v", err)
	}
	if err := svc.DeleteUser(ctx, admin.ID); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("delete missing user: %v", err)
	}
}

func TestConcurrentAccountChangesKeepLastAdministrator(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "accounts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	svc := account.NewService(store.NewStore(db))
	first := createAdministrator(t, svc, "first")
	second := createAdministrator(t, svc, "second")

	start := make(chan struct{})
	results := make(chan error, 2)
	go func() {
		<-start
		role := account.RoleUser
		_, err := svc.UpdateUser(ctx, first.ID, &account.UpdateUserRequest{Role: &role})
		results <- err
	}()
	go func() {
		<-start
		results <- svc.DeleteUser(ctx, second.ID)
	}()
	close(start)

	var rejected int
	for range 2 {
		err := <-results
		if errors.Is(err, account.ErrLastAdministrator) {
			rejected++
		} else if err != nil {
			t.Errorf("account change: %v", err)
		}
	}
	remaining, err := store.NewStore(db).CountAdmins(ctx)
	if err != nil || rejected != 1 || remaining != 1 {
		t.Fatalf("rejected %d changes, remaining administrators %d: %v", rejected, remaining, err)
	}
}

func TestDeleteRole_DeniesWhenRoleAssigned(t *testing.T) {
	svc, db := setupRBACService(t)
	defer db.Close()

	ctx := context.Background()
	role, err := svc.CreateRole(ctx, "editor", "Editor role")
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	if role.Name != "editor" {
		t.Fatalf("unexpected role name: %s", role.Name)
	}

	if _, err := svc.CreateUser(ctx, &account.CreateUserRequest{
		Username: "editor-user",
		Password: "secret123",
		Nickname: "Editor User",
		Role:     account.Role("editor"),
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}

	err = svc.DeleteRole(ctx, "editor")
	if err == nil {
		t.Fatal("expected error when deleting assigned role")
	}
	if !strings.Contains(err.Error(), "assigned") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestReplaceRolePermissions_DeniesEmptySystemRole(t *testing.T) {
	svc, db := setupRBACService(t)
	defer db.Close()

	err := svc.ReplaceRolePermissions(context.Background(), "admin", []string{})
	if err == nil {
		t.Fatal("expected error for empty system role permissions")
	}
	if !strings.Contains(err.Error(), "System Role") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestReplaceRolePermissionsKeepsEveryRequiredAdminGrant(t *testing.T) {
	svc, db := setupRBACService(t)
	defer db.Close()
	ctx := t.Context()
	admin := createAdministrator(t, svc, "administrator")
	ctx = account.WithManagementActor(ctx, admin.ID)
	required := []string{
		"account.read", "account.write", "file.read", "file.write", "profile.read", "profile.write",
		"server.config.read", "server.config.write", "space.read", "space.write",
	}
	for _, missing := range required {
		t.Run(missing, func(t *testing.T) {
			permissions := slices.DeleteFunc(slices.Clone(required), func(key string) bool { return key == missing })
			if err := svc.ReplaceRolePermissions(ctx, "admin", permissions); !errors.Is(err, account.ErrRequiredAdminPermissions) {
				t.Fatalf("removing %s: got %v", missing, err)
			}
			stored, err := svc.GetRolePermissionKeys(ctx, "admin")
			if err != nil || !slices.Equal(stored, required) {
				t.Fatalf("admin grants after rejected change: %v, %v", stored, err)
			}
		})
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO permissions(key, description) VALUES ('custom.read', 'Custom')"); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReplaceRolePermissions(ctx, "admin", append(slices.Clone(required), "custom.read")); err != nil {
		t.Fatalf("adding an optional grant: %v", err)
	}
	if err := svc.ReplaceRolePermissions(ctx, "admin", required); err != nil {
		t.Fatalf("removing an optional grant: %v", err)
	}
}

func TestMigrateRestoresAdminGrantsAndPreservesOtherSelections(t *testing.T) {
	svc, db := setupRBACService(t)
	defer db.Close()
	ctx := t.Context()
	required, err := svc.GetRolePermissionKeys(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_name = 'admin' AND permission_key <> 'profile.read';
		INSERT INTO permissions(key, description) VALUES ('custom.read', 'Custom');
		INSERT INTO role_permissions(role_name, permission_key) VALUES ('admin', 'custom.read')`); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReplaceRolePermissions(ctx, "user", []string{"profile.read"}); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	admin, err := svc.GetRolePermissionKeys(ctx, "admin")
	if err != nil || len(admin) != len(required)+1 {
		t.Fatalf("admin permissions after migration: %v, %v", admin, err)
	}
	for _, key := range append(required, "custom.read") {
		if !slices.Contains(admin, key) {
			t.Errorf("missing admin permission %q", key)
		}
	}
	user, err := svc.GetRolePermissionKeys(ctx, "user")
	if err != nil || !slices.Equal(user, []string{"profile.read"}) {
		t.Errorf("user permissions after migration: %v, %v", user, err)
	}
}

func TestStoreChecksRoleReferencesAtWrite(t *testing.T) {
	svc, db := setupRBACService(t)
	defer db.Close()
	ctx := t.Context()
	st := store.NewStore(db)
	if _, err := svc.CreateRole(ctx, "operators", "Operators"); err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser(ctx, &account.CreateUserRequest{Username: "operator", Nickname: "Operator", Role: "operators"}, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteRole(ctx, "operators"); err == nil {
		t.Fatal("deleted an assigned role")
	}
	active := account.RoleUser
	if _, err := st.UpdateUser(ctx, user.ID, &account.UpdateUserRequest{Role: &active}, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteRole(ctx, "operators"); err != nil {
		t.Fatal(err)
	}
	old := account.Role("operators")
	if _, err := st.UpdateUser(ctx, user.ID, &account.UpdateUserRequest{Role: &old}, nil); err == nil {
		t.Fatal("assigned a deleted role")
	}
	if _, err := st.CreateUser(ctx, &account.CreateUserRequest{Username: "another", Nickname: "Another", Role: old}, "fixture"); err == nil {
		t.Fatal("created a user with a deleted role")
	}
}

func TestInitialAdministratorStoreSerializesSetup(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "initial.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	st := store.NewStore(db)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, name := range []string{"operator-one", "operator-two"} {
		go func() {
			<-start
			_, err := st.CreateInitialAdmin(ctx, &account.CreateUserRequest{Username: name, Nickname: name}, "fixture")
			results <- err
		}()
	}
	close(start)
	ok, done := 0, 0
	for range 2 {
		switch err := <-results; {
		case err == nil:
			ok++
		case errors.Is(err, account.ErrInitialSetupCompleted):
			done++
		default:
			t.Fatal(err)
		}
	}
	if ok != 1 || done != 1 {
		t.Fatalf("inserted %d, already completed %d", ok, done)
	}
}
