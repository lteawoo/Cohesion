package libraryindex

import (
	"context"
	"errors"
	"io/fs"
)

const favoriteSubtree = "space_id=? AND (path=? OR (path>=? AND path<?))"

// MoveFavorites is called with both spaces' write locks held, after the filesystem move succeeds.
func (s *Service) MoveFavorites(ctx context.Context, sourceID int64, source string, destinationID int64, previous, destination string) error {
	if !fs.ValidPath(source) || !fs.ValidPath(destination) || !fs.ValidPath(previous) || previous == "." || source == "." || destination == "." {
		return errors.New("invalid favorite move path")
	}
	if sourceID == destinationID && source == destination {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Any old pins on the destination refer to the replaced item, including its children.
	if previous != destination && (sourceID != destinationID || previous != source) {
		if _, err = tx.ExecContext(ctx, "DELETE FROM library_favorites WHERE "+favoriteSubtree, destinationID, previous, previous+"/", previous+"0"); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM library_favorites WHERE "+favoriteSubtree,
		destinationID, destination, destination+"/", destination+"0"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE library_favorites SET space_id=?, path=? || substr(path,length(?)+1) WHERE "+favoriteSubtree,
		destinationID, destination, source, sourceID, source, source+"/", source+"0"); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) RemoveFavorites(ctx context.Context, spaceID int64, path string) error {
	if !fs.ValidPath(path) || path == "." {
		return errors.New("invalid favorite removal path")
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM library_favorites WHERE "+favoriteSubtree,
		spaceID, path, path+"/", path+"0")
	return err
}
