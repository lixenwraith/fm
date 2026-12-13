package fm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/tui"
)

// op is what a plan does with its entries
type op uint8

const (
	opCopy op = iota
	opMove
	opDelete
)

// ops holds each op's words as the status line and the toasts say them, and
// the mark it gives the entries it takes
var ops = [...]struct {
	verb, does, doing, done string
	mark                    mark
}{
	opCopy:   {"Copy", "copies", "copying", "Copied", markNone},
	opMove:   {"Move", "moves", "moving", "Moved", markGone},
	opDelete: {"Delete", "deletes", "deleting", "Deleted", markDelete},
}

// change is what a transfer does to the target's entry of the same name
type change uint8

const (
	changeAdd      change = iota // none there: the entry is new
	changeReplace                // a file or a link over one: replaced whole
	changeMerge                  // a directory into one: the two merge
	changeConflict               // a directory against a file, or the other way: left out
	changeInside                 // a directory into itself or below it: left out
)

// item is an entry of a plan, with what it changes in the target and the
// target's entry it replaces or merges into
type item struct {
	entry
	change change
	old    entry
}

// plan is an op over a pane's marked entries; a delete's target is its own pane
type plan struct {
	op       op
	from, to int
	src, dst string
	items    []item
	counts   [changeInside + 1]int // the items by change
	names    map[string]bool       // the items' names, where the op marks them
	kept     []*entry              // the target's entries it leaves as they are, which its preview lists first
}

// chunk is what a copy writes between two looks at its cancel and its counters
const chunk = 4 << 20

var errPartial = errors.New("part of the tree failed") // its failures are recorded

// planFor is o's plan over pane from's marked entries into the other pane, or,
// for a delete, in from itself; nil and why where there is none
func (a *app) planFor(o op, from int) (*plan, string) {
	src, to := a.panes[from], 1-from
	if o == opDelete {
		to = from
	}
	es := src.marked()
	switch {
	case len(es) == 0:
		return nil, "Nothing to " + strings.ToLower(ops[o].verb)
	case o != opDelete && a.edit != nil && a.edit.pane == to:
		return nil, "The other pane holds the editor"
	case o != opDelete && a.panes[to].dir == src.dir:
		return nil, "Both panes show this directory"
	}
	pl := makePlan(o, from, to, src.dir, es, a.panes[to].dir)
	if o != opDelete {
		pl.keep(a.panes[to].entries)
	}
	return pl, ""
}

// makePlan reads each entry's namesake in dst, never through a link: a link
// where a directory would merge is a conflict, not a way in
func makePlan(o op, from, to int, src string, es []entry, dst string) *plan {
	pl := &plan{op: o, from: from, to: to, src: src, dst: dst}
	if ops[o].mark != markNone {
		pl.names = make(map[string]bool, len(es))
	}
	for _, e := range es {
		it := item{entry: e}
		if o != opDelete {
			it.change = classify(filepath.Join(src, e.name), filepath.Join(dst, e.name), e, &it.old)
		}
		pl.items = append(pl.items, it)
		pl.counts[it.change]++
		if pl.names != nil {
			pl.names[e.name] = true
		}
	}
	return pl
}

// keep notes which of es, the target's entries, the plan leaves as they are
func (pl *plan) keep(es []entry) {
	touched := make(map[string]bool, len(pl.items))
	for _, it := range pl.items {
		if it.old.name != "" {
			touched[it.name] = true
		}
	}
	for k := range es {
		if !touched[es[k].name] {
			pl.kept = append(pl.kept, &es[k])
		}
	}
}

func classify(from, to string, e entry, old *entry) change {
	tree := e.dir && !e.link // a link travels as a link
	fi, err := os.Lstat(to)
	if err == nil {
		*old = entry{name: e.name, dir: fi.IsDir(), link: fi.Mode()&fs.ModeSymlink != 0,
			size: fi.Size(), mode: fi.Mode(), mtime: fi.ModTime()}
	}
	switch {
	case tree && inside(to, from):
		return changeInside
	case err != nil:
		return changeAdd
	case tree && fi.IsDir():
		return changeMerge
	case tree || fi.IsDir():
		return changeConflict
	}
	return changeReplace
}

// inside reports whether path is root or lies below it, links resolved
func inside(path, root string) bool {
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	if d, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(d, filepath.Base(path))
	}
	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
}

// job runs a plan on a goroutine of its own; the event loop reads its counters
// under mu and, once done is closed, its outcome
type job struct {
	plan   *plan
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	mu      sync.Mutex
	total   int64 // bytes a copy writes, once counted
	bytes   int64 // bytes written
	items   int   // items finished
	bad     int   // items that failed, whole or in part
	skipped int   // items a conflict left out
	current string
	errs    []error
}

func start(pl *plan) *job {
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{plan: pl, ctx: ctx, cancel: cancel, done: make(chan struct{})}
	go j.run()
	return j
}

