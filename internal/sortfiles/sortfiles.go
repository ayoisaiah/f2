// Package sort is used to sort file changes in a variety of ways
// Alphabetical order is the default
package sortfiles

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync/atomic"

	"golang.org/x/sync/errgroup"
	"gopkg.in/djherbis/times.v1"

	"github.com/maruel/natural"

	"github.com/ayoisaiah/f2/v2/internal/config"
	"github.com/ayoisaiah/f2/v2/internal/file"
	"github.com/ayoisaiah/f2/v2/internal/pathutil"
	"github.com/ayoisaiah/f2/v2/report"
)

func isPair(prev, curr *file.Change) bool {
	return pathutil.StripExtension(
		prev.SourcePath,
	) == pathutil.StripExtension(
		curr.SourcePath,
	)
}

// Pairs sorts the given file changes based on a custom pairing order.
// Files with extensions matching earlier entries in pairOrder are sorted
// before those matching later entries.
func Pairs(changes file.Changes, pairOrder []string) {
	slices.SortStableFunc(changes, func(a, b *file.Change) int {
		// Compare stripped paths
		if result := strings.Compare(
			pathutil.StripExtension(a.SourcePath),
			pathutil.StripExtension(b.SourcePath),
		); result != 0 {
			return result
		}

		// Compare extensions based on pairOrder
		aExt, bExt := filepath.Ext(a.Source), filepath.Ext(b.Source)

		for _, v := range pairOrder {
			v = "." + v

			switch {
			case strings.EqualFold(aExt, v):
				return -1
			case strings.EqualFold(bExt, v):
				return 1
			}
		}

		return 0
	})

	for i, v := range changes {
		if i > 0 && i < len(changes) {
			prev := changes[i-1]

			if isPair(prev, v) {
				if prev.PrimaryPair != nil {
					v.PrimaryPair = prev.PrimaryPair
				} else {
					v.PrimaryPair = prev
				}
			}
		}
	}
}

// ForRenamingAndUndo is used to sort files before directories to avoid renaming
// conflicts, and child directories before their parents. Undo mode reverses
// this: a directory is restored before anything inside it.
func ForRenamingAndUndo(changes file.Changes, revert bool) {
	slices.SortStableFunc(changes, func(a, b *file.Change) int {
		// In revert mode, restore parents before what is inside them, so that
		// the paths of the files and directories inside exist again
		if revert {
			if c := cmp.Compare(
				pathDepth(a.BaseDir),
				pathDepth(b.BaseDir),
			); c != 0 {
				return c
			}

			// At the same depth, files before directories as when renaming
			return cmp.Compare(boolToInt(a.IsDir), boolToInt(b.IsDir))
		}

		// Sort files before directories
		if !a.IsDir && b.IsDir {
			return -1
		}

		// sort child directories before parent directories
		return cmp.Compare(len(b.BaseDir), len(a.BaseDir))
	})
}

// Hierarchically ensures all files in the same directory are sorted
// before children directories.
func Hierarchically(changes file.Changes) {
	slices.SortStableFunc(changes, func(a, b *file.Change) int {
		lenA, lenB := len(a.BaseDir), len(b.BaseDir)
		if lenA == lenB {
			return 0
		}

		return cmp.Compare(lenA, lenB)
	})
}

func readSortMetadata(ch *file.Change, mode config.Sort) error {
	if mode == config.SortSize {
		info, err := os.Stat(ch.SourcePath)
		if err != nil {
			return err
		}

		ch.SortCriterion.Size = info.Size()

		return nil
	}

	source, err := times.Stat(ch.SourcePath)
	if err != nil {
		return err
	}

	ch.SortCriterion.HasFileInfo = false
	ch.SortCriterion.Time = source.ModTime()

	//nolint:exhaustive // fall back to modification time when unsupported
	switch mode {
	case config.SortBtime:
		if source.HasBirthTime() {
			ch.SortCriterion.Time = source.BirthTime()
		}
	case config.SortAtime:
		ch.SortCriterion.Time = source.AccessTime()
	case config.SortCtime:
		if source.HasChangeTime() {
			ch.SortCriterion.Time = source.ChangeTime()
		}
	}

	return nil
}

// A find expression can exclude the primary while keeping its siblings.
// Schedule each primary once so workers never write to the same change.
func sortSources(changes file.Changes) file.Changes {
	if !slices.ContainsFunc(changes, func(ch *file.Change) bool { return ch.PrimaryPair != nil }) {
		return changes
	}

	seen := make(map[*file.Change]bool)

	sources := make(file.Changes, 0, len(changes))
	for _, ch := range changes {
		source := cmp.Or(ch.PrimaryPair, ch)
		if !seen[source] {
			seen[source] = true
			sources = append(sources, source)
		}
	}

	return sources
}

