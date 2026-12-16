//nolint:testpackage // Exercise the pure view model without exporting it.
package report

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gookit/color"
	"github.com/mattn/go-runewidth"
	"github.com/sebdah/goldie/v2"
	"github.com/stretchr/testify/require"

	"github.com/ayoisaiah/f2/v2/internal/config"
	"github.com/ayoisaiah/f2/v2/internal/file"
	"github.com/ayoisaiah/f2/v2/internal/status"
)

func rename(old, target string) *file.Change {
	return &file.Change{SourcePath: old, TargetPath: target, Status: status.OK}
}

func TestPreview(t *testing.T) {
	pair := file.Changes{rename("DSC01.ARW", "001.ARW"), rename("DSC01.JPG", "001.JPG")}
	same := file.Changes{
		pair[0], pair[1],
		{SourcePath: "notes.txt", Status: status.Unchanged},
		{SourcePath: "map.png", Status: status.Unchanged},
	}
	conflicts := file.Changes{
		pair[0], pair[1],
		rename("DSC02.ARW", "002.ARW"),
		rename("DSC02.JPG", "002.JPG"),
		rename("DSC02 copy.JPG", "002.JPG"),
		rename("DSC03.JPG", "003.JPG"),
	}
	conflicts[4].Status = status.OverwritingNewPath
	conflicts[5].Status = status.PathExists

	large := make(file.Changes, 0, 312)
	for i := range 312 {
		large = append(
			large,
			rename(
				fmt.Sprintf("trip%d/IMG%03d.jpg", i/78, i),
				fmt.Sprintf("2024/%02d/%03d.jpg", 1+i/78, i),
			),
		)
	}

	for _, tc := range []struct {
		title      string
		changes    file.Changes
		pair, pipe bool
	}{
		{"same", same, true, false},
		{"recursive", file.Changes{
			rename("trips/london/a.jpg", "trips/london/1.jpg"),
			rename("trips/paris/b.jpg", "trips/paris/2.jpg"),
		}, false, false},
		{"flatten", file.Changes{rename("a/one.jpg", "all/one.jpg"), rename("b/two.jpg", "all/two.jpg")}, false, false},
		{"dates", file.Changes{
			rename("a.jpg", "2024/06-Jun/2024-06-28/001.jpg"),
			rename("wedding/b.jpg", "2024/07-Jul/2024-07-02/002.jpg"),
		}, false, false},
		{"large", large, false, true},
		{"conflicts", conflicts, true, true},
	} {
		t.Run(tc.title, func(t *testing.T) {
			t.Setenv("LC_ALL", "en_US.UTF-8")

			fixtures, err := filepath.Abs("testdata")
			require.NoError(t, err)
			t.Chdir(t.TempDir())

			for _, ch := range tc.changes {
				require.NoError(t, os.MkdirAll(filepath.Dir(ch.SourcePath), 0o700))
				require.NoError(t, os.WriteFile(ch.SourcePath, nil, 0o600))
			}

			var out, errOut bytes.Buffer

			conf := &config.Config{Stdout: &out, Stderr: &errOut, Pair: tc.pair, NoColor: true}
			preview(conf, tc.changes)

			g := goldie.New(t, goldie.WithFixtureDir(fixtures))
			g.Assert(t, tc.title, out.Bytes())
			require.Empty(t, errOut.String())

			if tc.title == "large" {
				out.Reset()
				t.Setenv("LC_ALL", "C")

				conf.NoTruncate = true
				preview(conf, tc.changes)
				require.Equal(t, len(tc.changes), strings.Count(out.String(), "  → "))
				require.Contains(t, out.String(), "|- 01/")
				require.Contains(t, out.String(), "`- 04/")
			}

			if !tc.pipe {
				return
			}

			out.Reset()

			conf.PipeOutput = true
			conf.NoColor = false
			preview(conf, tc.changes)
			g.Assert(t, tc.title+"_stdout", out.Bytes())
			g.Assert(t, tc.title+"_stderr", errOut.Bytes())
			require.Equal(t, len(tc.changes), strings.Count(out.String(), "\n"))
		})
	}
}

func TestPlan(t *testing.T) {
	changes := file.Changes{
		rename("a/1", "2024/june/1"),
		rename("a/2", "2024/june/day/2"),
		rename("a/3", "2024/june/3"),
		rename("b/4", "2024/june/day/4"),
	}

	for _, tc := range []struct {
		disk    foldersOnDisk
		name    string
		empty   []string
		limit   int
		created int
		rows    int
		more    int
	}{
		{
			name: "missing parents", disk: foldersOnDisk{"a": 3, "b": 2},
			limit: 1, created: 3, rows: 1, more: 1, empty: []string{"a/"},
		},
		{
			name: "existing parent", disk: foldersOnDisk{"2024": 1, filepath.FromSlash("2024/june"): 0},
			created: 1, rows: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := buildPlan(changes, tc.disk, false, false, tc.limit)
			require.Equal(t, "2024", p.root)
			require.Equal(t, tc.created, p.created)
			require.Equal(t, tc.empty, p.empty)
			require.Len(t, p.folders, 2)

			for _, g := range p.folders {
				require.Len(t, g.rows, tc.rows)
				require.Equal(t, tc.more, g.more)
			}
		})
	}
}

