package fm

import (
	"time"

	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/tui"
)

// chord is a key as a binding matches it: key, rune and modifiers alike
type chord struct {
	key terminal.Key
	r   rune
	mod terminal.Modifier
}

func key(k terminal.Key) chord                       { return chord{key: k} }
func with(k terminal.Key, m terminal.Modifier) chord { return chord{key: k, mod: m} }
func char(r rune) chord                              { return chord{key: terminal.KeyRune, r: r} }

// binding is a command: its slot on the F-key bar and its label there, the keys
// that run it beside that F-key, and its line in the help
type binding struct {
	fkey  int // 1 to 10, 0 for none
	label string
	keys  []chord
	help  string
	run   func(*app, terminal.Event)
}

var (
	// globalKeys hold in every mode
	globalKeys = []binding{
		{keys: []chord{key(terminal.KeyCtrlQ), key(terminal.KeyCtrlC)}, help: "quit", run: (*app).cmdQuit},
		{keys: []chord{key(terminal.KeyCtrlL)}, help: "draw the screen again", run: (*app).cmdRedraw},
	}
	browseKeys = []binding{
		{fkey: 1, label: "Help", help: "these keys", run: (*app).cmdHelp},
		{fkey: 2, label: "Rename", help: "rename the entry under the cursor, in its row", run: (*app).cmdRename},
		{fkey: 3, label: "View", help: "view the file, text or hex, and its statistics", run: (*app).cmdView},
		{fkey: 4, label: "Edit", help: "edit the file in the other pane", run: (*app).cmdEdit},
		{fkey: 5, label: "Copy", help: "copy the selection to the other pane", run: (*app).cmdCopy},
		{fkey: 6, label: "Move", help: "move the selection to the other pane", run: (*app).cmdMove},
		{fkey: 7, label: "Mkdir", help: "make a directory", run: (*app).cmdMkdir},
		{fkey: 8, label: "Delete", help: "delete the selection", run: (*app).cmdDelete},
		{fkey: 9, label: "Sort", help: "sort by name, size or time", run: (*app).cmdSort},
		{fkey: 10, label: "Compare", help: "select what the other pane lacks or holds older", run: (*app).cmdCompare},
		{keys: []chord{key(terminal.KeyUp), key(terminal.KeyDown), key(terminal.KeyPageUp),
			key(terminal.KeyPageDown), key(terminal.KeyHome), key(terminal.KeyEnd)}, help: "move the cursor", run: (*app).cmdCursor},
		{keys: []chord{with(terminal.KeyUp, terminal.ModShift), with(terminal.KeyDown, terminal.ModShift)},
			help: "select from the anchor to the cursor", run: (*app).cmdExtend},
		{keys: []chord{key(terminal.KeyEnter)}, help: "enter a directory, view a file", run: (*app).cmdOpen},
		{keys: []chord{key(terminal.KeyBackspace)}, help: "the parent directory", run: (*app).cmdParent},
		{keys: []chord{key(terminal.KeyTab)}, help: "the other pane", run: (*app).cmdSwitch},
		{keys: []chord{key(terminal.KeyInsert), key(terminal.KeyCtrlT)}, help: "select or unselect, and step down", run: (*app).cmdMark},
		{keys: []chord{key(terminal.KeyCtrlA)}, help: "select all", run: (*app).cmdAll},
		{keys: []chord{char('*')}, help: "invert the selection", run: (*app).cmdInvert},
		{keys: []chord{key(terminal.KeyEscape)}, help: "cancel the job, or clear the selection", run: (*app).cmdEscape},
		{keys: []chord{{key: terminal.KeyRune, r: '.', mod: terminal.ModAlt}}, help: "show or hide dot files", run: (*app).cmdHidden},
		{keys: []chord{key(terminal.KeyCtrlU)}, help: "swap the panes", run: (*app).cmdSwap},
		{keys: []chord{key(terminal.KeyCtrlR)}, help: "read both directories again", run: (*app).cmdReload},
	}
	viewKeys = []binding{
		{fkey: 1, label: "Help", help: "these keys", run: (*app).cmdHelp},
		{fkey: 3, label: "Close", keys: []chord{key(terminal.KeyEscape), char('q')}, help: "close the viewer", run: (*app).cmdCloseView},
		{fkey: 4, label: "Hex", help: "text or hex", run: (*app).cmdHex},
		{fkey: 7, label: "Search", keys: []chord{char('/')}, help: "search text, or bytes in hex as 0a1b", run: (*app).cmdSearch},
		{keys: []chord{char('n'), char('N')}, help: "the next or the previous match", run: (*app).cmdMatch},
		{keys: []chord{key(terminal.KeyUp), key(terminal.KeyDown), key(terminal.KeyLeft), key(terminal.KeyRight),
			key(terminal.KeyPageUp), key(terminal.KeyPageDown), key(terminal.KeyHome), key(terminal.KeyEnd)},
			help: "move through the file", run: (*app).cmdViewMove},
	}
	editKeys = []binding{
		{fkey: 1, label: "Help", help: "these keys", run: (*app).cmdHelp},
		{fkey: 2, label: "Save", keys: []chord{key(terminal.KeyCtrlS)}, help: "save", run: (*app).cmdSave},
		{fkey: 4, label: "Close", keys: []chord{key(terminal.KeyEscape)}, help: "close; twice over unsaved changes", run: (*app).cmdCloseEdit},
		{keys: []chord{key(terminal.KeyTab)}, help: "a tab", run: (*app).cmdTab},
	}
)

