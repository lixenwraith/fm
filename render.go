package fm

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lixenwraith/color"
	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/tui"
)

// th is fm's one palette, in true color
var th = struct {
	bg, fg, dim, panel        color.RGB
	border, accent            color.RGB
	cursor, cursorIdle        color.RGB // the cursor's row in the active pane and in the other
	selFg, selBg              color.RGB
	dir, link, exec           color.RGB
	bar, keyNum, keyFg, keyBg color.RGB // the F-key bar
	status                    color.RGB
	green, red, yellow        color.RGB
	orange                    color.RGB
}{
	bg: color.RGB{R: 26, G: 27, B: 38}, fg: color.RGB{R: 192, G: 202, B: 245},
	dim: color.RGB{R: 86, G: 95, B: 137}, panel: color.RGB{R: 31, G: 33, B: 48},
	border: color.RGB{R: 59, G: 66, B: 97}, accent: color.RGB{R: 122, G: 162, B: 247},
	cursor: color.RGB{R: 52, G: 59, B: 98}, cursorIdle: color.RGB{R: 38, G: 41, B: 60},
	selFg: color.RGB{R: 222, G: 176, B: 255}, selBg: color.RGB{R: 50, G: 38, B: 72},
	dir: color.RGB{R: 122, G: 162, B: 247}, link: color.RGB{R: 125, G: 207, B: 255},
	exec: color.RGB{R: 158, G: 206, B: 106},
	bar:  color.RGB{R: 22, G: 22, B: 30}, keyNum: color.RGB{R: 192, G: 202, B: 245},
	keyFg: color.RGB{R: 16, G: 18, B: 26}, keyBg: color.RGB{R: 96, G: 178, B: 190},
	status: color.RGB{R: 31, G: 32, B: 46},
	green:  color.RGB{R: 158, G: 230, B: 120}, red: color.RGB{R: 247, G: 118, B: 142},
	yellow: color.RGB{R: 240, G: 210, B: 110}, orange: color.RGB{R: 255, G: 158, B: 100},
}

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
	if a.view != nil {
		a.drawViewer(body, status)
	} else {
		for i, r := range tui.SplitH(body, 0.5, 0.5) {
			if a.edit != nil && a.edit.pane == i {
				a.drawEditor(r)
			} else {
				a.drawPane(r, i)
			}
		}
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
	border, title := th.border, th.dim
	if i == a.active {
		border, title = th.accent, th.fg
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
	list := inner.Sub(0, 0, inner.W-1, inner.H-1)
	bar := inner.Sub(inner.W-1, 0, 1, inner.H-1)
	a.geom.list[i], a.geom.bar[i] = list, bar
	items, cursor, field := a.rows(i, list.W-1)
	off := max(0, len(items)-list.H) // a target shows its end, where the plan's rows are
	if !target {
		p.scroll.SetVisible(list.H)
		p.scroll.SetTotal(len(items))
		p.scroll.EnsureVisible(cursor)
		off = p.scroll.Offset
	}
	cursorBg := th.cursorIdle
	if i == a.active {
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
		list.Sub(4, y, list.W-4, 1).TextField(a.field.tf, tui.TextFieldOpts{Border: tui.LineNone, Focused: true,
			Style: st, Placeholder: "name"})
	}
	a.drawFoot(inner.Sub(0, inner.H-1, inner.W, 1), i)
}

// rows lays pane i out for the list, w cells wide: its entries, marked by what
// an operation in hand does to them, or, as a transfer's target, the entries it
// leaves as they are with the plan's rows after them. cursor and field are rows,
// -1 for none.
func (a *app) rows(i, w int) (items []tui.ListItem, cursor, field int) {
	p, pl := a.panes[i], a.preview
	if pl != nil && pl.op != opDelete && pl.to == i {
		return a.targetRows(pl, w), -1, -1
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
		items = append(items, row(e, m, p.sel[e.name], pl, w))
	}
	if f := a.field; f != nil && f.pane == i && f.name == "" {
		at := 0
		if len(p.entries) > 0 && p.entries[0].name == up {
			at = 1
		}
		items = slices.Insert(items, at, row(entry{dir: true}, markNew, false, nil, w))
		cursor, field = at, at
	}
	return items, cursor, field
}

// targetRows are a transfer's target: the entries the plan leaves as they are,
// then each one it brings, a replaced one red above its yellow successor
func (a *app) targetRows(pl *plan, w int) []tui.ListItem {
	touched := map[string]bool{}
	for _, it := range pl.items {
		if it.old.name != "" {
			touched[it.name] = true
		}
	}
	var items []tui.ListItem
	for _, e := range a.panes[pl.to].entries {
		if !touched[e.name] {
			items = append(items, row(e, markNone, false, nil, w))
		}
	}
	for _, it := range pl.items {
		switch it.change {
		case changeAdd:
			items = append(items, row(it.entry, markAdd, false, pl, w))
		case changeReplace:
			items = append(items, row(it.old, markReplaced, false, pl, w), row(it.entry, markIncoming, false, pl, w))
		case changeMerge:
			items = append(items, row(it.entry, markMerge, false, pl, w))
		default:
			items = append(items, row(it.entry, markSkip, false, pl, w))
		}
	}
	return items
}

// row is an entry's list item w cells wide: its sign and its name, and as room
// allows its size or DIR in four cells and its time, short where room is short
func row(e entry, m mark, selected bool, pl *plan, w int) tui.ListItem {
	sign := "  "
	if m != markNone {
		if sign = marks[m].sign; sign == "" {
			sign = pl.arrows()
		}
	}
	size := human(e.size)
	switch {
	case e.name == up:
		size = "UP"
	case e.dir:
		size = "DIR"
	}
	name := func(nw int) string { return tui.PadRight(tui.Truncate(e.name+suffix(e), nw), nw) }
	var text string
	switch {
	case w >= 29:
		text = fmt.Sprintf("%s %s %4s %12s", sign, name(w-21), size, when(e.mtime))
	case w >= 23:
		text = fmt.Sprintf("%s %s %4s %6s", sign, name(w-15), size, whenShort(e.mtime))
	case w >= 16:
		text = fmt.Sprintf("%s %s %4s", sign, name(w-8), size)
	default:
		text = sign + " " + e.name + suffix(e)
	}
	it := tui.ListItem{Text: text, TextStyle: tui.Style{Fg: th.fg}}
	switch {
	case e.name == up || e.dir:
		it.TextStyle = tui.Style{Fg: th.dir, Attr: terminal.AttrBold}
	case e.link:
		it.TextStyle = tui.Style{Fg: th.link, Attr: terminal.AttrItalic}
	case e.mode&0o111 != 0:
		it.TextStyle.Fg = th.exec
	}
	if strings.HasPrefix(e.name, ".") && e.name != up {
		it.TextStyle.Attr |= terminal.AttrDim
	}
	if selected {
		it.Icon, it.IconFg, it.Bg = '*', th.selFg, th.selBg
		it.TextStyle = tui.Style{Fg: th.selFg, Attr: terminal.AttrBold}
	}
	if m != markNone {
		it.Bg, it.IconFg = marks[m].bg, marks[m].fg
		it.TextStyle = tui.Style{Fg: marks[m].fg, Attr: terminal.AttrBold}
	}
	return it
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

// whenShort is a time in six cells: today's hour, this year's day, or the year
func whenShort(t time.Time) string {
	now := time.Now()
	switch {
	case t.IsZero():
		return ""
	case t.YearDay() == now.YearDay() && t.Year() == now.Year():
		return t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("Jan _2")
	}
	return t.Format("2006")
}

func when(t time.Time) string {
	switch {
	case t.IsZero():
		return ""
	case t.Year() == time.Now().Year():
		return t.Format("Jan _2 15:04")
	}
	return t.Format("Jan _2  2006")
}

// drawFoot sums pane i up on its last row: as a target, what the plan does to
// it; else its counts, its size, the selection's, and how its file sizes spread
func (a *app) drawFoot(r tui.Region, i int) {
	p, opts := a.panes[i], tui.BarOpts{Bg: th.bg, Align: tui.BarAlignLeft, Separator: "  ", Padding: 1}
	if pl := a.preview; pl != nil && pl.op != opDelete && pl.to == i {
		n := pl.count()
		r.StatusBar(0, []tui.BarSection{
			{Label: "new ", Value: strconv.Itoa(n[changeAdd]), LabelStyle: tui.Style{Fg: th.dim}, ValueStyle: tui.Style{Fg: th.green, Attr: terminal.AttrBold}},
			{Label: "replaced ", Value: strconv.Itoa(n[changeReplace]), LabelStyle: tui.Style{Fg: th.dim}, ValueStyle: tui.Style{Fg: th.yellow, Attr: terminal.AttrBold}},
			{Label: "merged ", Value: strconv.Itoa(n[changeMerge]), LabelStyle: tui.Style{Fg: th.dim}, ValueStyle: tui.Style{Fg: th.yellow, Attr: terminal.AttrBold}},
			{Label: "left out ", Value: strconv.Itoa(n[changeConflict] + n[changeInside]), LabelStyle: tui.Style{Fg: th.dim}, ValueStyle: tui.Style{Fg: th.red, Attr: terminal.AttrBold}},
			{Label: "free ", Value: human(int64(p.free)), LabelStyle: tui.Style{Fg: th.dim}, ValueStyle: tui.Style{Fg: th.fg}},
		}, opts)
		return
	}
	dirs, files, size, sel, selSize := p.totals()
	sections := []tui.BarSection{
		{Value: fmt.Sprintf("%d dirs %d files", dirs, files), ValueStyle: tui.Style{Fg: th.dim}, Priority: 2},
		{Value: human(size), ValueStyle: tui.Style{Fg: th.dim}, Priority: 1},
		{Label: "free ", Value: human(int64(p.free)), LabelStyle: tui.Style{Fg: th.dim}, ValueStyle: tui.Style{Fg: th.dim}, Priority: 0},
	}
	if sel > 0 {
		sections = append(sections, tui.BarSection{Label: "sel ", Value: fmt.Sprintf("%d, %s", sel, human(selSize)),
			LabelStyle: tui.Style{Fg: th.selFg}, ValueStyle: tui.Style{Fg: th.selFg, Attr: terminal.AttrBold}, Priority: 3})
	}
	spark := 0
	if r.W >= 40 {
		spark = 8
		r.Text(r.W-spark-7, 0, "sizes", th.dim, th.bg, terminal.AttrNone)
		r.Sparkline(r.W-spark-1, 0, spark, p.decades(), tui.SparklineOpts{Style: tui.Style{Fg: th.accent}})
		spark += 7
	}
	r.Sub(0, 0, r.W-spark, 1).StatusBar(0, sections, opts)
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
		if e, ok := a.panes[a.active].at(); ok && e.name != up {
			a.drawEntry(r, e)
			return
		}
	}
	r.Text(0, 0, tui.Truncate(text, r.W), fg, th.status, terminal.AttrBold)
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

func (a *app) drawEntry(r tui.Region, e entry) {
	name := e.name
	if e.link {
		if t, err := os.Readlink(a.panes[a.active].path(e.name)); err == nil {
			name += " -> " + t
		}
	}
	dim := tui.Style{Fg: th.dim}
	r.StatusBar(0, []tui.BarSection{
		{Value: e.mode.String(), ValueStyle: dim, Priority: 1},
		{Value: sizeLong(e.size), ValueStyle: dim, Priority: 2},
		{Value: e.mtime.Format("2006-01-02 15:04:05"), ValueStyle: dim, Priority: 1},
		{Value: name, ValueStyle: tui.Style{Fg: th.fg}, Priority: 3},
	}, tui.BarOpts{Bg: th.status, Align: tui.BarAlignLeft, Separator: "  "})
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
	r.Text(0, 0, tui.Truncate(text, r.W-gw-15), th.fg, th.status, terminal.AttrNone)
	r.Gauge(r.W-gw-14, 0, gw, pct, 100, th.accent, th.status)
	r.TextRight(0, "Esc cancels ", th.dim, th.status, terminal.AttrNone)
}

// drawKeys draws the F-key bar of the mode on screen: ten slots, each its
// number and its label, MC's
func (a *app) drawKeys(r tui.Region) {
	r.Fill(th.bar)
	a.geom.fkeys = r
	labels := make([]string, 11)
	for _, b := range a.table() {
		labels[b.fkey] = b.label
	}
	for n := 1; n <= 10; n++ {
		x0, x1 := (n-1)*r.W/10, n*r.W/10
		num := strconv.Itoa(n)
		r.Text(x0, 0, num+" ", th.keyNum, th.bar, terminal.AttrBold)
		if labels[n] != "" {
			label := r.Sub(x0+len(num)+1, 0, x1-x0-len(num)-1, 1)
			label.Fill(th.keyBg)
			label.Text(0, 0, tui.Truncate(labels[n], label.W), th.keyFg, th.keyBg, terminal.AttrNone)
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
	}{{"Finding", findHelp}, {"Mouse", mouseHelp}} {
		lines = append(lines, line{text: part.title})
		for _, m := range part.pairs {
			lines = append(lines, line{keys: m[0], text: m[1]})
		}
		lines = append(lines, line{})
	}
	box := tui.Center(root, min(84, root.W-4), min(len(lines)+2, root.H-2))
	inner := box.Modal(tui.ModalOpts{Title: "fm keys", Hint: "any key closes", Border: tui.LineRounded,
		BorderFg: th.accent, TitleFg: th.fg, HintFg: th.dim, Bg: th.panel})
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
	terminal.KeyEscape: "Esc", terminal.KeyInsert: "Insert",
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

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
