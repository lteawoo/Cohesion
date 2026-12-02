package auth_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"taeu.kr/cohesion/internal/account"
	accountstore "taeu.kr/cohesion/internal/account/store"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/space"
	spacehandler "taeu.kr/cohesion/internal/space/handler"
	spacestore "taeu.kr/cohesion/internal/space/store"
)

func TestAccountManagementAuthorization(t *testing.T) {
	authSvc, accounts, db := setupAuthTestService(t)
	defer db.Close()
	ctx := t.Context()
	admin, delegate := seedAuthUsers(t, accounts)

	for role, permissions := range map[account.Role][]string{
		"delegate": {auth.PermissionAccountWrite, auth.PermissionProfileWrite, auth.PermissionFileRead},
		"limited":  {auth.PermissionFileRead},
		"advanced": {auth.PermissionServerWrite},
	} {
		if _, err := accounts.CreateRole(ctx, string(role), "test role"); err != nil {
			t.Fatal(err)
		}
		if err := accounts.ReplaceRolePermissions(ctx, string(role), permissions); err != nil {
			t.Fatal(err)
		}
	}

	// The middleware must use the current role, even with an older token.
	delegate.Role = account.RoleAdmin
	delegateTokens, err := authSvc.IssueTokenPair(delegate)
	if err != nil {
		t.Fatal(err)
	}
	role := account.Role("delegate")
	if _, err := accounts.UpdateUser(ctx, delegate.ID, &account.UpdateUserRequest{Role: &role}); err != nil {
		t.Fatal(err)
	}
	adminTokens, err := authSvc.IssueTokenPair(admin)
	if err != nil {
		t.Fatal(err)
	}

	st := accountstore.NewStore(db)
	addUser := func(name string, role account.Role) *account.User {
		t.Helper()
		user, err := st.CreateUser(ctx, &account.CreateUserRequest{Username: name, Nickname: name, Role: role}, "unused")
		if err != nil {
			t.Fatal(err)
		}
		return user
	}
	target := addUser("target", "limited")
	advanced := addUser("advanced", "advanced")
	disposable := addUser("disposable", "limited")
	spaceStore := spacestore.NewStore(db)
	shared, err := spaceStore.Create(ctx, &space.CreateSpaceRequest{SpaceName: "Shared", SpacePath: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	private, err := spaceStore.Create(ctx, &space.CreateSpaceRequest{SpaceName: "Private", SpacePath: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	addMembership := func(user *account.User, sp *space.Space, permission account.Permission) {
		t.Helper()
		if err := accounts.ReplaceUserPermissions(ctx, user.ID, []*account.UserSpacePermission{
			{UserID: user.ID, SpaceID: sp.ID, Permission: permission},
		}); err != nil {
			t.Fatal(err)
		}
	}
	addMembership(delegate, shared, account.PermissionWrite)
	addMembership(target, private, account.PermissionRead)

	mux := http.NewServeMux()
	account.NewHandler(accounts).RegisterRoutes(mux)
	auth.NewHandler(authSvc).RegisterRoutes(mux)
	spacehandler.NewHandler(space.NewService(spaceStore), nil, accounts).RegisterRoutes(mux)
	handler := authSvc.Middleware(mux)
	accountPath := func(user *account.User) string { return fmt.Sprintf("/api/accounts/%d", user.ID) }
	grant := func(sp *space.Space, permission string) string {
		return fmt.Sprintf(`{"spaceId":%d,"permission":%q}`, sp.ID, permission)
	}
	grants := func(entries ...string) string {
		return `{"permissions":[` + strings.Join(entries, ",") + `]}`
	}
	roleGrants := func(keys ...string) string {
		body, err := json.Marshal(map[string][]string{"permissions": keys})
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	create := func(name, role string) string {
		return fmt.Sprintf(`{"username":%q,"password":"test-password","nickname":%q,"role":%q}`, name, name, role)
	}

	for _, tc := range []struct {
		name, method, path, body string
		admin                    bool
		want                     int
	}{
		{"create admin", "POST", "/api/accounts", create("new-admin", "admin"), false, 403},
		{"create with higher role", "POST", "/api/accounts", create("new-advanced", "advanced"), false, 403},
		{"default role checked", "POST", "/api/accounts", create("new-default", ""), false, 403},
		{"update admin profile", "PATCH", accountPath(admin), `{"nickname":"Changed"}`, false, 403},
		{"update admin password", "PATCH", accountPath(admin), `{"password":"new-password"}`, false, 403},
		{"demote admin", "PATCH", accountPath(admin), `{"role":"limited"}`, false, 403},
		{"delete admin", "DELETE", accountPath(admin), "", false, 403},
		{"promote other to admin", "PATCH", accountPath(target), `{"role":"admin"}`, false, 403},
		{"promote self to admin", "PATCH", accountPath(delegate), `{"role":"admin"}`, false, 403},
		{"assign higher role", "PATCH", accountPath(target), `{"role":"advanced"}`, false, 403},
		{"manage higher role account", "PATCH", accountPath(advanced), `{"password":"new-password"}`, false, 403},
		{"reset password with broader space access", "PATCH", accountPath(target), `{"password":"new-password"}`, false, 403},
		{"edit admin role", "PUT", "/api/roles/admin/permissions", roleGrants(auth.PermissionAccountWrite), false, 403},
		{"grant unheld permission", "PUT", "/api/roles/limited/permissions", roleGrants(" " + auth.PermissionServerWrite + " "), false, 403},
		{"replace admin memberships", "PUT", accountPath(admin) + "/permissions", grants(grant(shared, "read")), false, 403},
		{"grant self access to another space", "PUT", accountPath(delegate) + "/permissions", grants(grant(private, "read")), false, 403},
		{"grant higher access within own space", "PUT", accountPath(target) + "/permissions", grants(grant(private, "read"), grant(shared, "manage")), false, 403},
		{"remove unrelated membership", "PUT", accountPath(target) + "/permissions", grants(), false, 403},
		{"grant higher access through space members", "PUT", fmt.Sprintf("/api/spaces/%d/members", shared.ID), fmt.Sprintf(`{"members":[{"userId":%d,"permission":"manage"}]}`, delegate.ID), false, 403},
		{"grant held permission", "PUT", "/api/roles/limited/permissions", roleGrants(auth.PermissionFileRead, auth.PermissionProfileWrite), false, 204},
		{"assign within delegation", "PATCH", accountPath(target), `{"role":"delegate"}`, false, 200},
		{"grant held space access and preserve unrelated grant", "PUT", accountPath(target) + "/permissions", grants(grant(private, "read"), grant(shared, "write")), false, 204},
		{"create with limited role", "POST", "/api/accounts", create("new-limited", "limited"), false, 201},
		{"delete limited account", "DELETE", accountPath(disposable), "", false, 204},
		{"remove required admin grants", "PUT", "/api/roles/admin/permissions", roleGrants(auth.PermissionProfileRead), true, 403},
		{"last admin demotion", "PATCH", accountPath(admin), `{"role":"limited"}`, true, 400},
		{"last admin deletion", "DELETE", accountPath(admin), "", true, 400},
		{"admin can update admin", "PATCH", accountPath(admin), `{"nickname":"Updated"}`, true, 200},
		{"admin can update memberships", "PUT", accountPath(admin) + "/permissions", grants(grant(private, "manage")), true, 204},
		{"admin can promote", "PATCH", accountPath(target), `{"role":"admin"}`, true, 200},
		{"admin can delete another admin", "DELETE", accountPath(target), "", true, 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token := delegateTokens.AccessToken
			if tc.admin {
				token = adminTokens.AccessToken
			}
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
			req.Header.Set("X-Cohesion-Actor", admin.Username)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("got %d, want %d: %s", rec.Code, tc.want, rec.Body)
			}
			if tc.want == http.StatusForbidden {
				var body map[string]string
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["error"] == "" {
					t.Fatalf("expected JSON error: %s", rec.Body)
				}
			}
		})
	}
}
