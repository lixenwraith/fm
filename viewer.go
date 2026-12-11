package fm

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/user"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/lixenwraith/color"
	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/tui"
)

const (
	viewCap  = 8 << 20 // bytes the viewer reads of a file
	maxMatch = 5000    // matches a search keeps
	sideW    = 34      // the statistics' column, on a screen 100 wide or more
)

// viewer is F3's state: a file's first viewCap bytes as text or hex, what they
// measure, and a search over them
type viewer struct {
	path    string
	info    fs.FileInfo
	data    []byte
	partial bool // the file holds more than data
	hex     bool
	lines   []int // where each line starts
	top     int   // the first line shown, as text
	left    int   // the first column shown, as text
	cursor  int   // the byte under the cursor, as hex
	row     int   // the first row shown, as hex
	bpr     int   // bytes a hex row holds, as last drawn
	rows    int   // rows the body showed, as last drawn
	starts  []int // where the matches start
	patLen  int
	match   int // the current match, -1 for none
	search  *tui.TextFieldState
	stats   fileStats
}

// fileStats is what the viewer measures of the bytes it read
type fileStats struct {
	owner    string
	text     bool
	utf8     bool
	lf, crlf int
	longest  int     // runes in the longest line
	entropy  float64 // bits a byte
	classes  [5]int  // printable, white space, control, high, NUL
	hist     [256]int
}

var classNames = [5]string{"printable", "space", "control", "high", "NUL"}

func (a *app) cmdView(terminal.Event) {
	p := a.panes[a.active]
	e, ok := p.at()
	switch {
	case !ok:
		return
	case e.dir:
		a.cmdOpen(terminal.Event{})
		return
	}
	v, err := openViewer(p.path(e.name))
	if err != nil {
		a.say(tui.ToastError, err.Error())
		return
	}
	a.view = v
}

// openViewer reads path, through a link, as far as viewCap
func openViewer(path string) (*viewer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, viewCap))
	if err != nil {
		return nil, err
	}
	v := &viewer{path: path, info: fi, data: data, partial: fi.Size() > int64(len(data)), match: -1}
	v.stats = measure(data, fi)
	v.hex = !v.stats.text
	v.lines = append(v.lines, 0)
	for i, c := range data {
		if c == '\n' && i+1 < len(data) {
			v.lines = append(v.lines, i+1)
		}
	}
	return v, nil
}

