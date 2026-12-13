package fm

import (
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lixenwraith/color"
	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/tui"
)

// th is fm's one palette, in true color
var th = struct {
	bg, fg, dim, panel        color.RGB
	border, active            color.RGB // a pane's border, and the border of the one with the keys
	title, titleIdle          color.RGB // a pane's path on its border, with the keys and without
	accent                    color.RGB
	cursor, cursorIdle        color.RGB // the cursor's row in the pane with the keys and in the other
	selFg, selBg              color.RGB
	dir, link, exec           color.RGB
	bar, keyNum, keyFg, keyBg color.RGB // the F-key bar
	status                    color.RGB
	green, red, yellow        color.RGB
	orange                    color.RGB
	ageKeys, ageIdle          [2]color.RGB // a date's color from the newest to the oldest, with the keys and without
}{
	bg: color.RGB{R: 26, G: 27, B: 38}, fg: color.RGB{R: 192, G: 202, B: 245},
	dim: color.RGB{R: 112, G: 122, B: 168}, panel: color.RGB{R: 31, G: 33, B: 48},
	border: color.RGB{R: 88, G: 98, B: 142}, active: color.RGB{R: 42, G: 195, B: 222},
	title: color.RGB{R: 226, G: 232, B: 255}, titleIdle: color.RGB{R: 150, G: 160, B: 200},
	accent: color.RGB{R: 122, G: 162, B: 247},
	cursor: color.RGB{R: 52, G: 59, B: 98}, cursorIdle: color.RGB{R: 38, G: 41, B: 60},
	selFg: color.RGB{R: 222, G: 176, B: 255}, selBg: color.RGB{R: 50, G: 38, B: 72},
	dir: color.RGB{R: 122, G: 162, B: 247}, link: color.RGB{R: 125, G: 207, B: 255},
	exec: color.RGB{R: 158, G: 206, B: 106},
	bar:  color.RGB{R: 22, G: 22, B: 30}, keyNum: color.RGB{R: 192, G: 202, B: 245},
	keyFg: color.RGB{R: 16, G: 18, B: 26}, keyBg: color.RGB{R: 96, G: 178, B: 190},
	status: color.RGB{R: 31, G: 32, B: 46},
	green:  color.RGB{R: 158, G: 230, B: 120}, red: color.RGB{R: 247, G: 118, B: 142},
	yellow: color.RGB{R: 240, G: 210, B: 110}, orange: color.RGB{R: 255, G: 158, B: 100},
	ageKeys: [2]color.RGB{{R: 170, G: 242, B: 130}, {R: 58, G: 102, B: 64}},
	ageIdle: [2]color.RGB{{R: 130, G: 182, B: 255}, {R: 58, G: 76, B: 122}},
}

// unitFg colors a size's unit by its magnitude
var unitFg = map[byte]color.RGB{'K': th.yellow, 'M': th.orange, 'G': th.red, 'T': th.red, 'P': th.red, 'E': th.red}

// The formats of a date: in a row, in a narrow row, and in full
const (
	stamp     = "06 01 02 15:04"
	stampDay  = "06 01 02"
	stampLong = "2006 01 02 15:04:05"
)

// mark is how a row shows what an operation in hand does to it, as a diff shows
// a line: green comes, red goes, yellow replaces or merges, orange is renamed
type mark uint8

const (
	markNone     mark = iota
	markAdd           // new in the target
	markReplaced      // the target's entry a file replaces
	markIncoming      // the file that replaces it
	markMerge         // a directory merging into the target's
	markSkip          // a conflict, left out
	markGone          // leaving its pane, moved
	markDelete        // deleted
	markRename        // being renamed
	markNew           // a directory being made
	markCount
)

// marks holds each mark's sign, its two leading cells, "" for the transfer's
// arrows, and its colors
var marks = [markCount]struct {
	sign   string
	fg, bg color.RGB
}{
	markAdd:      {"", th.green, color.RGB{R: 26, G: 56, B: 32}},
	markReplaced: {"--", th.red, color.RGB{R: 68, G: 28, B: 36}},
	markIncoming: {"", th.yellow, color.RGB{R: 60, G: 54, B: 22}},
	markMerge:    {"", th.yellow, color.RGB{R: 60, G: 54, B: 22}},
	markSkip:     {"!!", th.red, color.RGB{R: 68, G: 28, B: 36}},
	markGone:     {"", th.red, color.RGB{R: 68, G: 28, B: 36}},
	markDelete:   {"--", th.red, color.RGB{R: 68, G: 28, B: 36}},
	markRename:   {"==", th.orange, color.RGB{R: 72, G: 44, B: 22}},
	markNew:      {"++", th.green, color.RGB{R: 26, G: 56, B: 32}},
}

// arrows is a transfer's sign, pointing the way its entries travel
func (pl *plan) arrows() string {
	if pl.to < pl.from {
		return "<<"
	}
	return ">>"
}