// mouseHelp is the pointer's part of the help
var mouseHelp = [][2]string{
	{"click", "the entry alone; twice opens it"},
	{"press and drag", "select the entries the pointer passes"},
	{"Ctrl+click", "select or unselect one entry"},
	{"Shift+click, right", "select from the last entry clicked"},
	{"drag the selection", "to the other pane: move; with Ctrl, copy"},
	{"wheel, scrollbar", "scroll"},
	{"F-key bar", "run the key clicked"},
}

// table is the bindings of the mode on screen
func (a *app) table() []binding {
	switch {
	case a.view != nil:
		return viewKeys
	case a.edit != nil:
		return editKeys
	}
	return browseKeys
}

// dispatch runs the binding of table ev's key matches and reports whether one
// did
func (a *app) dispatch(table []binding, ev terminal.Event) bool {
	for _, b := range table {
		if b.fkey > 0 && ev.Key == terminal.KeyF1+terminal.Key(b.fkey-1) && ev.Modifiers == 0 {
			b.run(a, ev)
			return true
		}
		for _, c := range b.keys {
			if c.key == ev.Key && c.mod == ev.Modifiers && (c.key != terminal.KeyRune || c.r == ev.Rune) {
				b.run(a, ev)
				return true
			}
		}
	}
	return false
}

// fkeyAlias turns Alt+1 to Alt+0 into F1 to F10, as Esc and a digit are in
// Midnight Commander, for a terminal or a desktop that takes the F-keys
func fkeyAlias(ev terminal.Event) terminal.Event {
	if ev.Key == terminal.KeyRune && ev.Modifiers == terminal.ModAlt && ev.Rune >= '0' && ev.Rune <= '9' {
		n := (int(ev.Rune-'0')+9)%10 + 1
		return terminal.Event{Type: terminal.EventKey, Key: terminal.KeyF1 + terminal.Key(n-1)}
	}
	return ev
}

func (a *app) key(ev terminal.Event) {
	ev = fkeyAlias(ev)
	if a.dispatch(globalKeys, ev) {
		return
	}
	a.leaving = false
	switch {
	case a.help != nil:
		a.helpKey(ev)
	case a.view != nil:
		a.viewKey(ev)
	case a.edit != nil:
		a.editKey(ev)
	case a.field != nil:
		a.fieldKey(ev)
	case a.asking:
		a.askKey(ev)
	case a.g.kind != gestureNone:
		if ev.Key == terminal.KeyEscape {
			a.g.kind, a.preview = gestureNone, nil
		}
	case ev.Key == terminal.KeyRune && ev.Modifiers == 0 && a.finding():
		a.typeAhead(ev)
	case !a.dispatch(browseKeys, ev):
		a.typeAhead(ev)
	}
}

func (a *app) paste(text string) {
	switch {
	case a.field != nil:
		a.field.tf.Paste(text)
	case a.view != nil && a.view.search != nil:
		a.view.search.Paste(text)
	case a.edit != nil:
		a.edit.st.InsertString(text)
		a.edit.dirty = true
	}
}

func (a *app) cmdRedraw(terminal.Event) { a.term.Sync() }

func (a *app) cmdHelp(terminal.Event) { a.help = tui.NewViewportScroll() }

