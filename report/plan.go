package report

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mattn/go-runewidth"

	"github.com/ayoisaiah/f2/v2/internal/file"
	"github.com/ayoisaiah/f2/v2/internal/localize"
	"github.com/ayoisaiah/f2/v2/internal/pathutil"
	"github.com/ayoisaiah/f2/v2/internal/status"
)

type previewPlan struct {
	root, pairExample                 string
	folders                           []*folder
	problems                          []*problem
	files                             []plannedFile
	unchanged, ignored, empty, remove []string
	ready, conflicts                  int
	readyDirs, conflictDirs           int
	created                           int
	sourceWidth, nameWidth, extWidth  int
	moving                            bool
}

type folder struct {
	path   string
	rows   []*row
	more   int
	newDir bool
}

type row struct {
	originalTarget string
	name           string
	old            string
	source         string
	extensions     string
	overwrite      bool
	isDir          bool
}

type problem struct {
	target, reason string
	sources        []string
}

type plannedFile struct {
	old, target, reason string
}

// A negative count means the folder exists but its contents are unknown.
type foldersOnDisk map[string]int

func inspectFolders(changes file.Changes) foldersOnDisk {
	dirs := foldersOnDisk{}

	for _, ch := range changes {
		src := filepath.Dir(ch.SourcePath)
		if src == filepath.Dir(ch.TargetPath) {
			continue
		}

		if _, seen := dirs[src]; seen {
			continue
		}
		// An unreadable directory cannot safely be reported as empty.
		dirs[src] = -1
		if entries, err := os.ReadDir(src); err == nil {
			dirs[src] = len(entries)
		}
	}

	if _, ok := dirs["."]; !ok {
		dirs["."] = -1
	}

	checked := map[string]bool{}
	for _, ch := range changes {
		for dir := filepath.Dir(ch.TargetPath); !checked[dir]; dir = filepath.Dir(dir) {
			checked[dir] = true
			if _, ok := dirs[dir]; ok {
				break
			}
			// Only a definite absence warrants a new-folder marker.
			if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
				dirs[dir] = -1
				break
			}
		}
	}

	return dirs
}

func reasonFor(ch *file.Change, duplicate bool) string {
	if ch.Error != nil {
		return ch.Error.Error()
	}

	id := ch.Status.ID
	switch id {
	case status.OK.ID, status.Overwriting.ID, status.Unchanged.ID, "":
		if !duplicate {
			return ""
		}

		id = status.OverwritingNewPath.ID
	case status.OverwritingNewPath.ID, status.PathExists.ID, status.EmptyFilename.ID,
		status.TrailingPeriod.ID, status.FilenameLengthExceeded.ID, status.SourceAlreadyRenamed.ID,
		status.SourceNotFound.ID, status.ForbiddenCharacters.ID:
	default:
		return ch.Status.Message
	}

	reason := localize.T("preview." + id)
	if ch.Status.Detail != "" {
		reason += ": " + ch.Status.Detail
	}

	return reason
}

type pairKey struct{ old, target, state, original string }

func buildPlan(changes file.Changes, disk foldersOnDisk, pair, clean bool, limit int) *previewPlan {
	p := &previewPlan{}
	// Validation flags the later claimant. Show the first claimant alongside it.
	duplicates := map[string]bool{}

	for _, ch := range changes {
		if ch.Status == status.OverwritingNewPath {
			duplicates[ch.TargetPath] = true
		}
	}

	groups := map[string]*folder{}
	problems := map[[2]string]*problem{}
	rows := map[pairKey]*row{}
	outgoing := map[string]int{}
	renamedDirs := map[string]bool{}

	var moved []string

	for _, ch := range changes {
		old, target := ch.SourcePath, ch.TargetPath

		displayOld := old
		if ch.IsDir {
			displayOld = slash(old)
		}

		switch {
		case ch.Status == status.Unchanged && !duplicates[target]:
			p.unchanged = append(p.unchanged, displayOld)
			continue
		case ch.Status == status.Ignored:
			p.ignored = append(p.ignored, displayOld)
			continue
		}

		src, dst := filepath.Dir(old), filepath.Dir(target)
		p.moving = p.moving || src != dst
		reason := reasonFor(ch, duplicates[target])

		p.files = append(p.files, plannedFile{old, target, reason})
		if reason != "" {
			if ch.IsDir {
				p.conflictDirs++

				if target != "" {
					target = slash(target)
				}
			}

			p.addProblem(problems, displayOld, target, reason)

			continue
		}

		p.ready++
		if ch.IsDir {
			p.readyDirs++
			renamedDirs[old] = true
		}

		if src != dst {
			if outgoing[src] == 0 {
				moved = append(moved, src)
			}

			outgoing[src]++
		}

		g := groups[dst]
		if g == nil {
			_, exists := disk[dst]
			g = &folder{path: dst, newDir: !exists}
			groups[dst] = g
			p.folders = append(p.folders, g)
		}

		p.addRow(g, rows, ch, pair)
	}

	occupied := p.finishFolders(disk, limit)
	for _, dir := range moved {
		if occupied[dir] || renamedDirs[dir] || outgoing[dir] != disk[dir] {
			continue
		}

		if clean && dir != "." {
			p.remove = append(p.remove, slash(dir))
		} else {
			p.empty = append(p.empty, slash(dir))
		}
	}

	return p
}

