package libraryindex

import (
	"context"
	"errors"
	"io/fs"
)

var personalFileTables = [...]string{"library_favorites", "library_progress"}

const librarySubtree = "space_id=? AND (path=? OR (path>=? AND path<?))"

// MoveLibraryPaths is called with both spaces' write locks held, after the filesystem move succeeds.
func (s *Service) MoveLibraryPaths(ctx context.Context, sourceID int64, source string, destinationID int64, previous, destination string) error {
	if !fs.ValidPath(source) || !fs.ValidPath(destination) || !fs.ValidPath(previous) || previous == "." || source == "." || destination == "." {
		return errors.New("invalid library move path")
	}
	if sourceID == destinationID && source == destination {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Both kinds of personal records follow a rename in the same transaction.
	for _, table := range personalFileTables {
		if previous != destination && (sourceID != destinationID || previous != source) {
			if _, err = tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE "+librarySubtree, destinationID, previous, previous+"/", previous+"0"); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE "+librarySubtree,
			destinationID, destination, destination+"/", destination+"0"); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE library_favorites SET space_id=?, path=? || substr(path,length(?)+1) WHERE "+librarySubtree,
		destinationID, destination, source, sourceID, source, source+"/", source+"0"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE library_progress SET space_id=?, path=? || substr(path,length(?)+1), folded_path=? || substr(folded_path,length(?)+1) WHERE "+librarySubtree,
		destinationID, destination, source, foldedProgressPath(destination), foldedProgressPath(source), sourceID, source, source+"/", source+"0"); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) RemoveLibraryPaths(ctx context.Context, spaceID int64, path string) error {
	if !fs.ValidPath(path) || path == "." {
		return errors.New("invalid library removal path")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range personalFileTables {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE "+librarySubtree, spaceID, path, path+"/", path+"0"); err != nil {
			return err
		}
	}
	return tx.Commit()
}