func (j *job) over() bool {
	select {
	case <-j.done:
		return true
	default:
		return false
	}
}

func (j *job) run() {
	defer close(j.done)
	pl := j.plan
	if pl.op == opCopy {
		j.count()
	}
	for _, it := range pl.items {
		if j.ctx.Err() != nil {
			return
		}
		src, dst := filepath.Join(pl.src, it.name), filepath.Join(pl.dst, it.name)
		var err error
		switch {
		case it.change == changeConflict || it.change == changeInside:
			j.mu.Lock()
			j.skipped++
			j.mu.Unlock()
			continue
		case pl.op == opCopy:
			err = j.copy(src, dst)
		case pl.op == opMove:
			err = j.move(src, dst)
		default:
			j.at(src)
			err = os.RemoveAll(src)
		}
		if errors.Is(err, context.Canceled) {
			return
		}
		j.mu.Lock()
		j.items++
		if err != nil {
			j.bad++
			if !errors.Is(err, errPartial) && len(j.errs) < 100 {
				j.errs = append(j.errs, err)
			}
		}
		j.mu.Unlock()
	}
}

// count sums the bytes of the regular files a copy writes
func (j *job) count() {
	var n int64
	for _, it := range j.plan.items {
		if it.change >= changeConflict {
			continue
		}
		_ = filepath.WalkDir(filepath.Join(j.plan.src, it.name), func(_ string, d fs.DirEntry, err error) error {
			if j.ctx.Err() != nil {
				return j.ctx.Err()
			}
			if err == nil && d.Type().IsRegular() {
				if fi, err := d.Info(); err == nil {
					n += fi.Size()
				}
			}
			return nil
		})
	}
	j.mu.Lock()
	j.total = n
	j.mu.Unlock()
}

func (j *job) at(path string) {
	j.mu.Lock()
	j.current = path
	j.mu.Unlock()
}

func (j *job) fail(err error) {
	j.mu.Lock()
	if len(j.errs) < 100 {
		j.errs = append(j.errs, err)
	}
	j.mu.Unlock()
}

func (j *job) progress() (items int, bytes, total int64, current string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.items, j.bytes, j.total, j.current
}

// copy copies src to dst whatever src is, a link as a link; it never writes
// through a link at dst, and a file lands whole or not at all
func (j *job) copy(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	j.at(src)
	switch m := fi.Mode(); {
	case m&fs.ModeSymlink != 0:
		return copyLink(src, dst)
	case m.IsDir():
		return j.copyDir(src, dst, fi)
	case m.IsRegular():
		return j.copyFile(src, dst, fi)
	}
	return fmt.Errorf("%s: neither a file, a directory nor a link", src)
}

func (j *job) copyDir(src, dst string, fi fs.FileInfo) error {
	made := true
	if err := os.Mkdir(dst, 0o700); err != nil {
		if di, lerr := os.Lstat(dst); lerr != nil || !di.IsDir() {
			return err
		}
		made = false
	}
	names, err := readNames(src)
	if err != nil {
		return err
	}
	failed := false
	for _, name := range names {
		if err := j.ctx.Err(); err != nil {
			return err
		}
		if err := j.copy(filepath.Join(src, name), filepath.Join(dst, name)); err != nil {
			if errors.Is(err, context.Canceled) {
				return err
			}
			if !errors.Is(err, errPartial) {
				j.fail(err)
			}
			failed = true
		}
	}
	if made { // a directory merged into keeps its own mode and time
		_ = os.Chmod(dst, fi.Mode().Perm())
		_ = os.Chtimes(dst, time.Time{}, fi.ModTime())
	}
	if failed {
		return errPartial
	}
	return nil
}

func (j *job) copyFile(src, dst string, fi fs.FileInfo) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".fm-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // nothing left once renamed
	for {
		n, err := io.CopyN(tmp, in, chunk) // a file's own ReadFrom: copy_file_range where it can
		j.mu.Lock()
		j.bytes += n
		j.mu.Unlock()
		if err == io.EOF {
			break
		}
		if err == nil {
			err = j.ctx.Err()
		}
		if err != nil {
			tmp.Close()
			return err
		}
	}
	if err := tmp.Chmod(fi.Mode().Perm()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chtimes(tmp.Name(), time.Time{}, fi.ModTime())
	return os.Rename(tmp.Name(), dst)
}

