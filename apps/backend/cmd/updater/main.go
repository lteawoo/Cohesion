package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"taeu.kr/cohesion/internal/platform/logging"
	"taeu.kr/cohesion/internal/system"
)

type updaterArgs struct {
	pid         int
	target      string
	replacement string
	workdir     string
	argsFile    string
	cleanupDir  string
	healthURL   string
	versionURL  string
	targetVer   string
	launchMode  system.LaunchMode
}

func openRootLogFile(targetPath, fileName string) (*os.File, string, error) {
	targetDir := filepath.Dir(filepath.Clean(targetPath))
	if root := strings.TrimSpace(os.Getenv(system.RuntimeRootDirEnv)); root != "" {
		targetDir = root
	}
	logsDir := filepath.Join(targetDir, "logs")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		return nil, "", err
	}

	logPath := filepath.Join(logsDir, fileName)
	logFile, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, "", err
	}
	return logFile, logPath, nil
}

func main() {
	args, err := parseFlags()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s ERROR [updater] fatal.updater.invalid_args - invalid updater arguments err=%q\n", time.Now().UTC().Format(time.RFC3339), err.Error())
		os.Exit(2)
	}

	logger := newUpdaterLogger(logging.NewMirroredWriter(io.Discard, os.Stderr))
	logFile, updaterLogPath, logErr := openRootLogFile(args.target, "updater.log")
	if logErr != nil {
		logging.Event(logger.Error(), logging.ComponentUpdater, "error.updater.log_sink_init_failed").
			Err(logErr).
			Msg("failed to initialize updater log sink")
	} else {
		defer logFile.Close()
		logger = newUpdaterLogger(logging.NewMirroredWriter(logFile, os.Stderr))
		logging.Event(logger.Info(), logging.ComponentUpdater, logging.EventServiceReady).
			Str("service", "updater-log").
			Str("path", updaterLogPath).
			Msg("service log sink ready")
	}

	logDir := filepath.Dir(updaterLogPath)
	if updaterLogPath == "" {
		logDir = filepath.Join(filepath.Dir(args.target), "logs")
	}
	appLogPath := filepath.Join(logDir, "restart-console.log")
	logging.Event(logger.Info(), logging.ComponentUpdater, logging.EventBootStart).
		Int("pid", args.pid).
		Str("target", args.target).
		Str("replacement", args.replacement).
		Msg("updater flow started")
	if err := run(args, appLogPath, logger); err != nil {
		logging.Event(logger.Error(), logging.ComponentUpdater, "error.updater.run_failed").
			Err(err).
			Msg("updater flow failed")
		os.Exit(1)
	}
	logging.Event(logger.Info(), logging.ComponentUpdater, "updater.completed").
		Msg("updater flow completed")
}

func newUpdaterLogger(out io.Writer) zerolog.Logger {
	return zerolog.New(out).
		With().
		Timestamp().
		Str(logging.FieldComponent, logging.ComponentUpdater).
		Logger()
}