// focus is the pane the keys go to: the editor's, the viewer's while it has
// them, else the active one
func (a *app) focus() int {
	switch {
	case a.edit != nil:
		return a.edit.pane
	case a.view != nil && a.view.focused:
		return a.view.pane
	}
	return a.active
}

func (a *app) draw() {
	w, h := a.w, a.h
	if len(a.cells) != w*h {
		a.cells = make([]terminal.Cell, w*h)
	}
	root := tui.NewRegion(a.cells, w, 0, 0, w, h)
	root.Fill(th.bg)
	if w < 40 || h < 8 {
		root.TextCenter(h/2, "fm needs 40x8", th.fg, th.bg, terminal.AttrBold)
		return
	}
	body, rest := tui.SplitVFixed(root, h-2)
	status, keys := tui.SplitVFixed(rest, 1)
	for i, r := range tui.SplitH(body, 0.5, 0.5) {
		switch {
		case a.edit != nil && a.edit.pane == i:
			a.drawEditor(r)
		case a.view != nil && a.view.pane == i:
			a.drawViewer(r)
		default:
			a.drawPane(r, i)
		}
	}
	if a.view != nil && a.view.focused {
		a.drawViewStatus(status)
	} else {
		a.drawStatus(status)
	}
	a.drawKeys(keys)
	if a.help != nil {
		a.drawHelp(root)
	}
	if a.toast.Visible {
		body.Toast(a.toast.Opts)
	}
}

func (a *app) drawPane(r tui.Region, i int) {
	p := a.panes[i]
	border, title := th.border, th.titleIdle
	if i == a.focus() {
		border, title = th.active, th.title
	}
	target := a.preview != nil && a.preview.op != opDelete && a.preview.to == i
	if target {
		border = th.yellow
	}
	shown := tui.TruncateLeft(p.dir, max(1, r.W-16))
	inner := r.Pane(tui.PaneOpts{Title: shown, Border: tui.LineRounded, BorderFg: border, TitleFg: title, Bg: th.bg})
	a.geom.box[i], a.geom.title[i], a.geom.path[i] = r, r.Sub(3, 0, tui.RuneLen(shown), 1), shown
	if inner.W < 8 || inner.H < 2 {
		return
	}
	tag := " " + sorts[p.sort].label + " "
	if p.hidden {
		tag = " ." + tag[1:]
	}
	r.Text(r.W-2-tui.RuneLen(tag), 0, tag, title, th.bg, terminal.AttrNone)
	foot := 1
	if inner.H >= 8 {
		foot = 2 // a row for the graphs
	}
	list := inner.Sub(0, 0, inner.W-1, inner.H-foot)
	bar := inner.Sub(inner.W-1, 0, 1, inner.H-foot)
	a.geom.list[i], a.geom.bar[i] = list, bar
	items, cursor, field := a.rows(i, list.W-2) // the icon's cell before, a cell of gutter after
	off := max(0, len(items)-list.H)            // a target shows its end, where the plan's rows are
	if !target {
		p.scroll.SetVisible(list.H)
		p.scroll.SetTotal(len(items))
		p.scroll.EnsureVisible(cursor)
		off = p.scroll.Offset
	}
	cursorBg := th.cursorIdle
	if i == a.focus() {
		cursorBg = th.cursor
	}
	list.List(items, cursor, off, tui.ListOpts{CursorBg: cursorBg, DefaultBg: th.bg, IconWidth: 1})
	bar.ScrollBarStyled(0, off, list.H, len(items), tui.ScrollBarOpts{ThumbFg: border, TrackFg: th.border, HideIdle: true})
	if y := field - off; field >= 0 && y < list.H {
		st := tui.DefaultTextFieldStyle()
		mk := marks[markNew]
		if a.field.name != "" {
			mk = marks[markRename]
		}
		st.TextFg, st.TextBg, st.CursorFg, st.CursorBg = mk.fg, mk.bg, mk.bg, mk.fg
		list.Sub(4, y, list.W-5, 1).TextField(a.field.tf, tui.TextFieldOpts{Border: tui.LineNone, Focused: true,
			Style: st, Placeholder: "name"})
	}
	a.drawFoot(inner.Sub(0, inner.H-foot, inner.W, foot), i)
}

// ages spreads a pane's dates over a ramp of colors by the log of their age, so
// the newest is brightest, and one file far older than the rest does not crowd
// them into one shade
type ages struct {
	now      time.Time
	lo, span float64 // the log of the least age, and the logs' span
	ramp     [2]color.RGB
	n        int // the dates spread
}

func logAge(now, t time.Time) float64 { return math.Log(max(now.Sub(t).Seconds(), 1)) }

