package fm

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lixenwraith/color"
	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/tui"
)

const (
	viewCap   = 8 << 20                // bytes the viewer reads of a file
	maxMatch  = 5000                   // matches a search keeps
	quickRest = 150 * time.Millisecond // the list's cursor rests this long before the viewer reads its file
)

// viewer is F3's state: a file over the other pane, as text, as hex it edits,
// as an image, or as its statistics. It takes the keys until Tab gives them to
// the list, and then shows the file under the list's cursor, as Midnight
// Commander's quick view does.
type viewer struct {
	pane    int  // the pane it covers
	focused bool // it takes the keys
	want    string
	wantAt  time.Time // quick view reads want once the cursor has rested here

	path    string
	err     error // why the file shows nothing
	isDir   bool  // the path is a directory, named alone
	info    fs.FileInfo
	data    []byte
	partial bool // the file holds more than data
	stats   fileStats
	lines   []int    // where each line starts
	pic     *picture // the file read as an image

	hex      bool // its bytes, F6's
	keepHex  bool // F6 chose them, and quick view keeps them
	showInfo bool // its statistics, F8's
	hx       *hexView
	top      int // the first line shown, as text
	left     int // the first column shown, as text
	rows     int // rows the body showed, as last drawn

	starts []int // where the matches start
	patLen int
	match  int // the current match, -1 for none
	search *tui.TextFieldState
	warned bool // Esc or F5 pressed once over changed bytes
}

// fileStats is what the viewer measures of the bytes it read
type fileStats struct {
	text     bool
	utf8     bool
	lf, crlf int
	longest  int     // runes in the longest line
	entropy  float64 // bits a byte
	classes  [5]int  // printable, white space, control, high, NUL
	hist     [256]int
}

var classNames = [5]string{"printable", "space", "control", "high", "NUL"}

// cmdView views the file under the cursor over the other pane; a directory is
// entered
func (a *app) cmdView(ev terminal.Event) {
	p := a.panes[a.active]
	switch e, ok := p.at(); {
	case !ok:
	case e.dir:
		a.cmdOpen(ev)
	default:
		a.openView(p.path(e.name))
	}
}

// openView shows path in the viewer, with the keys
func (a *app) openView(path string) {
	if a.edit != nil {
		return
	}
	if a.view == nil {
		a.view = &viewer{pane: a.other()}
	}
	v := a.view
	v.focused, v.want = true, ""
	if path != v.path || v.err != nil {
		if !a.keepBytes() {
			return
		}
		v.load(path)
	}
}

// keepBytes reports whether the viewer may let go of its file: true unless it
// holds changed bytes, which it then says how to keep or drop
func (a *app) keepBytes() bool {
	v := a.view
	if v == nil || v.hx == nil || !v.hx.dirty() {
		return true
	}
	how := "F2 saves them, F5 drops them"
	if !v.focused {
		how = "Tab, then " + how
	}
	a.say(tui.ToastWarning, "Changed bytes in "+filepath.Base(v.path)+": "+how)
	return false
}

// load reads path into the viewer: text, hex for binary or where F6 chose it,
// or an image; the statistics stay up where F8 put them
func (v *viewer) load(path string) {
	*v = viewer{pane: v.pane, focused: v.focused, path: path, keepHex: v.keepHex, showInfo: v.showInfo, match: -1}
	fi, err := os.Stat(path)
	if err == nil && fi.IsDir() {
		v.info, v.isDir = fi, true
		return
	}
	if err = v.read(); err != nil {
		v.err = err
		return
	}
	v.pic, v.err = openPicture(path, v.data, !v.partial)
	v.hex = v.keepHex || v.pic == nil && (!v.stats.text || v.err != nil)
	if v.hex {
		v.hx = newHex(v.data, 0)
	}
}

// read reads the file, through a link, as far as viewCap, and measures it
func (v *viewer) read() error {
	f, err := os.Open(v.path)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s: not a regular file", filepath.Base(v.path))
	}
	data, err := io.ReadAll(io.LimitReader(f, viewCap))
	if err != nil {
		return err
	}
	v.info, v.data, v.partial = fi, data, fi.Size() > int64(len(data))
	v.stats = measure(data)
	v.lineStarts()
	return nil
}

