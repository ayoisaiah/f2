// Package replace substitutes each match according to the configured
// replacement directives which could be plain strings, builtin variables, or
// regex capture variables
package replace

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/ayoisaiah/f2/v2/internal/apperr"
	"github.com/ayoisaiah/f2/v2/internal/config"
	"github.com/ayoisaiah/f2/v2/internal/eval"
	"github.com/ayoisaiah/f2/v2/internal/file"
	"github.com/ayoisaiah/f2/v2/internal/pathutil"
	"github.com/ayoisaiah/f2/v2/internal/sortfiles"
	"github.com/ayoisaiah/f2/v2/internal/status"
	"github.com/ayoisaiah/f2/v2/replace/variables"
	"github.com/ayoisaiah/f2/v2/report"
)

// replaceString replaces all matches in the filename
// with the replacement string.
func replaceString(conf *config.Config, originalName string) string {
	return variables.RegexReplace(
		conf.Search.Regex,
		originalName,
		conf.Replacement,
		conf.ReplaceLimit,
		conf.ReplaceRange,
	)
}

// applyReplacements applies the configured replacement patterns to the source
// filename.
func applyReplacement(
	ctx context.Context,
	conf *config.Config,
	vars *variables.Variables,
	change *file.Change,
) error {
	originalName := change.Source
	fileExt := filepath.Ext(originalName)

	if conf.IgnoreExt && !change.IsDir {
		originalName = pathutil.StripExtension(originalName)
	}

	change.Target = replaceString(conf, originalName)

	// Replace any variables present with their corresponding values
	err := variables.Replace(ctx, conf, change, vars)
	if err != nil {
		return err
	}

	// Reattach the original extension to the new file name
	if conf.IgnoreExt && !change.IsDir {
		change.Target += fileExt
	}

	change.Target = strings.TrimSpace(filepath.Clean(change.Target))
	change.Status = status.OK
	change.TargetPath = filepath.Join(change.TargetDir, change.Target)

	return nil
}

// replaceMatches handles the replacement of matches in each file with the
// replacement string.
func replaceMatches(
	ctx context.Context,
	conf *config.Config,
	matches file.Changes,
) (file.Changes, error) {
	vars, err := variables.Extract(conf.Replacement)
	if err != nil {
		return nil, err
	}

	var pairs int

	for i := range matches {
		change := matches[i]

		if conf.Search.FindCond != nil && !change.MatchesFindCond {
			slog.Debug(
				"skipping match due to not meeting find condition",
				slog.Any("match", change),
			)

			change.Steps = append(change.Steps, change.TargetPath)

			continue
		}

		// Detect and rename file pairs
		if change.PrimaryPair != nil {
			ext := filepath.Ext(change.Source)
			primary := change.PrimaryPair

			// Strip only the original extension so dots introduced by the
			// replacement remain part of the shared stem.
			common := strings.TrimSuffix(primary.Target, filepath.Ext(primary.SourcePath))
			if primary.Target == "." {
				// filepath.Clean turns an empty replacement into a dot.
				common = ""
			}

			change.Target = common + ext
			change.TargetPath = filepath.Join(
				change.TargetDir,
				change.Target,
			)
			change.Status = status.OK
			pairs++

			change.Steps = append(change.Steps, change.TargetPath)

			continue
		}

		change.Position = i - pairs

		err := applyReplacement(ctx, conf, &vars, change)
		if err != nil {
			return nil, err
		}

		change.Steps = append(change.Steps, change.TargetPath)

		matches[i] = change
	}

	slog.Debug(
		"all replacements applied",
		slog.Any("changes", matches),
	)

	return matches, nil
}

func handleReplacementChain(
	ctx context.Context,
	conf *config.Config,
	matches file.Changes,
) (file.Changes, error) {
	for i, v := range conf.ReplacementSlice {
		conf.Replacement = v

		slog.Debug(
			"handling replacement chain",
			slog.Int("position", i),
			slog.String("replacement", v),
		)

		var err error

		matches, err = replaceMatches(ctx, conf, matches)
		if err != nil {
			return nil, err
		}

		if len(conf.ReplacementSlice)-1 == i {
			return matches, nil
		}

		err = conf.SetFind(i + 1)
		if err != nil {
			return nil, err
		}

		err = prepNextChain(ctx, conf, matches)
		if err != nil {
			return nil, err
		}
	}

	return matches, nil
}

