package fm

import (
	"cmp"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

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

// compareNames orders names as their lower cases do, a rune at a time, and
// names alike but for case by their bytes
func compareNames(a, b string) int {
	s, t := a, b
	for s != "" && t != "" {
		r, n := rune(s[0]), 1
		if r >= utf8.RuneSelf {
			r, n = utf8.DecodeRuneInString(s)
		}
		q, m := rune(t[0]), 1
		if q >= utf8.RuneSelf {
			q, m = utf8.DecodeRuneInString(t)
		}
		if r != q {
			if c := cmp.Compare(lower(r), lower(q)); c != 0 {
				return c
			}
		}
		s, t = s[n:], t[m:]
	}
	return cmp.Or(cmp.Compare(len(s), len(t)), cmp.Compare(a, b))
}

// lower is unicode.ToLower, ASCII inline
func lower(r rune) rune {
	if r < utf8.RuneSelf {
		if 'A' <= r && r <= 'Z' {
			r += 'a' - 'A'
		}
		return r
	}
	return unicode.ToLower(r)
}

// hasPrefixFold reports whether s starts with prefix, case aside, as their
// lower cases would
func hasPrefixFold(s, prefix string) bool {
	for _, p := range prefix {
		r, n := utf8.DecodeRuneInString(s)
		if n == 0 || lower(r) != lower(p) {
			return false
		}
		s = s[n:]
	}
	return true
}

// selection is the entries a pane has selected, kept by name so a reload keeps
// them, with their files' sizes summed as it changes
type selection struct {
	sizes map[string]int64 // each name's file size, 0 for a directory
	bytes int64
}

func (s *selection) has(name string) bool {
	_, ok := s.sizes[name]
	return ok
}

// count is how many are selected, and their files' bytes
func (s *selection) count() (int, int64) { return len(s.sizes), s.bytes }

func (s *selection) add(e entry) {
	if e.dir {
		s.put(e.name, 0)
	} else {
		s.put(e.name, e.size)
	}
}

// put selects name, its size n in place of any it had
func (s *selection) put(name string, n int64) {
	if s.sizes == nil {
		s.sizes = map[string]int64{}
	}
	s.bytes += n - s.sizes[name]
	s.sizes[name] = n
}

func (s *selection) drop(name string) {
	s.bytes -= s.sizes[name]
	delete(s.sizes, name)
}

func (s *selection) clear() {
	clear(s.sizes)
	s.bytes = 0
}

func (s *selection) clone() selection {
	return selection{sizes: maps.Clone(s.sizes), bytes: s.bytes}
}

// union adds what o selects
func (s *selection) union(o selection) {
	for name, n := range o.sizes {
		s.put(name, n)
	}
}

// pane is one side: a directory's entries in order, the cursor and the scroll
// over them, and the selection
type pane struct {
	dir     string
	entries []entry
	scroll  tui.ScrollState // Selection is the cursor
	sel     selection
	anchor  string // where a range starts: the entry a click or a key last selected
	sort    sortKey
	hidden  bool      // dot files shown
	stamp   time.Time // the directory's mtime as last read
	free    uint64    // bytes its file system has free for the user
	room    uint64    // those and the bytes used, as df's Use% counts them; 0 where unknown
	came    []string  // the directories gone up from, the next one down last
	dirs    int       // the directories listed, counted as read
	files   int       // the files listed,
	bytes   int64     // and their sizes summed

	sizes []int64     // the files' sizes, the least first, and
	dates []time.Time // the entries' dates, the newest first, for the foot's graphs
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
		p.sel.clear()
		p.anchor, p.scroll.Selection, p.scroll.Offset = "", 0, 0
	}
	p.dir, p.entries, p.stamp = dir, es, stamp
	p.dirs, p.files, p.bytes = 0, 0, 0
	p.sizes, p.dates = make([]int64, 0, len(es)), make([]time.Time, 0, len(es))
	for _, e := range es {
		switch {
		case e.name == up:
			continue
		case e.dir:
			p.dirs++
		default:
			p.files++
			p.bytes += e.size
			p.sizes = append(p.sizes, e.size)
		}
		if !e.mtime.IsZero() {
			p.dates = append(p.dates, e.mtime)
		}
	}
	slices.Sort(p.sizes)
	slices.SortFunc(p.dates, func(a, b time.Time) int { return b.Compare(a) })
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) == nil {
		avail := uint64(max(int64(st.Bavail), 0)) // UFS's goes below 0 once root's reserve is in use
		p.free, p.room = avail*uint64(st.Bsize), (avail+st.Blocks-st.Bfree)*uint64(st.Bsize)
	}
	if n, _ := p.sel.count(); n > 0 { // what dir still holds, at its size now
		was := p.sel
		p.sel = selection{}
		for _, e := range es {
			if was.has(e.name) {
				p.sel.add(e)
			}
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
		if p.sel.has(e.name) {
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
	e := p.entries[i]
	if p.sel.has(e.name) {
		p.sel.drop(e.name)
	} else {
		p.sel.add(e)
		p.anchor = e.name
	}
}

// span selects the rows from i to j, both included, beside what is selected
func (p *pane) span(i, j int) {
	if i > j {
		i, j = j, i
	}
	for k := max(i, 0); k <= j && k < len(p.entries); k++ {
		if p.selectable(k) {
			p.sel.add(p.entries[k])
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
	n, from := len(p.entries), 0
	if step != 0 {
		from = p.cursor() + step
	} else {
		step = 1
	}
	for i := range n {
		k := ((from+i*step)%n + n) % n
		if e := p.entries[k]; e.name != up && hasPrefixFold(e.name, prefix) {
			p.move(k)
			return true
		}
	}
	return false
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
			if p.sel.has(e.name) {
				p.sel.drop(e.name)
			} else {
				p.sel.add(e)
			}
		}
	}
}

// cmdEscape cancels the running job, or else clears the selection
func (a *app) cmdEscape(terminal.Event) {
	if a.job != nil {
		a.job.cancel()
	} else {
		a.panes[a.active].sel.clear()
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
		p.sel.clear()
		for k, e := range p.entries {
			o, ok := theirs[e.name]
			if p.selectable(k) && (!ok || !e.dir && !o.dir && (e.mtime.After(o.mtime) || e.mtime.Equal(o.mtime) && e.size != o.size)) {
				p.sel.add(e)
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