// lineStarts finds where each line starts, again after the bytes change
func (v *viewer) lineStarts() {
	v.lines = append(v.lines[:0], 0)
	for i, c := range v.data {
		if c == '\n' && i+1 < len(v.data) {
			v.lines = append(v.lines, i+1)
		}
	}
}

func measure(b []byte) fileStats {
	s := fileStats{text: !isBinary(b), utf8: utf8.Valid(b)}
	for _, c := range b {
		s.hist[c]++
		switch {
		case c == 0:
			s.classes[4]++
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			s.classes[1]++
		case c < 0x20 || c == 0x7f:
			s.classes[2]++
		case c >= 0x80:
			s.classes[3]++
		default:
			s.classes[0]++
		}
	}
	for _, n := range s.hist {
		if n > 0 {
			p := float64(n) / float64(len(b))
			s.entropy -= p * math.Log2(p)
		}
	}
	line := 0
	for i := 0; i < len(b); {
		r, size := utf8.DecodeRune(b[i:])
		if r == '\n' {
			s.lf++
			if i > 0 && b[i-1] == '\r' {
				s.crlf++
			}
			s.longest, line = max(s.longest, line), 0
		} else {
			line++
		}
		i += size
	}
	s.longest = max(s.longest, line)
	return s
}

// isBinary reports a NUL, or controls over three tenths of the first KiB
func isBinary(b []byte) bool {
	n, bad := min(len(b), 1024), 0
	for _, c := range b[:n] {
		if c == 0 {
			return true
		}
		if c < 0x09 || c > 0x0d && c < 0x20 {
			bad++
		}
	}
	return bad*10 > n*3
}

// line appends line k as text to b from column left, as far as w columns and
// one more, so a cut shows: its ending dropped, its tabs to the next fourth
// column
func (v *viewer) line(b []byte, k, left, w int) []byte {
	end := len(v.data)
	if k+1 < len(v.lines) {
		end = v.lines[k+1]
	}
	s, col := bytes.TrimRight(v.data[v.lines[k]:end], "\r\n"), 0
	for len(s) > 0 {
		r, size := utf8.DecodeRune(s)
		s = s[size:]
		n := 1
		if r == '\t' {
			r, n = ' ', 4-col%4
		}
		for ; n > 0; n-- {
			if col > left+w {
				return b
			}
			if col >= left {
				b = utf8.AppendRune(b, r)
			}
			col++
		}
	}
	return b
}

func (v *viewer) lineOf(off int) int { return sort.SearchInts(v.lines, off+1) - 1 }

// find marks every match of q, bytes in hex where q reads as hex, and moves to
// the first at or after the view
func (v *viewer) find(q string) (tui.ToastSeverity, string) {
	pat, ok := decodeHex(q)
	if !ok {
		pat = []byte(q)
	}
	v.patLen, v.starts, v.match = len(pat), v.starts[:0], -1
	for off := 0; len(pat) > 0 && len(v.starts) < maxMatch; {
		i := bytes.Index(v.data[off:], pat)
		if i < 0 {
			break
		}
		v.starts = append(v.starts, off+i)
		off += i + 1
	}
	if len(v.starts) == 0 {
		return tui.ToastWarning, "No match for " + q
	}
	at := v.lines[v.top]
	if v.hex {
		at = v.hx.cursor
	}
	v.match = sort.SearchInts(v.starts, at) % len(v.starts)
	v.show()
	return tui.ToastSuccess, plural(len(v.starts), "match", "matches")
}

// show brings the current match into view
func (v *viewer) show() {
	if v.hex {
		v.hx.move(v.starts[v.match])
		return
	}
	v.top = max(0, v.lineOf(v.starts[v.match])-2)
}

func decodeHex(s string) ([]byte, bool) {
	t := strings.ToLower(strings.NewReplacer(" ", "", "0x", "").Replace(s))
	if t == "" || len(t)%2 != 0 {
		return nil, false
	}
	out := make([]byte, len(t)/2)
	for i := range out {
		n, err := strconv.ParseUint(t[2*i:2*i+2], 16, 8)
		if err != nil {
			return nil, false
		}
		out[i] = byte(n)
	}
	return out, true
}