func prepNextChain(
	ctx context.Context,
	conf *config.Config,
	matches file.Changes,
) (err error) {
	var findVars variables.Variables

	if conf.Search.FindCond != nil {
		findVars, err = variables.Extract(
			conf.Search.FindCond.String(),
		)
		if err != nil {
			return err
		}
	}

	g, _ := errgroup.WithContext(ctx)
	g.SetLimit(runtime.NumCPU())

	for j := range matches {
		change := matches[j]

		change.Mu.Lock()
		originalTarget := change.Target

		// Update the source to the target from the previous replacement
		// in preparation for the next replacement
		change.Source = change.Target
		change.Mu.Unlock()

		slog.Debug(
			"preparing for next replacement chain",
			slog.Any("change", change),
			slog.String("change.source", change.Source),
		)

		if conf.Search.FindCond == nil {
			continue
		}

		if change.PrimaryPair != nil {
			change.PrimaryPair.Mu.Lock()
			primaryPairMatches := change.PrimaryPair.MatchesFindCond
			change.PrimaryPair.Mu.Unlock()

			if primaryPairMatches {
				change.Mu.Lock()
				change.MatchesFindCond = true
				change.Mu.Unlock()

				continue
			}
		}

		g.Go(func() error {
			change.Mu.Lock()
			defer change.Mu.Unlock()

			change.Target = conf.Search.FindCond.String()

			err := variables.Replace(ctx, conf, change, &findVars)
			if err != nil {
				change.Target = originalTarget
				return err
			}

			result, err := eval.Evaluate(change.Target)
			if err != nil {
				if conf.Verbose {
					report.SearchEvalFailed(
						conf.Stderr,
						change.SourcePath,
						change.Target,
						err,
					)
				}

				change.MatchesFindCond = false
			}

			slog.Debug(
				fmt.Sprintf(
					"find condition evaluated to %t",
					result,
				),
				slog.String("path", change.SourcePath),
				slog.String("evaluated", change.Target),
				slog.Any("err", apperr.Unwrap(err)),
			)

			if !result {
				change.MatchesFindCond = false
			}

			change.Target = originalTarget

			return nil
		})
	}

	return g.Wait()
}

// preExtractMetadata parallelizes the extraction of ID3 and Hashing metadata
// to speed up the replacement process.
func preExtractMetadata(
	ctx context.Context,
	conf *config.Config,
	matches file.Changes,
) error {
	type replacementVars struct {
		vars        variables.Variables
		hashPresent bool
		id3Present  bool
	}

	var extractionNeeded bool

	rvars := make([]replacementVars, len(conf.ReplacementSlice))

	for i, v := range conf.ReplacementSlice {
		vars, err := variables.Extract(v)
		if err != nil {
			return err
		}

		rvars[i].vars = vars

		if len(vars.HashMatches()) > 0 {
			rvars[i].hashPresent = true
			extractionNeeded = true
		}

		if len(vars.ID3Matches()) > 0 {
			rvars[i].id3Present = true
			extractionNeeded = true
		}
	}

	if !extractionNeeded {
		return nil
	}

	g, _ := errgroup.WithContext(ctx)
	g.SetLimit(runtime.NumCPU())

	for i := range matches {
		change := matches[i]

		if change.IsDir {
			continue
		}

		g.Go(func() error {
			for i := range rvars {
				rv := &rvars[i]

				if rv.id3Present && change.ID3Data == nil {
					err := variables.Replace(ctx, conf, change, &rv.vars)
					if err != nil {
						return err
					}
				}

				if rv.hashPresent && change.HashData == nil {
					err := variables.Replace(ctx, conf, change, &rv.vars)
					if err != nil {
						return err
					}
				}
			}

			return nil
		})
	}

	return g.Wait()
}

// Replace applies the file name replacements according to the --replace
// argument.
func Replace(
	ctx context.Context,
	conf *config.Config,
	matches file.Changes,
) (file.Changes, error) {
	err := preExtractMetadata(ctx, conf, matches)
	if err != nil {
		return matches, err
	}

	if conf.ExifToolVarPresent && matches.ShouldExtractExiftool() {
		names, indices := matches.SourceNamesWithIndices(conf.Pair)

		slog.Debug("extracting exif variables", slog.Any("paths", names))

		fileMeta, extractErr := variables.ExtractExiftoolMetadata(
			conf,
			names...)
		if extractErr != nil {
			return matches, extractErr
		}

		for i := range fileMeta {
			index := indices[i]

			slog.Debug(
				"attaching exif data to file",
				slog.String("match", matches[index].SourcePath),
				slog.String("exiftool_path", fileMeta[i].File),
				slog.Bool(
					"matches_exiftool",
					fileMeta[i].File == matches[index].SourcePath,
				),
			)

			matches[index].ExiftoolData = &fileMeta[i]
		}
	}

	if conf.CSVFilename != "" {
		for i := range matches {
			ch := matches[i]

			conf.Replacement = ch.Target

			vars, extractErr := variables.Extract(conf.Replacement)
			if extractErr != nil {
				return nil, extractErr
			}

			err = applyReplacement(ctx, conf, &vars, ch)
			if err != nil {
				return nil, err
			}

			ch.Steps = append(ch.Steps, ch.TargetPath)
		}
	}

	matches, err = handleReplacementChain(ctx, conf, matches)
	if err != nil {
		return nil, err
	}

	if (conf.IncludeDir || conf.CSVFilename != "") && conf.Exec {
		sortfiles.ForRenamingAndUndo(matches, conf.Revert)
	}

	slog.Debug(
		"replacement complete",
		slog.Any("changes", matches),
	)

	return matches, nil
}
