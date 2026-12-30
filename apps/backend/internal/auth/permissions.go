package auth

import (
	"context"
	"net/http"
	"strings"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/platform/apiroute"
)

const (
	PermissionAccountRead  = "account.read"
	PermissionAccountWrite = "account.write"
	PermissionProfileRead  = "profile.read"
	PermissionProfileWrite = "profile.write"
	PermissionServerRead   = "server.config.read"
	PermissionServerWrite  = "server.config.write"
	PermissionSpaceRead    = "space.read"
	PermissionSpaceWrite   = "space.write"
	PermissionFileRead     = "file.read"
	PermissionFileWrite    = "file.write"
)

type spacePermissionRequirement struct {
	spaceID  int64
	required account.Permission
}

type deniedAuditRule struct {
	Action            string
	AllowUnauthorized bool
}

func (s *Service) PermissionsForRole(ctx context.Context, role account.Role) []string {
	permissions, err := s.accountService.GetRolePermissionKeys(ctx, string(role))
	if err != nil || len(permissions) == 0 {
		return []string{}
	}
	return permissions
}

func (s *Service) HasPermission(ctx context.Context, role account.Role, permission string) (bool, error) {
	permissionKeys, err := s.accountService.GetRolePermissionKeys(ctx, string(role))
	if err != nil {
		return false, err
	}
	for _, item := range permissionKeys {
		if item == permission {
			return true, nil
		}
	}
	return false, nil
}

// CanReceiveFiles checks the link creator's current role and space membership.
func (s *Service) CanReceiveFiles(ctx context.Context, owner, spaceID int64) (bool, error) {
	return s.canManageFileLink(ctx, owner, spaceID, PermissionFileWrite, account.PermissionWrite)
}

func (s *Service) CanShareFiles(ctx context.Context, owner, spaceID int64) (bool, error) {
	return s.canManageFileLink(ctx, owner, spaceID, PermissionFileRead, account.PermissionManage)
}

func (s *Service) canManageFileLink(ctx context.Context, owner, spaceID int64, rolePermission string, spacePermission account.Permission) (bool, error) {
	user, err := s.accountService.GetUserByID(ctx, owner)
	if err != nil {
		return false, err
	}
	allowed, err := s.HasPermission(ctx, user.Role, rolePermission)
	if err != nil || !allowed {
		return false, err
	}
	return s.accountService.CanAccessSpaceByID(ctx, user.Username, spaceID, spacePermission)
}