func parseFlags() (updaterArgs, error) {
	parsed := updaterArgs{}

	flag.IntVar(&parsed.pid, "pid", 0, "target process pid")
	flag.StringVar(&parsed.target, "target", "", "current executable path")
	flag.StringVar(&parsed.replacement, "replacement", "", "new executable path")
	flag.StringVar(&parsed.workdir, "workdir", "", "working directory for restart")
	flag.StringVar(&parsed.argsFile, "args-file", "", "json file path for app arguments")
	flag.StringVar(&parsed.cleanupDir, "cleanup-dir", "", "temporary directory to cleanup")
	flag.StringVar(&parsed.healthURL, "health-url", "", "health endpoint url used to verify restarted app")
	flag.StringVar(&parsed.versionURL, "version-url", "", "version endpoint url used to verify restarted app")
	flag.StringVar(&parsed.targetVer, "target-version", "", "target version for logging")
	var launchModeRaw string
	flag.StringVar(&launchModeRaw, "launch-mode", "", "launch mode for restarted app")
	flag.Parse()

	if parsed.pid <= 0 {
		return updaterArgs{}, errors.New("pid is required")
	}
	if strings.TrimSpace(parsed.target) == "" {
		return updaterArgs{}, errors.New("target is required")
	}
	if strings.TrimSpace(parsed.replacement) == "" {
		return updaterArgs{}, errors.New("replacement is required")
	}
	if strings.TrimSpace(parsed.argsFile) == "" {
		return updaterArgs{}, errors.New("args-file is required")
	}
	if strings.TrimSpace(parsed.healthURL) == "" {
		return updaterArgs{}, errors.New("health-url is required")
	}
	if strings.TrimSpace(parsed.versionURL) == "" {
		return updaterArgs{}, errors.New("version-url is required")
	}

	parsed.target = filepath.Clean(parsed.target)
	parsed.replacement = filepath.Clean(parsed.replacement)
	if strings.TrimSpace(parsed.workdir) == "" {
		parsed.workdir = filepath.Dir(parsed.target)
	}
	parsed.workdir = filepath.Clean(parsed.workdir)
	if strings.TrimSpace(launchModeRaw) == "" {
		parsed.launchMode = system.DetectLaunchMode()
	} else {
		parsed.launchMode = system.ParseLaunchMode(launchModeRaw)
	}

	return parsed, nil
}

func run(args updaterArgs, appLogPath string, logger zerolog.Logger) error {
	if args.cleanupDir != "" {
		defer os.RemoveAll(args.cleanupDir)
	}

	statusStore := system.NewStatusStore()
	appArgs, err := readAppArgs(args.argsFile)
	if err != nil {
		_, _ = statusStore.MarkUpdateFailed(err)
		return err
	}
	if err := waitForProcessExit(args.pid, 90*time.Second); err != nil {
		_, _ = statusStore.MarkUpdateFailed(err)
		return err
	}

	backupPath, err := replaceWithRetry(args.target, args.replacement, 30*time.Second)
	if err != nil {
		return rollbackAndRestartPrevious(args, backupPath, appArgs, appLogPath, logger, statusStore, err)
	}
	process, processExitCh, err := restartApplication(args.target, args.workdir, appArgs, appLogPath, args.launchMode, logger)
	if err != nil {
		return rollbackAndRestartPrevious(args, backupPath, appArgs, appLogPath, logger, statusStore, fmt.Errorf("replacement start failed: %w", err))
	}
	logging.Event(logger.Info(), logging.ComponentUpdater, "updater.verify.started").
		Str("health_url", args.healthURL).
		Str("version_url", args.versionURL).
		Str("target_version", strings.TrimSpace(args.targetVer)).
		Msg("verifying restarted application")
	if _, statusErr := statusStore.MarkUpdateVerifying(args.targetVer); statusErr != nil {
		logging.Event(logger.Warn(), logging.ComponentUpdater, "warn.updater.verify_status_persist_failed").
			Err(statusErr).
			Msg("failed to persist verifying status")
	}
	if err := waitForReadyProcess(args.healthURL, args.versionURL, args.targetVer, 45*time.Second, processExitCh); err != nil {
		logging.Event(logger.Error(), logging.ComponentUpdater, "error.updater.verify_failed").
			Str("health_url", args.healthURL).
			Str("version_url", args.versionURL).
			Str("target_version", strings.TrimSpace(args.targetVer)).
			Err(err).
			Msg("replacement app failed verification")
		if process != nil && process.Process != nil {
			_ = process.Process.Kill()
			<-processExitCh
		}
		if _, statusErr := statusStore.MarkUpdateRollingBack(err); statusErr != nil {
			logging.Event(logger.Warn(), logging.ComponentUpdater, "warn.updater.rollback_status_persist_failed").
				Err(statusErr).
				Msg("failed to persist rolling back status")
		}
		return rollbackAndRestartPrevious(args, backupPath, appArgs, appLogPath, logger, statusStore, err)
	}
	if _, statusErr := statusStore.MarkUpdateSucceeded(args.targetVer); statusErr != nil {
		logging.Event(logger.Warn(), logging.ComponentUpdater, "warn.updater.verify_result_persist_failed").
			Err(statusErr).
			Msg("failed to persist update result")
	}
	logging.Event(logger.Info(), logging.ComponentUpdater, "updater.verify.completed").
		Str("health_url", args.healthURL).
		Str("version_url", args.versionURL).
		Str("target_version", strings.TrimSpace(args.targetVer)).
		Msg("replacement app verified successfully")
	_ = os.Remove(backupPath)

	return nil
}

