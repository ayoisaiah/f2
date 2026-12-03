package f2_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/ayoisaiah/f2/v2"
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