func copyLink(src, dst string) error {
	target, err := os.Readlink(src)
	if err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(dst), fmt.Sprintf(".fm-%x", rand.Uint64()))
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// move renames src to dst: a directory onto a directory merges into it, and a
// rename across filesystems copies, then removes what it copied whole
func (j *job) move(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	j.at(src)
	if di, err := os.Lstat(dst); err == nil && fi.IsDir() != di.IsDir() {
		return fmt.Errorf("%s: a directory and a file of one name", dst)
	} else if err == nil && fi.IsDir() {
		names, err := readNames(src)
		if err != nil {
			return err
		}
		failed := false
		for _, name := range names {
			if err := j.ctx.Err(); err != nil {
				return err
			}
			if err := j.move(filepath.Join(src, name), filepath.Join(dst, name)); err != nil {
				if errors.Is(err, context.Canceled) {
					return err
				}
				if !errors.Is(err, errPartial) {
					j.fail(err)
				}
				failed = true
			}
		}
		if failed {
			return errPartial
		}
		return os.Remove(src)
	}
	err = os.Rename(src, dst)
	if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	if err := j.copy(src, dst); err != nil {
		return err
	}
	return os.RemoveAll(src)
}

func readNames(dir string) ([]string, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Readdirnames(-1)
}

// askTransfer shows o's plan in its panes and waits for Enter
func (a *app) askTransfer(o op) {
	pl, why := a.planFor(o, a.active)
	if pl == nil {
		a.say(tui.ToastWarning, why)
		return
	}
	if o != opDelete {
		a.uncover()
	}
	a.preview, a.asking = pl, true
}

// uncover closes a viewer over the other pane, so a transfer's target shows
// its plan, unless the viewer holds changed bytes
func (a *app) uncover() {
	if v := a.view; v != nil && (v.hx == nil || !v.hx.dirty()) {
		a.view = nil
	}
}

func (a *app) cmdCopy(terminal.Event)   { a.askTransfer(opCopy) }
func (a *app) cmdMove(terminal.Event)   { a.askTransfer(opMove) }
func (a *app) cmdDelete(terminal.Event) { a.askTransfer(opDelete) }

func (a *app) askKey(ev terminal.Event) {
	switch ev.Key {
	case terminal.KeyEnter:
		pl := a.preview
		a.preview, a.asking = nil, false
		a.run(pl)
	case terminal.KeyEscape:
		a.preview, a.asking = nil, false
	}
}

func (a *app) run(pl *plan) {
	if a.job != nil {
		a.say(tui.ToastWarning, "Busy "+ops[a.job.plan.op].doing+": Esc cancels")
		return
	}
	a.job = start(pl)
}

// finish reads both panes again, the target's cursor on what came, and says
// how the job went
func (a *app) finish() {
	j, pl := a.job, a.job.plan
	a.job = nil
	for i, p := range a.panes {
		keep := ""
		if e, ok := p.at(); ok {
			keep = e.name
		}
		if i == pl.to && pl.op != opDelete {
			keep = pl.items[0].name
		}
		p.stamp = time.Time{}
		a.chdir(p, p.dir, keep)
	}
	a.panes[pl.from].sel.clear()
	n := len(pl.items)
	whole := n - j.bad - j.skipped
	msg := ops[pl.op].done + " " + plural(whole, "entry", "entries")
	switch {
	case j.ctx.Err() != nil:
		a.say(tui.ToastWarning, ops[pl.op].verb+" canceled after "+plural(j.items, "entry", "entries")+" of "+fmt.Sprint(n))
	case j.bad > 0 && len(j.errs) > 0:
		a.say(tui.ToastError, fmt.Sprintf("%s of %d; %d failed: %v", msg, n, j.bad, j.errs[0]))
	case j.skipped > 0:
		a.say(tui.ToastWarning, fmt.Sprintf("%s of %d; %d left out", msg, n, j.skipped))
	default:
		a.say(tui.ToastSuccess, msg)
	}
}

// rowField is a name typed in a pane's row: an entry's new name, or a
// directory's to make
type rowField struct {
	pane int
	name string // the entry renamed, "" for a mkdir
	tf   *tui.TextFieldState
}

func (a *app) cmdRename(terminal.Event) {
	p := a.panes[a.active]
	if e, ok := p.at(); ok && e.name != up {
		a.field = &rowField{pane: a.active, name: e.name, tf: tui.NewTextFieldState(e.name)}
	}
}

func (a *app) cmdMkdir(terminal.Event) {
	a.field = &rowField{pane: a.active, tf: tui.NewTextFieldState("")}
}

func (a *app) fieldKey(ev terminal.Event) {
	f := a.field
	switch ev.Key {
	case terminal.KeyEscape:
		a.field = nil
	case terminal.KeyEnter:
		p, name := a.panes[f.pane], f.tf.Value()
		var err error
		switch {
		case f.name == name:
		case strings.ContainsRune(name, '/') || name == "" || name == "." || name == up:
			err = fmt.Errorf("%q: a name, with no slash", name)
		case exists(p.path(name)):
			err = fmt.Errorf("%s exists", name)
		case f.name == "":
			err = os.Mkdir(p.path(name), 0o777)
		default:
			err = os.Rename(p.path(f.name), p.path(name))
		}
		if err != nil {
			a.say(tui.ToastError, err.Error())
			return
		}
		a.field = nil
		a.chdir(p, p.dir, name)
	default:
		f.tf.HandleKey(ev.Key, ev.Rune, ev.Modifiers)
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
