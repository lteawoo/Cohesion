package protocolfs

import (
	"errors"
	"os"

	"taeu.kr/cohesion/internal/audit"
)

type Audit struct {
	Recorder audit.Recorder
	Protocol string
}

func (a Audit) Authentication(actor string, authenticated bool, err error) {
	if a.Recorder == nil {
		return
	}
	result, reason := audit.ResultSuccess, ""
	if err != nil {
		result, reason = audit.ResultFailure, "authentication_error"
	} else if !authenticated {
		result, reason = audit.ResultFailure, "invalid_credentials"
		if actor == "" {
			result, reason = audit.ResultDenied, "missing_credentials"
		}
	}
	metadata := map[string]any{"protocol": a.Protocol}
	if reason != "" {
		metadata["reason"] = reason
	}
	a.Recorder.RecordBestEffort(audit.Event{
		Action: "protocol.auth", Actor: actor, Target: a.Protocol, Result: result, Metadata: metadata,
	})
}

func (a Audit) File(actor, action string, spaceID int64, relative string, err error) {
	a.file(actor, action, spaceID, relative, "", err)
}

func (a Audit) file(actor, action string, spaceID int64, relative, destination string, err error) {
	if a.Recorder == nil {
		return
	}
	result := audit.ResultSuccess
	if errors.Is(err, os.ErrPermission) {
		result = audit.ResultDenied
	} else if err != nil {
		result = audit.ResultFailure
	}
	if relative == "" {
		relative = "."
	}
	event := audit.Event{
		Action: action, Actor: actor, Target: relative, Result: result,
		Metadata: map[string]any{"protocol": a.Protocol, "path": relative},
	}
	if spaceID != 0 {
		event.SpaceID = &spaceID
	}
	if destination != "" {
		event.Metadata["destinationPath"] = destination
	}
	a.Recorder.RecordBestEffort(event)
}

func (e *Entry) record(action string, err error) {
	e.audit.File(e.username, action, e.Space.ID, e.relative, err)
}

func (e *Entry) recordDenial(err error) {
	if errors.Is(err, os.ErrPermission) {
		e.record("file.access", err)
	}
}

func (e *Entry) DenyAccess() error {
	e.record("file.access", os.ErrPermission)
	return os.ErrPermission
}
