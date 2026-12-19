//nolint:testpackage // Exercise the internal partial failure value without exporting it.
package rename

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ayoisaiah/f2/v2/internal/config"
	"github.com/ayoisaiah/f2/v2/internal/file"
	"github.com/ayoisaiah/f2/v2/internal/status"
)

func TestPostRenamePartialFailure(t *testing.T) {
	var stderr, stdout, backup bytes.Buffer

	renamer := NewRenamer(&config.Config{
		Verbose:        true,
		PipeOutput:     true,
		Stderr:         &stderr,
		Stdout:         &stdout,
		BackupLocation: &backup,
	})
	changes := file.Changes{
		{
			Status:     status.OK,
			Source:     "keep.txt",
			SourcePath: "keep.txt",
			Target:     "kept.txt",
			TargetPath: "kept.txt",
		},
		{
			Status: status.OK, Source: "ORIGINAL.txt", SourcePath: "ORIGINAL.txt", Target: "Original.txt", TargetPath: "Original.txt",
			Error: errors.New("file remains at the temporary path"),
		},
	}

	renamer.PostRename(changes, errRenameFailed.WithCtx([]int{1}))

	t.Run("report", func(t *testing.T) {
		output := stderr.String()
		if !strings.Contains(output, "file remains at the temporary path") ||
			!strings.Contains(output, "to 'kept.txt'") ||
			strings.Contains(output, "to 'Original.txt'") {
			t.Fatalf("expected only the successful rename plus the failure reason: %q", output)
		}

		if got := strings.TrimSpace(stdout.String()); got != "kept.txt" {
			t.Fatalf("expected only the successful path on stdout: %q", got)
		}
	})

	t.Run("undo record", func(t *testing.T) {
		var restored file.Backup
		if err := json.Unmarshal(backup.Bytes(), &restored); err != nil {
			t.Fatalf("undo record can't be decoded: %v", err)
		}

		if len(restored.Changes) != 1 || restored.Changes[0].Target != "kept.txt" {
			t.Fatalf("undo record must contain only the successful rename: %s", backup.Bytes())
		}
	})
}