func rollbackAndRestartPrevious(
	args updaterArgs,
	backupPath string,
	appArgs []string,
	appLogPath string,
	logger zerolog.Logger,
	statusStore *system.StatusStore,
	cause error,
) error {
	if _, statusErr := statusStore.MarkUpdateRollingBack(cause); statusErr != nil {
		logging.Event(logger.Warn(), logging.ComponentUpdater, "warn.updater.rollback_status_persist_failed").
			Err(statusErr).
			Msg("failed to persist rolling back status")
	}

	if rollbackErr := restoreBackup(args.target, backupPath); rollbackErr != nil {
		combinedErr := fmt.Errorf("%w (rollback failed: %v)", cause, rollbackErr)
		if _, statusErr := statusStore.MarkUpdateFailed(combinedErr); statusErr != nil {
			logging.Event(logger.Warn(), logging.ComponentUpdater, "warn.updater.failure_status_persist_failed").
				Err(statusErr).
				Msg("failed to persist update failure status")
		}
		return combinedErr
	}

	logging.Event(logger.Warn(), logging.ComponentUpdater, "warn.updater.rollback_started").
		Str("target", args.target).
		Msg("rolling back to previous binary")
	rollbackProcess, rollbackExitCh, restartErr := restartApplication(args.target, args.workdir, appArgs, appLogPath, args.launchMode, logger)
	if restartErr != nil {
		combinedErr := fmt.Errorf("%w (rollback restart failed: %v)", cause, restartErr)
		if _, statusErr := statusStore.MarkUpdateFailed(combinedErr); statusErr != nil {
			logging.Event(logger.Warn(), logging.ComponentUpdater, "warn.updater.failure_status_persist_failed").
				Err(statusErr).
				Msg("failed to persist update failure status")
		}
		return combinedErr
	}
	if rollbackVerifyErr := waitForReadyProcess(args.healthURL, args.versionURL, "", 45*time.Second, rollbackExitCh); rollbackVerifyErr != nil {
		if rollbackProcess != nil && rollbackProcess.Process != nil {
			_ = rollbackProcess.Process.Kill()
		}
		combinedErr := fmt.Errorf("%w (rollback verification failed: %v)", cause, rollbackVerifyErr)
		if _, statusErr := statusStore.MarkUpdateFailed(combinedErr); statusErr != nil {
			logging.Event(logger.Warn(), logging.ComponentUpdater, "warn.updater.failure_status_persist_failed").
				Err(statusErr).
				Msg("failed to persist update failure status")
		}
		return combinedErr
	}
	if _, statusErr := statusStore.MarkUpdateRolledBack(cause); statusErr != nil {
		logging.Event(logger.Warn(), logging.ComponentUpdater, "warn.updater.rollback_result_persist_failed").
			Err(statusErr).
			Msg("failed to persist rollback result")
	}
	logging.Event(logger.Info(), logging.ComponentUpdater, "updater.rollback_completed").
		Str("health_url", args.healthURL).
		Msg("rollback app verified successfully")
	return cause
}

func readAppArgs(argsFilePath string) ([]string, error) {
	payload, err := os.ReadFile(argsFilePath)
	if err != nil {
		return nil, err
	}

	var args []string
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, err
	}
	return args, nil
}