// scrollRange is the view's first row and how many rows it has, as text or hex
func (v *viewer) scrollRange() (offset, total int) {
	if v.hex {
		return v.hx.scrollRange()
	}
	return v.top, len(v.lines)
}

// scrollTo shows row o first, the hex cursor taken along into view
func (v *viewer) scrollTo(o int) {
	if v.hex {
		v.hx.scrollTo(o)
		return
	}
	v.top = max(0, min(o, len(v.lines)-v.rows))
}

// scrolls reports whether the body shows rows of text or hex, which scroll and
// are searched, rather than an image, the statistics or a note
func (v *viewer) scrolls() bool {
	return !v.isDir && !v.showInfo && (v.hex || v.pic == nil && v.err == nil)
}

// viewKey runs the search box, then the hex editor, then the viewer's
// bindings
func (a *app) viewKey(ev terminal.Event) {
	v := a.view
	switch {
	case v.search != nil:
		a.searchKey(ev)
	case v.hex && !v.showInfo && v.hx.key(ev):
		v.warned = false
	default:
		a.dispatch(viewKeys, ev)
	}
}

func (a *app) searchKey(ev terminal.Event) {
	v := a.view
	switch ev.Key {
	case terminal.KeyEscape:
		v.search = nil
	case terminal.KeyEnter:
		q := v.search.Value()
		v.search = nil
		if q != "" && v.scrolls() {
			a.say(v.find(q))
		}
	default:
		v.search.HandleKey(ev.Key, ev.Rune, ev.Modifiers)
	}
}

// cmdCloseView closes the viewer, once more over changed bytes
func (a *app) cmdCloseView(terminal.Event) {
	if v := a.view; v.hx != nil && v.hx.dirty() && !v.warned {
		v.warned = true
		a.say(tui.ToastWarning, "Changed bytes: F2 saves them, Esc again drops them")
		return
	}
	a.view = nil
}

// cmdViewFocus gives the keys to the list, where the viewer follows the cursor
func (a *app) cmdViewFocus(terminal.Event) {
	a.view.focused = false
	a.follow()
}

// follow has quick view read the file under the list's cursor once the cursor
// rests there
func (a *app) follow() {
	v := a.view
	if v == nil || v.focused {
		return
	}
	path := ""
	if e, ok := a.panes[a.active].at(); ok && e.name != up {
		path = a.panes[a.active].path(e.name)
	}
	if path != v.path && path != v.want {
		v.want, v.wantAt = path, time.Now()
	}
}

// quick reads the file quick view waits on once the cursor has rested, unless
// the viewer holds changed bytes
func (a *app) quick() {
	v := a.view
	if v == nil || v.want == "" || time.Since(v.wantAt) < quickRest {
		return
	}
	path := v.want
	if v.want = ""; a.keepBytes() {
		v.load(path)
	}
}

// cmdViewEdit trades the viewer for the editor on the same file
func (a *app) cmdViewEdit(terminal.Event) {
	if v := a.view; !v.isDir && v.info != nil && a.keepBytes() {
		a.view = nil
		a.editFile(v.path)
	}
}

func (a *app) cmdReloadView(terminal.Event) {
	if v := a.view; v.hx != nil && v.hx.dirty() && !v.warned {
		v.warned = true
		a.say(tui.ToastWarning, "Changed bytes: F5 again drops them")
		return
	}
	a.view.reload()
}

// watch reads the file again where its size or its time moved, as a pane reads
// its directory, unless bytes are changed
func (v *viewer) watch() {
	if v.info == nil || v.isDir || v.hx != nil && v.hx.dirty() {
		return
	}
	if fi, err := os.Stat(v.path); err == nil && (fi.Size() != v.info.Size() || !fi.ModTime().Equal(v.info.ModTime())) {
		v.reload()
	}
}

