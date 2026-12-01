package system

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupStatusStore(t *testing.T) *StatusStore {
	t.Helper()

	t.Setenv(lifecycleStatusPathEnv, filepath.Join(t.TempDir(), "system-status.json"))
	return NewStatusStore()
}

func TestStatusStoreMarksRestartLifecycle(t *testing.T) {
	store := setupStatusStore(t)

	status, err := store.MarkRestartAccepted(RestartRequest{
		Actor:     "admin",
		RequestID: "req-1",
		Port:      "3000",
	}, "v0.5.15")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if status.State != "restarting" {
		t.Fatalf("expected restarting state, got %q", status.State)
	}
	if status.RuntimeState != "restarting" {
		t.Fatalf("expected restarting runtime state, got %q", status.RuntimeState)
	}

	status, err = store.MarkServerReady("v0.5.15")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if status.State != "succeeded" {
		t.Fatalf("expected succeeded state, got %q", status.State)
	}
	if status.RuntimeState != "healthy" {
		t.Fatalf("expected healthy runtime state, got %q", status.RuntimeState)
	}
}

func TestStatusStorePersistsRestartFailureAcrossBoot(t *testing.T) {
	store := setupStatusStore(t)

	if _, err := store.MarkRestartAccepted(RestartRequest{Port: "3000"}, "v0.5.15"); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	status, err := store.MarkRestartFailed(assertionError("boot failed"))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if status.State != "failed" {
		t.Fatalf("expected failed state, got %q", status.State)
	}
	if status.RuntimeState != "failed" {
		t.Fatalf("expected failed runtime state, got %q", status.RuntimeState)
	}

	status, err = store.MarkServerReady("v0.5.15")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if status.State != "failed" {
		t.Fatalf("expected failed transition state after boot, got %q", status.State)
	}
	if status.RuntimeState != "healthy" {
		t.Fatalf("expected healthy runtime state after boot, got %q", status.RuntimeState)
	}
}

func TestStatusStoreMarksUpdateResult(t *testing.T) {
	store := setupStatusStore(t)

	if err := store.Save(SelfUpdateStatus{
		State:          "switching",
		Operation:      "update",
		CurrentVersion: "v0.5.15",
		TargetVersion:  "v0.5.16",
		StartedAt:      "2026-03-07T00:00:00Z",
		RuntimeState:   "updating",
		RuntimeMessage: "새 버전으로 전환 중입니다",
	}); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	status, err := store.MarkUpdateSucceeded("v0.5.16")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if status.State != "succeeded" {
		t.Fatalf("expected succeeded state, got %q", status.State)
	}
	if status.CurrentVersion != "v0.5.16" {
		t.Fatalf("expected currentVersion v0.5.16, got %q", status.CurrentVersion)
	}
	if status.RuntimeState != "healthy" {
		t.Fatalf("expected healthy runtime state, got %q", status.RuntimeState)
	}
}

type assertionError string

func (e assertionError) Error() string {
	return string(e)
}

func TestIndependentStatusStoresSerializeUpdates(t *testing.T) {
	store := setupStatusStore(t)
	const writers = 16
	done := make(chan error, writers)
	readerDone := make(chan error, 1)
	stop := make(chan struct{})
	go func() {
		reader := NewStatusStore()
		for {
			select {
			case <-stop:
				readerDone <- nil
				return
			default:
				if _, err := reader.Load(); err != nil {
					readerDone <- err
					return
				}
			}
		}
	}()
	defer func() {
		close(stop)
		if err := <-readerDone; err != nil {
			t.Error(err)
		}
	}()

	for range writers {
		go func() {
			_, err := NewStatusStore().Update(func(s *persistedLifecycleStatus) error {
				s.Status.Message += "x"
				return nil
			})
			done <- err
		}()
	}
	for range writers {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	result, err := store.Load()
	if err != nil || result.Message != strings.Repeat("x", writers) {
		t.Fatalf("updates lost: %q %v", result.Message, err)
	}
}

func TestIndependentReaderWaitsForPublication(t *testing.T) {
	writer := setupStatusStore(t)
	reader := NewStatusStore()
	if err := writer.Save(SelfUpdateStatus{Message: "old"}); err != nil {
		t.Fatal(err)
	}
	entered, publish := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := writer.Update(func(s *persistedLifecycleStatus) error {
			close(entered)
			<-publish
			s.Status.Message = "published"
			return nil
		})
		done <- err
	}()
	<-entered
	result := make(chan string, 1)
	go func() {
		v, err := reader.Load()
		if err != nil {
			result <- err.Error()
			return
		}
		result <- v.Message
	}()
	select {
	case early := <-result:
		close(publish)
		<-done
		t.Fatalf("reader escaped publication lock: %q", early)
	case <-time.After(50 * time.Millisecond):
	}
	close(publish)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := <-result; got != "published" {
		t.Fatalf("reader got %q", got)
	}
}
