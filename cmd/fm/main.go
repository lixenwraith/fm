// Command fm is a two-pane file manager in the terminal it runs in or, with -g,
// in a desktop window of its own; fm [-g] [left [right]].
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/lixenwraith/fm"
	"github.com/lixenwraith/terminal"
)

var (
	openWindow      func() (terminal.Terminal, error) // nil in a build without the window
	windowByDefault bool                              // an fm_gui build's -g
)

func main() {
	gui := flag.Bool("g", windowByDefault, "")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Usage: fm [-g] [left [right]]\n\n"+
			"Two panes, left and right, on the current directory where none is named.\n"+
			"  -g  run in a desktop window rather than the terminal (-g=false: the terminal)")
	}
	flag.Parse()
	if flag.NArg() > 2 {
		flag.Usage()
		os.Exit(2)
	}
	dirs := []string{".", ""}
	copy(dirs, flag.Args())
	if dirs[1] == "" {
		dirs[1] = dirs[0]
	}
	for i, d := range dirs {
		abs, err := filepath.Abs(d)
		if err != nil {
			fail(err.Error())
		}
		dirs[i] = abs
	}

	var term terminal.Terminal
	if *gui {
		if openWindow == nil {
			fail("-g: the desktop window is unavailable in this build")
		}
		t, err := openWindow()
		if err != nil {
			fail(fmt.Sprintf("desktop window: %v (fm -g=false runs in the terminal)", err))
		}
		term = t
	} else {
		term = terminal.New()
		defer func() {
			if r := recover(); r != nil {
				terminal.EmergencyReset(os.Stdout)
				panic(r)
			}
		}()
	}

	// A signal closes as the window's close button does, until fm has quit
	done := make(chan struct{})
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		select {
		case <-sig:
		case <-done:
			return
		}
		for {
			term.PostEvent(terminal.Event{Type: terminal.EventClosed})
			select {
			case <-done:
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	}()
	err := fm.Run(term, dirs[0], dirs[1])
	close(done)
	if err != nil {
		fail(err.Error())
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "fm:", msg)
	os.Exit(1)
}