// reload reads the file again, the view where it stood, or at the new end where
// it showed the end, so a file written to as it is viewed is followed; its
// matches and changed bytes are dropped
func (v *viewer) reload() {
	old := *v
	v.load(v.path)
	if v.isDir || v.info == nil {
		return
	}
	if v.pic != nil && old.pic != nil {
		v.pic.zoom, v.pic.cx, v.pic.cy = old.pic.zoom, old.pic.cx, old.pic.cy
	}
	v.rows, v.left = old.rows, old.left
	if v.hex = old.hex; v.hex {
		if v.hx == nil {
			v.hx = newHex(v.data, 0)
		}
		if h := old.hx; h != nil {
			v.hx.lay, v.hx.rows, v.hx.row, v.hx.text = h.lay, h.rows, h.row, h.text
			c := h.cursor
			if c >= len(old.data)-1 {
				c = len(v.data) - 1
			}
			v.hx.move(c)
		}
	}
	v.top = min(old.top, len(v.lines)-1)
	if old.top+old.rows >= len(old.lines) {
		v.top = max(0, len(v.lines)-v.rows)
	}
}

// cmdHex shows the bytes in hex, which typing edits, or the text or the image
// again
func (a *app) cmdHex(terminal.Event) {
	v := a.view
	if v.isDir || v.info == nil {
		return
	}
	v.showInfo = false
	if v.hex = !v.hex; v.hex {
		if v.hx == nil {
			v.hx = newHex(v.data, v.lines[v.top])
		}
		v.keepHex = true
		return
	}
	v.keepHex = false
	v.lineStarts() // the bytes may have changed
	v.top = max(0, min(v.lineOf(v.hx.cursor), len(v.lines)-1))
}

func (a *app) cmdInfo(terminal.Event) {
	if v := a.view; !v.isDir && v.info != nil {
		v.showInfo = !v.showInfo
	}
}

// cmdSaveView writes the bytes changed in hex into the file in place
func (a *app) cmdSaveView(terminal.Event) {
	v := a.view
	if v.hx == nil || !v.hx.dirty() {
		a.say(tui.ToastInfo, "No bytes changed: F6 shows them in hex, where typing changes them")
		return
	}
	n := len(v.hx.orig)
	fi, err := v.hx.patch(v.path, v.info)
	if err != nil {
		a.say(tui.ToastError, err.Error())
		return
	}
	v.info, v.warned = fi, false
	a.say(tui.ToastSuccess, "Saved "+plural(n, "byte", "bytes")+" to "+filepath.Base(v.path))
}

func (a *app) cmdSearch(terminal.Event) {
	if a.view.scrolls() {
		a.view.search = tui.NewTextFieldState("")
	}
}

func (a *app) cmdMatch(ev terminal.Event) {
	v := a.view
	if len(v.starts) == 0 || !v.scrolls() {
		return
	}
	step := 1
	if ev.Rune == 'N' {
		step = len(v.starts) - 1
	}
	v.match = (v.match + step) % len(v.starts)
	v.show()
}

// image is the picture the body shows, nil where it shows none
func (v *viewer) image() *picture {
	if v.hex || v.showInfo {
		return nil
	}
	return v.pic
}

// cmdZoom zooms an image in or out, to 1:1, or to fit
func (a *app) cmdZoom(ev terminal.Event) {
	p := a.view.image()
	if p == nil {
		return
	}
	switch ev.Rune {
	case '+', '=':
		p.step(1)
	case '-':
		p.step(-1)
	case '0':
		p.zoom = 100
	case 'f':
		p.zoom = 0
	}
}

// cmdViewMove scrolls the text, or pans the image
func (a *app) cmdViewMove(ev terminal.Event) {
	v := a.view
	if p := v.image(); p != nil {
		f := p.last
		dx, dy := max(1, f.vw/8), max(1, f.vh/8)
		switch ev.Key {
		case terminal.KeyUp:
			p.pan(0, -dy)
		case terminal.KeyDown:
			p.pan(0, dy)
		case terminal.KeyLeft:
			p.pan(-dx, 0)
		case terminal.KeyRight:
			p.pan(dx, 0)
		case terminal.KeyPageUp:
			p.pan(0, -f.vh)
		case terminal.KeyPageDown:
			p.pan(0, f.vh)
		}
		return
	}
	if !v.scrolls() || v.hex {
		return
	}
	page := max(1, v.rows-1)
	switch ev.Key {
	case terminal.KeyUp:
		v.scrollTo(v.top - 1)
	case terminal.KeyDown:
		v.scrollTo(v.top + 1)
	case terminal.KeyPageUp:
		v.scrollTo(v.top - page)
	case terminal.KeyPageDown:
		v.scrollTo(v.top + page)
	case terminal.KeyHome:
		v.top, v.left = 0, 0
	case terminal.KeyEnd:
		v.scrollTo(len(v.lines))
	case terminal.KeyLeft:
		v.left = max(0, v.left-8)
	case terminal.KeyRight:
		v.left += 8
	}
}

