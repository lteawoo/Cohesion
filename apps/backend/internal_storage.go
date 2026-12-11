package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"taeu.kr/cohesion/internal/config"
	"taeu.kr/cohesion/internal/platform/database"
	"taeu.kr/cohesion/internal/space"
	"taeu.kr/cohesion/internal/system"
)

func configureInternalStorage(ctx context.Context, db *sql.DB, spaces *space.Service, configDir string, secrets prewarmedSecrets) error {
	paths := []string{configDir}
	production := goEnv == "production"
	if production {
		home, err := config.ResolveProductionHomeDir()
		if err != nil {
			return fmt.Errorf("resolve production state root: %w", err)
		}
		paths = append(paths, home)
	}
	runtimeRoot, err := resolveRuntimeRootDir()
	if err != nil {
		return fmt.Errorf("resolve runtime storage: %w", err)
	}
	if strings.TrimSpace(os.Getenv(system.RuntimeRootDirEnv)) != "" {
		paths = append(paths, runtimeRoot)
	} else {
		// The executable may live in a shared directory.
		paths = append(paths, filepath.Join(runtimeRoot, "logs"), filepath.Join(runtimeRoot, "data", "system-status.json"), filepath.Join(runtimeRoot, "cohesion.pid"))
	}

	dbPath, err := database.FilePath(ctx, db)
	if err != nil {
		return fmt.Errorf("resolve database storage: %w", err)
	}
	if dbPath != "" {
		paths = append(paths, dbPath, dbPath+"-wal", dbPath+"-shm", dbPath+"-journal")
		if dir := filepath.Dir(dbPath); production || strings.EqualFold(filepath.Base(dir), "data") {
			paths = append(paths, dir)
		}
	}

	jwtPath := secrets.jwtSecretPath
	if jwtPath == "" && strings.TrimSpace(os.Getenv("COHESION_JWT_SECRET_FILE")) != "" {
		jwtPath, err = resolveJWTSecretPath()
		if err != nil {
			return err
		}
	}
	for _, keyPath := range []string{jwtPath, secrets.sftpHostKeyPath, secrets.storageKeyPath} {
		if keyPath == "" {
			continue
		}
		paths = append(paths, keyPath)
		dir := filepath.Dir(keyPath)
		// Development keys and databases can sit beside ordinary spaces in a shared directory.
		if production || strings.EqualFold(filepath.Base(dir), "secrets") || strings.EqualFold(filepath.Base(dir), "data") {
			paths = append(paths, dir)
		}
	}
	spaces.SetInternalStorageRoots(paths...)
	return nil
}
