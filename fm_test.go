package fm

import (
	"fmt"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lixenwraith/terminal"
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

// Ctrl+click adds one row or takes it away; Shift+click and a right click add
// the rows from the last one clicked, in the pane's order, to the selection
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
		t.Fatalf("after Ctrl+click on a and a right click on f, from a: %q", got)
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

// Compare selects on each side what the other lacks and each file later than
// its namesake there
func TestCompareSelectsWhatIsMissingOrNewer(t *testing.T) {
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
	a.cmdCompare(terminal.Event{})
	if l, r := selection(a.panes[0]), selection(a.panes[1]); l != "newer only-left" || r != "only-right" {
		t.Fatalf("left %q, right %q", l, r)
	}
}