// helpKey scrolls the help; any other key closes it
func (a *app) helpKey(ev terminal.Event) {
	switch ev.Key {
	case terminal.KeyUp:
		a.help.ScrollBy(-1)
	case terminal.KeyDown:
		a.help.ScrollBy(1)
	case terminal.KeyPageUp:
		a.help.PageUp()
	case terminal.KeyPageDown:
		a.help.PageDown()
	default:
		a.help = nil
	}
}

// geometry is where the last frame drew what the pointer can hit
type geometry struct {
	box    [2]tui.Region // each pane, its border included
	list   [2]tui.Region // its rows
	bar    [2]tui.Region // its scrollbar
	fkeys  tui.Region    // the F-key bar
	text   tui.Region    // the editor's text, its gutter left out
	scroll tui.Region    // the viewer's scrollbar
}

func in(r tui.Region, x, y int) bool { return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H }

// paneAt is the pane under x, y, or -1
func (a *app) paneAt(x, y int) int {
	for i, r := range a.geom.box {
		if in(r, x, y) {
			return i
		}
	}
	return -1
}

// gestureKind is what a held button does as the pointer moves
type gestureKind uint8

const (
	gestureNone    gestureKind = iota
	gesturePaint               // pressed on an unselected row: the rows from it to the pointer are the selection
	gesturePending             // pressed on a selected row: a release there collapses or unselects, a move drags
	gestureDrag                // the selection travels to the other pane
	gestureScroll              // a scrollbar's thumb is held
)

type gesture struct {
	kind     gestureKind
	pane     int
	row      int  // the entry pressed
	y        int  // the screen row pressed
	unmark   bool // a release in place unselects the row
	collapse bool // a release in place selects the row alone
	px, py   int  // the pointer
	thumb    tui.ScrollDrag
}

func (a *app) mouse(ev terminal.Event) {
	switch {
	case a.help != nil:
		switch ev.MouseBtn {
		case terminal.MouseBtnWheelUp:
			a.help.ScrollBy(-3)
		case terminal.MouseBtnWheelDown:
			a.help.ScrollBy(3)
		case terminal.MouseBtnLeft, terminal.MouseBtnRight:
			if ev.MouseAction == terminal.MouseActionPress {
				a.help = nil
			}
		}
		return
	case a.view != nil:
		a.viewMouse(ev)
		return
	}
	switch ev.MouseAction {
	case terminal.MouseActionPress:
		switch ev.MouseBtn {
		case terminal.MouseBtnLeft, terminal.MouseBtnRight:
			a.press(ev)
		case terminal.MouseBtnWheelUp:
			a.wheel(ev, -3)
		case terminal.MouseBtnWheelDown:
			a.wheel(ev, 3)
		}
	case terminal.MouseActionDrag:
		if ev.MouseBtn == terminal.MouseBtnLeft {
			a.dragTo(ev)
		}
	case terminal.MouseActionRelease:
		a.release(ev)
	}
}

func (a *app) press(ev terminal.Event) {
	x, y := ev.MouseX, ev.MouseY
	a.field, a.asking, a.preview = nil, false, nil // a click elsewhere drops what waited
	if in(a.geom.fkeys, x, y) {
		a.fkeyAt(x)
		return
	}
	i := a.paneAt(x, y)
	if i < 0 {
		return
	}
	if a.edit != nil && a.edit.pane == i {
		a.editClick(x, y)
		return
	}
	if a.edit == nil {
		a.active = i
	}
	p := a.panes[i]
	if bar := a.geom.bar[i]; in(bar, x, y) {
		a.g = gesture{kind: gestureScroll, pane: i}
		p.scroll.ScrollTo(a.g.thumb.Press(y-bar.Y, bar.H, p.scroll.Offset, p.scroll.Visible, p.scroll.Total))
		p.keepCursor()
		return
	}
	list := a.geom.list[i]
	if !in(list, x, y) || a.edit != nil {
		return
	}
	row := p.scroll.Offset + y - list.Y
	if row >= len(p.entries) {
		if ev.Modifiers == 0 && ev.MouseBtn == terminal.MouseBtnLeft {
			clear(p.sel)
		}
		return
	}
	now := time.Now()
	double := ev.MouseBtn == terminal.MouseBtnLeft && ev.Modifiers == 0 && now.Sub(a.click.at) < doubleClick &&
		a.click.pane == i && a.click.row == row
	a.click.at, a.click.pane, a.click.row = now, i, row
	p.move(row)
	if double {
		a.click.at = time.Time{}
		a.cmdOpen(ev)
		return
	}
	if !p.selectable(row) {
		return
	}
	name := p.entries[row].name
	switch {
	case ev.MouseBtn == terminal.MouseBtnRight || ev.Modifiers&terminal.ModShift != 0:
		p.span(p.anchorRow(row), row)
	case ev.Modifiers&terminal.ModCtrl != 0:
		a.g = gesture{kind: gesturePending, pane: i, row: row, y: y, unmark: p.sel[name]}
		if !p.sel[name] {
			p.sel[name], p.anchor = true, name
		}
	case p.sel[name]:
		a.g = gesture{kind: gesturePending, pane: i, row: row, y: y, collapse: true}
	default:
		clear(p.sel)
		p.sel[name], p.anchor = true, name
		a.g = gesture{kind: gesturePaint, pane: i, row: row, y: y, py: y}
	}
}

