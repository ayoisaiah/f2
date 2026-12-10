package validate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/ayoisaiah/f2/v2/internal/file"
	"github.com/ayoisaiah/f2/v2/internal/osutil"
	"github.com/ayoisaiah/f2/v2/internal/pathutil"
	"github.com/ayoisaiah/f2/v2/internal/status"
)

type targetKey struct {
	dir, name string
	isDir     bool
}

type validationCtx struct {
	nextIncrement       map[targetKey]int
	seenPaths           map[string]int
	sources             map[string]*file.Change
	unresolved          bool
	fixConflictsRegex   *regexp.Regexp
	fixConflictsPattern string
	changes             file.Changes
	changeIndex         int
	autoFix             bool
	allowOverwrites     bool
}

func (ctx *validationCtx) updateSeenPaths() {
	change := ctx.changes[ctx.changeIndex]
	if _, ok := ctx.seenPaths[change.TargetPath]; !ok {
		ctx.seenPaths[change.TargetPath] = ctx.changeIndex
	}
}

const maxFilenameLength = 255

func filenameRuneLength(r rune, size int) int {
	if runtime.GOOS == osutil.Windows {
		return utf16.RuneLen(r)
	}

	return size
}

func filenameLength(name string) int {
	length := 0

	for len(name) > 0 {
		r, size := utf8.DecodeRuneInString(name)
		length += filenameRuneLength(r, size)
		name = name[size:]
	}

	return length
}

func trimFilename(name string, budget int) string {
	end := 0

	for end < len(name) {
		r, size := utf8.DecodeRuneInString(name[end:])
		budget -= filenameRuneLength(r, size)

		if budget < 0 {
			break
		}

		end += size
	}

	return name[:end]
}

func splitTarget(change *file.Change) (dir, stem, ext string) {
	dir, stem = filepath.Split(change.Target)

	if !change.IsDir {
		ext = filepath.Ext(stem)
		stem = pathutil.StripExtension(stem)
	}

	return
}

func (ctx *validationCtx) fixTarget(change *file.Change) {
	dir, stem, ext := splitTarget(change)
	matches := ctx.fixConflictsRegex.FindAllStringSubmatchIndex(stem, -1)
	matches = slices.DeleteFunc(matches, func(match []int) bool {
		return len(match) < 4 || match[2] < 0 || match[3] < 0
	})

	counter, before := 0, stem
	if len(matches) > 0 {
		first := matches[0]

		var err error
		counter, err = strconv.Atoi(stem[first[2]:first[3]])
		if err != nil {
			slog.Debug("cannot read conflict counter", slog.Any("match", change), slog.Any("error", err))
			ctx.unresolved = true
			return
		}

		before = stem[:first[0]]
	}

	key := targetKey{change.TargetDir, change.Target, change.IsDir}
	available := maxFilenameLength - filenameLength(ext)

	for increment := max(1, ctx.nextIncrement[key]); ; increment++ {
		if increment < 1 || counter+increment < counter {
			slog.Debug("conflict counter overflowed", slog.Any("match", change))
			ctx.unresolved = true
			return
		}

		suffix := fmt.Sprintf(ctx.fixConflictsPattern, counter+increment)
		budget := available - filenameLength(suffix)
		if budget < 0 {
			slog.Debug("conflict suffix does not fit with the extension",
				slog.Any("match", change), slog.String("suffix", suffix))
			ctx.unresolved = true
			return
		}

		var tail strings.Builder

		if len(matches) > 0 {
			end := matches[0][1]
			for _, match := range matches[1:] {
				tail.WriteString(stem[end:match[0]])
				tail.WriteString(suffix)
				end = match[1]
			}

			tail.WriteString(stem[end:])
		}

		prefix := trimFilename(before, budget)
		after := trimFilename(tail.String(), budget-filenameLength(prefix))
		target := filepath.Join(dir, prefix+suffix+after+ext)

		if target == change.Target || checkForbiddenCharacters(target) != "" ||
			(runtime.GOOS == osutil.Windows && strings.HasSuffix(target, ".")) {
			slog.Debug("conflict pattern generated an invalid or unchanged target",
				slog.Any("match", change), slog.String("candidate", target))
			ctx.unresolved = true
			return
		}

		path := filepath.Join(change.TargetDir, target)

		if _, claimed := ctx.seenPaths[path]; claimed ||
			ctx.sources[path] != nil {
			continue
		}

		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			if err == nil {
				continue
			}

			slog.Debug("cannot check conflict target",
				slog.Any("match", change), slog.String("candidate", path), slog.Any("error", err))
			ctx.unresolved = true
			return
		}

		slog.Debug("auto-fix generated a new target",
			slog.String("source_path", change.SourcePath),
			slog.String("previous_target_path", change.TargetPath),
			slog.String("target_path", path))
		ctx.nextIncrement[key] = increment + 1
		change.AutoFixTarget(target)
		change.WillOverwrite = false

		return
	}
}

