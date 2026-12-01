package protocolfs

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"github.com/rs/zerolog/log"
)

// Ordinary rename cannot replace a nonempty collection. Keep its old tree on
// the same filesystem until the source has arrived. All three renames refuse
// collisions, including restoration if another client has created a new entry.
func replaceCollection(source, destination *Path) error {
	if err := checkStagingParent(destination.Dir); err != nil {
		return err
	}
	stageName := ".cohesion-upload-dav-move-" + rand.Text()
	if err := destination.Dir.Mkdir(stageName, 0700); err != nil {
		return err
	}
	defer destination.Dir.Remove(stageName) // removes only an empty directory
	stage, err := destination.Dir.OpenRoot(stageName)
	if err != nil {
		return err
	}
	defer stage.Close()
	saved := &Path{Dir: stage, Name: destination.Name}
	if err := destination.rename(saved, false); err != nil {
		return err
	}
	backupPath := filepath.Join(stage.Name(), destination.Name)
	if err := source.rename(destination, false); err != nil {
		if restoreErr := saved.rename(destination, false); restoreErr != nil {
			log.Error().Err(restoreErr).Str("backup", backupPath).Msg("WebDAV MOVE destination retained for recovery")
			return errors.Join(err, fmt.Errorf("restore MOVE destination: %w", restoreErr))
		}
		return err
	}
	if err := stage.RemoveAll(saved.Name); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Error().Err(err).Str("backup", backupPath).Msg("Failed to remove replaced WebDAV collection")
	}
	return nil
}

// Check directory identities only before staging. Native rename handles ordinary
// files and case-only renames, including case-sensitive volumes on macOS.
func rejectEnclosingDirectory(root, virtual string, candidate os.FileInfo) error {
	if !candidate.IsDir() {
		return nil
	}
	_, rel, err := SplitPath(virtual)
	if err != nil {
		return err
	}
	for parent := path.Dir(rel); parent != "."; parent = path.Dir(parent) {
		entry, err := Resolve(root, parent)
		if err != nil {
			return err
		}
		info, err := entry.Stat()
		entry.Dir.Close()
		if err != nil {
			return err
		}
		if os.SameFile(info, candidate) {
			return os.ErrInvalid
		}
	}
	return nil
}
