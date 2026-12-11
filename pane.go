package fm

import (
	"cmp"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/tui"
)

// entry is a directory's member as a pane lists it
type entry struct {
	name     string
	dir      bool // a directory, or a link to one
	link     bool
	size     int64 // a link's target's
	mode     fs.FileMode
	mtime    time.Time // modified: for a directory, when an entry came, went or was renamed in it
	uid, gid uint32
}

const up = ".." // the first row of every pane but the root's

// sortKey orders a pane's entries, directories first whatever the key
type sortKey uint8

const (
	byName sortKey = iota
	bySize
	byTime
	sortKeys
)

// sorts holds each key's label and order: names alike in case, the largest
// first, the newest first, and names again between equals
var sorts = [sortKeys]struct {
	label string
	cmp   func(a, b entry) int
}{
	byName: {"name", func(a, b entry) int { return compareNames(a.name, b.name) }},
	bySize: {"size", func(a, b entry) int { return cmp.Or(cmp.Compare(b.size, a.size), compareNames(a.name, b.name)) }},
	byTime: {"time", func(a, b entry) int { return cmp.Or(b.mtime.Compare(a.mtime), compareNames(a.name, b.name)) }},
}

func compareNames(a, b string) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
}

// pane is one side: a directory's entries in order, the cursor and the scroll
// over them, and the selection, kept by name so a reload keeps it
type pane struct {
	dir     string
	entries []entry
	scroll  tui.ScrollState // Selection is the cursor
	sel     map[string]bool
	anchor  string // where a range starts: the entry a click or a key last selected
	sort    sortKey
	hidden  bool      // dot files shown
	stamp   time.Time // the directory's mtime as last read
	free    uint64    // bytes its file system has free for the user
	came    []string  // the directories gone up from, the next one down last
	dirs    int       // the directories listed, counted as read
	files   int       // the files listed,
	bytes   int64     // and their sizes summed
}

// load reads dir into the pane with the cursor on keep where dir holds it; the
// selection keeps what dir still holds
func (p *pane) load(dir, keep string) error {
	es, stamp, err := readDir(dir, p.hidden)
	if err != nil {
		return err
	}
	slices.SortFunc(es, func(a, b entry) int {
		if a.dir != b.dir {
			if a.dir {
				return -1
			}
			return 1
		}
		return sorts[p.sort].cmp(a, b)
	})
	if filepath.Dir(dir) != dir {
		es = slices.Insert(es, 0, entry{name: up, dir: true})
	}
	if dir != p.dir {
		clear(p.sel)
		p.anchor, p.scroll.Selection, p.scroll.Offset = "", 0, 0
	}
	p.dir, p.entries, p.stamp = dir, es, stamp
	p.dirs, p.files, p.bytes = 0, 0, 0
	for _, e := range es {
		switch {
		case e.name == up:
		case e.dir:
			p.dirs++
		default:
			p.files++
			p.bytes += e.size
		}
	}
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) == nil {
		p.free = uint64(st.Bavail) * uint64(st.Bsize)
	}
	held := make(map[string]bool, len(es))
	for _, e := range es {
		held[e.name] = true
	}
	for name := range p.sel {
		if !held[name] {
			delete(p.sel, name)
		}
	}
	p.scroll.SetTotal(len(es))
	if i := p.index(keep); i >= 0 {
		p.scroll.Selection = i
	}
	p.move(p.scroll.Selection)
	return nil
}

func readDir(dir string, hidden bool) ([]entry, time.Time, error) {
	fi, err := os.Stat(dir)
	if err != nil {
		return nil, time.Time{}, err
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, time.Time{}, err
	}
	des, err := f.ReadDir(-1)
	f.Close()
	if err != nil {
		return nil, time.Time{}, err
	}
	es := make([]entry, 0, len(des))
	for _, de := range des {
		e := entry{name: de.Name()}
		if !hidden && strings.HasPrefix(e.name, ".") {
			continue
		}
		if info, err := de.Info(); err == nil { // a member gone since the read keeps its name alone
			e.dir, e.size, e.mode, e.mtime = info.IsDir(), info.Size(), info.Mode(), info.ModTime()
			if st, ok := info.Sys().(*syscall.Stat_t); ok {
				e.uid, e.gid = st.Uid, st.Gid
			}
		}
		if e.mode&fs.ModeSymlink != 0 {
			e.link = true
			if t, err := os.Stat(filepath.Join(dir, e.name)); err == nil {
				e.dir, e.size = t.IsDir(), t.Size()
			}
		}
		es = append(es, e)
	}
	return es, fi.ModTime(), nil
}

func (p *pane) cursor() int { return p.scroll.Selection }

// at is the entry under the cursor
func (p *pane) at() (entry, bool) {
	if c := p.cursor(); c >= 0 && c < len(p.entries) {
		return p.entries[c], true
	}
	return entry{}, false
}

func (p *pane) index(name string) int {
	if name == "" {
		return -1
	}
	return slices.IndexFunc(p.entries, func(e entry) bool { return e.name == name })
}

