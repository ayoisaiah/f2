package f2_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pterm/pterm"
	"github.com/stretchr/testify/require"

	"github.com/ayoisaiah/f2/v2"
	"github.com/ayoisaiah/f2/v2/internal/apperr"
	"github.com/ayoisaiah/f2/v2/internal/testutil"
)

func TestImagePairRenaming(t *testing.T) {
	var stdout bytes.Buffer

	var stdin bytes.Buffer

	var stderr bytes.Buffer

	app, err := f2.New(&stdin, &stdout)
	if err != nil {
		t.Fatal(err)
	}

	app.ErrWriter = &stderr

	err = app.Run(t.Context(), []string{
		"f2_test",
		"-r",
		"{x.cdt.YYYY}/{x.cdt.MM}-{x.cdt.MMM}/{x.cdt.YYYY}-{x.cdt.MM}-{x.cdt.DD}/{%03d}",
		"-R",
		"--target-dir",
		".",
		"--pair",
		"--reset-index-per-dir",
		"-F",
		"--fix-conflicts-pattern",
		"%03d",
		"--sort",
		"time_var",
		"--sort-var",
		"{x.cdt}",
		"--pair-order",
		"dng,jpg",
		"--exclude",
		"golden",
		"testdata",
	})
	if err != nil {
		t.Fatal(err)
	}

	tc := &testutil.TestCase{
		Name: "image pair renaming",
	}

	tc.SnapShot.Stdout = stdout.Bytes()
	tc.SnapShot.Stderr = stderr.Bytes()

	testutil.CompareGoldenFile(t, tc)
}

func TestEmptyPairPreview(t *testing.T) {
	t.Chdir(t.TempDir())

	for _, name := range []string{"old", "old.jpg"} {
		require.NoError(t, os.WriteFile(name, nil, 0o600))
	}

	var out bytes.Buffer

	app, err := f2.New(&bytes.Buffer{}, &out)
	require.NoError(t, err)
	err = app.Run(t.Context(), []string{"f2", "--pair", "-f", "^old", "-r", "", "--json"})
	require.ErrorIs(t, err, apperr.ErrConflict)

	var changes []struct{ Source, Target string }
	require.NoError(t, json.Unmarshal(out.Bytes(), &changes))
	require.Len(t, changes, 2)
	require.Equal(t, "old.jpg", changes[1].Source)
	require.Equal(t, ".jpg", changes[1].Target)
}

func TestPairConflictResolution(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		files        []string
		want         []string
		flags        []string
	}{
		{
			name:   "keep sidecars together across blocked suffixes",
			target: "photo",
			files:  []string{"old.raw", "old.jpg", "photo.jpg", "photo(1).raw"},
			want:   []string{"photo(2).raw", "photo(2).jpg", "photo.jpg", "photo(1).raw"},
			flags:  []string{"--pair-order", "raw,jpg"},
		},
		{
			name:   "keep dotted stem with extensionless primary",
			target: "photo.v2",
			files:  []string{"old", "old.jpg", "photo.jpg"},
			want:   []string{"photo.v2", "photo.v2.jpg", "photo.jpg"},
		},
		{
			name:   "suffix the full dotted stem on a sidecar conflict",
			target: "photo.v2",
			files:  []string{"old", "old.jpg", "photo.v2.jpg"},
			want:   []string{"photo.v2(1)", "photo.v2(1).jpg", "photo.v2.jpg"},
		},
		{
			name:  "restore both names on empty target",
			files: []string{"old", "old.jpg"},
			want:  []string{"old", "old.jpg"},
		},
		{
			name:   "honor explicit overwrites",
			target: "photo",
			files:  []string{"old.raw", "old.jpg", "photo.jpg"},
			want:   []string{"photo.raw", "photo.jpg"},
			flags:  []string{"--allow-overwrites"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("TMPDIR", t.TempDir())

			for _, name := range tc.files {
				require.NoError(t, os.WriteFile(name, []byte(name), 0o600))
			}

			var out bytes.Buffer

			app, err := f2.New(&bytes.Buffer{}, &out)
			require.NoError(t, err)

			args := []string{
				"f2",
				"--pair",
				"-f",
				"^old",
				"-r",
				tc.target,
				"-F",
				"-x",
			}
			require.NoError(t, app.Run(t.Context(), slices.Concat(args, tc.flags)))

			entries, err := os.ReadDir(".")
			require.NoError(t, err)
			require.Len(t, entries, len(tc.want))

			for i, name := range tc.want {
				got, err := os.ReadFile(name)
				require.NoError(t, err)
				require.Equal(t, tc.files[i], string(got))
			}
		})
	}
}

