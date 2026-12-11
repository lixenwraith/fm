package fm

import (
	"fmt"
	"io/fs"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/tui"
)

// testApp is an app over left and right with no terminal, drawn once so the
// pointer finds its rows
func testApp(t *testing.T, left, right string) *app {
	t.Helper()
	a, err := newApp(nil, left, right)
	if err != nil {
		t.Fatal(err)
	}
	a.w, a.h = 120, 30
	a.draw()
	return a
}

// files makes each name a file in dir, a name ending in / a directory
func files(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		var err error
		if strings.HasSuffix(n, "/") {
			err = os.MkdirAll(filepath.Join(dir, n), 0o755)
		} else {
			err = os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// pointer sends a mouse event at the row of pane i listing name
func (a *app) pointer(t *testing.T, act terminal.MouseAction, btn terminal.MouseButton, mod terminal.Modifier, i int, name string) {
	t.Helper()
	k := a.panes[i].index(name)
	if k < 0 {
		t.Fatalf("pane %d lists no %s", i, name)
	}
	l := a.geom.list[i]
	a.handle(terminal.Event{Type: terminal.EventMouse, MouseAction: act, MouseBtn: btn, Modifiers: mod,
		MouseX: l.X + 5, MouseY: l.Y + k - a.panes[i].scroll.Offset})
}

func (a *app) tap(t *testing.T, mod terminal.Modifier, i int, name string) {
	a.pointer(t, terminal.MouseActionPress, terminal.MouseBtnLeft, mod, i, name)
	a.pointer(t, terminal.MouseActionRelease, terminal.MouseBtnLeft, mod, i, name)
}

func selection(p *pane) string { return strings.Join(slices.Sorted(maps.Keys(p.sel)), " ") }

// rowText is a list row's text, its spans joined
func rowText(it tui.ListItem) string {
	var b strings.Builder
	for _, s := range it.Spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

// A press on an unselected row and a drag select the rows from it to the
// pointer, whichever way it goes, and nothing else
func TestPressAndDragSelectTheRowsPassed(t *testing.T) {
	left := t.TempDir()
	files(t, left, "a", "b", "c", "d", "e")
	a := testApp(t, left, t.TempDir())
	a.tap(t, 0, 0, "e")
	a.pointer(t, terminal.MouseActionPress, terminal.MouseBtnLeft, 0, 0, "c")
	a.pointer(t, terminal.MouseActionDrag, terminal.MouseBtnLeft, 0, 0, "d")
	a.pointer(t, terminal.MouseActionDrag, terminal.MouseBtnLeft, 0, 0, "a")
	a.pointer(t, terminal.MouseActionRelease, terminal.MouseBtnLeft, 0, 0, "a")
	if got := selection(a.panes[0]); got != "a b c" {
		t.Fatalf("selected %q, want a b c", got)
	}
}

// Ctrl+click and a middle click add one row or take it away; Shift+click and a
// right click add the rows from the last one selected, in the pane's order
func TestModifiedClicksAddToTheSelection(t *testing.T) {
	left := t.TempDir()
	files(t, left, "a", "b", "c", "d", "e", "f")
	a := testApp(t, left, t.TempDir())
	p := a.panes[0]
	a.tap(t, 0, 0, "a")
	a.tap(t, terminal.ModCtrl, 0, "c")
	if got := selection(p); got != "a c" {
		t.Fatalf("after Ctrl+click: %q", got)
	}
	a.tap(t, terminal.ModShift, 0, "e")
	if got := selection(p); got != "a c d e" {
		t.Fatalf("after Shift+click from c: %q", got)
	}
	a.tap(t, terminal.ModCtrl, 0, "a")
	a.pointer(t, terminal.MouseActionPress, terminal.MouseBtnRight, 0, 0, "f")
	if got := selection(p); got != "c d e f" {
		t.Fatalf("after Ctrl+click on a and a right click on f, from c: %q", got)
	}
	a.pointer(t, terminal.MouseActionPress, terminal.MouseBtnMiddle, 0, 0, "d")
	if got := selection(p); got != "c e f" {
		t.Fatalf("after a middle click on d: %q", got)
	}
}

// A modifier pressed or let go while the button is held counts as the reports
// that follow carry it: Ctrl during a paint keeps what was selected before, and
// a release in place with Ctrl unselects the row instead of keeping it alone
func TestAModifierCountsFromWhenItIsHeld(t *testing.T) {
	left := t.TempDir()
	files(t, left, "a", "b", "c", "d", "e")
	a := testApp(t, left, t.TempDir())
	p := a.panes[0]
	a.tap(t, 0, 0, "a")
	a.pointer(t, terminal.MouseActionPress, terminal.MouseBtnLeft, 0, 0, "c")
	a.pointer(t, terminal.MouseActionDrag, terminal.MouseBtnLeft, 0, 0, "d")
	a.pointer(t, terminal.MouseActionDrag, terminal.MouseBtnLeft, terminal.ModCtrl, 0, "d")
	a.pointer(t, terminal.MouseActionRelease, terminal.MouseBtnLeft, terminal.ModCtrl, 0, "d")
	if got := selection(p); got != "a c d" {
		t.Fatalf("a paint that got Ctrl: %q", got)
	}
	a.pointer(t, terminal.MouseActionPress, terminal.MouseBtnLeft, 0, 0, "d")
	a.pointer(t, terminal.MouseActionRelease, terminal.MouseBtnLeft, terminal.ModCtrl, 0, "d")
	if got := selection(p); got != "a c" {
		t.Fatalf("a press on d let go with Ctrl: %q", got)
	}
}

// The find box takes the keys that edit it, Backspace among them, so the pane
// stays where it is; Up and Down step through the names it starts, and Esc
// closes it at once
func TestTheFindBoxKeepsItsKeys(t *testing.T) {
	left := t.TempDir()
	files(t, left, "alpha", "beta", "bravo", "charlie")
	a := testApp(t, left, t.TempDir())
	p, dir := a.panes[0], a.panes[0].dir
	press := func(k terminal.Key, r rune) {
		a.handle(terminal.Event{Type: terminal.EventKey, Key: k, Rune: r})
	}
	press(terminal.KeyRune, 'b')
	press(terminal.KeyRune, 'r')
	if e, _ := p.at(); e.name != "bravo" {
		t.Fatalf("br finds %s", e.name)
	}
	press(terminal.KeyBackspace, 0)
	press(terminal.KeyDown, 0)
	if e, _ := p.at(); e.name != "bravo" || p.dir != dir || a.find == nil {
		t.Fatalf("Backspace and Down: on %s in %s, box open %v", e.name, p.dir, a.find != nil)
	}
	press(terminal.KeyEscape, 0)
	if a.find != nil || p.dir != dir {
		t.Fatalf("Esc leaves the box open %v, in %s", a.find != nil, p.dir)
	}
}

// A transfer's target lists the entries the plan leaves as they are first, and
// the plan's rows after them
func TestTheTargetListsThePlanAfterItsEntries(t *testing.T) {
	left, right := t.TempDir(), t.TempDir()
	files(t, left, "new", "same")
	files(t, right, "a", "same", "z")
	a := testApp(t, left, right)
	a.cmdAll(terminal.Event{})
	a.cmdCopy(terminal.Event{})
	items := a.targetRows(a.preview, 40, ages{})
	var signs []string
	for _, it := range items {
		signs = append(signs, strings.Fields(rowText(it))[0])
	}
	if got := strings.Join(signs, " "); got != ".. a z >> -- >>" {
		t.Fatalf("rows lead with %q", got)
	}
}

// A click on a directory of a pane's path goes up to it, and the forward
// button comes back down the way it went, a level a press
func TestThePathAndForwardWalkTheWayUpAndBack(t *testing.T) {
	root := t.TempDir()
	deep := filepath.Join(root, "b", "c")
	files(t, root, "b/c/")
	a := testApp(t, deep, t.TempDir())
	p := a.panes[0]
	shown := []rune(a.geom.path[0])
	x := len(shown) - len("b/c") // the b of b/c
	a.handle(terminal.Event{Type: terminal.EventMouse, MouseAction: terminal.MouseActionPress, MouseBtn: terminal.MouseBtnLeft,
		MouseX: a.geom.title[0].X + x, MouseY: a.geom.title[0].Y})
	if p.dir != filepath.Join(root, "b") {
		t.Fatalf("the click on b goes to %s", p.dir)
	}
	a.cmdParent(terminal.Event{})
	for _, want := range []string{filepath.Join(root, "b"), deep} {
		a.forward(p)
		if p.dir != want {
			t.Fatalf("forward goes to %s, want %s", p.dir, want)
		}
	}
}

// A viewer showing its file's end follows the file as it grows
func TestAViewerAtTheEndFollowsItsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	if err := os.WriteFile(path, []byte(strings.Repeat("line\n", 30)), 0o644); err != nil {
		t.Fatal(err)
	}
	v := &viewer{}
	if v.load(path); v.err != nil {
		t.Fatal(v.err)
	}
	v.rows = 10
	v.top = len(v.lines) - v.rows
	if err := os.WriteFile(path, []byte(strings.Repeat("line\n", 50)), 0o644); err != nil {
		t.Fatal(err)
	}
	if v.reload(); v.err != nil {
		t.Fatal(v.err)
	}
	if v.top != len(v.lines)-v.rows {
		t.Fatalf("top %d of %d lines", v.top, len(v.lines))
	}
}

// A size fits the four cells of its column, from bytes to exabytes
func TestASizeFitsFourCells(t *testing.T) {
	for n := int64(1); n > 0 && n < 1<<62; n = n*3/2 + 1 {
		for _, m := range []int64{n, n - 1, n + 1} {
			if s := human(m); len(s) > 4 {
				t.Fatalf("%d is %q", m, s)
			}
		}
	}
}

// A click on the selection keeps it for a drag, and its release in place
// leaves that row selected alone
func TestAClickInTheSelectionNarrowsItOnRelease(t *testing.T) {
	left := t.TempDir()
	files(t, left, "a", "b", "c")
	a := testApp(t, left, t.TempDir())
	a.cmdAll(terminal.Event{})
	a.pointer(t, terminal.MouseActionPress, terminal.MouseBtnLeft, 0, 0, "b")
	if got := selection(a.panes[0]); got != "a b c" {
		t.Fatalf("pressed: %q", got)
	}
	a.pointer(t, terminal.MouseActionRelease, terminal.MouseBtnLeft, 0, 0, "b")
	if got := selection(a.panes[0]); got != "b" {
		t.Fatalf("released: %q", got)
	}
}

// The selection dragged over the other pane previews its plan, a move, or a
// copy while Ctrl is held, and the release runs what the release's modifiers
// say
func TestADropRunsThePlanItPreviews(t *testing.T) {
	left, right := t.TempDir(), t.TempDir()
	files(t, left, "new", "old")
	files(t, right, "old")
	if err := os.WriteFile(filepath.Join(left, "old"), []byte("fresh"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := testApp(t, left, right)
	a.cmdAll(terminal.Event{})
	a.pointer(t, terminal.MouseActionPress, terminal.MouseBtnLeft, 0, 0, "new")
	over := terminal.Event{Type: terminal.EventMouse, MouseAction: terminal.MouseActionDrag, MouseBtn: terminal.MouseBtnLeft,
		MouseX: a.geom.list[1].X + 3, MouseY: a.geom.list[1].Y + 2}
	a.handle(over)
	if pl := a.preview; pl == nil || pl.op != opMove || pl.count()[changeAdd] != 1 || pl.count()[changeReplace] != 1 {
		t.Fatalf("plain drag previews %+v", a.preview)
	}
	over.Modifiers = terminal.ModCtrl
	a.handle(over)
	if a.preview.op != opCopy {
		t.Fatalf("Ctrl drag previews %v", a.preview.op)
	}
	over.MouseAction = terminal.MouseActionRelease
	a.handle(over)
	<-a.job.done
	a.onTick()
	got, _ := os.ReadFile(filepath.Join(right, "old"))
	if string(got) != "fresh" || !exists(filepath.Join(left, "old")) || !exists(filepath.Join(right, "new")) {
		t.Fatalf("after the copy: right/old %q, left kept old %v", got, exists(filepath.Join(left, "old")))
	}
}

// A plan reads each name's namesake in the target without following a link
// there: new, replaced, merged, a directory against anything else, or a
// directory into itself
func TestThePlanSaysWhatEachNameDoesToTheTarget(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	files(t, src, "new", "file", "dir/", "clash/", "clash2", "linked/", "self/sub/")
	files(t, dst, "file", "dir/", "clash", "clash2/", "real/")
	if err := os.Symlink(filepath.Join(dst, "real"), filepath.Join(dst, "linked")); err != nil {
		t.Fatal(err)
	}
	es, _, err := readDir(src, true)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]change{"new": changeAdd, "file": changeReplace, "dir": changeMerge, "clash": changeConflict,
		"clash2": changeConflict, "linked": changeConflict, "self": changeAdd}
	for _, it := range makePlan(opCopy, 0, 1, src, es, dst).items {
		if it.change != want[it.name] {
			t.Errorf("%s: change %d, want %d", it.name, it.change, want[it.name])
		}
	}
	self := []entry{{name: "self", dir: true}}
	if c := makePlan(opCopy, 0, 1, src, self, filepath.Join(src, "self", "sub")).items[0].change; c != changeInside {
		t.Errorf("self into its own sub: change %d", c)
	}
}

// grow fills dir with a random tree of files, links and directories, named
// from a few letters so that two trees share names
func grow(t *testing.T, rnd *rand.Rand, dir string, depth int) {
	for _, name := range []string{"a", "b", "c", "d"} {
		path := filepath.Join(dir, name)
		var err error
		switch rnd.IntN(5) {
		case 0, 1:
			err = os.WriteFile(path, []byte(fmt.Sprint(name, rnd.IntN(1000))), 0o644)
		case 2:
			if depth > 0 {
				if err = os.Mkdir(path, 0o755); err == nil {
					grow(t, rnd, path, depth-1)
				}
			}
		case 3:
			err = os.Symlink(fmt.Sprint("t", rnd.IntN(3)), path)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// snapshot is a tree as each path's kind and content: "d", "f:" and the
// file's bytes, or "l:" and the link's target
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		switch {
		case d.IsDir():
			out[rel] = "d"
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			out[rel] = "l:" + target
			return err
		default:
			b, err := os.ReadFile(path)
			out[rel] = "f:" + string(b)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// expect is what copying src into dst leaves in dst, and what moving it leaves
// of src: a file or a link replaces its namesake that is no directory, a
// directory merges into a directory, and a directory against anything else
// stays as it was on both sides, all below it with it
func expect(dst, src map[string]string) (target, left map[string]string) {
	target, left = maps.Clone(dst), map[string]string{}
	blocked := map[string]bool{}
	for _, p := range slices.Sorted(maps.Keys(src)) {
		s := src[p]
		d, there := target[p]
		if blocked[filepath.Dir(p)] || there && (s == "d") != (d == "d") {
			blocked[p], left[p] = true, s
			for q := filepath.Dir(p); q != "."; q = filepath.Dir(q) {
				left[q] = "d"
			}
			continue
		}
		if s != "d" || !there {
			target[p] = s
		}
	}
	return target, left
}

// Over random trees that share names, a copy leaves the target as its plan
// says and the source as it was, a move the same target and of the source only
// what it could not move, and neither a part file
func TestCopyAndMoveLeaveTheTreesThePlanSays(t *testing.T) {
	for seed := range uint64(40) {
		for _, o := range []op{opCopy, opMove} {
			rnd := rand.New(rand.NewPCG(seed, 7))
			src, dst := t.TempDir(), t.TempDir()
			grow(t, rnd, src, 3)
			grow(t, rnd, dst, 3)
			before, into := snapshot(t, src), snapshot(t, dst)
			target, left := expect(into, before)
			es, _, err := readDir(src, true)
			if err != nil {
				t.Fatal(err)
			}
			j := start(makePlan(o, 0, 1, src, es, dst))
			<-j.done
			if got := snapshot(t, dst); !maps.Equal(got, target) {
				t.Fatalf("seed %d, %s: target\n%v\nwant\n%v", seed, ops[o].verb, got, target)
			}
			if o == opCopy {
				left = before
			}
			if got := snapshot(t, src); !maps.Equal(got, left) {
				t.Fatalf("seed %d, %s: source\n%v\nwant\n%v", seed, ops[o].verb, got, left)
			}
		}
	}
}

var testTime = time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)

// Diff selects on each side what the other lacks and each file later than
// its namesake there
func TestDiffSelectsWhatIsMissingOrNewer(t *testing.T) {
	left, right := t.TempDir(), t.TempDir()
	files(t, left, "only-left", "same", "newer", "both/")
	files(t, right, "only-right", "same", "newer", "both/")
	for _, f := range []string{"same", "newer"} {
		if err := os.Chtimes(filepath.Join(right, f), testTime, testTime); err != nil {
			t.Fatal(err)
		}
		if f == "same" {
			if err := os.Chtimes(filepath.Join(left, f), testTime, testTime); err != nil {
				t.Fatal(err)
			}
		}
	}
	a := testApp(t, left, right)
	a.cmdDiff(terminal.Event{})
	if l, r := selection(a.panes[0]), selection(a.panes[1]); l != "newer only-left" || r != "only-right" {
		t.Fatalf("left %q, right %q", l, r)
	}
}

// keyEv is a key's event, r for a rune
func keyEv(k terminal.Key, r rune) terminal.Event {
	return terminal.Event{Type: terminal.EventKey, Key: k, Rune: r}
}

// A file named for a pane opens its directory with the cursor on it
func TestAFileOpensItsDirectoryWithTheCursorOnIt(t *testing.T) {
	dir := t.TempDir()
	files(t, dir, "a", "b", "c")
	a := testApp(t, filepath.Join(dir, "b"), dir)
	if p := a.panes[0]; p.dir != dir || p.entries[p.cursor()].name != "b" {
		t.Fatalf("pane on %s, cursor on %q", p.dir, p.entries[p.cursor()].name)
	}
}

// A row takes the width it is given, so the cell before the scrollbar stays
// free, and a directory's size column is blank
func TestARowFillsItsWidthAndLeavesADirectorysSizeBlank(t *testing.T) {
	now := time.Now()
	g := agesOf(nil, now, true)
	for w := 4; w <= 80; w++ {
		for _, e := range []entry{{name: "notes.txt", size: 4096, mtime: now}, {name: "src", dir: true, mtime: now}} {
			if got := tui.RuneLen(rowText(row(e, markNone, false, nil, w, g))); got != w {
				t.Fatalf("%s at %d cells takes %d", e.name, w, got)
			}
		}
	}
	if f := strings.Fields(rowText(row(entry{name: "src", dir: true, mtime: now}, markNone, false, nil, 40, g))); f[1] != now.Format("06") {
		t.Fatalf("a directory's row reads %q", f)
	}
}

// A date's color runs from the newest end of the ramp to the oldest by the log
// of its age: a day sits mid-way between a minute and ten years, where a linear
// scale would crowd it into the newest shade
func TestADateDarkensByTheLogOfItsAge(t *testing.T) {
	now := time.Now()
	es := []entry{{mtime: now.Add(-time.Minute)}, {mtime: now.Add(-24 * time.Hour)}, {mtime: now.Add(-10 * 365 * 24 * time.Hour)}}
	g := agesOf(es, now, true)
	if g.of(es[0].mtime) != th.ageKeys[0] || g.of(es[2].mtime) != th.ageKeys[1] {
		t.Fatalf("the ends %v %v, want %v", g.of(es[0].mtime), g.of(es[2].mtime), th.ageKeys)
	}
	ramp := th.ageKeys
	f := float64(int(ramp[0].G)-int(g.of(es[1].mtime).G)) / float64(int(ramp[0].G)-int(ramp[1].G))
	if f < 1.0/3 || f > 2.0/3 {
		t.Fatalf("a day is %.2f along the ramp", f)
	}
}

// The size graph gives a lone file at either end a bar of its own, low but
// shown, with an empty bin between it and the rest
func TestALoneSizeStandsApartInTheGraph(t *testing.T) {
	xs := []float64{math.Log2(2)}
	for range 50 {
		xs = append(xs, math.Log2(1<<20+1))
	}
	xs = append(xs, math.Log2(1<<40+1))
	counts, _, _ := bins(xs, 20)
	if counts[0] <= 0 || counts[19] <= 0 || counts[0] >= slices.Max(counts) {
		t.Fatalf("ends %.2f %.2f of %v", counts[0], counts[19], counts)
	}
	if !slices.Contains(counts[1:10], 0) || !slices.Contains(counts[10:19], 0) {
		t.Fatalf("no empty bin apart from the ends: %v", counts)
	}
}

// The F-key bar shows F10 as 0, and each label a cell in from its digit, on
// the label's color
func TestTheKeyBarSpacesEachLabelFromItsDigit(t *testing.T) {
	a := testApp(t, t.TempDir(), t.TempDir())
	bar := a.geom.fkeys
	cells := a.cells[bar.Y*a.w : (bar.Y+1)*a.w]
	x := bar.X + 9*bar.W/10
	if c, gap, l := cells[x], cells[x+1], cells[x+2]; c.Rune != '0' || gap.Rune != ' ' || gap.Bg != th.keyBg || l.Rune != 'D' {
		t.Fatalf("F10's slot starts %q %q %q, the gap on %v", c.Rune, gap.Rune, l.Rune, gap.Bg)
	}
}

// A hex row fits the width it is given, from the widest layout down, and a
// wider body never holds fewer bytes a row
func TestAHexRowFitsItsWidth(t *testing.T) {
	for _, digits := range []int{4, 6, 8} {
		prev := 0
		for w := 2; w <= 200; w++ {
			l, ok := fitHex(w, digits)
			if !ok {
				t.Fatalf("%d cells fit no layout", w)
			}
			if _, _, lw := l.cols(digits); lw > w || l.bpr < prev {
				t.Fatalf("%d cells: %+v takes %d, after %d bytes a row", w, l, lw, prev)
			}
			prev = l.bpr
		}
	}
}

// Hex edits write the bytes changed into the file in place, its inode and the
// bytes around them kept; Backspace puts a byte back, and a file changed since
// it was read is refused
func TestHexEditsPatchTheFileInPlace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bin")
	data := []byte{0, 1, 2, 3, 4, 5, 6, 7}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	h := newHex(slices.Clone(data), 1)
	for _, ev := range []terminal.Event{keyEv(terminal.KeyRune, 'a'), keyEv(terminal.KeyRune, 'B'),
		{Type: terminal.EventKey, Key: terminal.KeyBacktab, Modifiers: terminal.ModShift}, keyEv(terminal.KeyRune, 'Z'),
		keyEv(terminal.KeyRune, 'Y'), keyEv(terminal.KeyBackspace, 0)} {
		h.key(ev)
	}
	got, err := h.patch(path, fi)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !slices.Equal(b, []byte{0, 0xab, 'Z', 3, 4, 5, 6, 7}) || !os.SameFile(fi, got) {
		t.Fatalf("file % x, same inode %v", b, os.SameFile(fi, got))
	}
	if err := os.WriteFile(path, []byte("longer now"), 0o644); err != nil {
		t.Fatal(err)
	}
	if h.set(0, 9); func() error { _, err := h.patch(path, got); return err }() == nil {
		t.Fatal("a file changed since it was read was patched")
	}
}

// With the keys given to the list, the viewer shows the file under the cursor
// once the cursor rests there, not while it moves
func TestQuickViewFollowsTheCursorOnceItRests(t *testing.T) {
	left := t.TempDir()
	files(t, left, "a", "b")
	a := testApp(t, left, t.TempDir())
	p := a.panes[0]
	p.move(p.index("a"))
	a.handle(keyEv(terminal.KeyF3, 0))
	a.handle(keyEv(terminal.KeyTab, 0))
	a.handle(keyEv(terminal.KeyDown, 0))
	a.handle(keyEv(terminal.KeyNone, 0))
	v := a.view
	if v == nil || v.focused || filepath.Base(v.path) != "a" {
		t.Fatalf("before the rest: viewer %+v", v)
	}
	v.wantAt = v.wantAt.Add(-quickRest)
	if a.handle(keyEv(terminal.KeyNone, 0)); filepath.Base(v.path) != "b" || string(v.data) != "b" {
		t.Fatalf("after the rest the viewer shows %s", v.path)
	}
}

// F6 in the editor shows the text's bytes with the cursor on its byte, and the
// bytes changed there come back as text, unsaved
func TestTheEditorsHexKeepsTheCursorAndTheChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t")
	if err := os.WriteFile(path, []byte("ab\ncd"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := testApp(t, filepath.Dir(path), t.TempDir())
	a.editFile(path)
	e := a.edit
	e.st.CursorLine, e.st.CursorCol = 1, 1
	a.cmdEditHex(terminal.Event{})
	if e.hx.cursor != 4 {
		t.Fatalf("hex cursor on %d", e.hx.cursor)
	}
	a.editKey(keyEv(terminal.KeyRune, '7'))
	a.editKey(keyEv(terminal.KeyRune, 'a'))
	a.cmdEditHex(terminal.Event{})
	if e.hx != nil || e.st.Value() != "ab\ncz" || !e.changed() {
		t.Fatalf("text %q, changed %v", e.st.Value(), e.changed())
	}
}