func measure(b []byte, fi fs.FileInfo) fileStats {
	s := fileStats{text: !isBinary(b), utf8: utf8.Valid(b), owner: owner(fi)}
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

func owner(fi fs.FileInfo) string {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	u, g := strconv.FormatUint(uint64(st.Uid), 10), strconv.FormatUint(uint64(st.Gid), 10)
	if x, err := user.LookupId(u); err == nil {
		u = x.Username
	}
	if x, err := user.LookupGroupId(g); err == nil {
		g = x.Name
	}
	return u + ":" + g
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

// line is line k as text: its ending dropped, its tabs to the next fourth column
func (v *viewer) line(k int) string {
	end := len(v.data)
	if k+1 < len(v.lines) {
		end = v.lines[k+1]
	}
	b := bytes.TrimRight(v.data[v.lines[k]:end], "\r\n")
	if bytes.IndexByte(b, '\t') < 0 {
		return string(b)
	}
	var sb strings.Builder
	col := 0
	for _, r := range string(b) {
		if r == '\t' {
			n := 4 - col%4
			sb.WriteString(strings.Repeat(" ", n))
			col += n
		} else {
			sb.WriteRune(r)
			col++
		}
	}
	return sb.String()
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
	at := v.cursor
	if !v.hex {
		at = v.lines[v.top]
	}
	v.match = sort.SearchInts(v.starts, at) % len(v.starts)
	v.show()
	return tui.ToastSuccess, plural(len(v.starts), "match", "matches")
}

// show brings the current match into view
func (v *viewer) show() {
	if v.hex {
		v.cursor = v.starts[v.match]
		v.follow()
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

// follow scrolls the hex rows to the cursor's
func (v *viewer) follow() {
	if v.bpr == 0 || v.rows == 0 {
		return
	}
	r := v.cursor / v.bpr
	v.row = max(0, min(v.row, r), r-v.rows+1)
}

// scrollRange is the view's first row and how many rows it has, as text or hex
func (v *viewer) scrollRange() (offset, total int) {
	if v.hex {
		return v.row, (len(v.data) + max(v.bpr, 1) - 1) / max(v.bpr, 1)
	}
	return v.top, len(v.lines)
}

// scrollTo shows row o first, the hex cursor taken along into view
func (v *viewer) scrollTo(o int) {
	_, total := v.scrollRange()
	o = max(0, min(o, total-v.rows))
	if !v.hex {
		v.top = o
		return
	}
	v.row = o
	v.cursor = max(o*v.bpr, min(v.cursor, (o+v.rows)*v.bpr-1, len(v.data)-1))
}

func (a *app) viewKey(ev terminal.Event) {
	v := a.view
	if v.search == nil {
		a.dispatch(viewKeys, ev)
		return
	}
	switch ev.Key {
	case terminal.KeyEscape:
		v.search = nil
	case terminal.KeyEnter:
		q := v.search.Value()
		v.search = nil
		if q != "" {
			a.say(v.find(q))
		}
	default:
		v.search.HandleKey(ev.Key, ev.Rune, ev.Modifiers)
	}
}

func (a *app) cmdCloseView(terminal.Event) { a.view = nil }

// cmdViewEdit trades the viewer for the editor, over the other pane, as F4 is
// outside it
func (a *app) cmdViewEdit(ev terminal.Event) {
	a.view = nil
	a.cmdEdit(ev)
}

func (a *app) cmdReloadView(terminal.Event) {
	if err := a.view.reload(); err != nil {
		a.say(tui.ToastError, err.Error())
	}
}

// watch reads the file again where its size or its time moved, as a pane reads
// its directory
func (v *viewer) watch() {
	if fi, err := os.Stat(v.path); err == nil && (fi.Size() != v.info.Size() || !fi.ModTime().Equal(v.info.ModTime())) {
		_ = v.reload()
	}
}

// reload reads the file again, the view where it stood, or at the new end where
// it showed the end, so a file written to as it is viewed is followed; its
// matches are dropped
func (v *viewer) reload() error {
	n, err := openViewer(v.path)
	if err != nil {
		return err
	}
	end := v.hex && v.cursor >= len(v.data)-1 || !v.hex && v.top+v.rows >= len(v.lines)
	n.hex, n.left, n.bpr, n.rows = v.hex, v.left, v.bpr, v.rows
	n.top, n.row = min(v.top, len(n.lines)-1), v.row
	n.cursor = max(0, min(v.cursor, len(n.data)-1))
	if end {
		n.top, n.cursor = max(0, len(n.lines)-n.rows), max(0, len(n.data)-1)
	}
	n.follow()
	*v = *n
	return nil
}

func (a *app) cmdHex(terminal.Event) {
	v := a.view
	if v.hex = !v.hex; v.hex {
		v.cursor = min(v.lines[v.top], max(len(v.data)-1, 0))
	} else {
		v.top = max(0, v.lineOf(v.cursor))
	}
}

func (a *app) cmdSearch(terminal.Event) { a.view.search = tui.NewTextFieldState("") }

func (a *app) cmdMatch(ev terminal.Event) {
	v := a.view
	if len(v.starts) == 0 {
		return
	}
	step := 1
	if ev.Rune == 'N' {
		step = len(v.starts) - 1
	}
	v.match = (v.match + step) % len(v.starts)
	v.show()
}

func (a *app) cmdViewMove(ev terminal.Event) {
	v := a.view
	if !v.hex {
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
		return
	}
	c := v.cursor
	switch ev.Key {
	case terminal.KeyUp:
		c -= v.bpr
	case terminal.KeyDown:
		c += v.bpr
	case terminal.KeyLeft:
		c--
	case terminal.KeyRight:
		c++
	case terminal.KeyPageUp:
		c -= v.rows * v.bpr
	case terminal.KeyPageDown:
		c += v.rows * v.bpr
	case terminal.KeyHome:
		c = 0
	case terminal.KeyEnd:
		c = len(v.data) - 1
	}
	v.cursor = max(0, min(c, len(v.data)-1))
	v.follow()
}

func (a *app) viewMouse(ev terminal.Event) {
	v, bar := a.view, a.geom.scroll
	x, y := ev.MouseX, ev.MouseY
	switch {
	case ev.MouseBtn == terminal.MouseBtnWheelUp || ev.MouseBtn == terminal.MouseBtnWheelDown:
		by := 3
		if ev.MouseBtn == terminal.MouseBtnWheelUp {
			by = -3
		}
		o, _ := v.scrollRange()
		v.scrollTo(o + by)
	case ev.MouseAction == terminal.MouseActionPress && in(a.geom.fkeys, x, y):
		a.fkeyAt(x)
	case ev.MouseAction == terminal.MouseActionPress && in(bar, x, y):
		o, total := v.scrollRange()
		a.g = gesture{kind: gestureScroll}
		v.scrollTo(a.g.thumb.Press(y-bar.Y, bar.H, o, v.rows, total))
	case ev.MouseAction == terminal.MouseActionDrag && a.g.kind == gestureScroll:
		o, total := v.scrollRange()
		v.scrollTo(a.g.thumb.Drag(y-bar.Y, bar.H, o, v.rows, total))
	case ev.MouseAction == terminal.MouseActionRelease:
		a.g = gesture{}
	}
}

// drawViewer draws the file over the panes: its name, its bytes as text or hex
// with a scrollbar, and its statistics beside them where the screen is wide
func (a *app) drawViewer(body, status tui.Region) {
	v := a.view
	head, main := tui.SplitVFixed(body, 1)
	head.Fill(th.bar)
	mode := "text"
	if v.hex {
		mode = "hex"
	}
	if v.partial {
		mode = "the first " + human(viewCap) + ", " + mode
	}
	head.Text(1, 0, tui.TruncateLeft(v.path, max(1, head.W-tui.RuneLen(mode)-4)), th.fg, th.bar, terminal.AttrBold)
	head.TextRight(0, mode+" ", th.dim, th.bar, terminal.AttrNone)
	if main.W >= 100 {
		side := main.Sub(main.W-sideW, 0, sideW, main.H)
		main = main.Sub(0, 0, main.W-sideW, main.H)
		a.drawStats(side.Pane(tui.PaneOpts{Title: "statistics", Border: tui.LineRounded, BorderFg: th.border,
			TitleFg: th.dim, Bg: th.panel}), v)
	}
	bar := main.Sub(main.W-1, 0, 1, main.H)
	main = main.Sub(0, 0, main.W-1, main.H)
	a.geom.scroll, v.rows = bar, main.H
	main.Fill(th.bg)
	if v.hex {
		v.drawHex(main)
	} else {
		v.drawText(main)
	}
	o, total := v.scrollRange()
	bar.ScrollBarStyled(0, o, main.H, total, tui.ScrollBarOpts{ThumbFg: th.accent, TrackFg: th.border, HideIdle: true})
	a.drawViewStatus(status)
}

func (v *viewer) drawText(r tui.Region) {
	gut := len(strconv.Itoa(len(v.lines))) + 1
	cur := -1
	if v.match >= 0 {
		cur = v.lineOf(v.starts[v.match])
	}
	for y := 0; y < r.H && v.top+y < len(v.lines); y++ {
		k, bg := v.top+y, th.bg
		if k == cur {
			bg = marks[markIncoming].bg
			r.Sub(0, y, r.W, 1).Fill(bg)
		}
		r.Text(0, y, tui.PadLeft(strconv.Itoa(k+1), gut-1), th.dim, bg, terminal.AttrNone)
		s := v.line(k)
		for range v.left {
			_, n := utf8.DecodeRuneInString(s)
			if n == 0 {
				break
			}
			s = s[n:]
		}
		r.Text(gut, y, tui.Truncate(s, r.W-gut), th.fg, bg, terminal.AttrNone)
	}
}

func (v *viewer) drawHex(r tui.Region) {
	v.bpr = 8
	if r.W >= 10+16*3+2+17 {
		v.bpr = 16
	}
	v.follow()
	ascii := 10 + v.bpr*3 + v.bpr/8
	for y := 0; y < r.H; y++ {
		base := (v.row + y) * v.bpr
		if base >= len(v.data) {
			break
		}
		r.Text(0, y, fmt.Sprintf("%08x", base), th.dim, th.bg, terminal.AttrNone)
		for i := 0; i < v.bpr && base+i < len(v.data); i++ {
			off, b := base+i, v.data[base+i]
			fg, bg, attr := byteColor(b), th.bg, terminal.AttrNone
			if in, cur := v.matchAt(off); in {
				bg = marks[markMerge].bg
				if cur {
					bg = marks[markAdd].bg
				}
			}
			if off == v.cursor {
				fg, bg, attr = th.bg, th.accent, terminal.AttrBold
			}
			x := 10 + i*3 + i/8
			r.Cell(x, y, hexDigit(b>>4), fg, bg, attr)
			r.Cell(x+1, y, hexDigit(b&0xf), fg, bg, attr)
			ch := '·'
			if b >= 0x20 && b < 0x7f {
				ch = rune(b)
			}
			r.Cell(ascii+i, y, ch, fg, bg, attr)
		}
	}
}

func (v *viewer) matchAt(off int) (in, current bool) {
	i := sort.SearchInts(v.starts, off+1) - 1
	if i < 0 || off >= v.starts[i]+v.patLen {
		return false, false
	}
	return true, i == v.match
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

func hexDigit(n byte) rune { return rune("0123456789abcdef"[n]) }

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
	ks, vs := tui.Style{Fg: th.dim}, tui.Style{Fg: th.fg}
	pairs := [][2]string{
		{"size", sizeLong(v.info.Size())},
		{"mode", v.info.Mode().String()},
		{"owner", s.owner},
		{"modified", v.info.ModTime().Format("2006-01-02 15:04")},
		{"kind", kind},
		{"lines", fmt.Sprintf("%d, longest %d", len(v.lines), s.longest)},
		{"entropy", fmt.Sprintf("%.2f bits a byte", s.entropy)},
	}
	for y, kv := range pairs {
		r.KeyValueColumn(y, 9, kv[0], kv[1], ks, vs, ' ')
	}
	y := len(pairs) + 1
	r.Text(0, y, "bytes 00 to ff", th.dim, th.panel, terminal.AttrNone)
	bins := make([]float64, r.W)
	for b, n := range s.hist {
		bins[b*r.W/256] += float64(n)
	}
	r.Sparkline(0, y+1, r.W, bins, tui.SparklineOpts{Style: tui.Style{Fg: th.accent}})
	y += 3
	for k, name := range classNames {
		share := float64(s.classes[k]) / float64(max(len(v.data), 1))
		r.Text(0, y+k, name, th.dim, th.panel, terminal.AttrNone)
		r.Progress(10, y+k, r.W-17, share, th.accent, th.border)
		r.Text(r.W-6, y+k, fmt.Sprintf("%5.1f%%", share*100), th.fg, th.panel, terminal.AttrNone)
	}
	if v.partial {
		r.Text(0, y+len(classNames)+1, "of the first "+human(viewCap), th.yellow, th.panel, terminal.AttrNone)
	}
}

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
	pos, total := v.top, len(v.lines)
	if v.hex && len(v.data) > 0 {
		b, ch := v.data[v.cursor], "·"
		if b >= 0x20 && b < 0x7f {
			ch = string(rune(b))
		}
		secs = []tui.BarSection{
			{Label: "byte ", Value: fmt.Sprintf("0x%02x %3d 0b%08b %s", b, b, b, ch), LabelStyle: dim, ValueStyle: val, Priority: 3},
			{Label: "offset ", Value: fmt.Sprintf("0x%x of 0x%x", v.cursor, len(v.data)), LabelStyle: dim, ValueStyle: val, Priority: 2},
		}
		pos, total = v.cursor, len(v.data)
	} else if !v.hex {
		secs = []tui.BarSection{{Label: "line ", Value: fmt.Sprintf("%d of %d", v.top+1, len(v.lines)), LabelStyle: dim, ValueStyle: val, Priority: 2}}
	}
	if len(v.starts) > 0 {
		secs = append(secs, tui.BarSection{Label: "match ", Value: fmt.Sprintf("%d of %d", v.match+1, len(v.starts)),
			LabelStyle: dim, ValueStyle: tui.Style{Fg: th.green}, Priority: 1})
	}
	gw := min(20, r.W/5)
	r.Sub(0, 0, r.W-gw-2, 1).StatusBar(0, secs, tui.BarOpts{Bg: th.status, Align: tui.BarAlignLeft, Separator: "  "})
	r.Gauge(r.W-gw-1, 0, gw, pos, max(total-1, 1), th.accent, th.status)
}
