package fm

import (
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"unicode/utf8"

	"github.com/lixenwraith/color"
	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/tui"
)

const editCap = 4 << 20 // bytes the editor opens

// editor is F4's state: a file open over the other pane, as text or, for a
// binary file or after F6, as hex
type editor struct {
	pane   int
	path   string // the file's, links resolved
	st     *tui.EditorState
	hx     *hexView // the bytes, while F6 shows them
	dirty  bool     // the text changed, or bytes the hex view gave back
	warned bool     // Esc pressed once over unsaved changes
}

// changed reports changes not saved, in the text or in the bytes on screen
func (e *editor) changed() bool { return e.dirty || e.hx != nil && e.hx.dirty() }

// cmdEdit edits the file under the cursor over the other pane
func (a *app) cmdEdit(terminal.Event) {
	p := a.panes[a.active]
	if e, ok := p.at(); ok && !e.dir {
		a.editFile(p.path(e.name))
		return
	}
	a.say(tui.ToastWarning, "F4 edits a file")
}

// editFile opens path, through a link, in the editor: as text, or as hex where
// it is binary
func (a *app) editFile(path string) {
	if a.view != nil {
		if !a.keepBytes() {
			return
		}
		a.view = nil
	}
	path, err := filepath.EvalSymlinks(path)
	var fi os.FileInfo
	if err == nil {
		fi, err = os.Stat(path)
	}
	var data []byte
	switch {
	case err != nil:
	case !fi.Mode().IsRegular():
		err = &os.PathError{Op: "edit", Path: path, Err: syscall.EINVAL}
	case fi.Size() > editCap:
		a.say(tui.ToastWarning, filepath.Base(path)+" is over "+human(editCap)+": F3 views it, and F6 there edits its bytes")
		return
	default:
		data, err = os.ReadFile(path)
	}
	if err != nil {
		a.say(tui.ToastError, err.Error())
		return
	}
	e := &editor{pane: a.other(), path: path, st: tui.NewEditorState(string(data))}
	if isBinary(data) {
		e.hx = newHex(data, 0)
	}
	a.edit = e
	a.preview, a.asking = nil, false
}

// editKey runs the hex view's keys while it shows, then the editor's bindings,
// and else hands the key to the text, which is changed where a line count or
// the cursor's line moved
func (a *app) editKey(ev terminal.Event) {
	e := a.edit
	if e.hx != nil && e.hx.key(ev) {
		e.warned = false
		return
	}
	if a.dispatch(editKeys, ev) || e.hx != nil {
		return
	}
	e.warned = false
	st := e.st
	n, line := len(st.Lines), st.CursorLine
	before := st.Lines[line]
	if st.HandleKey(ev.Key, ev.Rune, ev.Modifiers) && (len(st.Lines) != n || st.Lines[min(line, len(st.Lines)-1)] != before) {
		e.dirty = true
	}
}

// cmdTab types a tab into the text; in hex it switches the column typed in
func (a *app) cmdTab(terminal.Event) {
	if e := a.edit; e.hx != nil {
		e.hx.text, e.hx.low = !e.hx.text, false
		return
	}
	a.edit.st.Insert('\t')
	a.edit.dirty = true
}

// cmdEditHex shows the text as bytes in hex, and the bytes as text again
func (a *app) cmdEditHex(terminal.Event) {
	e := a.edit
	if e.hx == nil {
		data := []byte(e.st.Value())
		e.hx = newHex(data, offsetOf(e.st))
		return
	}
	if e.hx.dirty() {
		e.dirty = true
	}
	at := e.hx.cursor
	e.st = tui.NewEditorState(string(e.hx.data))
	e.hx = nil
	e.st.CursorLine, e.st.CursorCol = lineCol(e.st, at)
}