func loadSortMetadata(changes file.Changes, mode config.Sort) error {
	sources := sortSources(changes)
	needsRead := func(ch *file.Change) bool {
		return !ch.SortCriterion.HasFileInfo ||
			(mode != config.SortSize && mode != config.SortMtime)
	}

	// Batch the reads to bound concurrency without starting a goroutine per file.
	workers := runtime.GOMAXPROCS(0)
	batchSize := max(1, (len(sources)+workers-1)/workers)

	var (
		g      errgroup.Group
		failed atomic.Bool
	)

	for batch := range slices.Chunk(sources, batchSize) {
		if !slices.ContainsFunc(batch, needsRead) {
			continue
		}

		g.Go(func() error {
			for _, ch := range batch {
				if failed.Load() {
					return nil
				}

				if !needsRead(ch) {
					continue
				}

				if err := readSortMetadata(ch, mode); err != nil {
					failed.Store(true)

					return err
				}
			}

			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return err
	}

	for _, ch := range changes {
		if ch.PrimaryPair == nil {
			continue
		}

		if mode == config.SortSize {
			ch.SortCriterion.Size = ch.PrimaryPair.SortCriterion.Size
		} else {
			ch.SortCriterion.Time = ch.PrimaryPair.SortCriterion.Time
		}

		ch.SortCriterion.HasFileInfo = false
	}

	return nil
}

// ByTime sorts the changes by the specified file timing attribute
// (modified time, access time, change time, or birth time).
func ByTime(changes file.Changes, conf *config.Config) {
	if err := loadSortMetadata(changes, conf.Sort); err != nil {
		report.ExitWithErr(conf.Stderr, fmt.Errorf("error getting file times info: %w", err))
	}

	slices.SortStableFunc(changes, func(a, b *file.Change) int {
		aTime := a.SortCriterion.Time
		bTime := b.SortCriterion.Time

		if conf.SortPerDir && a.BaseDir != b.BaseDir {
			return 0
		}

		if conf.ReverseSort {
			return -cmp.Compare(aTime.UnixNano(), bTime.UnixNano())
		}

		return cmp.Compare(aTime.UnixNano(), bTime.UnixNano())
	})
}

// BySize sorts the file changes in place based on their file size, either in
// ascending or descending order depending on the `reverseSort` flag.
func BySize(changes file.Changes, conf *config.Config) {
	if err := loadSortMetadata(changes, config.SortSize); err != nil {
		report.ExitWithErr(conf.Stderr, fmt.Errorf("error getting file info: %w", err))
	}

	slices.SortStableFunc(changes, func(a, b *file.Change) int {
		// Don't sort files in different directories relative to each other
		if conf.SortPerDir && a.BaseDir != b.BaseDir {
			return 0
		}

		if conf.ReverseSort {
			return cmp.Compare(b.SortCriterion.Size, a.SortCriterion.Size)
		}

		return cmp.Compare(a.SortCriterion.Size, b.SortCriterion.Size)
	})
}

// Natural sorts the changes according to natural order (meaning numbers are
// interpreted naturally). However, non-numeric characters are remain sorted in
// ASCII order.
func Natural(changes file.Changes, reverseSort bool) {
	sort.SliceStable(changes, func(i, j int) bool {
		sourcePathA := changes[i].SourcePath
		sourcePathB := changes[j].SourcePath

		if changes[i].PrimaryPair != nil {
			sourcePathA = changes[i].PrimaryPair.SourcePath
		}

		if changes[j].PrimaryPair != nil {
			sourcePathB = changes[j].PrimaryPair.SourcePath
		}

		if reverseSort {
			return natural.Less(sourcePathB, sourcePathA)
		}

		return natural.Less(sourcePathA, sourcePathB)
	})
}

// Changes is used to sort changes according to the configured sort value.
func Changes(
	changes file.Changes,
	conf *config.Config,
) {
	if conf.SortPerDir {
		Hierarchically(changes)
	}

	//nolint:exhaustive // default sort not needed
	switch conf.Sort {
	case config.SortNatural:
		Natural(changes, conf.ReverseSort)
	case config.SortSize:
		BySize(changes, conf)
	case config.SortMtime,
		config.SortAtime,
		config.SortBtime,
		config.SortCtime:
		ByTime(changes, conf)
	case config.SortTimeVar:
		ByTimeVar(changes, conf)
	case config.SortStringVar:
		ByStringVar(changes, conf)
	case config.SortIntVar:
		ByIntVar(changes, conf)
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}

	return 0
}

func pathDepth(p string) int {
	clean := filepath.Clean(p)
	rest := strings.TrimPrefix(clean, filepath.VolumeName(clean))
	rest = strings.TrimPrefix(rest, string(filepath.Separator))

	if rest == "" || rest == "." {
		return 0
	}

	return 1 + strings.Count(rest, string(filepath.Separator))
}