// checkSourceNotFoundConflict reports if the source file is missing in an
// undo operation. It is automatically fixed by changing the status so that
// the file is skipped when renaming.
func checkSourceNotFoundConflict(
	ctx *validationCtx,
) (conflictDetected bool) {
	change := ctx.changes[ctx.changeIndex]

	if change.Status == status.SourceNotFound {
		conflictDetected = true

		slog.Debug(
			"conflict: source file not found",
			slog.Any("match", change),
		)

		if ctx.autoFix {
			change.Status = status.Ignored
			slog.Debug(
				"auto-fix: change ignored",
				slog.Any("match", change),
			)
		}
	}

	return
}

// checkEmptyFilenameConflict reports if the file renaming has resulted
// in an empty string. This conflict is automatically fixed by leaving
// the filename unchanged.
func checkEmptyFilenameConflict(
	ctx *validationCtx,
) (conflictDetected bool) {
	change := ctx.changes[ctx.changeIndex]

	if change.Target == "." || change.Target == "" {
		conflictDetected = true

		slog.Debug(
			"empty filename detected",
			slog.Any("match", change),
		)

		change.AutoFixTarget("")
		change.Status = status.EmptyFilename

		if ctx.autoFix {
			// The file is left unchanged
			change.AutoFixTarget(change.Source)

			if change.OriginalName == change.Target {
				change.Status = status.Unchanged
			}

			slog.Debug(
				"auto-fix: orignal name restored",
				slog.Any("match", change),
			)
		}
	}

	return
}

// checkPathExistsConflict reports if the newly renamed path
// already exists on the filesystem.
func checkPathExistsConflict(
	ctx *validationCtx,
) (conflictDetected bool) {
	change := ctx.changes[ctx.changeIndex]

	// Report if target path exists on the filesystem
	if _, err := os.Stat(change.TargetPath); err == nil ||
		errors.Is(err, os.ErrExist) {
		// Don't report a conflict for an unchanged filename
		if change.SourcePath == change.TargetPath {
			change.Status = status.Unchanged
			return
		}

		// Case-insensitive filesystems should not report conflicts
		// if only the case of the filename is being changed.
		if strings.EqualFold(
			change.SourcePath,
			change.TargetPath,
		) {
			return
		}

		// Don't report a conflict if overwriting files are allowed
		if ctx.allowOverwrites {
			change.WillOverwrite = true
			change.Status = status.Overwriting

			return
		}

		// Don't report a conflict if target path is changing before
		// the source path is renamed. When fixing conflicts, a target
		// that changes later is fine too: the renames are reordered below.
		if ctx.autoFix {
			if owner := ctx.sources[change.TargetPath]; owner != nil &&
				vacatesSource(owner) {
				return
			}
		} else {
			for _, earlier := range ctx.changes[:ctx.changeIndex] {
				if change.TargetPath == earlier.SourcePath &&
					vacatesSource(earlier) {
					return
				}
			}
		}

		conflictDetected = true
		change.Status = status.PathExists

		slog.Debug(
			"conflict: target path already exists",
			slog.Any("match", change),
		)

		if ctx.autoFix {
			ctx.fixTarget(change)
		}
	}

	return conflictDetected
}

