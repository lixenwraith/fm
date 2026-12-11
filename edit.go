package fm

import (
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"unicode/utf8"

	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/tui"
)

const editCap = 4 << 20 // bytes the editor opens

// editor is F4's state: a text file open over the other pane
type editor struct {
	pane   int
	path   string // the file's, links resolved
	st     *tui.EditorState
	dirty  bool
	warned bool // Esc pressed once over unsaved changes
}

func (a *app) cmdEdit(terminal.Event) {
	p := a.panes[a.active]
	e, ok := p.at()
	if !ok || e.dir {
		a.say(tui.ToastWarning, "F4 edits a file")
		return
	}
	path, err := filepath.EvalSymlinks(p.path(e.name))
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
		a.say(tui.ToastWarning, e.name+" is over "+human(editCap)+": F3 views it")
		return
	default:
		data, err = os.ReadFile(path)
	}
	if err != nil {
		a.say(tui.ToastError, err.Error())
		return
	}
	if isBinary(data) {
		a.say(tui.ToastWarning, e.name+" is binary: F3 views it")
		return
	}
	a.edit = &editor{pane: a.other(), path: path, st: tui.NewEditorState(string(data))}
	a.preview, a.asking = nil, false
}

// editKey runs the editor's bindings, and else hands the key to the text,
// which is changed where a line count or the cursor's line moved
func (a *app) editKey(ev terminal.Event) {
	e := a.edit
	if a.dispatch(editKeys, ev) {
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

func (a *app) cmdTab(terminal.Event) {
	a.edit.st.Insert('\t')
	a.edit.dirty = true
}

func (a *app) cmdSave(terminal.Event) {
	if err := a.edit.save(); err != nil {
		a.say(tui.ToastError, err.Error())
		return
	}
	a.say(tui.ToastSuccess, "Saved "+filepath.Base(a.edit.path))
}

func (a *app) cmdCloseEdit(ev terminal.Event) {
	if e := a.edit; e.dirty && !e.warned {
		e.warned = true
		a.say(tui.ToastWarning, "Unsaved changes: F2 saves, Esc again leaves them")
		return
	}
	a.edit = nil
	a.cmdReload(ev)
}

// save writes the text whole: to a new file renamed over the old, so a failed
// write leaves the old one as it was, or in place where the file has other
// hard links, which a rename would part from it
func (e *editor) save() error {
	fi, err := os.Stat(e.path)
	if err != nil {
		return err
	}
	data := e.st.Value()
	st, _ := fi.Sys().(*syscall.Stat_t)
	if st != nil && st.Nlink > 1 {
		if err := os.WriteFile(e.path, []byte(data), fi.Mode().Perm()); err != nil {
			return err
		}
		e.dirty = false
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(e.path), ".fm-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(data)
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
		e.dirty = false
	}
	return err
}

// editClick puts the editor's cursor where x, y points
func (a *app) editClick(x, y int) {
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
	if e.dirty {
		title += " +"
	}
	inner := r.Pane(tui.PaneOpts{Title: title, Border: tui.LineRounded, BorderFg: th.orange, TitleFg: th.orange, Bg: th.bg})
	a.geom.box[e.pane] = r
	inner.Editor(e.st, tui.EditorOpts{LineNumbers: true, Border: tui.LineNone, Focused: true, Style: tui.EditorStyle{
		TextFg: th.fg, TextBg: th.bg, CursorFg: th.bg, CursorBg: th.fg, LineNumFg: th.dim, LineNumBg: th.bg,
		CurrentLineBg: th.cursorIdle, BorderFg: th.border}})
	gut := len(strconv.Itoa(len(e.st.Lines))) + 1
	a.geom.text = inner.Sub(gut, 0, inner.W-gut, inner.H)
}
