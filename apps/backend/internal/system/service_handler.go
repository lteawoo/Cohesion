package system

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/platform/web"
	sm "taeu.kr/cohesion/internal/servicemanager"
)

func (h *Handler) service(w http.ResponseWriter, r *http.Request) (failure *web.Error) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok || claims.Role != account.RoleAdmin {
		return &web.Error{Code: 403, Err: errors.New("admin required"), Message: "Administrator access required"}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	o := sm.Options{Channel: h.meta.InstallChannel}
	s, err := sm.Run(ctx, sm.Native{}, "status", o)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		op := "restart"
		if r.Method == http.MethodPut {
			op = "autostart"
		}
		defer func() {
			result := audit.ResultSuccess
			if failure != nil {
				result = audit.ResultFailure
			}
			h.recordAudit(r, audit.Event{Action: "system.service." + op, Result: result, Target: s.Manager})
		}()
		if err != nil || !slices.Contains(s.Capabilities, op) {
			return &web.Error{Code: 409, Err: sm.ErrExternal, Message: "Use the local service manager"}
		}
		if op == "restart" {
			err = sm.QueueRestart(ctx)
		} else {
			var body struct {
				Enabled *bool `json:"enabled"`
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
			dec.DisallowUnknownFields()
			if dec.Decode(&body) != nil || body.Enabled == nil || dec.Decode(&struct{}{}) != io.EOF {
				return &web.Error{Code: 400, Err: errors.New("invalid input"), Message: "Provide enabled as a boolean"}
			}
			action := "disable"
			if *body.Enabled {
				action = "enable"
			}
			s, err = sm.Run(ctx, sm.Native{}, action, o)
		}
		if err == nil && op == "restart" {
			w.WriteHeader(http.StatusAccepted)
		}
	}
	if err != nil {
		return &web.Error{Code: 503, Err: err, Message: "Check local service manager permissions and status"}
	}
	if err = json.NewEncoder(w).Encode(s); err != nil {
		return &web.Error{Code: 500, Err: err, Message: "Service status unavailable"}
	}
	return nil
}