func (a *app) dragTo(ev terminal.Event) {
	g := &a.g
	g.px, g.py = ev.MouseX, ev.MouseY
	switch g.kind {
	case gestureScroll:
		p, bar := a.panes[g.pane], a.geom.bar[g.pane]
		p.scroll.ScrollTo(g.thumb.Drag(ev.MouseY-bar.Y, bar.H, p.scroll.Offset, p.scroll.Visible, p.scroll.Total))
		p.keepCursor()
	case gesturePaint:
		a.paint(ev.MouseY)
	case gesturePending:
		if ev.MouseY == g.y && a.paneAt(ev.MouseX, ev.MouseY) == g.pane {
			return
		}
		g.kind = gestureDrag
		fallthrough
	case gestureDrag:
		a.aim(ev)
	}
}

// paint makes the rows from the one pressed to the pointer's row y the
// selection, scrolling a row toward a pointer past the list's edge
func (a *app) paint(y int) {
	p, list := a.panes[a.g.pane], a.geom.list[a.g.pane]
	switch {
	case y < list.Y:
		p.scroll.ScrollBy(-1)
		y = list.Y
	case y >= list.Y+list.H:
		p.scroll.ScrollBy(1)
		y = list.Y + list.H - 1
	}
	row := min(p.scroll.Offset+y-list.Y, len(p.entries)-1)
	clear(p.sel)
	p.span(a.g.row, row)
	p.scroll.Selection = row
}

// aim previews the drag's plan while the pointer is over the other pane: a
// move, or with Ctrl a copy
func (a *app) aim(ev terminal.Event) {
	o := opMove
	if ev.Modifiers&terminal.ModCtrl != 0 {
		o = opCopy
	}
	if a.paneAt(ev.MouseX, ev.MouseY) != 1-a.g.pane {
		a.preview = nil
		return
	}
	if pl := a.preview; pl != nil && pl.op == o {
		return
	}
	a.preview, _ = a.planFor(o, a.g.pane)
}

func (a *app) release(ev terminal.Event) {
	g := a.g
	a.g.kind = gestureNone
	switch g.kind {
	case gestureScroll:
		a.g.thumb.Release()
	case gesturePending:
		p := a.panes[g.pane]
		if !p.selectable(g.row) {
			return
		}
		name := p.entries[g.row].name
		if g.unmark {
			delete(p.sel, name)
		} else if g.collapse {
			clear(p.sel)
			p.sel[name], p.anchor = true, name
		}
	case gestureDrag:
		a.aim(ev) // the modifiers the release carries decide
		pl := a.preview
		a.preview = nil
		if pl != nil {
			a.run(pl)
		}
	}
}

func (a *app) wheel(ev terminal.Event, by int) {
	i := a.paneAt(ev.MouseX, ev.MouseY)
	switch {
	case i < 0:
	case a.edit != nil && a.edit.pane == i:
		a.edit.st.CursorLine = max(0, min(a.edit.st.CursorLine+by, len(a.edit.st.Lines)-1))
	default:
		a.panes[i].scroll.ScrollBy(by)
		a.panes[i].keepCursor()
	}
}

// fkeyAt runs the binding of the F-key bar's slot at x, drawn from
// (n-1)*w/10 to n*w/10
func (a *app) fkeyAt(x int) {
	n, dx := 1, x-a.geom.fkeys.X
	for n < 10 && dx >= n*a.geom.fkeys.W/10 {
		n++
	}
	a.key(terminal.Event{Type: terminal.EventKey, Key: terminal.KeyF1 + terminal.Key(n-1)})
}
