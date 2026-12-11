package fm

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif" // the formats the viewer shows as images
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"

	"github.com/lixenwraith/ascimage"
	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/tui"
)

const maxPixels = 1 << 26 // pixels an image may hold for the viewer to decode it

// zooms are the steps + and - take between, in percent of 1:1
var zooms = []int{5, 10, 15, 20, 25, 33, 50, 67, 75, 100, 125, 150, 200, 300, 400, 600, 800}

// picture is an image as the viewer shows it, in quadrant cells: a raster
// converted at the size shown, or an .aimg's own cells; fit to the pane, or at
// a zoom of 1:1 about a centre the arrows move
type picture struct {
	img    image.Image
	conv   *ascimage.ConvertedImage // an .aimg's cells, in true color
	format string
	w, h   int     // the raster's pixels, or the .aimg's cells
	zoom   int     // percent of 1:1, 0 to fit
	cx, cy float64 // the view's centre, a fraction of the grid
	last   frame   // as last drawn
	key    frame   // the window cells holds
	cells  []terminal.Cell
}

// openPicture reads path as an image where its first bytes, head, make one: an
// .aimg or .aimgz by its magic, else a PNG, JPEG or GIF; nil for none. whole
// says head is the whole file.
func openPicture(path string, head []byte, whole bool) (*picture, error) {
	if ascimage.Gzipped(head) || bytes.HasPrefix(head, []byte("ASCIMG\n")) {
		d, err := ascimage.ReadDualMode(bytes.NewReader(head))
		if !whole {
			d, err = ascimage.LoadDualMode(path)
		}
		if err != nil {
			return nil, nil // a gzip of something else
		}
		return &picture{conv: d.ToConvertedImage(terminal.ColorModeTrueColor), format: "aimg", w: d.Width, h: d.Height,
			cx: 0.5, cy: 0.5}, nil
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(head))
	if err != nil {
		return nil, nil
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, fmt.Errorf("%s of %dx%d pixels, past the %d the viewer decodes", format, cfg.Width, cfg.Height, maxPixels)
	}
	var img image.Image
	if whole {
		img, _, err = image.Decode(bytes.NewReader(head))
	} else {
		var f *os.File
		if f, err = os.Open(path); err == nil {
			img, _, err = image.Decode(f)
			f.Close()
		}
	}
	if err != nil {
		return nil, err
	}
	return &picture{img: img, format: format, w: cfg.Width, h: cfg.Height, cx: 0.5, cy: 0.5}, nil
}

// frame is the picture laid out in a viewport vw by vh: its grid's size, and
// the grid cell at the viewport's top left, negative where a grid smaller
// than the viewport sits centred in it
type frame struct {
	gw, gh, ox, oy, vw, vh int
}

// gridAt is the grid w cells wide
func (p *picture) gridAt(w int) (int, int) {
	w = max(1, w)
	if p.conv != nil {
		return w, max(1, int(math.Round(float64(p.h)*float64(w)/float64(p.w))))
	}
	return ascimage.CalculateOutputSize(p.w, p.h, w, ascimage.DefaultAspect)
}

// base is the grid at 1:1: a cell to two pixels across, or an .aimg's own
func (p *picture) base() int {
	if p.conv != nil {
		return p.w
	}
	return (p.w + 1) / 2
}

func (p *picture) frame(vw, vh int) frame {
	f := frame{vw: vw, vh: vh}
	if p.zoom == 0 {
		w := vw
		if _, h := p.gridAt(w); h > vh {
			w = int(float64(vw) * float64(vh) / float64(h))
		}
		if p.conv != nil {
			w = min(w, p.w) // an .aimg past 1:1 only repeats its cells
		}
		f.gw, f.gh = p.gridAt(min(w, ascimage.MaxSide))
	} else {
		f.gw, f.gh = p.gridAt(min(p.base()*p.zoom/100, ascimage.MaxSide))
	}
	f.ox, f.oy = place(f.gw, vw, p.cx), place(f.gh, vh, p.cy)
	return f
}

// place is a grid's first cell in a viewport: centred in a larger one, else
// about the view's centre, as far as the grid's edges
func place(grid, port int, c float64) int {
	if grid <= port {
		return -(port - grid) / 2
	}
	return max(0, min(int(math.Round(c*float64(grid)-float64(port)/2)), grid-port))
}

// rect is the part of the grid the viewport shows
func (f frame) rect() image.Rectangle {
	return image.Rect(max(f.ox, 0), max(f.oy, 0), min(f.ox+f.vw, f.gw), min(f.oy+f.vh, f.gh))
}

// percent is the zoom the last frame showed, of 1:1
func (p *picture) percent() int {
	return max(1, int(math.Round(float64(p.last.gw)*100/float64(p.base()))))
}

// pan moves the view by cells, as far as the grid's edges
func (p *picture) pan(dx, dy int) {
	f := p.last
	if f.gw > f.vw {
		p.cx = (float64(max(0, min(f.ox+dx, f.gw-f.vw))) + float64(f.vw)/2) / float64(f.gw)
	}
	if f.gh > f.vh {
		p.cy = (float64(max(0, min(f.oy+dy, f.gh-f.vh))) + float64(f.vh)/2) / float64(f.gh)
	}
}

// step zooms to the next of zooms past the one shown, in (dir 1) or out (-1),
// the centre kept
func (p *picture) step(dir int) {
	cur := p.percent()
	for i := range zooms {
		z := zooms[i]
		if dir < 0 {
			z = zooms[len(zooms)-1-i]
		}
		if dir > 0 && z > cur || dir < 0 && z < cur {
			p.zoom = z
			return
		}
	}
}

// draw draws the picture in r, converting only the cells it shows, and those
// again only where the window moved
func (p *picture) draw(r tui.Region) {
	f := p.frame(r.W, r.H)
	p.last = f
	rect := f.rect()
	if f != p.key || p.cells == nil {
		p.cells, p.key = p.window(f, rect), f
	}
	i := 0
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			if c := p.cells[i]; c.Rune != 0 { // a transparent cell leaves the pane's background
				r.CellOpaque(x-f.ox, y-f.oy, c.Rune, c.Fg, c.Bg, c.Attrs)
			}
			i++
		}
	}
}

// window is rect's cells of the grid f lays out: a raster converted, an
// .aimg's cells each the one under the grid cell's centre
func (p *picture) window(f frame, rect image.Rectangle) []terminal.Cell {
	if p.conv == nil {
		return ascimage.ConvertRect(p.cells, p.img, f.gw, f.gh, rect, ascimage.ModeQuadrant, terminal.ColorModeTrueColor)
	}
	src, out := p.conv, p.cells[:0]
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		row := (2*y + 1) * src.Height / (2 * f.gh) * src.Width
		for x := rect.Min.X; x < rect.Max.X; x++ {
			out = append(out, src.Cells[row+(2*x+1)*src.Width/(2*f.gw)])
		}
	}
	return out
}

// tag names the picture and its zoom for the viewer's border
func (p *picture) tag() string {
	z := "fit"
	if p.zoom > 0 {
		z = fmt.Sprintf("%d%%", p.zoom)
	}
	return fmt.Sprintf("%s %dx%d %s", p.format, p.w, p.h, z)
}