func TestConditionalSearch(t *testing.T) {
	cases := []testutil.TestCase{
		{
			Name: "use dates to conditionally match files",
			Args: []string{
				"f2_test",
				"-f",
				"{{x.cdt.DD} in [27, 28]}",
				"-r",
				"{f.up}",
				"-f",
				"{{x.cdt.DD} > 27}",
				"-r",
				"{%03d}",
				"-R",
				"--pair",
			},
		},
		{
			Name: "only match files named img33.dng",
			Args: []string{
				"f2_test",
				"-f",
				"{`{xt.FileName}` == `img33.dng`}",
				"-r",
				"{f.up}{ext.up}",
				"-R",
			},
		},
	}

	for _, tc := range cases {
		var stdout bytes.Buffer

		var stdin bytes.Buffer

		var stderr bytes.Buffer

		app, err := f2.New(&stdin, &stdout)
		if err != nil {
			t.Fatal(err)
		}

		app.ErrWriter = &stderr

		err = app.Run(t.Context(), tc.Args)
		if err != nil {
			t.Fatal(err)
		}

		tc.SnapShot.Stdout = stdout.Bytes()
		tc.SnapShot.Stderr = stderr.Bytes()

		testutil.CompareGoldenFile(t, &tc)
	}
}

// Undo must restore a recursive rename that also renamed directories: the
// files are restored inside directories that are restored first.
func TestUndoRecursiveRenameOfDirectories(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	t.Chdir(root)

	for _, path := range []string{"My Dir/My File.txt", "My Dir/Sub Dir/Other File.txt"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(path), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	run := func(args ...string) {
		t.Helper()

		var stdin, stdout, stderr bytes.Buffer

		app, err := f2.New(&stdin, &stdout)
		if err != nil {
			t.Fatal(err)
		}

		app.ErrWriter = &stderr

		if err := app.Run(t.Context(), append([]string{"f2_test"}, args...)); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, stderr.String())
		}
	}

	run("-f", " ", "-r", "_", "-R", "-d", "-x")
	run("-u", "-x")

	for _, path := range []string{"My Dir/My File.txt", "My Dir/Sub Dir/Other File.txt"} {
		if got, err := os.ReadFile(path); err != nil || string(got) != path {
			t.Errorf("%s not restored: %v", path, err)
		}
	}
}

func TestUndoRecursiveRenameSingleCharDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	t.Chdir(root)

	path := "a/a file.txt"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(path), 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) {
		t.Helper()

		var stdin, stdout, stderr bytes.Buffer

		app, err := f2.New(&stdin, &stdout)
		if err != nil {
			t.Fatal(err)
		}

		app.ErrWriter = &stderr

		if err := app.Run(t.Context(), append([]string{"f2_test"}, args...)); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, stderr.String())
		}
	}

	run("-f", "a", "-r", "b", "-R", "-d", "-x")
	run("-u", "-x")

	if got, err := os.ReadFile(path); err != nil || string(got) != path {
		t.Errorf("%s not restored: %v", path, err)
	}
}

func TestUndoRecursiveRenameManuallyRestoredDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	t.Chdir(root)

	path := "My Dir/My File.txt"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(path), 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) {
		t.Helper()

		var stdin, stdout, stderr bytes.Buffer

		app, err := f2.New(&stdin, &stdout)
		if err != nil {
			t.Fatal(err)
		}

		app.ErrWriter = &stderr

		if err := app.Run(t.Context(), append([]string{"f2_test"}, args...)); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, stderr.String())
		}
	}

	run("-f", " ", "-r", "_", "-R", "-d", "-x")

	if err := os.Rename("My_Dir", "My Dir"); err != nil {
		t.Fatal(err)
	}

	var stdin, stdout, stderr bytes.Buffer

	app, err := f2.New(&stdin, &stdout)
	if err != nil {
		t.Fatal(err)
	}

	app.ErrWriter = &stderr

	err = app.Run(t.Context(), []string{"f2_test", "-u", "--json"})
	if err == nil {
		t.Fatal("expected conflict error for manually restored directory")
	}

	var changes []struct {
		Source string `json:"source"`
		Target string `json:"target"`
		Status string `json:"status"`
	}

	if err := json.Unmarshal(stdout.Bytes(), &changes); err != nil {
		t.Fatalf("failed to unmarshal JSON output: %v\n%s", err, stdout.String())
	}

	statuses := make(map[string]string, len(changes))
	for _, ch := range changes {
		statuses[ch.Source] = ch.Status
	}

	if got, ok := statuses["My_File.txt"]; !ok || got != "ok" {
		t.Errorf("expected My_File.txt status %q, got %q (present=%v)", "ok", got, ok)
	}

	if got, ok := statuses["My_Dir"]; !ok || got != "target_exists" {
		t.Errorf("expected My_Dir status %q, got %q (present=%v)", "target_exists", got, ok)
	}
}