// checkSourceAlreadyRenamedConflict detects a source overwritten by an earlier move.
func checkSourceAlreadyRenamedConflict(
	ctx *validationCtx,
) (conflictDetected bool) {
	change := ctx.changes[ctx.changeIndex]

	seenIndex, ok := ctx.seenPaths[change.SourcePath]
	if !ok {
		return
	}

	conflictDetected = true
	change.Status = status.SourceAlreadyRenamed

	slog.Debug(
		"conflict: source has already been renamed",
		slog.Any("match", change),
		slog.Int("match.index", ctx.changeIndex),
		slog.Any("prev_change", ctx.changes[seenIndex]),
		slog.Int("prev_change.index", seenIndex),
	)

	return
}

// checkOverwritingPathConflict ensures that a newly renamed path
// is not overwritten by another renamed file. Such conflicts are solved by
// appending a number to the filename until no conflict is detected.
func checkOverwritingPathConflict(
	ctx *validationCtx,
) (conflictDetected bool) {
	change := ctx.changes[ctx.changeIndex]
	if ctx.autoFix && change.SourcePath == change.TargetPath {
		return
	}

	if i, ok := ctx.seenPaths[change.TargetPath]; ok {
		conflictDetected = true
		change.Status = status.OverwritingNewPath

		slog.Debug(
			"conflict: overwriting renamed file",
			slog.Any("match", change),
			slog.Any("prev_change", ctx.changes[i]),
		)
	}

	if !conflictDetected {
		return
	}

	if ctx.autoFix {
		ctx.fixTarget(change)
	}

	return
}

// checkForbiddenCharacters is responsible for ensuring that target file names
// do not contain forbidden characters for the current OS.
func checkForbiddenCharacters(path string) string {
	if runtime.GOOS == osutil.Windows {
		// partialWindowsForbiddenCharRegex is used here as forward and backward
		// slashes are used for auto creating directories
		if osutil.PartialWindowsForbiddenCharRegex.MatchString(path) {
			return strings.Join(
				osutil.PartialWindowsForbiddenCharRegex.FindAllString(
					path,
					-1,
				),
				",",
			)
		}
	}

	if runtime.GOOS == osutil.Darwin {
		if strings.Contains(path, ":") {
			return ":"
		}
	}

	return ""
}

// checkTrailingPeriodConflictInWindows reports if the file renaming has
// resulted in files or sub directories that end in trailing dots.
// This conflict is automatically resolved by removing the trailing periods.
func checkTrailingPeriodConflictInWindows(
	ctx *validationCtx,
) (conflictDetected bool) {
	change := ctx.changes[ctx.changeIndex]
	if runtime.GOOS == osutil.Windows {
		pathComponents := strings.Split(
			change.TargetPath,
			string(os.PathSeparator),
		)

		for _, v := range pathComponents {
			if v == "." || v == ".." {
				continue
			}

			if v != strings.TrimRight(v, ".") {
				conflictDetected = true

				break
			}
		}

		if conflictDetected {
			change.Status = status.TrailingPeriod

			slog.Debug(
				"conflict: trailing period detected",
				slog.Any("match", change),
			)
		}

		if ctx.autoFix && conflictDetected {
			for j, v := range pathComponents {
				if v == "." || v == ".." {
					continue
				}

				s := strings.TrimRight(v, ".")
				pathComponents[j] = s
			}

			change.AutoFixTarget(strings.Join(
				pathComponents,
				string(os.PathSeparator),
			))

			slog.Debug(
				"auto-fix: trailing periods removed",
				slog.Any("match", change),
			)

			return
		}
	}

	return
}

// checkFileNameLengthConflict reports if the file renaming has resulted in a
// name that exceeds 255 UTF-16 units on Windows or 255 bytes on Unix.
// Auto-fix trims the stem while retaining the extension.
func checkFileNameLengthConflict(
	ctx *validationCtx,
) (conflictDetected bool) {
	change := ctx.changes[ctx.changeIndex]

	if filenameLength(filepath.Base(change.Target)) <= maxFilenameLength {
		return
	}

	conflictDetected = true
	change.Status = status.FilenameLengthExceeded

	slog.Debug(
		"conflict: filename length exceeded",
		slog.Any("match", change),
	)

	if !ctx.autoFix {
		return
	}

	dir, stem, ext := splitTarget(change)
	budget := maxFilenameLength - filenameLength(ext)
	if budget < 0 {
		slog.Debug("extension exceeds the filename limit", slog.Any("match", change))
		ctx.unresolved = true
		return
	}
	change.AutoFixTarget(filepath.Join(dir, trimFilename(stem, budget)+ext))

	slog.Debug(
		"auto-fix: trim file name length",
		slog.Any("match", change),
	)

	return
}