func requiredPermissionForRequest(r *http.Request) (string, bool) {
	method := r.Method
	path := r.URL.Path

	if path == "/api/external-tools" || strings.HasPrefix(path, "/api/external-tools/") || strings.HasPrefix(path, "/api/external-storage/") {
		if method == http.MethodGet {
			return PermissionServerRead, true
		}
		return PermissionServerWrite, true
	}
	if path == "/api/browse/base-directories" {
		return PermissionSpaceWrite, true
	}
	if path == "/api/browse" {
		return PermissionSpaceWrite, true
	}
	if path == "/api/spaces/validate-root" && method == http.MethodPost {
		return PermissionSpaceWrite, true
	}
	if path == "/api/library/index" || path == "/api/library/workers" {
		if method == http.MethodGet {
			return PermissionServerRead, true
		}
		if method == http.MethodPut || method == http.MethodPost {
			return PermissionServerWrite, true
		}
	}
	if path == "/api/library/connection" && (method == http.MethodGet || method == http.MethodPost) {
		return PermissionSpaceWrite, true
	}
	if method == http.MethodGet && (path == "/api/library/processing" || strings.HasPrefix(path, "/api/library/processing/")) {
		return PermissionServerRead, true
	}
	if (path == "/api/search/files" || path == "/api/library/activity" || path == "/api/library/recent") && method == http.MethodGet {
		return PermissionFileRead, true
	}
	if path == "/api/library/storage" {
		return PermissionFileRead, true
	}
	if path == "/api/library/storage/trash" {
		return PermissionFileWrite, true
	}
	if path == "/api/library/favorites" && (method == http.MethodGet || method == http.MethodPut || method == http.MethodDelete) {
		return PermissionFileRead, true
	}
	if path == "/api/library/progress" && method == http.MethodPut {
		return PermissionFileRead, true
	}
	if (path == "/api/library/recent/opened" || path == "/api/library/progress/query") && method == http.MethodPost {
		return PermissionFileRead, true
	}
	if path == "/api/auth/me" && method == http.MethodPatch {
		return PermissionProfileWrite, true
	}
	if path == "/api/spaces/usage" && method == http.MethodGet {
		return PermissionSpaceRead, true
	}

	if path == "/api/spaces" {
		if method == http.MethodGet {
			return PermissionSpaceRead, true
		}
		if method == http.MethodPost {
			return PermissionSpaceWrite, true
		}
	}

	if route, ok := apiroute.ParseSpace(path); ok {
		switch route.Resource {
		case "":
			if method == http.MethodDelete || method == http.MethodPatch {
				return PermissionSpaceWrite, true
			}
		case "quota":
			if method == http.MethodPatch {
				return PermissionSpaceWrite, true
			}
		case "members":
			switch method {
			case http.MethodGet:
				return PermissionAccountRead, true
			case http.MethodPut:
				return PermissionAccountWrite, true
			}
		case "jobs/retry":
			return PermissionFileWrite, true
		case "preview", "preview-status", "jobs":
			return PermissionFileRead, true
		case "files":
			return fileRolePermission(route.FileAction), true
		}
	}
	if strings.HasPrefix(path, "/api/downloads/") {
		return PermissionFileRead, true
	}

	if strings.HasPrefix(path, "/api/accounts") {
		if method == http.MethodGet {
			return PermissionAccountRead, true
		}
		return PermissionAccountWrite, true
	}
	if path == "/api/audit/logs" || strings.HasPrefix(path, "/api/audit/logs/") {
		if method == http.MethodGet {
			return PermissionAccountRead, true
		}
		return PermissionAccountWrite, true
	}
	if strings.HasPrefix(path, "/api/roles") || path == "/api/permissions" {
		if method == http.MethodGet {
			return PermissionAccountRead, true
		}
		return PermissionAccountWrite, true
	}

	switch path {
	case "/api/config":
		if method == http.MethodGet {
			return PermissionServerRead, true
		}
		if method == http.MethodPut {
			return PermissionServerWrite, true
		}
	case "/api/system/service":
		if method == http.MethodGet {
			return PermissionServerRead, true
		}
	case "/api/system/service/autostart", "/api/system/service/restart":
		return PermissionServerWrite, true
	case "/api/system/restart":
		if method == http.MethodPost {
			return PermissionServerWrite, true
		}
	case "/api/system/update/status":
		if method == http.MethodGet {
			return PermissionServerRead, true
		}
	case "/api/system/update/start":
		if method == http.MethodPost {
			return PermissionServerWrite, true
		}
	}

	return "", false
}

func requiredSpacePermissionForRequest(r *http.Request) (*spacePermissionRequirement, bool) {
	route, ok := apiroute.ParseSpace(r.URL.Path)
	if !ok {
		return nil, false
	}
	var required account.Permission
	switch route.Resource {
	case "jobs/retry":
		required = account.PermissionWrite
	case "browse", "preview", "preview-status", "jobs":
		required = account.PermissionRead
	case "":
		if r.Method != http.MethodPatch && r.Method != http.MethodDelete {
			return nil, false
		}
		required = account.PermissionWrite
	case "quota":
		if r.Method != http.MethodPatch {
			return nil, false
		}
		required = account.PermissionWrite
	case "members":
		required = account.PermissionRead
		if r.Method == http.MethodPut {
			required = account.PermissionWrite
		}
	case "files":
		switch {
		case route.FileAction == "download-links":
			required = account.PermissionManage
		case fileRolePermission(route.FileAction) == PermissionFileRead:
			required = account.PermissionRead
		default:
			required = account.PermissionWrite
		}
	}
	return &spacePermissionRequirement{spaceID: route.ID, required: required}, true
}

