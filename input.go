package fm

import (
	"maps"
	"path/filepath"
	"strings"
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
		{keys: []chord{key(terminal.KeyCtrlQ)}, help: `quit; cd "$(fm)" goes to the active pane's directory`, run: (*app).cmdQuit},
		{keys: []chord{key(terminal.KeyCtrlC)}, help: `quit; cd "$(fm)" stays where it was`, run: (*app).cmdQuitHere},
		{keys: []chord{key(terminal.KeyCtrlZ)}, help: "to the background: the shell until fg, the window minimized", run: (*app).cmdSuspend},
		{keys: []chord{key(terminal.KeyCtrlL)}, help: "draw the screen again", run: (*app).cmdRedraw},
	}
	browseKeys = []binding{
		{fkey: 1, label: "Help", help: "these keys", run: (*app).cmdHelp},
		{fkey: 2, label: "Rename", help: "rename the entry under the cursor, in its row", run: (*app).cmdRename},
		{fkey: 3, label: "View", help: "view the file in the other pane: text, hex, an image, its statistics", run: (*app).cmdView},
		{fkey: 4, label: "Edit", help: "edit the file in the other pane, a binary one in hex", run: (*app).cmdEdit},
		{fkey: 5, label: "Copy", help: "copy the selection to the other pane", run: (*app).cmdCopy},
		{fkey: 6, label: "Move", help: "move the selection to the other pane", run: (*app).cmdMove},
		{fkey: 7, label: "Mkdir", help: "make a directory", run: (*app).cmdMkdir},
		{fkey: 8, label: "Delete", keys: []chord{key(terminal.KeyDelete)}, help: "delete the selection", run: (*app).cmdDelete},
		{fkey: 9, label: "Sort", help: "sort by name, size or time", run: (*app).cmdSort},
		{fkey: 10, label: "Diff", help: "select what the other pane lacks or holds older", run: (*app).cmdDiff},
		{keys: []chord{key(terminal.KeyUp), key(terminal.KeyDown), key(terminal.KeyPageUp),
			key(terminal.KeyPageDown), key(terminal.KeyHome), key(terminal.KeyEnd)}, help: "move the cursor", run: (*app).cmdCursor},
		{keys: []chord{with(terminal.KeyUp, terminal.ModShift), with(terminal.KeyDown, terminal.ModShift)},
			help: "select from the anchor to the cursor", run: (*app).cmdExtend},
		{keys: []chord{key(terminal.KeyEnter)}, help: "enter a directory, view a file", run: (*app).cmdOpen},
		{keys: []chord{key(terminal.KeyRight)}, help: "into the directory under the cursor", run: (*app).cmdInto},
		{keys: []chord{key(terminal.KeyLeft), key(terminal.KeyBackspace)}, help: "the parent directory", run: (*app).cmdParent},
		{keys: []chord{key(terminal.KeyTab)}, help: "the other pane, or the viewer over it", run: (*app).cmdSwitch},
		{keys: []chord{char(' ')}, help: "select or unselect the entry under the cursor", run: (*app).cmdToggle},
		{keys: []chord{key(terminal.KeyInsert), key(terminal.KeyCtrlT)}, help: "select or unselect, and step down", run: (*app).cmdMark},
		{keys: []chord{key(terminal.KeyCtrlA)}, help: "select all", run: (*app).cmdAll},
		{keys: []chord{char('*')}, help: "invert the selection", run: (*app).cmdInvert},
		{keys: []chord{key(terminal.KeyEscape)}, help: "cancel the job, or clear the selection", run: (*app).cmdEscape},
		{keys: []chord{{key: terminal.KeyRune, r: '.', mod: terminal.ModAlt}}, help: "show or hide dot files", run: (*app).cmdHidden},
		{keys: []chord{char('~')}, help: "the home directory", run: (*app).cmdHome},
		{keys: []chord{key(terminal.KeyCtrlU)}, help: "swap the panes", run: (*app).cmdSwap},
		{keys: []chord{key(terminal.KeyCtrlR)}, help: "read both directories again", run: (*app).cmdReload},
	}
	viewKeys = []binding{
		{fkey: 1, label: "Help", help: "these keys", run: (*app).cmdHelp},
		{fkey: 2, label: "Save", keys: []chord{key(terminal.KeyCtrlS)}, help: "write the bytes changed in hex into the file", run: (*app).cmdSaveView},
		{fkey: 3, label: "Close", keys: []chord{key(terminal.KeyEscape), char('q')}, help: "close the viewer; twice over changed bytes", run: (*app).cmdCloseView},
		{fkey: 4, label: "Edit", help: "edit the file instead", run: (*app).cmdViewEdit},
		{fkey: 5, label: "Reload", help: "read the file again; it is also read again as it changes", run: (*app).cmdReloadView},
		{fkey: 6, label: "Hex", help: "the bytes in hex, which typing changes; again, the text or the image", run: (*app).cmdHex},
		{fkey: 7, label: "Search", keys: []chord{char('/')}, help: "search text, or bytes in hex as 0a1b", run: (*app).cmdSearch},
		{fkey: 8, label: "Info", help: "the file's statistics", run: (*app).cmdInfo},
		{keys: []chord{key(terminal.KeyTab)}, help: "the keys to the list, where the viewer shows the file under the cursor", run: (*app).cmdViewFocus},
		{keys: []chord{char('n'), char('N')}, help: "the next or the previous match", run: (*app).cmdMatch},
		{keys: []chord{char('+'), char('='), char('-'), char('0'), char('f')}, help: "zoom an image in or out, to 1:1, or to fit", run: (*app).cmdZoom},
		{keys: []chord{key(terminal.KeyUp), key(terminal.KeyDown), key(terminal.KeyLeft), key(terminal.KeyRight),
			key(terminal.KeyPageUp), key(terminal.KeyPageDown), key(terminal.KeyHome), key(terminal.KeyEnd)},
			help: "move through the file, pan an image", run: (*app).cmdViewMove},
	}
	editKeys = []binding{
		{fkey: 1, label: "Help", help: "these keys", run: (*app).cmdHelp},
		{fkey: 2, label: "Save", keys: []chord{key(terminal.KeyCtrlS)}, help: "save", run: (*app).cmdSave},
		{fkey: 4, label: "Close", keys: []chord{key(terminal.KeyEscape)}, help: "close; twice over unsaved changes", run: (*app).cmdCloseEdit},
		{fkey: 6, label: "Hex", help: "the text as bytes in hex, and back", run: (*app).cmdEditHex},
		{keys: []chord{key(terminal.KeyTab)}, help: "a tab; in hex, the column typed in", run: (*app).cmdTab},
	}
)