func TestPairConflict(t *testing.T) {
	changes := file.Changes{rename("a.JPG", "1.JPG"), rename("a.ARW", "1.ARW")}
	changes[0].Status = status.PathExists
	p := buildPlan(changes, nil, true, false, 0)
	require.Equal(t, 1, p.conflicts)
	require.Equal(t, "ARW", p.folders[0].rows[0].extensions)
	require.Empty(t, p.pairExample)
}

func TestRootDestination(t *testing.T) {
	root := filepath.VolumeName(t.TempDir()) + string(filepath.Separator)
	changes := file.Changes{
		rename("a", filepath.Join(root, "sub", "a")),
		rename("b", filepath.Join(root, "b")),
	}
	p := buildPlan(changes, foldersOnDisk{root: 0}, false, false, 0)
	require.Empty(t, p.root)

	var out bytes.Buffer
	terminal{Writer: &out, width: 80}.list(p)
	require.Contains(t, out.String(), "\n"+slash(root)+"\n")
}

func TestBrokenDestinationSymlink(t *testing.T) {
	t.Chdir(t.TempDir())

	if err := os.Symlink("missing", "out"); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	changes := file.Changes{rename("a", "out/a")}
	p := buildPlan(changes, inspectFolders(changes), false, false, 0)
	require.Zero(t, p.created)
	require.False(t, p.folders[0].newDir)
}

func TestForbiddenCharacters(t *testing.T) {
	ch := rename("a", "b?")
	ch.Status = status.ForbiddenCharacters.Append("?")
	tag, reason := conflictFor(ch, false)
	require.Equal(t, "invalid characters: ?", tag)
	require.Equal(t, "the new name contains forbidden characters: ?", reason)
}

func TestEscapedWidths(t *testing.T) {
	require.Equal(t, `a\t\n\r\e\b\a\x00\x7f\u009b旅行`, safe("a\t\n\r\x1b\b\a\x00\x7f\u009b旅行"))

	changes := file.Changes{rename("a.\t", "b\b.\t"), rename("a.\n", "b\b.\n"), rename("c.", "d.")}
	p := buildPlan(changes, nil, true, false, 0)
	require.Equal(t, 5, p.extWidth)
	require.Equal(t, 3, p.nameWidth)
	require.Equal(t, "d.", p.folders[0].rows[1].name)
}

func TestShorten(t *testing.T) {
	for w := 1; w < 20; w++ {
		require.LessOrEqual(t, runewidth.StringWidth(shorten("旅行/long-folder/photo.jpg", w)), w)
	}
}

func TestPreviewColors(t *testing.T) {
	// RenderString caches terminal support before the test sets TERM.
	color.ForceColor()
	t.Cleanup(color.RevertColorLevel)

	t.Setenv("COLORTERM", "truecolor")

	var out bytes.Buffer

	conf := &config.Config{Stdout: &out}
	changes := file.Changes{rename("old", "new")}

	for _, tc := range []struct {
		term, code string
		plain      bool
	}{
		{"xterm", "\x1b[1;38;2;", false},
		{"screen", "\x1b[1;38;5;", false},
		{"xterm", "DRY RUN", true},
	} {
		t.Setenv("TERM", tc.term)
		out.Reset()

		conf.NoColor = tc.plain
		preview(conf, changes)
		require.Contains(t, out.String(), "\n"+tc.code)

		if !tc.plain {
			require.Contains(t, out.String(), "m DRY RUN \x1b[0m")
		}
	}
}

func TestDirectoryPreview(t *testing.T) {
	changes := file.Changes{
		{SourcePath: "old.photos", TargetPath: "photos", IsDir: true, Status: status.OK},
		{
			SourcePath:    "old.jpg",
			TargetPath:    "photo.jpg",
			Status:        status.Overwriting,
			WillOverwrite: true,
		},
		{SourcePath: "archive", TargetPath: "backup", IsDir: true, Status: status.PathExists},
	}

	var out, errOut bytes.Buffer

	conf := &config.Config{Stdout: &out, Stderr: &errOut, NoColor: true}
	preview(conf, changes)
	require.Contains(t, out.String(), "old.photos/  → photos/")
	require.Contains(t, out.String(), "~ renamed folder")
	require.Contains(t, out.String(), "! overwriting")
	require.Contains(t, out.String(), "archive/     → backup/")
	require.Contains(t, out.String(), "✕ target exists\n")
	require.Contains(t, out.String(), "1 file, 1 folder to rename · ✕ 1 folder in conflict")

	out.Reset()

	conf.PipeOutput = true
	preview(conf, changes)
	require.Equal(
		t,
		"old.photos\tphotos\tok\nold.jpg\tphoto.jpg\tok\narchive\tbackup\tconflict: target already exists on disk\n",
		out.String(),
	)
	require.Equal(t, "DRY RUN  2 files to rename  1 file in conflict\n", errOut.String())
}

