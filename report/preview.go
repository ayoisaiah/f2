package report

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gookit/color"
	"github.com/mattn/go-runewidth"
	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/term"

	"github.com/ayoisaiah/f2/v2/internal/config"
	"github.com/ayoisaiah/f2/v2/internal/file"
	"github.com/ayoisaiah/f2/v2/internal/localize"
)

const (
	defaultWidth  = 120
	wideCharWidth = 2
	tagGap        = 2
	largeRun      = 50
	rowLimit      = 3
	name          = "ffffff"
	body          = "bdbdc0"
	context       = "939396"
	arrow         = "78787b"
	tree          = "505053"
	folderColor   = "folder"
	green         = "48b78c"
	warning       = "ffe54f"
	banner        = "261f15"
	purple        = "a78bfa"
	blue          = "79b8ff"
	cyan          = "55c9d8"
	red           = "ff5e62"
)

type terminal struct {
	io.Writer
	width int
	level color.Level
	ascii bool
}

func preview(conf *config.Config, changes file.Changes) {
	limit := 0
	if len(changes) > largeRun && !conf.NoTruncate && !conf.PipeOutput {
		limit = rowLimit
	}

	p := buildPlan(
		changes,
		inspectFolders(changes),
		conf.Pair,
		conf.Clean && !conf.Revert,
		limit,
	)
	if conf.PipeOutput {
		for _, f := range p.files {
			state := "ok"
			if f.reason != "" {
				state = "conflict: " + f.reason
			}

			fmt.Fprintf(
				conf.Stdout,
				"%s\t%s\t%s\n",
				safe(f.old),
				safe(f.target),
				safe(state),
			)
		}

		fmt.Fprintln(conf.Stderr, p.summary(terminal{}, false))

		return
	}

	t := terminal{Writer: conf.Stdout, width: defaultWidth}
	if !conf.NoColor {
		// PTerm forces truecolor globally, so check the actual terminal once per run.
		t.level = color.DetectColorLevel()
	}

	if out, ok := conf.Stdout.(*os.File); ok {
		if w, _, err := term.GetSize(int(out.Fd())); err == nil && w > 0 {
			t.width = w
		}
	}

	locale := cmp.Or(
		os.Getenv("LC_ALL"),
		os.Getenv("LC_CTYPE"),
		os.Getenv("LANG"),
	)
	t.ascii = !strings.Contains(
		strings.ReplaceAll(strings.ToLower(locale), "-", ""),
		"utf8",
	)
	t.render(p)
}

func safe(s string) string {
	var b strings.Builder

	start := 0

	for i, r := range s {
		if !unicode.IsControl(r) {
			continue
		}

		b.WriteString(s[start:i])

		if r == '\x1b' {
			b.WriteString(`\e`)
		} else {
			quoted := strconv.QuoteRune(r)
			b.WriteString(quoted[1 : len(quoted)-1])
		}

		start = i + utf8.RuneLen(r)
	}

	if start == 0 {
		return s
	}

	b.WriteString(s[start:])

	return b.String()
}

func (t terminal) paint(role, s string) string {
	if t.level < color.Level256 {
		return s
	}

	code := func(hex string, bg bool) string {
		c := color.Hex(hex, bg)
		if t.level == color.LevelRgb {
			return c.String()
		}

		return c.C256().String()
	}

	var style string

	switch role {
	case banner:
		s = " " + s + " "
		style = "1;" + code(banner, false) + ";" + code(warning, true)
	case folderColor:
		style = "1;" + code(purple, false)
	default:
		style = code(role, false)
	}

	return color.RenderString(style, s)
}

func count(n int, noun string) string {
	return localize.TWithOpts(&i18n.LocalizeConfig{
		MessageID:   "preview." + noun,
		PluralCount: n,
	})
}

func itemCount(total, dirs int) string {
	if dirs == 0 {
		return count(total, "file")
	}

	if total == dirs {
		return count(dirs, "folder")
	}

	return count(total-dirs, "file") + ", " + count(dirs, "folder")
}