// agesOf spreads the dates of es, in the ramp of the pane with the keys or of
// the other
func agesOf(es []entry, now time.Time, focused bool) ages {
	g := ages{now: now, ramp: th.ageIdle, lo: math.Inf(1)}
	if focused {
		g.ramp = th.ageKeys
	}
	hi := math.Inf(-1)
	for _, e := range es {
		if e.name != up && !e.mtime.IsZero() {
			l := logAge(now, e.mtime)
			g.lo, hi, g.n = min(g.lo, l), max(hi, l), g.n+1
		}
	}
	g.span = hi - g.lo
	return g
}

// at is the color at f along the ramp, 0 the newest's and 1 the oldest's
func (g ages) at(f float64) color.RGB { return g.ramp[0].Lerp(g.ramp[1], max(0, min(1, f))) }

// of is t's color
func (g ages) of(t time.Time) color.RGB {
	if g.span <= 0 {
		return g.ramp[0]
	}
	return g.at((logAge(g.now, t) - g.lo) / g.span)
}

// rows lays pane i out for the list, w cells wide: its entries, marked by what
// an operation in hand does to them, or, as a transfer's target, the entries it
// leaves as they are with the plan's rows after them. cursor and field are rows,
// -1 for none.
func (a *app) rows(i, w int) (items []tui.ListItem, cursor, field int) {
	p, pl := a.panes[i], a.preview
	g := agesOf(p.entries, time.Now(), i == a.focus())
	if pl != nil && pl.op != opDelete && pl.to == i {
		return a.targetRows(pl, w, g), -1, -1
	}
	planned := map[string]bool{}
	if pl != nil && pl.from == i {
		for _, it := range pl.items {
			planned[it.name] = true
		}
	}
	cursor, field = p.cursor(), -1
	items = make([]tui.ListItem, 0, len(p.entries)+1)
	for k, e := range p.entries {
		m := markNone
		switch {
		case planned[e.name] && pl.op == opDelete:
			m = markDelete
		case planned[e.name] && pl.op == opMove:
			m = markGone
		case a.field != nil && a.field.pane == i && a.field.name == e.name:
			m, field = markRename, k
		}
		items = append(items, row(e, m, p.sel[e.name], pl, w, g))
	}
	if f := a.field; f != nil && f.pane == i && f.name == "" {
		at := 0
		if len(p.entries) > 0 && p.entries[0].name == up {
			at = 1
		}
		items = slices.Insert(items, at, row(entry{dir: true}, markNew, false, nil, w, g))
		cursor, field = at, at
	}
	return items, cursor, field
}

// targetRows are a transfer's target: the entries the plan leaves as they are,
// then each one it brings, a replaced one red above its yellow successor
func (a *app) targetRows(pl *plan, w int, g ages) []tui.ListItem {
	touched := map[string]bool{}
	for _, it := range pl.items {
		if it.old.name != "" {
			touched[it.name] = true
		}
	}
	var items []tui.ListItem
	for _, e := range a.panes[pl.to].entries {
		if !touched[e.name] {
			items = append(items, row(e, markNone, false, nil, w, g))
		}
	}
	for _, it := range pl.items {
		switch it.change {
		case changeAdd:
			items = append(items, row(it.entry, markAdd, false, pl, w, g))
		case changeReplace:
			items = append(items, row(it.old, markReplaced, false, pl, w, g), row(it.entry, markIncoming, false, pl, w, g))
		case changeMerge:
			items = append(items, row(it.entry, markMerge, false, pl, w, g))
		default:
			items = append(items, row(it.entry, markSkip, false, pl, w, g))
		}
	}
	return items
}

// row is an entry's list item w cells wide: its sign, its name and, as room
// allows, its size, its unit colored, and its date, colored by its age; a
// directory's size is left blank. A mark of the preview colors the row whole.
func row(e entry, m mark, selected bool, pl *plan, w int, g ages) tui.ListItem {
	sign := "  "
	if m != markNone {
		if sign = marks[m].sign; sign == "" {
			sign = pl.arrows()
		}
	}
	nameW, sized, format := w-3, false, "" // the sign and a space before the name
	switch {
	case w >= 31:
		nameW, sized, format = w-9-len(stamp), true, stamp // a space, the size, a space and the date after
	case w >= 25:
		nameW, sized, format = w-9-len(stampDay), true, stampDay
	case w >= 15:
		nameW, sized = w-8, true
	}
	name := tui.Style{Fg: th.fg}
	switch {
	case e.name == up || e.dir:
		name = tui.Style{Fg: th.dir, Attr: terminal.AttrBold}
	case e.link:
		name = tui.Style{Fg: th.link, Attr: terminal.AttrItalic}
	case e.mode&0o111 != 0:
		name.Fg = th.exec
	}
	if strings.HasPrefix(e.name, ".") && e.name != up {
		name.Attr |= terminal.AttrDim
	}
	if selected {
		name = tui.Style{Fg: th.selFg, Attr: terminal.AttrBold}
	}
	spans := []tui.Span{{Text: sign + " "}, {Text: tui.PadRight(tui.Truncate(e.name+suffix(e), max(nameW, 1)), nameW), Style: name}}
	if sized {
		spans = append(spans, tui.Span{Text: " "})
		if e.dir || e.name == up {
			spans = append(spans, tui.Span{Text: "    "})
		} else {
			spans = append(spans, sizeSpans(e.size, 4, tui.Style{Fg: th.fg})...)
		}
	}
	if format != "" {
		d := strings.Repeat(" ", len(format))
		if !e.mtime.IsZero() {
			d = e.mtime.Format(format)
		}
		spans = append(spans, tui.Span{Text: " " + d, Style: tui.Style{Fg: g.of(e.mtime)}})
	}
	it := tui.ListItem{Spans: spans}
	if selected {
		it.Icon, it.IconFg, it.Bg = '*', th.selFg, th.selBg
	}
	if m != markNone {
		it.Bg, it.IconFg = marks[m].bg, marks[m].fg
		for k := range spans {
			spans[k].Style = tui.Style{Fg: marks[m].fg, Attr: terminal.AttrBold}
		}
	}
	return it
}