// mouseHelp, findHelp and hexHelp are the help's parts that are no binding's
var (
	mouseHelp = [][2]string{
		{"click", "the entry alone; twice opens it"},
		{"press and drag", "select the entries passed; with Ctrl or Shift, beside the rest"},
		{"Ctrl+click, middle click", "select or unselect one entry"},
		{"Shift+click, right click", "select from the last entry selected"},
		{"drag the selection", "to the other pane: move; with Ctrl, copy, until the release"},
		{"the viewer", "click it for its keys; wheel scrolls, with Ctrl zooms an image"},
		{"back, forward buttons", "the parent directory, and back down"},
		{"a pane's path", "click a directory in it to go there"},
		{"wheel, scrollbar", "scroll"},
		{"F-key bar", "run the key clicked"},
	}
	findHelp = [][2]string{
		{"a letter", "find a name by its start; the box goes after a pause"},
		{"↑ ↓", "the previous or the next name it starts"},
		{"Enter, Esc", "open the name found, or close the box"},
	}
	hexHelp = [][2]string{
		{"0-9 a-f", "set the nibble under the cursor, and step on"},
		{"Shift+Tab, a click", "type characters in the text column, or hex again"},
		{"Backspace", "put the byte before back as it was"},
		{"F2", "write the changed bytes, orange, into the file"},
	}
)

