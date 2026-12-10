//go:build !windows
// +build !windows

package validate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ayoisaiah/f2/v2/internal/file"
	"github.com/ayoisaiah/f2/v2/internal/status"
	"github.com/ayoisaiah/f2/v2/internal/testutil"
)

func TestValidateUnix(t *testing.T) {
	t.Helper()

	testCases := []testutil.TestCase{
		{
			Name: "detect filename longer than 255 bytes",
			Changes: file.Changes{
				{
					Source:  "1984.pdf",
					Target:  "😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀.pdf",
					BaseDir: "ebooks",
					Status:  status.FilenameLengthExceeded,
				},
			},
			ConflictDetected: true,
		},
		{
			Name: "auto fix name length conflict on Unix OSes",
			Changes: file.Changes{
				{
					Source:  "1984.pdf",
					Target:  "😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀.pdf",
					BaseDir: "ebooks",
				},
			},
			Want: []string{
				"ebooks/😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀.pdf",
			},
			Args: []string{"-r", "", "-F"},
		},
	}

	validateTest(t, testCases)
}

func TestValidateUnixMaxLengthCycle(t *testing.T) {
	runWithDeadline(t, func() {
		dir := t.TempDir()
		prefix := strings.Repeat("a", 250)
		nameA := prefix + "1.txt" // 255 bytes
		nameB := prefix + "2.txt" // 255 bytes

		for _, name := range []string{nameA, nameB} {
			if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}

		wantBroken := filepath.Join(dir, strings.Repeat("a", 248)+"(1).txt")

		testCases := []testutil.TestCase{
			{
				Name: "auto fix cyclic rename of max-length existing files",
				Changes: file.Changes{
					{
						Source:  nameA,
						Target:  nameB,
						BaseDir: dir,
					},
					{
						Source:  nameB,
						Target:  nameA,
						BaseDir: dir,
					},
				},
				Want: []string{wantBroken, filepath.Join(dir, nameA)},
				Args: autoFixArgs,
			},
		}

		validateTest(t, testCases)
	})
}

func TestValidateUnixMaxLengthExtensionCycle(t *testing.T) {
	runWithDeadline(t, func() {
		ext := "." + strings.Repeat("a", 253)
		validateFileCycle(t, "1"+ext, "2"+ext, true, func(name string) int {
			return len(name)
		})
	})
}

func TestValidateLiteralPipeInConflictPattern(t *testing.T) {
	dir := t.TempDir()
	writeTestFiles(t, dir, "backup.txt")
	validateTest(t, []testutil.TestCase{
		{
			Name: "pipe in a format is literal",
			Changes: file.Changes{
				{Source: "original.txt", Target: "backup.txt", BaseDir: dir},
			},
			Want: []string{filepath.Join(dir, "backup_1|backup.txt")},
			Args: append(autoFixArgs, "--fix-conflicts-pattern", "_%d|backup"),
		},
	})
}