func (t terminal) render(p *previewPlan) {
	t.list(p)
	t.notes(p.unchanged, localize.T("preview.unchanged"), "= "+localize.T("status.unchanged"))
	t.notes(p.ignored, localize.T("preview.ignored"), "")

	fmt.Fprintln(
		t,
		t.paint(tree, strings.Repeat("─", min(defaultWidth, t.width))),
	)
	fmt.Fprintln(t, p.summary(t, true))

	if len(p.empty) > 0 {
		line := fmt.Sprintf(
			localize.T("preview.empty_folders"),
			count(len(p.empty), "folder"),
			safe(strings.Join(p.empty, " · ")),
		)
		fmt.Fprintln(t, t.paint(warning, "!"), t.paint(body, line))
	}

	if len(p.remove) > 0 {
		line := fmt.Sprintf(
			localize.T("preview.remove"),
			count(len(p.remove), "folder"),
			safe(strings.Join(p.remove, " · ")),
		)
		fmt.Fprintln(t, t.paint(warning, "−"), t.paint(body, line))
	}

	if p.pairExample != "" {
		line := fmt.Sprintf(localize.T("preview.pair"), safe(p.pairExample))
		fmt.Fprintln(t, t.paint(context, line))
	}
}

func (t terminal) notes(paths []string, label, tag string) {
	const maxNames = 5

	if len(paths) == 0 {
		return
	}

	if tag != "" && len(paths) <= maxNames {
		width := t.width - tagGap - runewidth.StringWidth(tag)
		for _, path := range paths {
			text := shorten(safe(path), width)
			fmt.Fprintln(
				t,
				t.paint(
					context,
					text,
				)+t.tag(
					runewidth.StringWidth(text),
					context,
					tag,
				),
			)
		}

		return
	}

	line := fmt.Sprintf(label, len(paths))
	if len(paths) <= maxNames {
		line += ": " + safe(strings.Join(paths, " · "))
	}

	fmt.Fprintln(t, t.paint(context, line))
}

func (p *previewPlan) summary(t terminal, interactive bool) string {
	ready, mark, sep := "", "", "  "
	readyDirs, conflictDirs := 0, 0

	if interactive {
		ready, mark, sep = "✓ ", "✕ ", t.paint(context, " · ")
		readyDirs, conflictDirs = p.readyDirs, p.conflictDirs
	}

	line := t.paint(
		green,
		ready+fmt.Sprintf(localize.T("preview.ready"), itemCount(p.ready, readyDirs)),
	)
	if p.conflicts == 0 {
		line += sep + t.paint(context, localize.T("preview.none"))
	} else {
		line += sep + t.paint(
			red,
			mark+fmt.Sprintf(localize.T("preview.conflicting"), itemCount(p.conflicts, conflictDirs)),
		)
	}

	if p.created > 0 {
		line += sep + t.paint(
			body,
			fmt.Sprintf(localize.T("preview.created"), count(p.created, "folder")),
		)
	}

	if interactive {
		hint, flag := "preview.apply", "-x/--exec"
		if p.conflicts > 0 {
			hint, flag = "preview.instructions", "-F"
		}

		line += sep + fmt.Sprintf(t.paint(context, localize.T(hint)), t.paint(name, flag))
	}

	return t.paint(banner, strings.ToUpper(localize.T("report.dry_run"))) + sep + line
}

func displayDir(dir string) string {
	if !filepath.IsAbs(dir) && dir != "." && dir != ".." &&
		!strings.HasPrefix(slash(dir), "../") {
		return "./" + slash(dir)
	}

	return slash(dir)
}

func (t terminal) list(p *previewPlan) {
	if p.root != "" {
		fmt.Fprintln(t, t.paint(folderColor, safe(displayDir(p.root))))
	}

	for i, g := range p.folders {
		indent, branch := "   ", ""

		dir := displayDir(g.path)
		switch {
		case p.root != "":
			dir = strings.TrimPrefix(slash(g.path), slash(p.root))

			branch, indent = "├─ ", "│    "
			if t.ascii {
				branch, indent = "|- ", "|    "
			}

			if i == len(p.folders)-1 {
				branch, indent = "└─ ", "     "
				if t.ascii {
					branch = "`- "
				}
			}
		case !p.moving && g.path == "." && len(p.folders) == 1:
			dir, indent = "", ""
		}

		if i > 0 && p.root == "" {
			fmt.Fprintln(t)
		}

		if dir != "" {
			header := t.paint(tree, branch) + t.paint(folderColor, safe(dir))

			if g.newDir {
				header += t.tag(
					runewidth.StringWidth(branch+safe(dir)),
					green,
					"+ "+localize.T("preview.new_folder"),
				)
			}

			fmt.Fprintln(t, header)
		}

		for _, r := range g.rows {
			t.printRow(p, indent, r)
		}

		if g.more > 0 {
			fmt.Fprintln(
				t,
				t.paint(
					tree,
					indent,
				)+t.paint(
					context,
					fmt.Sprintf(localize.T("preview.more"), g.more),
				),
			)
		}

		for _, r := range g.conflicts {
			t.printRow(p, indent, r)
		}
	}
}