func fileRolePermission(action string) string {
	switch action {
	case "download-links", "download", "download-ticket", "download-multiple", "download-multiple-ticket", "archive-downloads", "archive-download-ticket":
		return PermissionFileRead
	default:
		return PermissionFileWrite
	}
}

func deniedAuditRuleForRequest(r *http.Request) (deniedAuditRule, bool) {
	method := r.Method
	path := r.URL.Path

	if path == "/api/accounts" {
		switch method {
		case http.MethodGet:
			return deniedAuditRule{Action: "account.list", AllowUnauthorized: true}, true
		case http.MethodPost:
			return deniedAuditRule{Action: "account.create", AllowUnauthorized: true}, true
		}
	}
	if strings.HasPrefix(path, "/api/accounts/") {
		accountPath := strings.TrimPrefix(path, "/api/accounts/")
		if strings.Trim(accountPath, "/") == "" && method == http.MethodGet {
			return deniedAuditRule{Action: "account.list", AllowUnauthorized: true}, true
		}
		parts := strings.Split(accountPath, "/")
		if len(parts) > 0 && parts[0] != "" {
			if len(parts) == 1 && method == http.MethodPatch {
				return deniedAuditRule{Action: "account.update", AllowUnauthorized: true}, true
			}
			if len(parts) == 1 && method == http.MethodDelete {
				return deniedAuditRule{Action: "account.delete", AllowUnauthorized: true}, true
			}
			if len(parts) > 1 && parts[1] == "permissions" && method == http.MethodPut {
				return deniedAuditRule{Action: "account.permissions.replace", AllowUnauthorized: true}, true
			}
		}
	}

	if path == "/api/roles" {
		switch method {
		case http.MethodGet:
			return deniedAuditRule{Action: "role.list", AllowUnauthorized: true}, true
		case http.MethodPost:
			return deniedAuditRule{Action: "role.create", AllowUnauthorized: true}, true
		}
	}
	if strings.HasPrefix(path, "/api/roles/") {
		rolePath := strings.TrimPrefix(path, "/api/roles/")
		if strings.Trim(rolePath, "/") == "" && method == http.MethodGet {
			return deniedAuditRule{Action: "role.list", AllowUnauthorized: true}, true
		}
		parts := strings.Split(rolePath, "/")
		if len(parts) > 0 && parts[0] != "" {
			if len(parts) == 1 && method == http.MethodDelete {
				return deniedAuditRule{Action: "role.delete", AllowUnauthorized: true}, true
			}
			if len(parts) > 1 && parts[1] == "permissions" && method == http.MethodPut {
				return deniedAuditRule{Action: "role.permissions.replace", AllowUnauthorized: true}, true
			}
		}
	}
	if path == "/api/permissions" && method == http.MethodGet {
		return deniedAuditRule{Action: "permission.list", AllowUnauthorized: true}, true
	}
	if path == "/api/auth/me" && method == http.MethodPatch {
		return deniedAuditRule{Action: "profile.update", AllowUnauthorized: true}, true
	}
	if tail, ok := strings.CutPrefix(path, "/api/me/shares/"); ok {
		kind, id, found := strings.Cut(tail, "/")
		if found && id != "" && !strings.Contains(id, "/") {
			if action := ShareAuditAction(kind, method); action != "" {
				return deniedAuditRule{Action: action, AllowUnauthorized: true}, true
			}
		}
	}

	if (path == "/api/audit/logs" || strings.HasPrefix(path, "/api/audit/logs/")) && method == http.MethodGet {
		return deniedAuditRule{Action: "audit.logs.read", AllowUnauthorized: true}, true
	}
	if path == "/api/audit/logs/cleanup" && method == http.MethodPost {
		return deniedAuditRule{Action: "audit.logs.cleanup", AllowUnauthorized: true}, true
	}

	if path == "/api/config" {
		if method == http.MethodGet {
			return deniedAuditRule{Action: "config.read", AllowUnauthorized: true}, true
		}
		if method == http.MethodPut {
			return deniedAuditRule{Action: "config.update", AllowUnauthorized: true}, true
		}
	}
	if path == "/api/system/restart" && method == http.MethodPost {
		return deniedAuditRule{Action: "system.restart", AllowUnauthorized: true}, true
	}
	if path == "/api/system/update/start" && method == http.MethodPost {
		return deniedAuditRule{Action: "system.update.start", AllowUnauthorized: true}, true
	}

	if path == "/api/spaces" && method == http.MethodPost {
		return deniedAuditRule{Action: "space.create", AllowUnauthorized: true}, true
	}
	if route, ok := apiroute.ParseSpace(path); ok {
		var action string
		switch {
		case route.Resource == "" && method == http.MethodDelete:
			action = "space.delete"
		case route.Resource == "" && method == http.MethodPatch:
			action = "space.update"
		case route.Resource == "quota" && method == http.MethodPatch:
			action = "space.quota.update"
		case route.Resource == "members" && method == http.MethodPut:
			action = "space.members.replace"
		case route.Resource == "preview" && (method == http.MethodGet || method == http.MethodHead):
			action = "file.preview"
		case route.Resource == "files":
			action, _ = DeniedAuditActionForSpaceFileRequest(route.FileAction, method)
		}
		if action != "" {
			return deniedAuditRule{Action: action, AllowUnauthorized: true}, true
		}
	}
	if strings.HasPrefix(path, "/api/downloads/") && method == http.MethodGet {
		return deniedAuditRule{Action: "file.download-ticket", AllowUnauthorized: true}, true
	}

	return deniedAuditRule{}, false
}