// sizeSpans is a size w cells wide, right aligned, its number in st and its
// unit in the unit's color
func sizeSpans(n int64, w int, st tui.Style) []tui.Span {
	s := human(n)
	num, unit := s, ""
	if c := s[len(s)-1]; c > '9' {
		num, unit = s[:len(s)-1], s[len(s)-1:]
	}
	spans := []tui.Span{{Text: tui.PadLeft(num, w-len(unit)), Style: st}}
	if unit != "" {
		spans = append(spans, tui.Span{Text: unit, Style: tui.Style{Fg: unitFg[unit[0]], Attr: st.Attr}})
	}
	return spans
}

// suffix marks a name's kind as ls -F does
func suffix(e entry) string {
	switch {
	case e.name == up:
		return ""
	case e.link:
		return "@"
	case e.dir:
		return "/"
	case e.mode&0o111 != 0:
		return "*"
	}
	return ""
}

// drawFoot sums pane i up on its last rows: as a target, what the plan does to
// it; else its counts, its files' size, the selection's and the room left. A
// second row, where there is one, graphs how its sizes and its ages spread.
func (a *app) drawFoot(r tui.Region, i int) {
	p := a.panes[i]
	opts := tui.BarOpts{Bg: th.bg, Align: tui.BarAlignLeft, Separator: "  ", Padding: 1}
	dim, val := tui.Style{Fg: th.dim}, tui.Style{Fg: th.fg, Attr: terminal.AttrBold}
	free := tui.BarSection{Label: "free ", LabelStyle: dim, Spans: sizeSpans(int64(p.free), 0, tui.Style{Fg: th.fg}), Priority: 0}
	if pl := a.preview; pl != nil && pl.op != opDelete && pl.to == i {
		n := pl.count()
		r.StatusBar(0, []tui.BarSection{
			{Label: "new ", Value: strconv.Itoa(n[changeAdd]), LabelStyle: dim, ValueStyle: tui.Style{Fg: th.green, Attr: terminal.AttrBold}},
			{Label: "replaced ", Value: strconv.Itoa(n[changeReplace]), LabelStyle: dim, ValueStyle: tui.Style{Fg: th.yellow, Attr: terminal.AttrBold}},
			{Label: "merged ", Value: strconv.Itoa(n[changeMerge]), LabelStyle: dim, ValueStyle: tui.Style{Fg: th.yellow, Attr: terminal.AttrBold}},
			{Label: "left out ", Value: strconv.Itoa(n[changeConflict] + n[changeInside]), LabelStyle: dim, ValueStyle: tui.Style{Fg: th.red, Attr: terminal.AttrBold}},
			free,
		}, opts)
	} else {
		sections := []tui.BarSection{
			{Spans: []tui.Span{{Text: strconv.Itoa(p.dirs), Style: tui.Style{Fg: th.dir, Attr: terminal.AttrBold}}, {Text: noun(p.dirs, " dir", " dirs") + "  ", Style: dim},
				{Text: strconv.Itoa(p.files), Style: val}, {Text: noun(p.files, " file", " files"), Style: dim}}, Priority: 2},
			{Spans: sizeSpans(p.bytes, 0, val), Priority: 3},
		}
		if n, size := p.selected(); n > 0 {
			sel := tui.Style{Fg: th.selFg, Attr: terminal.AttrBold}
			sections = append(sections, tui.BarSection{Label: "sel ", LabelStyle: tui.Style{Fg: th.selFg},
				Spans: append([]tui.Span{{Text: strconv.Itoa(n) + ", ", Style: sel}}, sizeSpans(size, 0, sel)...), Priority: 4})
		}
		r.StatusBar(0, append(sections, free), opts)
	}
	if r.H > 1 {
		a.drawGraphs(r.Sub(1, 1, r.W-2, 1), p, agesOf(p.entries, time.Now(), i == a.focus()))
	}
}

