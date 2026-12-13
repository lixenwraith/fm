package fm

import (
	"fmt"
	"io/fs"
	"maps"
	"math/bits"
	"os"
	"path/filepath"
	"slices"

	"github.com/lixenwraith/color"
	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/tui"
)

// hexLayout is one way a row of bytes fits a width: the bytes it holds, a
// space between each or only between groups of four, the text beside them, and
// the offset before them
type hexLayout struct {
	bpr    int
	spaced bool
	text   bool
	offset bool
}

// hexLayouts are tried widest first, and the first that fits is drawn; a body
// narrower than the last says so
var hexLayouts = []hexLayout{
	{32, true, true, true}, {32, false, true, true},
	{16, true, true, true}, {16, false, true, true},
	{8, true, true, true}, {8, false, true, true},
	{4, false, true, true}, {4, false, false, true},
	{4, false, false, false}, {2, false, false, false}, {1, false, false, false},
}

// hexAt is the column byte i of a row starts at among the row's bytes: spaced,
// a space after each and another after every eighth; else a space after every
// fourth
func (l hexLayout) hexAt(i int) int {
	if l.spaced {
		return 3*i + i/8
	}
	return 2*i + i/4
}

// cols is where a row's bytes and its text start, and the cells it takes, with
// offsets of digits hex digits
func (l hexLayout) cols(digits int) (bytes, text, width int) {
	if l.offset {
		bytes = digits + 2
	}
	end := bytes + l.hexAt(l.bpr-1) + 2
	if !l.text {
		return bytes, end, end
	}
	return bytes, end + 2, end + 2 + l.bpr
}

// fitHex is the widest layout w cells hold
func fitHex(w, digits int) (hexLayout, bool) {
	for _, l := range hexLayouts {
		if _, _, lw := l.cols(digits); lw <= w {
			return l, true
		}
	}
	return hexLayout{}, false
}

// offsetDigits is the even number of hex digits, four at least, the last of n
// offsets takes
func offsetDigits(n int) int {
	d := max(1, (bits.Len(uint(max(n-1, 0)))+3)/4)
	return max(4, d+d%2)
}

// hexView shows bytes as rows of hex beside their text, laid out to its width,
// and edits them in place: a hex digit sets the nibble under the cursor, a
// character the byte, in the column typed in; Backspace puts a byte back
type hexView struct {
	data   []byte
	orig   map[int]byte // each byte changed, as it was read
	cursor int          // the byte under the cursor
	low    bool         // the cursor is on its low nibble
	text   bool         // typing goes to the text column
	row    int          // the first row shown
	rows   int          // rows shown, as last drawn
	lay    hexLayout    // as last drawn
	at     tui.Region   // the rows, as last drawn
}

func newHex(data []byte, cursor int) *hexView {
	h := &hexView{data: data, orig: map[int]byte{}}
	h.move(cursor)
	return h
}

func (h *hexView) dirty() bool { return len(h.orig) > 0 }

// set writes b at off; writing back the byte read there is no change
func (h *hexView) set(off int, b byte) {
	was, ok := h.orig[off]
	if !ok {
		was = h.data[off]
	}
	if h.data[off] = b; b == was {
		delete(h.orig, off)
	} else {
		h.orig[off] = was
	}
}

// revert puts back the byte read at off
func (h *hexView) revert(off int) {
	if was, ok := h.orig[off]; ok {
		h.data[off] = was
		delete(h.orig, off)
	}
}

// move puts the cursor on byte c, clamped, on its high nibble, and the rows
// shown around it
func (h *hexView) move(c int) {
	h.cursor, h.low = max(0, min(c, len(h.data)-1)), false
	h.follow()
}

func (h *hexView) follow() {
	if bpr := h.lay.bpr; bpr > 0 && h.rows > 0 {
		r := h.cursor / bpr
		h.row = max(0, min(h.row, r), r-h.rows+1)
	}
}

// scrollRange is the first row shown and the rows there are
func (h *hexView) scrollRange() (offset, total int) {
	bpr := max(h.lay.bpr, 1)
	return h.row, (len(h.data) + bpr - 1) / bpr
}

// scrollTo shows row o first, the cursor taken along into view
func (h *hexView) scrollTo(o int) {
	_, total := h.scrollRange()
	bpr := max(h.lay.bpr, 1)
	h.row = max(0, min(o, total-h.rows))
	h.cursor = max(0, min(max(h.cursor, h.row*bpr), (h.row+h.rows)*bpr-1, len(h.data)-1))
}

// key moves the cursor, edits the byte under it or switches the column typed
// in, and reports whether it took the key: a rune that is no hex digit in the
// hex column is a command's
func (h *hexView) key(ev terminal.Event) bool {
	if ev.Modifiers != 0 && ev.Key != terminal.KeyBacktab {
		return false
	}
	bpr := max(h.lay.bpr, 1)
	page := max(h.rows, 1) * bpr
	switch ev.Key {
	case terminal.KeyUp:
		h.move(h.cursor - bpr)
	case terminal.KeyDown:
		h.move(h.cursor + bpr)
	case terminal.KeyLeft:
		h.move(h.cursor - 1)
	case terminal.KeyRight:
		h.move(h.cursor + 1)
	case terminal.KeyPageUp:
		h.move(h.cursor - page)
	case terminal.KeyPageDown:
		h.move(h.cursor + page)
	case terminal.KeyHome:
		h.move(0)
	case terminal.KeyEnd:
		h.move(len(h.data) - 1)
	case terminal.KeyBacktab:
		h.text, h.low = !h.text, false
	case terminal.KeyBackspace:
		if !h.low {
			h.move(h.cursor - 1)
		}
		h.low = false
		h.revert(h.cursor)
	case terminal.KeyRune:
		return len(h.data) > 0 && h.typed(ev.Rune)
	default:
		return false
	}
	return true
}

