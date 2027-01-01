package find

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/ayoisaiah/f2/v2/internal/config"
)

func TestHandleCSVAbsoluteTarget(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.txt")
	target := filepath.Join(dir, "target.txt")
	csvPath := filepath.Join(dir, "rename.csv")

	if err := os.WriteFile(source, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(csvPath, []byte(source+","+target+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	changes, err := handleCSV(&config.Config{CSVFilename: csvPath, WorkingDir: dir})
	if err != nil {
		t.Fatal(err)
	}

	if len(changes) != 1 {
		t.Fatalf("expected absolute target to produce one change, got %d", len(changes))
	}

	change := changes[0]
	if change.TargetDir != "" {
		t.Errorf("expected empty target directory, got %q", change.TargetDir)
	}

	if change.Target != target {
		t.Errorf("expected target %q, got %q", target, change.Target)
	}

	if change.Source != "source.txt" {
		t.Errorf("expected source %q, got %q", "source.txt", change.Source)
	}
}

func TestIsMaxDepth(t *testing.T) {
	cases := []struct {
		Name        string
		RootPath    string
		CurrentPath string
		MaxDepth    int
		Expected    bool
	}{
		{
			Name:        "non-recursive search stops at immediate directories",
			RootPath:    "/testdata/images",
			CurrentPath: "/testdata/images/jpegs",
			MaxDepth:    -1,
			Expected:    true,
		},
		{
			Name:        "recursive search continues below the root",
			RootPath:    "/testdata/images",
			CurrentPath: "/testdata/images/jpegs",
			MaxDepth:    1,
			Expected:    false,
		},
		{
			Name:        "infinite recursion means no max depth",
			RootPath:    "/testdata/images",
			CurrentPath: "/testdata/images/jpegs",
			MaxDepth:    0,
			Expected:    false,
		},
		{
			Name:        "max depth value exceeded by 1",
			RootPath:    "/testdata/images",
			CurrentPath: "/testdata/images/jpegs/unsplash/download",
			MaxDepth:    1,
			Expected:    true,
		},
		{
			Name:        "directory at the depth limit",
			RootPath:    "/testdata/images",
			CurrentPath: "/testdata/images/jpegs/unsplash/download",
			MaxDepth:    2,
			Expected:    true,
		},
	}

	for i := range cases {
		tc := cases[i]

		t.Run(tc.Name, func(t *testing.T) {
			// Ensure os-specifc separators are used
			rootPath, currentPath := filepath.FromSlash(
				tc.RootPath,
			), filepath.FromSlash(
				tc.CurrentPath,
			)

			got := isMaxDepth(rootPath, currentPath, tc.MaxDepth)

			if got != tc.Expected {
				t.Fatalf(
					"expected max depth to be: %t, but got: %t",
					tc.Expected,
					got,
				)
			}
		})
	}
}

func TestWalkDirectoryStopsAtMaxDepth(t *testing.T) {
	for _, tc := range []struct {
		name      string
		parent    string
		recursive bool
	}{
		{"non-recursive", ".", false},
		{"recursive", "level", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			parent := filepath.Join(root, tc.parent)

			child := filepath.Join(parent, "match-dir")
			if err := os.MkdirAll(child, 0o700); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(filepath.Join(parent, "match-file"), nil, 0o600); err != nil {
				t.Fatal(err)
			}

			if err := os.Chmod(child, 0); err != nil {
				t.Fatal(err)
			}

			if _, err := os.ReadDir(child); err == nil {
				t.Skip("directory is readable despite permissions")
			} else if !os.IsPermission(err) {
				t.Fatal(err)
			}

			conf := &config.Config{
				Search:           &config.Search{Regex: regexp.MustCompile("^match")},
				IncludeDir:       true,
				Recursive:        tc.recursive,
				MaxDepth:         1,
				FilesAndDirPaths: []string{root},
			}

			matches, err := Find(t.Context(), conf)
			if err != nil {
				t.Fatal(err)
			}

			if len(matches) != 2 || matches[0].Source != "match-dir" ||
				matches[1].Source != "match-file" {
				t.Fatalf("expected the directory and its sibling, got %v", matches)
			}
		})
	}
}

func TestReadCSVFileUTF8BOM(t *testing.T) {
	for _, tt := range []struct {
		name  string
		input string
		want  string
	}{
		{"plain", "old.txt,new.txt\n", "old.txt"},
		{"leading BOM", "\ufeffold.txt,new.txt\n", "old.txt"},
		{"quoted first field", "\ufeff\"one,two.txt\",new.txt\r\n", "one,two.txt"},
		{"embedded BOM", "\"\ufeffold.txt\",new.txt\n", "\ufeffold.txt"},
		{"short file", "x", "x"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "rename.csv")
			if err := os.WriteFile(path, []byte(tt.input), 0o600); err != nil {
				t.Fatal(err)
			}

			records, err := readCSVFile(path)
			if err != nil {
				t.Fatal(err)
			}

			if len(records) != 1 || len(records[0]) == 0 || records[0][0] != tt.want {
				t.Fatalf("expected first field %q, got %q", tt.want, records)
			}
		})
	}
}
