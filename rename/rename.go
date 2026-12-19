// Package rename handles the actual file renaming operations and manages
// backups for potential undo operations.
package rename

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ayoisaiah/f2/v2/internal/apperr"
	"github.com/ayoisaiah/f2/v2/internal/config"
	"github.com/ayoisaiah/f2/v2/internal/file"
	"github.com/ayoisaiah/f2/v2/internal/localize"
	"github.com/ayoisaiah/f2/v2/internal/osutil"
	"github.com/ayoisaiah/f2/v2/internal/status"
	"github.com/ayoisaiah/f2/v2/report"
)

var errRenameFailed = &apperr.Error{
	Message: localize.T("error.rename_failed"),
}

// Renamer handles the state and logic for a renaming operation.
type Renamer struct {
	conf          *config.Config
	traversedDirs map[string]struct{}
}

// NewRenamer creates a new Renamer instance.
func NewRenamer(conf *config.Config) *Renamer {
	return &Renamer{
		conf:          conf,
		traversedDirs: make(map[string]struct{}),
	}
}

// commit iterates over all the matches and renames them on the filesystem.
// Directories are auto-created if necessary, and errors are aggregated.
func (r *Renamer) commit(fileChanges file.Changes) []int {
	slog.Debug(
		"committing file changes",
		slog.Int("change_count", len(fileChanges)),
	)

	var errIndices []int

	for i := range fileChanges {
		ch := fileChanges[i]

		if ch.Status == status.Ignored {
			slog.Debug(
				"skipping ignored file",
				slog.Any("match", ch),
			)

			continue
		}

		targetPath := ch.TargetPath

		// skip paths that are unchanged in every aspect
		if ch.SourcePath == targetPath {
			slog.Debug(
				"skipping unchanged file",
				slog.Any("match", ch),
			)

			continue
		}

		// Workaround for case insensitive filesystems where renaming a filename to
		// its upper or lowercase equivalent doesn't work. Fixing this involves the
		// following steps:
		// 1. Prefix and suffix <target> with __<time>__
		// 2. Rename <source> to <target>
		// 3. Rename __<time>__<target>__<time>__ to <target>
		var isCaseChangeOnly bool // only the target case is changing
		if strings.EqualFold(ch.SourcePath, targetPath) {
			isCaseChangeOnly = true
			timeStr := fmt.Sprintf("%d", time.Now().UnixNano())
			targetPath = filepath.Join(
				ch.TargetDir,
				"__"+timeStr+"__"+ch.Target+"__"+timeStr+"__", // step 1
			)

			slog.Debug(
				"using intermediate target for case-insensitive filesystem",
				slog.String("source", ch.SourcePath),
				slog.String("target", ch.TargetPath),
				slog.String("intermediate_target", targetPath),
			)
		}

		// If target contains a slash, create all missing
		// directories before renaming the file
		if strings.Contains(ch.Target, "/") ||
			strings.Contains(ch.Target, `\`) &&
				runtime.GOOS == osutil.Windows {
			// No need to check if the `dir` exists or if there are several
			// consecutive slashes since `os.MkdirAll` handles that
			dir := filepath.Dir(ch.Target)

			err := os.MkdirAll(
				filepath.Join(ch.TargetDir, dir),
				osutil.DirPermission,
			)
			if err != nil {
				errIndices = append(errIndices, i)
				ch.Error = err

				slog.Error(
					"error while creating directories",
					slog.Any("match", ch),
				)
			}
		}

		r.traversedDirs[ch.BaseDir] = struct{}{}

		slog.Debug(
			"renaming source to target",
			slog.Any("match", ch),
			slog.Any("target", targetPath),
		)

		err := os.Rename(ch.SourcePath, targetPath) // step 2
		// if the intermediate rename is successful,
		// proceed with the original renaming operation
		if err == nil && isCaseChangeOnly {
			slog.Debug(
				"renaming intermediate target to final target",
				slog.Any("match", ch),
				slog.String("intermediate_target", targetPath),
			)

			err = finalizeCaseRename(targetPath, ch.TargetPath, os.Rename) // step 3
		}

		if err != nil {
			errIndices = append(errIndices, i)
			ch.Error = err

			slog.Error(
				"renaming error detected",
				slog.Any("match", ch),
			)
		}
	}

	return errIndices
}

// Rename renames files according to the provided changes and configuration
// handling conflicts and backups.
func (r *Renamer) Rename(
	fileChanges file.Changes,
) error {
	if r.conf.TargetDir != "" {
		slog.Debug(
			"ensure that target directory exists",
			slog.String("target_dir", r.conf.TargetDir),
		)

		err := os.MkdirAll(r.conf.TargetDir, osutil.DirPermission)
		if err != nil {
			return err
		}
	}

	renameErrs := r.commit(fileChanges)
	if len(renameErrs) > 0 {
		slog.Debug(
			"renaming operation completed with errors",
			slog.Int("error_count", len(renameErrs)),
		)

		return errRenameFailed.WithCtx(renameErrs)
	}

	return nil
}

// PostRename handles actions after a renaming operation, such as printing
// results, cleaning empty directories, and creating a backup file if applicable.
func (r *Renamer) PostRename(
	fileChanges file.Changes,
	renameErr error,
) {
	var cleanedDirs []string

	if r.conf.Clean && !r.conf.Revert {
		for dir := range r.traversedDirs {
			if dir == "." { // don't try to clean the working directory
				continue
			}

			slog.Debug(
				"attempting to cleaning directory",
				slog.String("dir", dir),
			)

			// This will fail if the directory is not empty so no need
			// to check before hand
			err := os.Remove(dir)
			if err == nil {
				cleanedDirs = append(cleanedDirs, dir)
			} else {
				slog.Error(
					"failed to clean directory",
					slog.String("dir", dir),
					slog.Any("error", err),
				)
			}
		}
	}

	if len(fileChanges) != 0 && !r.conf.Revert {
		err := backupChanges(
			fileChanges,
			cleanedDirs,
			r.conf.BackupFilename,
			r.conf.BackupLocation,
		)
		if err != nil {
			report.BackupFailed(r.conf.Stderr, err)
		}
	}

	if r.conf.Revert && renameErr == nil {
		backupFilePath := filepath.Join(
			os.TempDir(),
			"f2",
			"backups",
			r.conf.BackupFilename,
		)

		if err := os.Remove(backupFilePath); err != nil {
			report.BackupFileRemovalFailed(r.conf.Stderr, err)
		} else {
			slog.Debug(
				"successfully removed backup file",
				slog.String("path", backupFilePath),
			)
		}
	}

	report.PrintResults(r.conf, fileChanges, renameErr)
}

func finalizeCaseRename(intermediate, final string, renameFile func(string, string) error) error {
	if err := renameFile(intermediate, final); err != nil {
		return err
	}

	// Some CIFS mounts acknowledge a rename without moving the entry.
	// Check once so a stranded file is reported with its recovery path.
	_, err := os.Lstat(intermediate)
	switch {
	case err == nil:
		return fmt.Errorf(
			"rename to %q reported success, but the file remains at %q",
			final,
			intermediate,
		)
	case errors.Is(err, os.ErrNotExist):
		return nil
	default:
		return fmt.Errorf("verify rename from %q to %q: %w", intermediate, final, err)
	}
}