// table is the bindings of the mode on screen
func (a *app) table() []binding {
	switch {
	case a.view != nil && a.view.focused:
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
	if ev.Action == terminal.KeyRelease {
		return // releases are asked for so a lone Ctrl reaches a drag; a key acts going down
	}
	ev = fkeyAlias(ev)
	if a.dispatch(globalKeys, ev) {
		return
	}
	a.leaving = false
	switch {
	case a.help != nil:
		a.helpKey(ev)
	case a.view != nil && a.view.focused:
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
	case a.find != nil && a.findKey(ev):
	case a.dispatch(browseKeys, ev):
	default:
		a.typeAhead(ev)
	}
}

func (a *app) paste(text string) {
	switch {
	case a.field != nil:
		a.field.tf.Paste(text)
	case a.view != nil && a.view.focused && a.view.search != nil:
		a.view.search.Paste(text)
	case a.edit != nil && a.edit.hx == nil:
		a.edit.st.InsertString(text)
		a.edit.dirty = true
	case a.find != nil:
		a.find.tf.Paste(text)
		a.find.at = time.Now()
		a.panes[a.active].seek(a.find.tf.Value(), 0)
	}
}

func (a *app) cmdRedraw(terminal.Event) { a.term.Sync() }

func (a *app) cmdHelp(terminal.Event) { a.help = tui.NewViewportScroll() }

func (a *app) cmdSuspend(terminal.Event) {
	if err := a.term.Suspend(); err != nil {
		a.say(tui.ToastWarning, err.Error())
	}
}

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

// finder is the type-ahead's box: the start of a name, which the cursor seeks,
// up for findLapse after its last key and blinking for findFade more
type finder struct {
	tf *tui.TextFieldState
	at time.Time
}

// typeAhead opens the find box on a letter that runs no command
func (a *app) typeAhead(ev terminal.Event) {
	if ev.Key != terminal.KeyRune || ev.Modifiers != 0 || ev.Rune < ' ' {
		return
	}
	a.find = &finder{tf: tui.NewTextFieldState(string(ev.Rune)), at: time.Now()}
	a.panes[a.active].seek(a.find.tf.Value(), 0)
}

// findKey edits the find box, steps through its names, opens one or closes the
// box, and reports whether it took the key; another key closes the box and goes
// on as it would
func (a *app) findKey(ev terminal.Event) bool {
	f, p := a.find, a.panes[a.active]
	switch {
	case ev.Key == terminal.KeyEscape:
		a.find = nil
		return true
	case ev.Key == terminal.KeyEnter:
		a.find = nil
		a.cmdOpen(ev)
		return true
	case ev.Key == terminal.KeyUp || ev.Key == terminal.KeyDown:
		step := 1
		if ev.Key == terminal.KeyUp {
			step = -1
		}
		p.seek(f.tf.Value(), step)
	case ev.Key == terminal.KeyRune && ev.Modifiers == 0, ev.Key == terminal.KeyBackspace, ev.Key == terminal.KeyDelete,
		ev.Key == terminal.KeyLeft, ev.Key == terminal.KeyRight, ev.Key == terminal.KeyHome, ev.Key == terminal.KeyEnd:
		f.tf.HandleKey(ev.Key, ev.Rune, ev.Modifiers)
		if f.tf.Value() == "" {
			a.find = nil
			return true
		}
		p.seek(f.tf.Value(), 0)
	default:
		a.find = nil
		return false
	}
	f.at = time.Now()
	return true
}

// geometry is where the last frame drew what the pointer can hit
type geometry struct {
	box    [2]tui.Region // each pane, its border included
	list   [2]tui.Region // its rows
	bar    [2]tui.Region // its scrollbar
	title  [2]tui.Region // its path on the top border
	path   [2]string     // the path as shown there, cut short at its start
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
	gesturePaint               // pressed on an unselected row: the rows from it to the pointer are selected
	gesturePending             // pressed on a selected row, or with Ctrl: a release in place decides, a move drags
	gestureDrag                // the selection travels to the other pane
	gestureScroll              // a scrollbar's thumb is held
)

// gesture is what the held button does, the modifiers read from each report,
// so one pressed or let go before the release counts
type gesture struct {
	kind   gestureKind
	pane   int
	row    int             // the entry pressed
	y      int             // the screen row pressed
	was    bool            // the entry pressed was selected before the press
	base   map[string]bool // the selection before a paint, which Ctrl or Shift keeps
	px, py int             // the pointer
	mods   terminal.Modifier
	thumb  tui.ScrollDrag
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
	case a.view != nil && (in(a.geom.box[a.view.pane], ev.MouseX, ev.MouseY) || a.g.kind == gestureScroll && a.g.pane == a.view.pane):
		a.viewMouse(ev)
		return
	}
	switch ev.MouseAction {
	case terminal.MouseActionPress:
		switch ev.MouseBtn {
		case terminal.MouseBtnLeft, terminal.MouseBtnMiddle, terminal.MouseBtnRight:
			a.press(ev)
		case terminal.MouseBtnWheelUp:
			a.wheel(ev, -3)
		case terminal.MouseBtnWheelDown:
			a.wheel(ev, 3)
		case terminal.MouseBtnBack, terminal.MouseBtnForward:
			if i := a.paneAt(ev.MouseX, ev.MouseY); i >= 0 && a.edit == nil && a.view == nil {
				a.active = i
				if ev.MouseBtn == terminal.MouseBtnBack {
					a.cmdParent(ev)
				} else {
					a.forward(a.panes[i])
				}
			}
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
	a.field, a.asking, a.preview, a.find = nil, false, nil, nil // a click elsewhere drops what waited
	if in(a.geom.fkeys, x, y) {
		if ev.MouseBtn == terminal.MouseBtnLeft {
			a.fkeyAt(x)
		}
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
	if a.edit != nil {
		return
	}
	if a.view != nil {
		a.view.focused = false
	}
	a.active = i
	p := a.panes[i]
	if in(a.geom.title[i], x, y) {
		a.climb(p, x-a.geom.title[i].X, a.geom.path[i])
		return
	}
	if bar := a.geom.bar[i]; in(bar, x, y) {
		a.g = gesture{kind: gestureScroll, pane: i}
		p.scroll.ScrollTo(a.g.thumb.Press(y-bar.Y, bar.H, p.scroll.Offset, p.scroll.Visible, p.scroll.Total))
		p.keepCursor()
		return
	}
	list := a.geom.list[i]
	if !in(list, x, y) {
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
	case ev.MouseBtn == terminal.MouseBtnMiddle:
		p.toggle(row)
	case ev.MouseBtn == terminal.MouseBtnRight || ev.Modifiers&terminal.ModShift != 0:
		p.span(p.anchorRow(row), row)
	case ev.Modifiers&terminal.ModCtrl != 0 || p.sel[name]:
		a.g = gesture{kind: gesturePending, pane: i, row: row, y: y, was: p.sel[name], mods: ev.Modifiers}
		if !p.sel[name] {
			p.sel[name], p.anchor = true, name
		}
	default:
		a.g = gesture{kind: gesturePaint, pane: i, row: row, y: y, py: y, base: maps.Clone(p.sel)}
		clear(p.sel)
		p.sel[name], p.anchor = true, name
	}
}

func (a *app) dragTo(ev terminal.Event) {
	g := &a.g
	g.px, g.py, g.mods = ev.MouseX, ev.MouseY, ev.Modifiers
	switch g.kind {
	case gestureScroll:
		p, bar := a.panes[g.pane], a.geom.bar[g.pane]
		p.scroll.ScrollTo(g.thumb.Drag(ev.MouseY-bar.Y, bar.H, p.scroll.Offset, p.scroll.Visible, p.scroll.Total))
		p.keepCursor()
	case gesturePaint:
		a.paint()
	case gesturePending:
		if ev.MouseY == g.y && a.paneAt(ev.MouseX, ev.MouseY) == g.pane {
			return
		}
		g.kind = gestureDrag
		a.uncover()
		fallthrough
	case gestureDrag:
		a.aim(ev)
	}
}

// paint selects the rows from the one pressed to the pointer's, beside what
// was selected before while Ctrl or Shift is held, scrolling a row toward a
// pointer past the list's edge
func (a *app) paint() {
	g := &a.g
	p, list, y := a.panes[g.pane], a.geom.list[g.pane], g.py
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
	if g.mods&(terminal.ModCtrl|terminal.ModShift) != 0 {
		maps.Copy(p.sel, g.base)
	}
	p.span(g.row, row)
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

// release ends the gesture as the release's modifiers say: a press in place
// with Ctrl unselects an entry it found selected, without collapses the
// selection to it
func (a *app) release(ev terminal.Event) {
	g := a.g
	a.g.kind = gestureNone
	switch g.kind {
	case gestureScroll:
		a.g.thumb.Release()
	case gesturePaint:
		a.g.kind, a.g.py, a.g.mods = gesturePaint, ev.MouseY, ev.Modifiers
		a.paint()
		a.g.kind = gestureNone
	case gesturePending:
		p := a.panes[g.pane]
		if !p.selectable(g.row) {
			return
		}
		name := p.entries[g.row].name
		switch {
		case ev.Modifiers&terminal.ModCtrl != 0 && g.was:
			delete(p.sel, name)
		case ev.Modifiers&terminal.ModCtrl == 0 && g.was:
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

// climb goes to the directory of p's path that column x of the shown path
// falls in, the path cut short at its start; the current one does nothing
func (a *app) climb(p *pane, x int, shown string) {
	full, vis := []rune(p.dir), []rune(shown)
	end := len(full) - len(vis) + x
	if x >= len(vis) || end < 0 {
		return
	}
	for end < len(full) && full[end] != filepath.Separator {
		end++
	}
	if end == len(full) {
		return
	}
	dir := string(full[:end])
	if dir == "" {
		dir = string(filepath.Separator)
	}
	if rel, err := filepath.Rel(dir, p.dir); err == nil && rel != "." {
		a.up(p, dir, strings.Split(rel, string(filepath.Separator)))
	}
}