// typed writes r at the cursor and steps on: in the text column a character
// as its byte, in the hex column a digit as the nibble under the cursor
func (h *hexView) typed(r rune) bool {
	c := h.cursor
	if h.text {
		if r >= 0x20 && r < 0x7f {
			h.set(c, byte(r))
			h.move(c + 1)
		}
		return true // a character beyond ASCII has no byte of its own, and runs nothing
	}
	n, ok := hexValue(r)
	switch {
	case !ok:
		return false
	case h.low:
		h.set(c, h.data[c]&0xf0|n)
		h.move(c + 1)
	default:
		h.set(c, n<<4|h.data[c]&0x0f)
		h.low = true
	}
	return true
}

func hexValue(r rune) (byte, bool) {
	switch {
	case r >= '0' && r <= '9':
		return byte(r - '0'), true
	case r >= 'a' && r <= 'f':
		return byte(r-'a') + 10, true
	case r >= 'A' && r <= 'F':
		return byte(r-'A') + 10, true
	}
	return 0, false
}

// click puts the cursor on the byte or the nibble x, y points at, and typing
// in the column it is in
func (h *hexView) click(x, y int) {
	if !in(h.at, x, y) || h.lay.bpr == 0 {
		return
	}
	b0, t0, _ := h.lay.cols(offsetDigits(len(h.data)))
	col, base := x-h.at.X, (h.row+y-h.at.Y)*h.lay.bpr
	if h.lay.text && col >= t0 {
		if i := col - t0; i < h.lay.bpr {
			h.move(base + i)
			h.text = true
		}
		return
	}
	for i := range h.lay.bpr {
		if at := b0 + h.lay.hexAt(i); col == at || col == at+1 {
			h.move(base + i)
			h.text, h.low = false, col == at+1 && h.cursor == base+i
			return
		}
	}
}

// draw lays the bytes out to r, the cursor's next nibble or character in the
// column typed in reversed, a changed byte orange, and the background hl gives
// an offset, as a search's match, behind the rest
func (h *hexView) draw(r tui.Region, hl func(off int) (color.RGB, bool)) {
	h.at, h.rows = r, r.H
	digits := offsetDigits(len(h.data))
	lay, ok := fitHex(r.W, digits)
	if !ok {
		r.TextFit(0, 0, r.W, "narrow", tui.AlignLeft, tui.Style{Fg: th.dim, Bg: th.bg})
		return
	}
	h.lay = lay
	h.follow()
	b0, t0, _ := lay.cols(digits)
	for y := 0; y < r.H; y++ {
		base := (h.row + y) * lay.bpr
		if base >= len(h.data) {
			break
		}
		if lay.offset {
			for d := range digits {
				r.CellStyled(d, y, hexDigit(byte(base>>(4*(digits-1-d)))&0xf), tui.Style{Fg: th.dim, Bg: th.bg})
			}
		}
		for i := 0; i < lay.bpr && base+i < len(h.data); i++ {
			off, b := base+i, h.data[base+i]
			fg, bg, attr := byteColor(b), th.bg, terminal.AttrNone
			if c, ok := hl(off); ok {
				bg = c
			}
			if _, ok := h.orig[off]; ok {
				fg, bg, attr = marks[markRename].fg, marks[markRename].bg, terminal.AttrBold
			}
			cells := [3]struct {
				x  int
				ch rune
			}{{b0 + lay.hexAt(i), hexDigit(b >> 4)}, {b0 + lay.hexAt(i) + 1, hexDigit(b & 0xf)}, {t0 + i, printable(b)}}
			for k, c := range cells {
				if k == 2 && !lay.text {
					break
				}
				cfg, cbg, cattr := fg, bg, attr
				if off == h.cursor {
					cbg = th.cursor
					if typing := h.text && k == 2 || !h.text && k == btoi(h.low); typing {
						cfg, cbg, cattr = th.bg, th.active, terminal.AttrBold
					}
				}
				r.Cell(c.x, y, c.ch, cfg, cbg, cattr)
			}
		}
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// printable is a byte as the text column shows it: itself where it is
// printable ASCII, else a dot in the middle
func printable(b byte) rune {
	if b >= 0x20 && b < 0x7f {
		return rune(b)
	}
	return '·'
}

func hexDigit(n byte) rune { return rune("0123456789abcdef"[n]) }

// patch writes the changed bytes into path in place, a run of them at a time,
// so a file of any size, and its links and owner, stay as they are; the file
// must be as it was read, by size and time
func (h *hexView) patch(path string, read fs.FileInfo) (fs.FileInfo, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.Size() != read.Size() || !fi.ModTime().Equal(read.ModTime()) {
		return nil, fmt.Errorf("%s changed since it was read: F5 reads it again", filepath.Base(path))
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return nil, err
	}
	offs := slices.Sorted(maps.Keys(h.orig))
	for i := 0; i < len(offs) && err == nil; {
		j := i + 1
		for j < len(offs) && offs[j] == offs[j-1]+1 {
			j++
		}
		_, err = f.WriteAt(h.data[offs[i]:offs[j-1]+1], int64(offs[i]))
		i = j
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	clear(h.orig)
	return os.Stat(path)
}