// viewMouse runs the pointer over the viewer's pane, which a press gives the
// keys: the wheel scrolls the rows or pans the image, with Ctrl zooms it; a
// press in hex puts the cursor there; the scrollbar is dragged
func (a *app) viewMouse(ev terminal.Event) {
	v, bar := a.view, a.geom.scroll
	x, y := ev.MouseX, ev.MouseY
	switch {
	case ev.MouseBtn == terminal.MouseBtnWheelUp || ev.MouseBtn == terminal.MouseBtnWheelDown:
		by := 3
		if ev.MouseBtn == terminal.MouseBtnWheelUp {
			by = -3
		}
		switch p := v.image(); {
		case p != nil && ev.Modifiers&terminal.ModCtrl != 0:
			p.step(-by / 3)
		case p != nil:
			p.pan(0, by)
		case v.scrolls():
			o, _ := v.scrollRange()
			v.scrollTo(o + by)
		}
	case ev.MouseAction == terminal.MouseActionPress && v.scrolls() && in(bar, x, y):
		v.focused = true
		o, total := v.scrollRange()
		a.g = gesture{kind: gestureScroll, pane: v.pane}
		v.scrollTo(a.g.thumb.Press(y-bar.Y, bar.H, o, v.rows, total))
	case ev.MouseAction == terminal.MouseActionPress:
		v.focused = true
		if v.hex && !v.showInfo {
			v.hx.click(x, y)
		}
	case ev.MouseAction == terminal.MouseActionDrag && a.g.kind == gestureScroll:
		o, total := v.scrollRange()
		v.scrollTo(a.g.thumb.Drag(y-bar.Y, bar.H, o, v.rows, total))
	case ev.MouseAction == terminal.MouseActionRelease:
		a.g = gesture{}
	}
}

// drawViewer draws the file in its pane: its name on the border, and its
// bytes as text or hex with a scrollbar, its image, or its statistics
func (a *app) drawViewer(r tui.Region) {
	v := a.view
	border, title := th.border, th.titleIdle
	if v.focused {
		border, title = th.active, th.title
	}
	name := filepath.Base(v.path)
	if v.hx != nil && v.hx.dirty() {
		name += " +"
	}
	tag := " " + v.tag() + " "
	inner := r.Pane(tui.PaneOpts{Title: tui.Truncate(name, max(1, r.W-tui.RuneLen(tag)-6)), Border: tui.LineRounded,
		BorderFg: border, TitleFg: title, Bg: th.bg})
	a.geom.box[v.pane] = r
	if r.W > tui.RuneLen(tag)+8 {
		r.Text(r.W-2-tui.RuneLen(tag), 0, tag, title, th.bg, terminal.AttrNone)
	}
	if inner.W < 2 || inner.H < 1 {
		return
	}
	v.rows = inner.H
	switch {
	case v.isDir:
		inner.TextFit(1, 0, inner.W-2, name+"/ is a directory", tui.AlignLeft, tui.Style{Fg: th.dir, Bg: th.bg})
	case v.err != nil && (v.info == nil || !v.hex && !v.showInfo):
		for y, l := range tui.WrapText(v.err.Error(), inner.W-2) {
			inner.Text(1, y, l, th.red, th.bg, terminal.AttrNone)
		}
	case v.showInfo:
		a.drawStats(inner, v)
	case v.pic != nil && !v.hex:
		v.pic.draw(inner)
	default:
		body, bar := inner.Sub(0, 0, inner.W-1, inner.H), inner.Sub(inner.W-1, 0, 1, inner.H)
		a.geom.scroll = bar
		if v.hex {
			v.hx.draw(body, v.matchAt)
		} else {
			v.drawText(body)
		}
		o, total := v.scrollRange()
		bar.ScrollBarStyled(0, o, body.H, total, tui.ScrollBarOpts{ThumbFg: border, TrackFg: th.border, HideIdle: true})
	}
}