func TestAutoFixedPreview(t *testing.T) {
	t.Chdir(t.TempDir())

	ch := &file.Change{
		SourcePath: "a.jpg",
		Target:     "photo.jpg",
		TargetPath: "photo.jpg",
		Status:     status.OK,
	}
	ch.AutoFixTarget("photo(1).jpg")
	ch.AutoFixTarget("photo(2).jpg")
	require.Equal(t, "photo.jpg", *ch.OriginalTargetPath)

	changes := file.Changes{ch, rename("a.arw", "photo(2).arw")}

	var out bytes.Buffer

	conf := &config.Config{Stdout: &out, Pair: true, NoColor: true}
	preview(conf, changes)
	require.Equal(t, 1, strings.Count(out.String(), "~ auto fixed from photo.jpg"))
	require.NotContains(t, out.String(), "jpg arw")
	require.Contains(t, out.String(), "photo(2)")
	out.Reset()
	require.NoError(t, changes.RenderJSON(&out))
	require.NotContains(t, out.String(), "photo.jpg")

	out.Reset()

	changes[1].OriginalTargetPath = new("photo.arw")
	preview(conf, changes)
	require.Contains(t, out.String(), "jpg arw")
	require.Contains(t, out.String(), "~ auto fixed from photo\n")

	out.Reset()

	conf.Pair = false
	preview(conf, changes)
	require.Contains(t, out.String(), "~ auto fixed from photo.jpg")
	require.Contains(t, out.String(), "~ auto fixed from photo.arw")
}

func TestCleanupPreview(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir("src", 0o700))
	require.NoError(t, os.WriteFile("src/a", nil, 0o600))

	changes := file.Changes{rename("src/a", "out/a")}

	var out bytes.Buffer

	conf := &config.Config{Stdout: &out, NoColor: true, Clean: true}
	preview(conf, changes)
	require.Contains(t, out.String(), "− 1 folder to remove: src/")
	require.NotContains(t, out.String(), "left empty")
	require.DirExists(t, "src")

	out.Reset()

	conf.Revert = true
	preview(conf, changes)
	require.Contains(t, out.String(), "1 folder left empty: src/")
	require.NotContains(t, out.String(), "to remove")

	out.Reset()

	conf.Revert = false

	require.NoError(t, os.WriteFile("src/.hidden", nil, 0o600))
	preview(conf, changes)
	require.NotContains(t, out.String(), "to remove")

	p := buildPlan(
		file.Changes{rename("a", "../a")},
		foldersOnDisk{".": 1, "..": 1},
		false,
		true,
		0,
	)
	require.Empty(t, p.remove)
}

func TestFolderConflicts(t *testing.T) {
	longName := strings.Repeat("x", 256) + ".jpg"
	changes := file.Changes{
		rename("src/a", "out/a"),
		rename("src/b", "out/b"),
		rename("src/c", "out/c"),
		rename("src/d", "out/d"),
		{SourcePath: "src/e", TargetPath: "out/b", Status: status.OverwritingNewPath},
		{SourcePath: "src/f", TargetPath: "out/c", Status: status.OverwritingNewPath},
		{
			SourcePath: "src/g",
			TargetPath: "blocked/" + longName,
			Status:     status.FilenameLengthExceeded,
		},
		{SourcePath: "src/h", Status: status.EmptyFilename},
	}
	p := buildPlan(changes, foldersOnDisk{"src": 8, ".": -1}, false, false, 1)
	require.Equal(t, 1, p.created)
	require.Equal(t, 6, p.conflicts)

	var out bytes.Buffer
	terminal{Writer: &out, width: 60}.list(p)
	text := out.String()
	require.Contains(t, text, "./out/")
	require.Contains(t, text, "… 1 more")
	require.Equal(t, 4, strings.Count(text, "✕ duplicate target"))
	require.NotContains(t, text, "two files want the same name")
	require.Contains(t, text, "./blocked/\n")

	chunk := strings.Repeat("x", 27)
	pad := strings.Repeat(" ", 12)
	require.Contains(t, text, "→ "+chunk+"  ✕ filename too long\n"+pad+chunk)
	require.Equal(t, 256, strings.Count(text, "x"))
	require.Contains(t, text, pad+strings.Repeat("x", 13)+".jpg\n")
	require.Contains(t, text, "./src/\n")
	require.Regexp(t, `(?m)^ +h +→ +✕ empty filename$`, text)
	require.Equal(t, p.conflicts, strings.Count(text, "✕"))

	for line := range strings.Lines(text) {
		if strings.Contains(line, "✕ ") {
			require.Equal(t, 60, runewidth.StringWidth(strings.TrimSuffix(line, "\n")))
		}
	}
}

func TestWrapName(t *testing.T) {
	for _, tc := range []struct {
		name  string
		want  []string
		width int
	}{
		{"trip-photo_01 new.jpg", []string{"trip-", "photo_", "01 ", "new.jpg"}, 7},
		{"東京写真.jpg", []string{"東京", "写真", ".jpg"}, 4},
		{"cafe\u0301.jpg", []string{"cafe\u0301", ".jpg"}, 4},
		{"東京", []string{"東", "京"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, wrapName(tc.name, tc.width))
		})
	}
}
