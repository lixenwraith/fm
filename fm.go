// Package fm is a two-pane file manager drawn on a terminal.Terminal: the screen
// of the terminal it runs in, or a desktop window's. Entries are selected,
// dragged or sent from one pane to the other, and a transfer shows in its target
// pane, before it runs, what it adds, replaces and merges.
package fm

import (
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/tui"
)

const (
	tickFast    = 100 * time.Millisecond // while a job, a gesture or a toast moves
	tickIdle    = time.Second            // otherwise, often enough to see a directory change
	doubleClick = 400 * time.Millisecond
	findLapse   = time.Second // a pause that starts the type-ahead's word anew
	toastTicks  = 30          // fast ticks a toast stays
)

// app is the program's state, which Run's goroutine alone reads and writes; a
// job's goroutine shares only the job's counters
type app struct {
	term   terminal.Terminal
	w, h   int
	cells  []terminal.Cell
	panes  [2]*pane
	active int
	quit   bool

	g     gesture
	click struct {
		at        time.Time
		pane, row int
	} // the last press, for a double click
	preview *plan               // a drag's or an ask's plan, drawn in its panes
	asking  bool                // the preview waits for Enter
	field   *rowField           // a rename or mkdir typed in its row
	view    *viewer             // F3, over the whole screen
	edit    *editor             // F4, over the other pane
	help    *tui.ViewportScroll // F1, nil while closed
	job     *job
	toast   tui.ToastState
	find    string    // the type-ahead's letters
	findAt  time.Time // when the last one came
	leaving bool      // a quit was asked once over unsaved changes
	looked  time.Time // when the panes last looked at their directories

	geom geometry
	fast atomic.Bool // the clock ticks at tickFast
}

// Run draws two panes on term, showing left and right, until the user quits; it
// Inits term and Finis it before it returns
func Run(term terminal.Terminal, left, right string) error {
	a, err := newApp(term, left, right)
	if err != nil {
		return err
	}
	if err := term.Init(); err != nil {
		return err
	}
	defer term.Fini()
	_ = term.SetMouseMode(terminal.MouseModeClick | terminal.MouseModeDrag)
	_ = term.SetPasteMode(true)
	stop := make(chan struct{})
	defer close(stop)
	go a.tick(stop)
	a.w, a.h = term.Size()
	for !a.quit {
		a.draw()
		term.Flush(a.cells, a.w, a.h)
		a.handle(term.PollEvent())
	}
	return nil
}

func newApp(term terminal.Terminal, left, right string) (*app, error) {
	a := &app{term: term}
	for i, dir := range []string{left, right} {
		a.panes[i] = &pane{sel: map[string]bool{}}
		if err := a.panes[i].load(dir, ""); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// tick posts KeyNone, which no key makes, as the clock: every tickFast while
// fast holds, every tickIdle otherwise
func (a *app) tick(stop <-chan struct{}) {
	t := time.NewTicker(tickFast)
	defer t.Stop()
	last := time.Now()
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			if a.fast.Load() || now.Sub(last) >= tickIdle {
				last = now
				a.term.PostEvent(terminal.Event{Type: terminal.EventKey, Key: terminal.KeyNone})
			}
		}
	}
}

func (a *app) handle(ev terminal.Event) {
	switch ev.Type {
	case terminal.EventResize:
		a.w, a.h = ev.Width, ev.Height
	case terminal.EventClosed:
		a.cmdQuit(ev)
	case terminal.EventError:
		a.stop()
	case terminal.EventMouse:
		a.mouse(ev)
	case terminal.EventPaste:
		a.paste(ev.Text)
	case terminal.EventKey:
		if ev.Key == terminal.KeyNone {
			a.onTick()
		} else {
			a.key(ev)
		}
	}
	a.fast.Store(a.job != nil || a.g.kind != gestureNone || a.toast.Visible)
}

func (a *app) onTick() {
	if a.toast.Visible {
		a.toast.Tick()
	}
	if a.job != nil && a.job.over() {
		a.finish()
	}
	if a.g.kind == gesturePaint {
		a.paint(a.g.py) // a pointer held past the list's edge keeps it scrolling
	}
	if time.Since(a.looked) >= tickIdle {
		a.looked = time.Now()
		a.watch()
	}
}

func (a *app) say(sev tui.ToastSeverity, msg string) {
	o := tui.DefaultToastOpts(msg, sev)
	o.Position, o.Style = tui.ToastBottomRight, tui.ToastStyleRounded
	a.toast.Show(o, toastTicks)
}

// cmdQuit quits, once more where the editor holds unsaved changes
func (a *app) cmdQuit(terminal.Event) {
	if a.edit != nil && a.edit.dirty && !a.leaving {
		a.leaving = true
		a.say(tui.ToastWarning, "Unsaved changes in "+filepath.Base(a.edit.path)+": quit again to leave them")
		return
	}
	a.stop()
}

// stop quits, a running job canceled and given two seconds to take its part
// files away
func (a *app) stop() {
	if j := a.job; j != nil {
		j.cancel()
		select {
		case <-j.done:
		case <-time.After(2 * time.Second):
		}
	}
	a.quit = true
}

func (a *app) other() int { return 1 - a.active }