// drawGraphs graphs on r how p's file sizes and its entries' ages spread, each
// on a log scale from its least to its most, which it names at its ends; a
// bar's height is the log of its bin's count, so a lone file shows, and an
// empty bin is blank. Narrow, it graphs the sizes alone.
func (a *app) drawGraphs(r tui.Region, p *pane, g ages) {
	w := r.W
	if w >= 44 {
		w = (r.W - 2) / 2
		a.drawAges(r.Sub(w+2, 0, r.W-w-2, 1), p, g)
	}
	a.drawSizes(r.Sub(0, 0, w, 1), p)
}

// bins counts xs into n bins between their least and their most, and reports
// the bounds; equal values fill the first bin
func bins(xs []float64, n int) (counts []float64, lo, hi float64) {
	counts, lo, hi = make([]float64, n), math.Inf(1), math.Inf(-1)
	for _, x := range xs {
		lo, hi = min(lo, x), max(hi, x)
	}
	for _, x := range xs {
		k := 0
		if hi > lo {
			k = min(int((x-lo)/(hi-lo)*float64(n)), n-1)
		}
		counts[k]++
	}
	top := math.Log1p(slices.Max(counts))
	for k, c := range counts {
		counts[k] = math.Log1p(c) / top
	}
	return counts, lo, hi
}

// graph draws a bar a bin in r from x, each in the color its bin's middle
// gives, and returns the column after
func graph(r tui.Region, x int, counts []float64, fg func(mid float64) color.RGB) int {
	for k, c := range counts {
		r.Sparkline(x+k, 0, 1, []float64{c}, tui.SparklineOpts{Max: 1, Gaps: true,
			Style: tui.Style{Fg: fg((float64(k) + 0.5) / float64(len(counts)))}})
	}
	return x + len(counts)
}

// drawSizes graphs the files' sizes by the log of their size
func (a *app) drawSizes(r tui.Region, p *pane) {
	var xs []float64
	for _, e := range p.entries {
		if !e.dir && e.name != up {
			xs = append(xs, math.Log2(float64(e.size)+1))
		}
	}
	x, n := 5, r.W-15 // the label, and the bars between the ends' sizes
	if len(xs) == 0 || n < 4 {
		return
	}
	r.Text(0, 0, "size", th.dim, th.bg, terminal.AttrNone)
	counts, lo, hi := bins(xs, n)
	size := func(l float64) int64 { return int64(math.Round(math.Exp2(l) - 1)) }
	x = r.Spans(x, 0, sizeSpans(size(lo), 4, tui.Style{Fg: th.fg}))
	x = graph(r, x+1, counts, func(mid float64) color.RGB {
		s := human(size(lo + mid*(hi-lo)))
		if c, ok := unitFg[s[len(s)-1]]; ok {
			return c
		}
		return th.fg
	})
	r.Spans(x+1, 0, sizeSpans(size(hi), 4, tui.Style{Fg: th.fg}))
}

// drawAges graphs the entries' dates by the log of their age, the newest
// left, in the colors of their dates
func (a *app) drawAges(r tui.Region, p *pane, g ages) {
	x, n := 4, r.W-14
	if g.n == 0 || n < 4 {
		return
	}
	r.Text(0, 0, "age", th.dim, th.bg, terminal.AttrNone)
	xs := make([]float64, 0, g.n)
	for _, e := range p.entries {
		if e.name != up && !e.mtime.IsZero() {
			xs = append(xs, logAge(g.now, e.mtime))
		}
	}
	counts, lo, hi := bins(xs, n)
	age := func(l float64) string { return shortAge(time.Duration(math.Exp(l) * float64(time.Second))) }
	r.TextFit(x, 0, 4, age(lo), tui.AlignRight, tui.Style{Fg: g.at(0), Bg: th.bg})
	x = graph(r, x+5, counts, g.at)
	r.Text(x+1, 0, age(hi), g.at(1), th.bg, terminal.AttrNone)
}

// shortAge is an age in four cells at most: now, minutes, hours, days, months
// or years
func shortAge(d time.Duration) string {
	switch day := 24 * time.Hour; {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	case d < day:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	case d < 60*day:
		return strconv.Itoa(int(d/day)) + "d"
	case d < 730*day:
		return strconv.Itoa(int(d/(30*day))) + "mo"
	default:
		return strconv.Itoa(int(d/(365*day))) + "y"
	}
}