// tag says what the viewer shows, for its border
func (v *viewer) tag() string {
	var t string
	switch {
	case v.isDir:
		return "directory"
	case v.showInfo:
		t = "info"
	case v.hex:
		t = "hex"
	case v.pic != nil:
		t = v.pic.tag()
	default:
		t = "text"
	}
	if v.partial {
		t = "first " + human(viewCap) + ", " + t
	}
	return t
}

func (v *viewer) drawText(r tui.Region) {
	gut := len(strconv.Itoa(len(v.lines))) + 1
	cur := -1
	if v.match >= 0 {
		cur = v.lineOf(v.starts[v.match])
	}
	var b []byte
	for y := 0; y < r.H && v.top+y < len(v.lines); y++ {
		k, bg := v.top+y, th.bg
		if k == cur {
			bg = marks[markIncoming].bg
			r.Sub(0, y, r.W, 1).Fill(bg)
		}
		r.Number(0, y, gut-1, k+1, tui.Style{Fg: th.dim, Bg: bg})
		b = v.line(b[:0], k, v.left, r.W-gut)
		r.TextFit(gut, y, r.W-gut, string(b), tui.AlignLeft, tui.Style{Fg: th.fg, Bg: bg})
	}
}

// matchAt is the background of a byte a search matched, the current match's
// apart, for the hex rows
func (v *viewer) matchAt(off int) (color.RGB, bool) {
	i := sort.SearchInts(v.starts, off+1) - 1
	switch {
	case i < 0 || off >= v.starts[i]+v.patLen:
		return color.RGB{}, false
	case i == v.match:
		return marks[markAdd].bg, true
	}
	return marks[markMerge].bg, true
}

// byteColor tells a byte's class at a glance: NUL, white space, control, high
// or printable
func byteColor(b byte) color.RGB {
	switch {
	case b == 0:
		return color.RGB{R: 65, G: 72, B: 104}
	case b == ' ' || b == '\t' || b == '\n' || b == '\r':
		return th.link
	case b < 0x20 || b == 0x7f:
		return th.selFg
	case b >= 0x80:
		return th.orange
	}
	return th.fg
}

// drawStats lists what the file is and what its bytes measure: kind, lines,
// entropy, a histogram of its byte values and the share of each class
func (a *app) drawStats(r tui.Region, v *viewer) {
	r, s := r.Sub(1, 0, r.W-2, r.H), v.stats
	kind := "binary"
	if s.text {
		kind = "text"
		if s.utf8 {
			kind += ", UTF-8"
		}
		switch {
		case s.crlf > 0 && s.crlf == s.lf:
			kind += ", CRLF"
		case s.crlf > 0:
			kind += ", LF and CRLF"
		case s.lf > 0:
			kind += ", LF"
		}
	}
	if p := v.pic; p != nil {
		kind = fmt.Sprintf("%s image, %dx%d", p.format, p.w, p.h)
	}
	ks, vs := tui.Style{Fg: th.dim}, tui.Style{Fg: th.fg}
	uid, gid := statIDs(v.info)
	pairs := [][2]string{
		{"size", sizeLong(v.info.Size())},
		{"mode", lsMode(v.info.Mode())},
		{"owner", a.owner(uid, gid)},
		{"modified", v.info.ModTime().Format(stampLong)},
		{"kind", kind},
		{"lines", fmt.Sprintf("%d, longest %d", len(v.lines), s.longest)},
		{"entropy", fmt.Sprintf("%.2f bits a byte", s.entropy)},
	}
	for y, kv := range pairs {
		r.KeyValueColumn(y, 9, kv[0], kv[1], ks, vs, ' ')
	}
	y := len(pairs) + 1
	r.Text(0, y, "bytes 00 to ff", th.dim, th.bg, terminal.AttrNone)
	bins := make([]float64, r.W)
	for b, n := range s.hist {
		bins[b*r.W/256] += float64(n)
	}
	r.Sparkline(0, y+1, r.W, bins, tui.SparklineOpts{Style: tui.Style{Fg: th.accent}})
	y += 3
	for k, name := range classNames {
		share := float64(s.classes[k]) / float64(max(len(v.data), 1))
		r.Text(0, y+k, name, th.dim, th.bg, terminal.AttrNone)
		r.Progress(10, y+k, r.W-17, share, th.accent, th.border)
		r.Text(r.W-6, y+k, fmt.Sprintf("%5.1f%%", share*100), th.fg, th.bg, terminal.AttrNone)
	}
	if v.partial {
		r.Text(0, y+len(classNames)+1, "of the first "+human(viewCap), th.yellow, th.bg, terminal.AttrNone)
	}
}