// A non-empty backup path means the old executable was moved. Return it even
// when publishing the staged file fails so recovery never discards that copy.
func replaceWithRetry(targetPath, replacementPath string, timeout time.Duration) (string, error) {
	if err := os.Chmod(replacementPath, 0755); err != nil {
		return "", fmt.Errorf("prepare replacement executable: %w", err)
	}
	backupPath := targetPath + ".bak"
	deadline := time.Now().Add(timeout)
	for {
		err := os.Rename(targetPath, backupPath)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("backup current executable: %w", err)
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err := os.Rename(replacementPath, targetPath); err != nil {
		return backupPath, fmt.Errorf("publish replacement executable: %w", err)
	}
	return backupPath, nil
}

func restoreBackup(targetPath, backupPath string) error {
	if backupPath == "" {
		return nil // replacement failed before the old binary was moved
	}
	return os.Rename(backupPath, targetPath)
}

func restartApplication(targetPath, workdir string, appArgs []string, appLogPath string, launchMode system.LaunchMode, logger zerolog.Logger) (*exec.Cmd, <-chan error, error) {
	cmd := exec.Command(targetPath, appArgs...)
	cmd.Dir = workdir
	cleanupOutput, err := configureRestartApplicationOutput(cmd, launchMode, appLogPath, logger)
	if err != nil {
		return nil, nil, err
	}
	defer cleanupOutput()
	cmd.Stdin = nil
	cmd.Env = os.Environ()

	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("failed to restart app: %w", err)
	}

	exitCh := make(chan error, 1)
	go func() {
		exitCh <- cmd.Wait()
		close(exitCh)
	}()

	return cmd, exitCh, nil
}

func configureRestartApplicationOutput(cmd *exec.Cmd, launchMode system.LaunchMode, appLogPath string, logger zerolog.Logger) (func(), error) {
	if launchMode.IsInteractive() {
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		logging.Event(logger.Info(), logging.ComponentUpdater, logging.EventServiceReady).
			Str("service", "app-stdio-inherit").
			Str("launch_mode", launchMode.String()).
			Msg("service status updated")
		return func() {}, nil
	}

	appLogFile, err := openAppLogFile(appLogPath)
	if err != nil {
		logging.Event(logger.Warn(), logging.ComponentUpdater, "warn.updater.app_log_open_failed").
			Str("path", appLogPath).
			Err(err).
			Msg("failed to open app log file, falling back to stdio")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return func() {}, nil
	}

	cmd.Stdout = appLogFile
	cmd.Stderr = appLogFile
	logging.Event(logger.Info(), logging.ComponentUpdater, logging.EventServiceReady).
		Str("service", "app-log-redirect").
		Str("path", appLogPath).
		Msg("service status updated")
	return func() {
		_ = appLogFile.Close()
	}, nil
}

func openAppLogFile(appLogPath string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(appLogPath), 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(appLogPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
}

func waitForReadyProcess(healthURL, versionURL, targetVersion string, timeout time.Duration, processExitCh <-chan error) error {
	deadline := time.Now().Add(timeout)
	for {
		select {
		case err := <-processExitCh:
			if err == nil {
				return errors.New("replacement process exited before health check passed")
			}
			return fmt.Errorf("replacement process exited before health check passed: %w", err)
		default:
		}

		if err := probeHealthEndpoint(healthURL); err == nil {
			if err := probeVersionEndpoint(versionURL, targetVersion); err == nil {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("readiness check did not succeed within %s", timeout)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func probeVersionEndpoint(versionURL, targetVersion string) error {
	if strings.TrimSpace(targetVersion) == "" {
		return nil
	}

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(versionURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected version status: %d", resp.StatusCode)
	}

	var payload struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return err
	}
	if got, want := normalizeVersionTag(payload.Version), normalizeVersionTag(targetVersion); got != want {
		return fmt.Errorf("unexpected version: got %q want %q", got, want)
	}
	return nil
}

func probeHealthEndpoint(healthURL string) error {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(healthURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected health status: %d", resp.StatusCode)
	}
	return nil
}

func normalizeVersionTag(version string) string {
	trimmed := strings.TrimSpace(version)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "v") {
		return "v" + trimmed
	}
	return trimmed
}