// Undo must restore the name a file had before the first replacement, not the
// result of an earlier one.
func TestUndoChainedReplacements(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Chdir(t.TempDir())

	require.NoError(t, os.WriteFile("IMG 0412.jpg", nil, 0o600))

	for _, step := range []struct {
		want string
		args []string
	}{
		{"holiday_0412.jpg", []string{"-f", "IMG", "-r", "holiday", "-f", " ", "-r", "_", "-x"}},
		{"IMG 0412.jpg", []string{"-u", "-x"}},
	} {
		app, err := f2.New(&bytes.Buffer{}, &bytes.Buffer{})
		require.NoError(t, err)

		app.ErrWriter = &bytes.Buffer{}

		require.NoError(t, app.Run(t.Context(), append([]string{"f2_test"}, step.args...)))
		require.FileExists(t, step.want)
	}
}

func TestCSVDryRunShowsNewNames(t *testing.T) {
	var stdout bytes.Buffer

	var stderr bytes.Buffer

	app, err := f2.New(&bytes.Buffer{}, &stdout)
	if err != nil {
		t.Fatal(err)
	}

	app.ErrWriter = &stderr

	dir := t.TempDir()

	for name, content := range map[string]string{
		"a.txt":   "",
		"b.txt":   "",
		"new.csv": "a.txt,apple.txt\nb.txt,banana.txt\n",
	} {
		err = os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	t.Chdir(dir)

	err = app.Run(t.Context(), []string{
		"f2_test",
		"--csv",
		"new.csv",
		"--no-color",
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Chdir(wd)

	tc := &testutil.TestCase{
		Name: "csv dry run shows new names",
	}

	tc.SnapShot.Stdout = stdout.Bytes()
	tc.SnapShot.Stderr = stderr.Bytes()

	testutil.CompareGoldenFile(t, tc)
}

func TestPreviewOptions(t *testing.T) {
	t.Chdir(t.TempDir())

	for _, path := range []string{"a", "b"} {
		require.NoError(t, os.WriteFile(path, nil, 0o600))
	}

	for _, tc := range []struct {
		wantErr error
		name    string
		output  string
		flags   []string
	}{
		{
			name:    "pipe",
			flags:   []string{"-f", "a", "-r", "b", "--no-truncate"},
			wantErr: apperr.ErrConflictReported,
			output:  "a\tb\tconflict: target already exists on disk",
		},
		{
			name:    "duplicate",
			flags:   []string{"-f", "[ab]", "-r", "a", "--allow-overwrites"},
			wantErr: apperr.ErrConflictReported,
			output:  "a\ta\tconflict: two files want the same name\nb\ta\tconflict: two files want the same name",
		},
		{
			name:    "json",
			flags:   []string{"-f", "a", "-r", "b", "--json"},
			wantErr: apperr.ErrConflict,
			output:  "target_exists",
		},
		{
			name:    "quiet",
			flags:   []string{"-f", "a", "-r", "b", "--quiet"},
			wantErr: apperr.ErrConflict,
			output:  "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer

			app, err := f2.New(&bytes.Buffer{}, &out)
			require.NoError(t, err)

			app.ErrWriter = &stderr

			t.Cleanup(func() { pterm.EnableOutput() })

			err = app.Run(t.Context(), append([]string{"f2"}, tc.flags...))
			require.ErrorIs(t, err, tc.wantErr)

			if tc.output == "" {
				require.Empty(t, out.String())
			} else {
				require.Contains(t, out.String(), tc.output)
			}

			require.NotContains(t, out.String(), "\x1b")

			if errors.Is(tc.wantErr, apperr.ErrConflictReported) {
				require.Contains(t, stderr.String(), "in conflict")
			} else {
				require.Empty(t, stderr.String())
			}
		})
	}
}