// drawViewStatus is the status line while the viewer has the keys: its search
// box, or where it stands
func (a *app) drawViewStatus(r tui.Region) {
	v := a.view
	r.Fill(th.status)
	if v.search != nil {
		st := tui.DefaultTextFieldStyle()
		st.TextBg, st.TextFg, st.PrefixFg, st.CursorBg, st.CursorFg = th.status, th.fg, th.accent, th.fg, th.status
		r.TextField(v.search, tui.TextFieldOpts{Prefix: " search: ", Border: tui.LineNone, Focused: true, Style: st,
			Placeholder: "text, or hex bytes as 0a1b"})
		return
	}
	dim, val := tui.Style{Fg: th.dim}, tui.Style{Fg: th.fg}
	var secs []tui.BarSection
	pos, total := 0, 0
	switch p := v.image(); {
	case v.hex && len(v.data) > 0:
		h := v.hx
		b := h.data[h.cursor]
		col := "hex"
		if h.text {
			col = "text"
		}
		secs = []tui.BarSection{
			{Label: "byte ", Value: fmt.Sprintf("0x%02x %3d 0b%08b %c", b, b, b, printable(b)), LabelStyle: dim, ValueStyle: val, Priority: 3},
			{Label: "offset ", Value: fmt.Sprintf("0x%x of 0x%x", h.cursor, len(h.data)), LabelStyle: dim, ValueStyle: val, Priority: 2},
			{Label: "typing ", Value: col + ", Shift+Tab switches", LabelStyle: dim, ValueStyle: val},
		}
		if h.dirty() {
			secs = append(secs, tui.BarSection{Value: plural(len(h.orig), "byte", "bytes") + " changed, F2 saves",
				ValueStyle: tui.Style{Fg: th.orange, Attr: terminal.AttrBold}, Priority: 4})
		}
		pos, total = h.cursor, len(h.data)
	case p != nil:
		secs = []tui.BarSection{{Label: "zoom ", Value: fmt.Sprintf("%d%%", p.percent()), LabelStyle: dim, ValueStyle: val, Priority: 2},
			{Value: "+ - zoom, 0 1:1, f fit, arrows pan", ValueStyle: dim, Priority: 1}}
	case v.scrolls():
		secs = []tui.BarSection{{Label: "line ", Value: fmt.Sprintf("%d of %d", v.top+1, len(v.lines)), LabelStyle: dim, ValueStyle: val, Priority: 2}}
		pos, total = v.top, len(v.lines)
	}
	if len(v.starts) > 0 && v.scrolls() {
		secs = append(secs, tui.BarSection{Label: "match ", Value: fmt.Sprintf("%d of %d", v.match+1, len(v.starts)),
			LabelStyle: dim, ValueStyle: tui.Style{Fg: th.green}, Priority: 1})
	}
	gw := 0
	if total > 0 {
		gw = min(20, r.W/5)
		r.Gauge(r.W-gw-1, 0, gw, pos, max(total-1, 1), th.accent, th.status)
	}
	if len(secs) > 0 {
		r.Sub(0, 0, r.W-gw-2, 1).StatusBar(0, secs, tui.BarOpts{Bg: th.status, Align: tui.BarAlignLeft, Separator: "  "})
	}
}