func DeniedAuditActionForSpaceFileRequest(action, method string) (string, bool) {
	switch action {
	case "download-links":
		resolved := ShareAuditAction("download", method)
		return resolved, resolved != ""
	case "file-requests":
		resolved := ShareAuditAction("request", method)
		return resolved, resolved != ""
	default:
		return DeniedAuditActionForSpaceFileAction(action)
	}
}

// ShareAuditAction maps changes to a download link or an upload request.
func ShareAuditAction(kind, method string) string {
	switch kind {
	case "download":
		switch method {
		case http.MethodPost:
			return "download_link.create"
		case http.MethodPatch:
			return "download_link.update"
		case http.MethodDelete:
			return "download_link.revoke"
		}
	case "request":
		switch method {
		case http.MethodPost:
			return "file_request.create"
		case http.MethodPatch:
			return "file_request.update"
		case http.MethodDelete:
			return "file_request.close"
		}
	}
	return ""
}

// DeniedAuditActionForSpaceFileAction maps space file actions to denied audit actions.
func DeniedAuditActionForSpaceFileAction(action string) (string, bool) {
	switch action {
	case "preview":
		return "file.preview", true
	case "download":
		return "file.download", true
	case "download-ticket":
		return "file.download-ticket", true
	case "rename":
		return "file.rename", true
	case "delete":
		return "file.delete", true
	case "delete-multiple":
		return "file.delete-multiple", true
	case "create-folder":
		return "file.mkdir", true
	case "upload", "upload-sessions":
		return "file.upload", true
	case "move":
		return "file.move", true
	case "copy":
		return "file.copy", true
	case "download-multiple":
		return "file.download-multiple", true
	case "download-multiple-ticket":
		return "file.download-multiple-ticket", true
	case "archive-downloads":
		return "file.archive-download", true
	case "archive-download-ticket":
		return "file.archive-download-ticket", true
	default:
		return "", false
	}
}