// checkForbiddenCharactersConflict is used to detect if forbidden characters
// are present in the target path for a file or directory according to the
// naming rules of the respective OS. This detection excludes forward and
// backward slashes as their presence has a special meaning in the renaming
// ration (automatic directory creation).
// Conflicts are automatically fixed by removing the culprit characters.
func checkForbiddenCharactersConflict(
	ctx *validationCtx,
) (conflictDetected bool) {
	change := ctx.changes[ctx.changeIndex]

	forbiddenChars := checkForbiddenCharacters(change.Target)
	if forbiddenChars != "" {
		conflictDetected = true
		change.Status = status.ForbiddenCharacters.Append(forbiddenChars)

		slog.Debug(
			"conflict: forbidden characters detected",
			slog.Any("target", change.Target),
			slog.Any("characters", forbiddenChars),
		)

		if !ctx.autoFix {
			return
		}

		newTarget := change.Target

		if runtime.GOOS == osutil.Windows {
			newTarget = osutil.PartialWindowsForbiddenCharRegex.ReplaceAllString(
				change.Target,
				"",
			)
		}

		if runtime.GOOS == osutil.Darwin {
			newTarget = strings.ReplaceAll(
				change.Target,
				":",
				"",
			)
		}

		change.AutoFixTarget(newTarget)

		slog.Debug(
			"auto-fix: forbidden characters removed",
			slog.Any("match", change),
		)
	}

	return
}

func checkAndHandleConflict(ctx *validationCtx) bool {
	if ctx.autoFix && ignoresSource(ctx.changes[ctx.changeIndex]) {
		return checkSourceNotFoundConflict(ctx)
	}

	checks := [...]func(*validationCtx) bool{
		checkEmptyFilenameConflict,
		checkTrailingPeriodConflictInWindows,
		checkFileNameLengthConflict,
		checkForbiddenCharactersConflict,
		checkPathExistsConflict,
		checkOverwritingPathConflict,
		checkSourceNotFoundConflict,
	}

	for _, check := range checks {
		if check(ctx) {
			return true
		}
	}
	return !ctx.autoFix && checkSourceAlreadyRenamedConflict(ctx)
}

func ignoresSource(change *file.Change) bool {
	return change.Status == status.Ignored ||
		change.Status == status.SourceNotFound
}

func vacatesSource(change *file.Change) bool {
	return !ignoresSource(change) &&
		!strings.EqualFold(change.SourcePath, change.TargetPath)
}

func movesSource(change *file.Change) bool {
	return !ignoresSource(change) && change.SourcePath != change.TargetPath
}

func sameFile(source, target string) bool {
	sourceInfo, err := os.Lstat(source)
	if err != nil {
		return false
	}
	targetInfo, err := os.Lstat(target)
	return err == nil && os.SameFile(sourceInfo, targetInfo)
}

// orderChanges follows each target to its current owner, then emits the moves
// from the free end of the chain back to its start.
func (ctx *validationCtx) orderChanges() {
	ordered := make(file.Changes, 0, len(ctx.changes))
	done := make(map[*file.Change]bool, len(ctx.changes))
	onChain := make(map[*file.Change]bool)
	var chain file.Changes

	for _, start := range ctx.changes {
		for ch := start; ch != nil && !done[ch]; {
			onChain[ch] = true
			chain = append(chain, ch)
			if !movesSource(ch) {
				break
			}

			next := ctx.sources[ch.TargetPath]
			if next == nil || ignoresSource(next) {
				break
			}
			if !vacatesSource(next) &&
				(!movesSource(next) || !ctx.allowOverwrites || sameFile(next.SourcePath, next.TargetPath)) {
				if !ctx.allowOverwrites || movesSource(next) {
					slog.Debug("destination will stay occupied",
						slog.Any("match", ch), slog.Any("destination_owner", next))
					ch.Status = status.PathExists
					ctx.fixTarget(ch)
					if ctx.unresolved {
						return
					}
					ctx.seenPaths[ch.TargetPath] = 0
				}
				break
			}

			if onChain[next] {
				slog.Debug("detected rename cycle", slog.Any("match", next))
				next.Status = status.SourceAlreadyRenamed
				ctx.fixTarget(next)
				if ctx.unresolved {
					return
				}
				ctx.seenPaths[next.TargetPath] = 0
				ordered = append(ordered, next)
				done[next] = true
				break
			}
			ch = next
		}

		for i := len(chain) - 1; i >= 0; i-- {
			ch := chain[i]
			if !done[ch] {
				ordered = append(ordered, ch)
				done[ch] = true
			}

			delete(onChain, ch)
		}

		chain = chain[:0]
	}

	if !ctx.preservesDirectoryOrder(ordered) {
		return
	}
	if slog.Default().Enabled(context.Background(), slog.LevelDebug) {
		reordered := 0
		for i, ch := range ordered {
			if ch != ctx.changes[i] {
				reordered++
			}
		}
		slog.Debug("ordered rename batch", slog.Int("changes", len(ordered)), slog.Int("reordered", reordered))
	}
	copy(ctx.changes, ordered)
}