// offsetOf is the byte offset of the text's cursor
func offsetOf(st *tui.EditorState) int {
	off := 0
	for _, l := range st.Lines[:st.CursorLine] {
		off += len(l) + 1
	}
	l := st.Lines[st.CursorLine]
	col := 0
	for i := range l {
		if col == st.CursorCol {
			return off + i
		}
		col++
	}
	return off + len(l)
}

// lineCol is the line and the column, in runes, of byte off of the text
func lineCol(st *tui.EditorState, off int) (int, int) {
	for k, l := range st.Lines {
		if off <= len(l) || k == len(st.Lines)-1 {
			return k, utf8.RuneCountInString(l[:min(off, len(l))])
		}
		off -= len(l) + 1
	}
	return 0, 0
}

func (a *app) cmdSave(terminal.Event) {
	if err := a.edit.save(); err != nil {
		a.say(tui.ToastError, err.Error())
		return
	}
	a.say(tui.ToastSuccess, "Saved "+filepath.Base(a.edit.path))
}

func (a *app) cmdCloseEdit(ev terminal.Event) {
	if e := a.edit; e.changed() && !e.warned {
		e.warned = true
		a.say(tui.ToastWarning, "Unsaved changes: F2 saves, Esc again leaves them")
		return
	}
	a.edit = nil
	a.cmdReload(ev)
}

// save writes the text, or the bytes on screen, whole: to a new file renamed
// over the old, so a failed write leaves the old one as it was, or in place
// where the file has other hard links, which a rename would part from it
func (e *editor) save() error {
	fi, err := os.Stat(e.path)
	if err != nil {
		return err
	}
	var data []byte
	if e.hx != nil {
		data = e.hx.data
	} else {
		data = []byte(e.st.Value())
	}
	st, _ := fi.Sys().(*syscall.Stat_t)
	if st != nil && st.Nlink > 1 {
		if err := os.WriteFile(e.path, data, fi.Mode().Perm()); err != nil {
			return err
		}
		e.saved()
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(e.path), ".fm-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(fi.Mode().Perm())
	}
	if err == nil && st != nil {
		_ = tmp.Chown(int(st.Uid), int(st.Gid)) // keeps the owner where fm may give it
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), e.path)
	}
	if err == nil {
		e.saved()
	}
	return err
}

func (e *editor) saved() {
	e.dirty = false
	if e.hx != nil {
		clear(e.hx.orig)
	}
}

// editClick puts the editor's cursor where x, y points
func (a *app) editClick(x, y int) {
	if e := a.edit; e.hx != nil {
		e.hx.click(x, y)
		return
	}
	t, st := a.geom.text, a.edit.st
	if !in(t, x, y) {
		return
	}
	st.CursorLine = min(st.ScrollY+y-t.Y, len(st.Lines)-1)
	st.CursorCol = min(st.ScrollX+x-t.X, utf8.RuneCountInString(st.Lines[st.CursorLine]))
}

func (a *app) drawEditor(r tui.Region) {
	e := a.edit
	title := "edit " + filepath.Base(e.path)
	if e.changed() {
		title += " +"
	}
	inner := r.Pane(tui.PaneOpts{Title: title, Border: tui.LineRounded, BorderFg: th.orange, TitleFg: th.orange, Bg: th.bg})
	a.geom.box[e.pane] = r
	if e.hx != nil {
		e.hx.draw(inner, func(int) (color.RGB, bool) { return color.RGB{}, false })
		return
	}
	inner.Editor(e.st, tui.EditorOpts{LineNumbers: true, Border: tui.LineNone, Focused: true, Style: tui.EditorStyle{
		TextFg: th.fg, TextBg: th.bg, CursorFg: th.bg, CursorBg: th.fg, LineNumFg: th.dim, LineNumBg: th.bg,
		CurrentLineBg: th.cursorIdle, BorderFg: th.border}})
	gut := len(strconv.Itoa(len(e.st.Lines))) + 1
	a.geom.text = inner.Sub(gut, 0, inner.W-gut, inner.H)
}