func (p *pane) path(name string) string { return filepath.Join(p.dir, name) }

// move puts the cursor on row i, clamped, and scrolls it into view
func (p *pane) move(i int) { p.scroll.Select(i) }

// keepCursor moves the cursor into the rows a scroll by the wheel or the bar
// shows
func (p *pane) keepCursor() {
	s := &p.scroll
	s.Selection = max(0, min(max(s.Selection, s.Offset), s.Offset+s.Visible-1, len(p.entries)-1))
}

func (p *pane) selectable(i int) bool {
	return i >= 0 && i < len(p.entries) && p.entries[i].name != up
}

// marked is what an operation takes: the selection in the pane's order, or the
// entry under the cursor where nothing is selected
func (p *pane) marked() []entry {
	var es []entry
	for _, e := range p.entries {
		if p.sel[e.name] {
			es = append(es, e)
		}
	}
	if e, ok := p.at(); len(es) == 0 && ok && e.name != up {
		es = append(es, e)
	}
	return es
}

func (p *pane) toggle(i int) {
	if !p.selectable(i) {
		return
	}
	name := p.entries[i].name
	if p.sel[name] {
		delete(p.sel, name)
	} else {
		p.sel[name], p.anchor = true, name
	}
}

// span selects the rows from i to j, both included, beside what is selected
func (p *pane) span(i, j int) {
	if i > j {
		i, j = j, i
	}
	for k := max(i, 0); k <= j && k < len(p.entries); k++ {
		if p.selectable(k) {
			p.sel[p.entries[k].name] = true
		}
	}
}

// anchorRow is the row a range starts from: the anchor's, or row where the
// pane has none, which then becomes it
func (p *pane) anchorRow(row int) int {
	if i := p.index(p.anchor); i >= 0 {
		return i
	}
	if p.selectable(row) {
		p.anchor = p.entries[row].name
	}
	return row
}

// seek puts the cursor on an entry whose name starts with prefix, case aside:
// the first, or with a step the next past the cursor that way, round the end;
// it reports whether one does
func (p *pane) seek(prefix string, step int) bool {
	prefix, n, from := strings.ToLower(prefix), len(p.entries), 0
	if step != 0 {
		from = p.cursor() + step
	} else {
		step = 1
	}
	for i := range n {
		k := ((from+i*step)%n + n) % n
		if e := p.entries[k]; e.name != up && strings.HasPrefix(strings.ToLower(e.name), prefix) {
			p.move(k)
			return true
		}
	}
	return false
}

// selected counts the selection and sums its files' sizes
func (p *pane) selected() (n int, size int64) {
	if len(p.sel) == 0 {
		return 0, 0
	}
	for _, e := range p.entries {
		if p.sel[e.name] {
			n++
			if !e.dir {
				size += e.size
			}
		}
	}
	return n, size
}

// chdir loads dir into p with the cursor on keep, and says why where it cannot
func (a *app) chdir(p *pane, dir, keep string) {
	if err := p.load(dir, keep); err != nil {
		a.say(tui.ToastError, err.Error())
	}
}

// watch reads a pane's directory again when its mtime moved, and climbs to the
// nearest directory left where it is gone
func (a *app) watch() {
	if a.g.kind != gestureNone || a.field != nil || a.job != nil {
		return
	}
	for _, p := range a.panes {
		fi, err := os.Stat(p.dir)
		if err == nil && fi.ModTime().Equal(p.stamp) {
			continue
		}
		dir := p.dir
		if err != nil {
			p.came = nil
		}
		for ; err != nil && filepath.Dir(dir) != dir; _, err = os.Stat(dir) {
			dir = filepath.Dir(dir)
		}
		keep := ""
		if e, ok := p.at(); ok {
			keep = e.name
		}
		_ = p.load(dir, keep)
	}
}

func (a *app) cmdCursor(ev terminal.Event) {
	p := a.panes[a.active]
	c, page := p.cursor(), max(1, p.scroll.Visible-1)
	switch ev.Key {
	case terminal.KeyUp:
		c--
	case terminal.KeyDown:
		c++
	case terminal.KeyPageUp:
		c -= page
	case terminal.KeyPageDown:
		c += page
	case terminal.KeyHome:
		c = 0
	case terminal.KeyEnd:
		c = len(p.entries) - 1
	}
	p.move(c)
}

// cmdExtend steps the cursor and selects the rows from the anchor to it
func (a *app) cmdExtend(ev terminal.Event) {
	p := a.panes[a.active]
	from := p.anchorRow(p.cursor())
	if ev.Key == terminal.KeyUp {
		p.move(p.cursor() - 1)
	} else {
		p.move(p.cursor() + 1)
	}
	p.span(from, p.cursor())
}

func (a *app) cmdMark(terminal.Event) {
	p := a.panes[a.active]
	p.toggle(p.cursor())
	p.move(p.cursor() + 1)
}

func (a *app) cmdToggle(terminal.Event) {
	p := a.panes[a.active]
	p.toggle(p.cursor())
}