// drawStatus says what is in hand: a job, a question, a drag, a name typed, the
// type-ahead's word, or else the entry under the cursor
func (a *app) drawStatus(r tui.Region) {
	r.Fill(th.status)
	text, fg := "", th.fg
	switch {
	case a.job != nil:
		a.drawJob(r)
		return
	case a.edit != nil && a.edit.hx != nil:
		h := a.edit.hx
		text = fmt.Sprintf(" %s  offset 0x%x of 0x%x", a.edit.path, h.cursor, len(h.data))
		if h.dirty() {
			text += ", " + plural(len(h.orig), "byte", "bytes") + " changed"
		}
		fg = th.dim
	case a.edit != nil:
		st := a.edit.st
		text, fg = fmt.Sprintf(" %s  line %d of %d, column %d", a.edit.path, st.CursorLine+1, len(st.Lines), st.CursorCol+1), th.dim
	case a.asking:
		pl := a.preview
		text, fg = fmt.Sprintf(" %s %s", ops[pl.op].verb, plural(len(pl.items), "entry", "entries")), th.yellow
		if pl.op == opDelete {
			text, fg = text+"?  Enter deletes, Esc keeps them", th.red
		} else {
			text += " to " + pl.dst + "?  Enter " + ops[pl.op].does + ", Esc cancels"
		}
	case a.g.kind == gestureDrag && a.preview != nil:
		pl := a.preview
		text = fmt.Sprintf(" %s %s to %s", ops[pl.op].verb, plural(len(pl.items), "entry", "entries"), pl.dst)
		if pl.op == opMove {
			text += "  (Ctrl copies)"
		}
	case a.g.kind == gestureDrag:
		text, fg = " Drop on the other pane: a move, with Ctrl a copy", th.dim
	case a.field != nil && a.field.name != "":
		text, fg = " Rename "+a.field.name+":  Enter renames, Esc keeps it", th.orange
	case a.field != nil:
		text, fg = " New directory:  Enter makes it, Esc cancels", th.green
	case a.find != nil:
		a.drawFind(r)
		return
	default:
		if p := a.panes[a.active]; len(p.entries) > 0 {
			if e, ok := p.at(); ok && e.name != up {
				a.drawEntry(r, p, e)
				return
			}
		}
	}
	r.TextFit(0, 0, r.W, text, tui.AlignLeft, tui.Style{Fg: fg, Bg: th.status, Attr: terminal.AttrBold})
}

// drawFind draws the find box, blinking from its lapse until it goes
func (a *app) drawFind(r tui.Region) {
	f := a.find
	if since := time.Since(f.at); since >= findLapse && (since-findLapse)/findBlink%2 == 0 {
		return
	}
	r.Text(0, 0, " find: ", th.accent, th.status, terminal.AttrBold)
	st := tui.DefaultTextFieldStyle()
	st.TextFg, st.TextBg, st.CursorFg, st.CursorBg = th.fg, th.status, th.status, th.fg
	fw := max(1, min(40, r.W-20))
	r.Sub(7, 0, fw, 1).TextField(f.tf, tui.TextFieldOpts{Border: tui.LineNone, Focused: true, Style: st})
	if e, ok := a.panes[a.active].at(); !ok || !strings.HasPrefix(strings.ToLower(e.name), strings.ToLower(f.tf.Value())) {
		r.Text(8+fw, 0, "no match", th.red, th.status, terminal.AttrNone)
	}
}

// drawEntry details the entry under the cursor: its mode, owner and group,
// size, date and name, a link's target after it
func (a *app) drawEntry(r tui.Region, p *pane, e entry) {
	dim := tui.Style{Fg: th.dim}
	name := []tui.Span{{Text: e.name, Style: tui.Style{Fg: th.fg, Attr: terminal.AttrBold}}}
	if e.link {
		if t, err := os.Readlink(p.path(e.name)); err == nil {
			name = append(name, tui.Span{Text: " -> ", Style: dim}, tui.Span{Text: t, Style: tui.Style{Fg: th.link}})
		}
	}
	owner := a.owner(e.uid, e.gid)
	user, group, _ := strings.Cut(owner, ":")
	secs := []tui.BarSection{
		{Spans: modeSpans(lsMode(e.mode)), Priority: 1},
		{Spans: []tui.Span{{Text: user, Style: tui.Style{Fg: th.fg}}, {Text: ":", Style: dim}, {Text: group, Style: tui.Style{Fg: th.titleIdle}}}, Priority: 1},
	}
	switch {
	case e.dir:
	case e.size < 1000:
		secs = append(secs, tui.BarSection{Value: sizeLong(e.size), ValueStyle: tui.Style{Fg: th.fg, Attr: terminal.AttrBold}, Priority: 2})
	default:
		secs = append(secs, tui.BarSection{Spans: append(sizeSpans(e.size, 0, tui.Style{Fg: th.fg, Attr: terminal.AttrBold}),
			tui.Span{Text: " " + sizeLong(e.size), Style: dim}), Priority: 2})
	}
	g := agesOf(p.entries, time.Now(), true)
	secs = append(secs, tui.BarSection{Value: e.mtime.Format(stampLong), ValueStyle: tui.Style{Fg: g.of(e.mtime)}, Priority: 1},
		tui.BarSection{Spans: name, Priority: 3})
	r.StatusBar(0, secs, tui.BarOpts{Bg: th.status, Align: tui.BarAlignLeft, Separator: "  "})
}