func (p *previewPlan) addProblem(groups map[[2]string]*problem, old, target, reason string) {
	p.conflicts++
	key := [2]string{target, reason}

	g := groups[key]
	if g == nil {
		g = &problem{target: target, reason: reason}
		groups[key] = g
		p.problems = append(p.problems, g)
	}

	g.sources = append(g.sources, old)
}

func (p *previewPlan) addRow(g *folder, rows map[pairKey]*row, ch *file.Change, pair bool) {
	old, target := ch.SourcePath, ch.TargetPath

	r := &row{isDir: ch.IsDir, overwrite: ch.WillOverwrite || ch.Status == status.Overwriting}

	if ch.OriginalTargetPath != nil && *ch.OriginalTargetPath != target {
		original := *ch.OriginalTargetPath
		if filepath.Dir(original) == g.path && original != "" {
			original = filepath.Base(original)
		}

		if original == "" || original == "." {
			original = localize.T("preview.empty")
		} else if ch.IsDir {
			original = slash(original)
		}

		r.originalTarget = original
	}

	ext := filepath.Ext(old)
	if pair && !ch.IsDir && len(ext) > 1 && ext == filepath.Ext(target) &&
		ext != filepath.Base(old) &&
		ext != filepath.Base(target) {
		old, target = pathutil.StripExtension(old), pathutil.StripExtension(target)

		key := pairKey{old: old, target: target, state: ch.Status.ID}
		if r.originalTarget != "" {
			key.original = strings.TrimSuffix(r.originalTarget, ext)
		}

		extension := strings.TrimPrefix(ext, ".")
		if prev := rows[key]; prev != nil {
			prev.extensions += " " + extension

			prev.originalTarget = key.original
			if p.pairExample == "" {
				p.pairExample = prev.extensions
			}

			p.extWidth = max(p.extWidth, runewidth.StringWidth(safe(prev.extensions)))

			return
		}

		rows[key] = r
		r.extensions = extension
		p.extWidth = max(p.extWidth, runewidth.StringWidth(safe(extension)))
	}

	r.name, r.old = filepath.Base(target), filepath.Base(old)

	if r.isDir {
		r.old, r.name = slash(r.old), slash(r.name)
	}

	if src := filepath.Dir(old); src != g.path {
		r.source = slash(src)
	}

	g.rows = append(g.rows, r)
	p.sourceWidth = max(p.sourceWidth, runewidth.StringWidth(safe(r.source+r.old)))
	p.nameWidth = max(p.nameWidth, runewidth.StringWidth(safe(r.name)))
}

func slash(dir string) string {
	return strings.TrimSuffix(filepath.ToSlash(dir), "/") + "/"
}

func (p *previewPlan) finishFolders(disk foldersOnDisk, limit int) map[string]bool {
	occupied := map[string]bool{}

	for _, g := range p.folders {
		if limit > 0 && len(g.rows) > limit {
			g.more = len(g.rows) - limit
			g.rows = g.rows[:limit]
		}

		for dir := g.path; !occupied[dir]; dir = filepath.Dir(dir) {
			occupied[dir] = true
			if _, ok := disk[dir]; ok || dir == filepath.Dir(dir) {
				break
			}

			p.created++
		}
	}

	if p.moving && len(p.folders) > 1 {
		// Compare parents so even a destination that contains another retains its header.
		root := filepath.Dir(p.folders[0].path)
		for _, g := range p.folders {
			if g.path == filepath.Dir(g.path) {
				return occupied
			}

			for root != "." && !strings.HasPrefix(slash(filepath.Dir(g.path)), slash(root)) {
				if root == filepath.Dir(root) {
					return occupied
				}

				root = filepath.Dir(root)
			}
		}

		if root != "." && root != ".." {
			p.root = root
		}
	}

	return occupied
}
