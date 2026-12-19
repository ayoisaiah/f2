package sortfiles

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ayoisaiah/f2/v2/internal/config"
	"github.com/ayoisaiah/f2/v2/internal/file"
)

func TestCachedSortMetadata(t *testing.T) {
	dir := t.TempDir()

	path := filepath.Join(dir, "empty")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	// Only the size and modification time should be available without a stat.
	for _, mode := range []config.Sort{
		config.SortSize, config.SortMtime, config.SortAtime, config.SortCtime, config.SortBtime,
	} {
		t.Run(mode.String(), func(t *testing.T) {
			cached := &file.Change{SourcePath: filepath.Join(dir, "missing")}
			cached.SetSortInfo(info)
			changes := file.Changes{cached, {SourcePath: path}}

			err := loadSortMetadata(changes, mode)
			if mode != config.SortSize && mode != config.SortMtime {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("got %v, want a missing file error", err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if cached.SortCriterion.Size != 0 || !cached.SortCriterion.Time.Equal(info.ModTime()) {
				t.Fatalf("unexpected cached metadata: %+v", cached.SortCriterion)
			}
		})
	}
}

func TestSortByFilteredPrimary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.raw")
	if err := os.WriteFile(path, []byte("raw"), 0o600); err != nil {
		t.Fatal(err)
	}

	primary := &file.Change{SourcePath: path}

	changes := file.Changes{{PrimaryPair: primary}, {PrimaryPair: primary}}
	if err := loadSortMetadata(changes, config.SortSize); err != nil {
		t.Fatal(err)
	}

	for _, ch := range changes {
		if got := ch.SortCriterion.Size; got != 3 {
			t.Fatalf("got size %d, want primary size 3", got)
		}
	}
}

func TestSortFollowsSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "target")
	link := filepath.Join(dir, "link")

	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(path, link); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}

	ch := &file.Change{SourcePath: link}
	ch.SetSortInfo(info)

	if err := loadSortMetadata(file.Changes{ch}, config.SortSize); err != nil {
		t.Fatal(err)
	}

	if got := ch.SortCriterion.Size; got != 0 {
		t.Fatalf("got size %d, want target size 0", got)
	}
}