// lsMode is a mode as ls -l writes it
func lsMode(m fs.FileMode) string {
	b := []byte("----------")
	switch {
	case m&fs.ModeDir != 0:
		b[0] = 'd'
	case m&fs.ModeSymlink != 0:
		b[0] = 'l'
	case m&fs.ModeNamedPipe != 0:
		b[0] = 'p'
	case m&fs.ModeSocket != 0:
		b[0] = 's'
	case m&fs.ModeCharDevice != 0:
		b[0] = 'c'
	case m&fs.ModeDevice != 0:
		b[0] = 'b'
	}
	for i := range 9 {
		if m&(1<<(8-i)) != 0 {
			b[1+i] = "rwxrwxrwx"[i]
		}
	}
	for _, s := range []struct {
		bit     fs.FileMode
		at      int
		on, off byte
	}{{fs.ModeSetuid, 3, 's', 'S'}, {fs.ModeSetgid, 6, 's', 'S'}, {fs.ModeSticky, 9, 't', 'T'}} {
		if m&s.bit != 0 {
			if b[s.at] == 'x' {
				b[s.at] = s.on
			} else {
				b[s.at] = s.off
			}
		}
	}
	return string(b)
}

// modeSpans colors a mode as ls's colors do: the kind as its entries are,
// reading yellow, writing red, running green
func modeSpans(mode string) []tui.Span {
	spans := make([]tui.Span, 0, len(mode))
	for i, c := range []byte(mode) {
		fg := th.dim
		switch {
		case i == 0 && c == 'd':
			fg = th.dir
		case i == 0 && c == 'l':
			fg = th.link
		case i == 0 && c != '-':
			fg = th.yellow
		case c == 'r':
			fg = th.yellow
		case c == 'w':
			fg = th.red
		case c == 'x' || c == 's' || c == 't':
			fg = th.green
		case c == 'S' || c == 'T':
			fg = th.orange
		}
		spans = append(spans, tui.Span{Text: string(c), Style: tui.Style{Fg: fg}})
	}
	return spans
}

// statIDs is a file's owner and group
func statIDs(fi fs.FileInfo) (uid, gid uint32) {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Uid, st.Gid
	}
	return 0, 0
}

// owner names a file's owner and group, user:group, numbers where the system
// names none; each name is looked up once
func (a *app) owner(uid, gid uint32) string {
	if a.names == nil {
		a.names = map[[2]uint32]string{}
	}
	if s, ok := a.names[[2]uint32{uid, gid}]; ok {
		return s
	}
	u, g := strconv.FormatUint(uint64(uid), 10), strconv.FormatUint(uint64(gid), 10)
	if x, err := user.LookupId(u); err == nil {
		u = x.Username
	}
	if x, err := user.LookupGroupId(g); err == nil {
		g = x.Name
	}
	a.names[[2]uint32{uid, gid}] = u + ":" + g
	return u + ":" + g
}

func (a *app) drawJob(r tui.Region) {
	j := a.job
	items, bytes, total, current := j.progress()
	pl := j.plan
	text := fmt.Sprintf(" %s %d of %d", ops[pl.op].doing, items, len(pl.items))
	pct := items * 100 / max(len(pl.items), 1)
	if total > 0 {
		text += fmt.Sprintf(", %s of %s", human(bytes), human(total))
		pct = int(bytes * 100 / total)
	}
	text += "  " + filepath.Base(current)
	gw := min(24, r.W/4)
	r.TextFit(0, 0, r.W-gw-15, text, tui.AlignLeft, tui.Style{Fg: th.fg, Bg: th.status})
	r.Gauge(r.W-gw-14, 0, gw, pct, 100, th.accent, th.status)
	r.TextRight(0, "Esc cancels ", th.dim, th.status, terminal.AttrNone)
}

// drawKeys draws the F-key bar of the mode on screen: ten slots, MC's, each its
// digit, F10's 0, at its left edge, then its label on the bar's color a cell in
func (a *app) drawKeys(r tui.Region) {
	r.Fill(th.bar)
	a.geom.fkeys = r
	labels := make([]string, 11)
	for _, b := range a.table() {
		labels[b.fkey] = b.label
	}
	for n := 1; n <= 10; n++ {
		x0, x1 := (n-1)*r.W/10, n*r.W/10
		r.Text(x0, 0, strconv.Itoa(n%10), th.keyNum, th.bar, terminal.AttrBold)
		if labels[n] != "" {
			label := r.Sub(x0+1, 0, x1-x0-1, 1)
			label.Fill(th.keyBg)
			label.TextFit(1, 0, label.W-1, labels[n], tui.AlignLeft, tui.Style{Fg: th.keyFg, Bg: th.keyBg})
		}
	}
}