func (a *app) cmdAll(terminal.Event) {
	p := a.panes[a.active]
	p.span(0, len(p.entries)-1)
}

func (a *app) cmdInvert(terminal.Event) {
	p := a.panes[a.active]
	for i, e := range p.entries {
		if p.selectable(i) {
			p.sel[e.name] = !p.sel[e.name]
			if !p.sel[e.name] {
				delete(p.sel, e.name)
			}
		}
	}
}

// cmdEscape cancels the running job, or else clears the selection
func (a *app) cmdEscape(terminal.Event) {
	if a.job != nil {
		a.job.cancel()
	} else {
		clear(a.panes[a.active].sel)
	}
}

func (a *app) cmdOpen(ev terminal.Event) {
	if e, ok := a.panes[a.active].at(); ok && !e.dir {
		a.cmdView(ev)
		return
	}
	a.cmdInto(ev)
}

// cmdInto enters the directory under the cursor, `..` going up
func (a *app) cmdInto(ev terminal.Event) {
	p := a.panes[a.active]
	switch e, ok := p.at(); {
	case !ok || !e.dir:
	case e.name == up:
		a.cmdParent(ev)
	default:
		a.down(p, e.name)
	}
}

func (a *app) cmdParent(terminal.Event) {
	p := a.panes[a.active]
	if parent := filepath.Dir(p.dir); parent != p.dir {
		a.up(p, parent, []string{filepath.Base(p.dir)})
	}
}

// cmdHome takes the active pane to the home directory
func (a *app) cmdHome(terminal.Event) {
	p := a.panes[a.active]
	home, err := os.UserHomeDir()
	switch {
	case err != nil:
		a.say(tui.ToastError, err.Error())
	case home != p.dir:
		if err := p.load(home, ""); err != nil {
			a.say(tui.ToastError, err.Error())
			return
		}
		p.came = nil
	}
}

// up goes from p's directory to dir, an ancestor, the cursor on the way back,
// which forward then takes down a level at a time: names are those levels
func (a *app) up(p *pane, dir string, names []string) {
	if err := p.load(dir, names[0]); err != nil {
		a.say(tui.ToastError, err.Error())
		return
	}
	for i := len(names) - 1; i >= 0; i-- {
		p.came = append(p.came, names[i])
	}
}

// down enters p's directory name, the way back down kept where it is that way
func (a *app) down(p *pane, name string) {
	if err := p.load(p.path(name), ""); err != nil {
		a.say(tui.ToastError, err.Error())
		return
	}
	if n := len(p.came); n > 0 && p.came[n-1] == name {
		p.came = p.came[:n-1]
	} else {
		p.came = nil
	}
}

// forward goes back down to where p came up from
func (a *app) forward(p *pane) {
	if n := len(p.came); n > 0 {
		a.down(p, p.came[n-1])
	}
}

// cmdSwitch gives the keys to the other pane, or to the viewer over it
func (a *app) cmdSwitch(terminal.Event) {
	switch {
	case a.view != nil:
		a.view.focused = true
	case a.edit == nil:
		a.active = a.other()
	}
}

func (a *app) cmdSwap(terminal.Event) {
	if a.edit == nil {
		a.panes[0], a.panes[1] = a.panes[1], a.panes[0]
	}
}

func (a *app) cmdHidden(terminal.Event) {
	p := a.panes[a.active]
	p.hidden = !p.hidden
	keep := ""
	if e, ok := p.at(); ok {
		keep = e.name
	}
	a.chdir(p, p.dir, keep)
}

func (a *app) cmdSort(terminal.Event) {
	p := a.panes[a.active]
	p.sort = (p.sort + 1) % sortKeys
	keep := ""
	if e, ok := p.at(); ok {
		keep = e.name
	}
	a.chdir(p, p.dir, keep)
}

func (a *app) cmdReload(terminal.Event) {
	for _, p := range a.panes {
		p.stamp = time.Time{}
	}
	a.watch()
}

// cmdDiff selects in each pane what the other lacks, and each file later than
// its namesake there or as old and of another size; a directory on both sides
// is not looked into
func (a *app) cmdDiff(terminal.Event) {
	var n [2]int
	for i, p := range a.panes {
		theirs := make(map[string]entry, len(a.panes[1-i].entries))
		for _, e := range a.panes[1-i].entries {
			theirs[e.name] = e
		}
		clear(p.sel)
		for k, e := range p.entries {
			o, ok := theirs[e.name]
			if p.selectable(k) && (!ok || !e.dir && !o.dir && (e.mtime.After(o.mtime) || e.mtime.Equal(o.mtime) && e.size != o.size)) {
				p.sel[e.name] = true
				n[i]++
			}
		}
	}
	if n[0]+n[1] == 0 {
		a.say(tui.ToastSuccess, "Both panes hold the same names, none newer")
		return
	}
	a.say(tui.ToastInfo, plural(n[a.active], "entry", "entries")+" here and "+
		plural(n[a.other()], "entry", "entries")+" there are missing or newer on the other side")
}