func (t terminal) tag(used int, role, label string) string {
	pad := min(t.width, defaultWidth) - used - runewidth.StringWidth(label)
	return strings.Repeat(" ", max(tagGap, pad)) + t.paint(role, label)
}

func (t terminal) printRow(p *previewPlan, indent string, r *row) {
	const separator = "  → "

	width := runewidth.StringWidth(indent + separator)

	extensions := ""
	if p.extWidth > 0 {
		extensions = "  " + t.paint(
			purple,
			runewidth.FillRight(safe(r.extensions), p.extWidth),
		)
		width += 2 + p.extWidth
	}

	target, colorRole := safe(r.name), name
	available := t.width - width - p.nameWidth

	var label, role string

	switch {
	case r.conflict != "":
		available = min(defaultWidth, t.width) - width
		label, role = "✕ "+safe(r.conflict), red
		half := (available - tagGap - runewidth.StringWidth(label)) / 2
		available -= min(half, runewidth.StringWidth(target))
	case r.overwrite:
		label, role = "! "+localize.T("preview.overwrite"), warning
	case r.originalTarget != "":
		format := "~ " + localize.T("preview.auto_fixed")

		room := available - tagGap - runewidth.StringWidth(fmt.Sprintf(format, ""))
		half := room / 2
		nameRoom := room - min(half, p.sourceWidth)
		label, role = fmt.Sprintf(format, shorten(safe(r.originalTarget), nameRoom)), cyan
	case r.isDir:
		label, role = "~ "+localize.T("preview.renamed_folder"), blue
	}

	if label != "" {
		available -= tagGap + runewidth.StringWidth(label)
	}

	src, old := safe(r.source), safe(r.old)
	sourceWidth := max(1, min(p.sourceWidth, available))

	short := shorten(src+old, sourceWidth)
	if strings.HasSuffix(short, old) {
		src = strings.TrimSuffix(short, old)
	} else {
		src, old = "", short
	}

	padding := strings.Repeat(
		" ",
		max(0, sourceWidth-runewidth.StringWidth(short)),
	)
	left := t.paint(tree, indent) + t.paint(context, src) + t.paint(body, old)

	prefix := left + padding + extensions + t.paint(arrow, separator)

	var continuation []string

	column := width + sourceWidth
	if r.conflict != "" {
		room := min(t.width, defaultWidth) - column - tagGap - runewidth.StringWidth(label)

		colorRole = red

		if r.showFullName && runewidth.StringWidth(target) > room {
			if room < wideCharWidth {
				// Leave space for a wide character when the tag fills the first line.
				continuation = wrapName(target, t.width-column)
				target = ""
			} else {
				lines := wrapName(target, room)
				target, continuation = lines[0], lines[1:]
			}
		} else {
			target = shorten(target, room)
		}
	}

	right := t.paint(colorRole, target)
	if label != "" {
		used := column + runewidth.StringWidth(target)
		right += t.tag(used, role, label)
	}

	fmt.Fprintln(t, prefix+right)

	if len(continuation) > 0 {
		pad := strings.Repeat(" ", column-runewidth.StringWidth(indent))
		for _, line := range continuation {
			fmt.Fprintln(t, t.paint(tree, indent)+pad+t.paint(red, line))
		}
	}
}

func wrapName(s string, width int) []string {
	var lines []string

	for s != "" {
		line := runewidth.Truncate(s, max(wideCharWidth, width), "")
		if len(line) < len(s) {
			if i := strings.LastIndexAny(line, "-_ "); i >= 0 {
				line = line[:i+1]
			}
		}

		lines = append(lines, line)
		s = s[len(line):]
	}

	return lines
}

func shorten(s string, width int) string {
	n := runewidth.StringWidth(s)
	if n <= width {
		return s
	}

	if width <= 1 {
		return "…"
	}

	left := (width - 1) / 2

	return runewidth.Truncate(
		s,
		left,
		"",
	) + runewidth.TruncateLeft(
		s,
		n-(width-left-1),
		"…",
	)
}
