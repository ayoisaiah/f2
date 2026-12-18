package validate_test

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ayoisaiah/f2/v2/internal/file"
	"github.com/ayoisaiah/f2/v2/internal/osutil"
	"github.com/ayoisaiah/f2/v2/internal/status"
	"github.com/ayoisaiah/f2/v2/internal/testutil"
	"github.com/ayoisaiah/f2/v2/rename"
	"github.com/ayoisaiah/f2/v2/validate"
)

func TestAutoFixPairs(t *testing.T) {
	long := strings.Repeat("a", 251)
	for _, tc := range []struct {
		name     string
		target   string
		want     string
		pattern  string
		occupied []string
	}{
		{name: "primary occupied", target: "photo", occupied: []string{"photo.raw"}, want: "photo(1)"},
		{name: "secondary occupied", target: "photo", occupied: []string{"photo.jpeg"}, want: "photo(1)"},
		{
			name:     "different members block successive counters",
			target:   "photo",
			occupied: []string{"photo.jpeg", "photo(1).raw", "photo(2).xmp"},
			want:     "photo(3)",
		},
		{
			name:     "custom counter in subdirectory",
			target:   "out/photo_04",
			occupied: []string{"out/photo_04.xmp", "out/photo_05.jpeg"},
			pattern:  "_%02d",
			want:     "out/photo_06",
		},
		{name: "only longest extension exceeds limit", target: long, want: long[:250]},
		{
			name:     "suffix must fit longest extension",
			target:   long[:250],
			occupied: []string{long[:250] + ".raw"},
			want:     long[:247] + "(1)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			require.NoError(t, os.Mkdir("out", 0o700))
			writeTestFiles(t, ".", tc.occupied...)

			args := []string{"-r", "", "-F", "--pair"}
			if tc.pattern != "" {
				args = append(args, "--fix-conflicts-pattern", tc.pattern)
			}

			conf := testutil.GetConfig(t, &testutil.TestCase{Args: args}, ".")

			extensions := []string{".raw", ".jpeg", ".xmp"}
			changes := make(file.Changes, 0, len(extensions))

			for _, ext := range extensions {
				ch := &file.Change{
					Source: "old" + ext,
					Target: filepath.FromSlash(tc.target) + ext,
					Status: status.OK,
				}
				if len(changes) > 0 {
					ch.PrimaryPair = changes[0]
				}

				writeTestFiles(t, ".", ch.Source)
				changes = append(changes, ch)
			}

			testutil.UpdateFileChanges(changes)
			require.False(
				t,
				validate.Validate(
					changes,
					true,
					false,
					conf.FixConflictsPatternRegex,
					conf.FixConflictsPattern,
				),
			)

			for _, ch := range changes {
				ext := filepath.Ext(ch.Source)
				require.Equal(t, filepath.FromSlash(tc.want)+ext, ch.TargetPath)
				require.Equal(t, ch.TargetPath, ch.Steps[1])
				require.NotNil(t, ch.OriginalTargetPath)
				require.Equal(t, filepath.FromSlash(tc.target)+ext, *ch.OriginalTargetPath)
				require.Equal(t, status.OK, ch.Status)
			}

			require.NoError(t, rename.NewRenamer(conf).Rename(changes))

			for _, ch := range changes {
				checkFileContents(t, ".", ch.TargetPath, ch.Source)
			}

			for _, name := range tc.occupied {
				checkFileContents(t, ".", name, name)
			}
		})
	}
}

func TestAutoFixPairBatch(t *testing.T) {
	for _, tc := range []struct {
		name   string
		want   string
		before file.Changes
		after  file.Changes
	}{
		{
			name: "reserve all new paths and release the original ones",
			before: file.Changes{
				{Source: "first.jpg", Target: "b.jpg"},
				{Source: "other.raw", Target: "b(1).raw"},
			},
			after: file.Changes{
				{Source: "later.raw", Target: "b.raw"},
				{Source: "last.raw", Target: "b(2).raw"},
			},
			want: "b(2)",
		},
		{
			name:  "break cycle involving only secondary",
			after: file.Changes{{Source: "b.jpg", Target: "a.jpg"}},
			want:  "b(1)",
		},
		{
			name:  "follow a vacating owner without adding suffixes",
			after: file.Changes{{Source: "b.jpg", Target: "c.jpg"}},
			want:  "b",
		},
		{
			name:  "destination owner becomes unchanged",
			after: file.Changes{{Source: "b.jpg", Target: ""}},
			want:  "b(1)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())

			primary := &file.Change{Source: "a.raw", Target: "b.raw"}
			secondary := &file.Change{Source: "a.jpg", Target: "b.jpg", PrimaryPair: primary}

			changes := slices.Concat(tc.before, file.Changes{primary, secondary}, tc.after)
			for _, ch := range changes {
				ch.Status = status.OK
				writeTestFiles(t, ".", ch.Source)
			}

			testutil.UpdateFileChanges(changes)

			conf := testutil.GetConfig(t, &testutil.TestCase{Args: autoFixArgs}, ".")
			require.False(
				t,
				validate.Validate(
					changes,
					true,
					false,
					conf.FixConflictsPatternRegex,
					conf.FixConflictsPattern,
				),
			)
			require.Equal(t, tc.want+".raw", primary.Target)
			require.Equal(t, tc.want+".jpg", secondary.Target)
			require.NoError(t, rename.NewRenamer(conf).Rename(changes))

			for _, ch := range changes {
				checkFileContents(t, ".", ch.Target, ch.Source)

				if ch.Source == "later.raw" {
					require.Equal(t, "b.raw", ch.Target)
				}
			}
		})
	}
}

func TestCleanedPairExtension(t *testing.T) {
	for _, tc := range []struct {
		name, sibling string
		conflict      bool
	}{
		{"keep the cleaned extension on its own member", ".jpg", false},
		{"reject identical cleaned extensions", ".ab", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			// On systems that allow colons, supply the already cleaned target.
			target := "photo.ab"
			if runtime.GOOS == osutil.Windows || runtime.GOOS == osutil.Darwin {
				target = "photo.a:b"
			}

			primary := &file.Change{Source: "old.a:b", Target: target, Status: status.OK}
			sidecar := &file.Change{
				Source: "old" + tc.sibling, Target: "photo" + tc.sibling, PrimaryPair: primary, Status: status.OK,
			}
			changes := file.Changes{primary, sidecar}
			testutil.UpdateFileChanges(changes)
			writeTestFiles(t, ".", "photo.ab")

			conf := testutil.GetConfig(t, &testutil.TestCase{Args: autoFixArgs}, ".")
			conflict := validate.Validate(
				changes,
				true,
				false,
				conf.FixConflictsPatternRegex,
				conf.FixConflictsPattern,
			)
			require.Equal(t, tc.conflict, conflict)

			if !conflict {
				require.Equal(t, "photo(1).ab", primary.Target)
				require.Equal(t, "photo(1).jpg", sidecar.Target)
			}
		})
	}
}