func (ctx *validationCtx) preservesDirectoryOrder(ordered file.Changes) bool {
	hasMovingDirectory := slices.ContainsFunc(
		ordered,
		func(ch *file.Change) bool {
			return ch.IsDir && movesSource(ch)
		},
	)
	if !hasMovingDirectory {
		return true
	}
	before := make(map[*file.Change]int, len(ctx.changes))
	after := make(map[*file.Change]int, len(ordered))
	for i, ch := range ctx.changes {
		before[ch] = i
		after[ordered[i]] = i
	}
	for _, ch := range ordered {
		if !movesSource(ch) {
			continue
		}
		for path := ch.SourcePath; path != filepath.Dir(path); {
			path = filepath.Dir(path)
			parent := ctx.sources[path]
			if parent != nil && parent.IsDir && movesSource(parent) &&
				(before[parent] < before[ch]) != (after[parent] < after[ch]) {
				slog.Debug("rename order would reverse a parent and child move",
					slog.String("parent_source_path", parent.SourcePath),
					slog.String("child_source_path", ch.SourcePath))
				parent.Status = status.SourceAlreadyRenamed
				ctx.unresolved = true
				return false
			}
		}
	}
	return true
}

func detectConflicts(
	changes file.Changes,
	autoFix, allowOverwrites bool,
	fixConflictsRegex *regexp.Regexp,
	fixConflictsPattern string,
) bool {
	ctx := validationCtx{
		changes:             changes,
		autoFix:             autoFix,
		allowOverwrites:     allowOverwrites,
		fixConflictsRegex:   fixConflictsRegex,
		fixConflictsPattern: fixConflictsPattern,
		seenPaths:           make(map[string]int, len(changes)),
	}

	if autoFix {
		ctx.sources = make(map[string]*file.Change, len(changes))
		ctx.nextIncrement = make(map[targetKey]int)

		for _, ch := range changes {
			if ignoresSource(ch) {
				continue
			}

			if ctx.sources[ch.SourcePath] != nil {
				slog.Debug("duplicate rename source", slog.String("source_path", ch.SourcePath))
				ch.Status = status.SourceAlreadyRenamed
				return true
			}

			ctx.sources[ch.SourcePath] = ch
		}
	}

	conflicts := false

	for i := range changes {
		ctx.changeIndex = i

		for checkAndHandleConflict(&ctx) {
			if ctx.unresolved {
				return true
			}

			if !autoFix {
				conflicts = true
				break
			}
		}

		if !autoFix || !ignoresSource(changes[i]) {
			ctx.updateSeenPaths()
		}
	}

	if autoFix {
		ctx.orderChanges()
	}

	return conflicts || ctx.unresolved
}

// Validate detects and reports any conflicts that can occur while renaming a
// file. Conflicts are automatically fixed if specified in the program options.
func Validate(
	matches file.Changes,
	autoFix, allowOverwrites bool,
	fixConflictsRegex *regexp.Regexp,
	fixConflictsPattern string,
) bool {
	return detectConflicts(
		matches,
		autoFix,
		allowOverwrites,
		fixConflictsRegex,
		fixConflictsPattern,
	)
}
