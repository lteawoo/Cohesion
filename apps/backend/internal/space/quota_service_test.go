package space

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHasUploadStageWithinCaseVariants(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "TransferFolder")
	child := filepath.Join(parent, "Nested")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(child, UploadStagePrefix+"test")
	if err := os.WriteFile(stage, nil, 0600); err != nil {
		t.Fatal(err)
	}
	quota := NewQuotaService(nil)
	quota.TrackUploadStage(stage)
	if !quota.HasUploadStageWithin(parent) || quota.HasUploadStageWithin(stage) {
		t.Fatal("expected a match only for the stage's ancestor")
	}
	t.Run("case-insensitive volume", func(t *testing.T) {
		variant := filepath.Join(root, "transferfolder")
		if _, err := os.Stat(variant); os.IsNotExist(err) {
			t.Skip("temporary filesystem is case-sensitive")
		} else if err != nil {
			t.Fatal(err)
		}
		if !quota.HasUploadStageWithin(variant) {
			t.Fatal("case-variant ancestor did not match the active stage")
		}
		quota.ForgetUploadStage(stage)
		if quota.HasUploadStageWithin(variant) {
			t.Fatal("forgotten stage still matches its ancestor")
		}
	})
}