// drawHelp lists every binding by mode, the pointer's gestures last, in a box
// that scrolls
func (a *app) drawHelp(root tui.Region) {
	type line struct{ keys, text string }
	var lines []line
	for _, part := range []struct {
		title string
		table []binding
	}{{"Panes", browseKeys}, {"Viewer (F3)", viewKeys}, {"Editor (F4)", editKeys}, {"Anywhere", globalKeys}} {
		lines = append(lines, line{text: part.title})
		for _, b := range part.table {
			lines = append(lines, line{keys: spell(b), text: b.help})
		}
		lines = append(lines, line{})
	}
	for _, part := range []struct {
		title string
		pairs [][2]string
	}{{"Hex (F6 in the viewer or the editor)", hexHelp}, {"Finding", findHelp}, {"Mouse", mouseHelp}} {
		lines = append(lines, line{text: part.title})
		for _, m := range part.pairs {
			lines = append(lines, line{keys: m[0], text: m[1]})
		}
		lines = append(lines, line{})
	}
	box := tui.Center(root, min(88, root.W-4), min(len(lines)+2, root.H-2))
	inner := box.Modal(tui.ModalOpts{Title: "fm keys", Hint: "any key closes", Border: tui.LineRounded,
		BorderFg: th.active, TitleFg: th.title, HintFg: th.dim, Bg: th.panel})
	ks, vs := tui.Style{Fg: th.accent, Attr: terminal.AttrBold}, tui.Style{Fg: th.fg}
	inner.Window(len(lines), a.help, tui.Style{Bg: th.panel}, func(full tui.Region) {
		for y, l := range lines {
			if l.keys == "" {
				full.Text(1, y, l.text, th.yellow, th.panel, terminal.AttrBold)
			} else {
				full.Sub(1, y, full.W-1, 1).KeyValueColumn(0, 27, l.keys, l.text, ks, vs, ' ')
			}
		}
	})
}

// spell names a binding's keys for the help, its F-key first
func spell(b binding) string {
	var names []string
	if b.fkey > 0 {
		names = append(names, "F"+strconv.Itoa(b.fkey))
	}
	for _, c := range b.keys {
		names = append(names, chordName(c))
	}
	return strings.Join(names, " ")
}

var keyNames = map[terminal.Key]string{
	terminal.KeyUp: "↑", terminal.KeyDown: "↓", terminal.KeyLeft: "←", terminal.KeyRight: "→",
	terminal.KeyPageUp: "PgUp", terminal.KeyPageDown: "PgDn", terminal.KeyHome: "Home", terminal.KeyEnd: "End",
	terminal.KeyEnter: "Enter", terminal.KeyBackspace: "Backspace", terminal.KeyTab: "Tab",
	terminal.KeyEscape: "Esc", terminal.KeyInsert: "Insert", terminal.KeyDelete: "Delete",
}

func chordName(c chord) string {
	var b strings.Builder
	if c.mod&terminal.ModCtrl != 0 {
		b.WriteString("Ctrl+")
	}
	if c.mod&terminal.ModAlt != 0 {
		b.WriteString("Alt+")
	}
	if c.mod&terminal.ModShift != 0 {
		b.WriteString("Shift+")
	}
	switch name, ok := keyNames[c.key]; {
	case ok:
		b.WriteString(name)
	case c.key == terminal.KeyRune:
		b.WriteRune(c.r)
	case c.key >= terminal.KeyCtrlA && c.key <= terminal.KeyCtrlZ:
		b.WriteString("Ctrl+" + string(rune('A'+c.key-terminal.KeyCtrlA)))
	default:
		b.WriteString(terminal.KeyName(c.key))
	}
	return b.String()
}

// human is a size in four cells at most: the bytes under 1000, else K, M, G, T,
// P or E of 1024 each, with a tenth under 10
func human(n int64) string {
	if n < 1000 {
		return strconv.FormatInt(n, 10)
	}
	f, unit := float64(n)/1024, 0
	for f >= 999.5 && unit < 5 {
		f /= 1024
		unit++
	}
	if f < 9.95 {
		return fmt.Sprintf("%.1f%c", f, "KMGTPE"[unit])
	}
	return fmt.Sprintf("%.0f%c", f, "KMGTPE"[unit])
}

// sizeLong is a size to the byte, its thousands apart
func sizeLong(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s + " B"
}

func plural(n int, one, many string) string { return strconv.Itoa(n) + " " + noun(n, one, many) }

// noun is one for one of a thing, else many
func noun(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
