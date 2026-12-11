// Command fm is a two-pane file manager in the terminal it runs in or, with -g,
// in a desktop window of its own; fm [-g] [left [right]], more arguments
// ignored. Its output caught, as by cd "$(fm)", is the directory its quit
// leaves the shell in.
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
			"Two panes, left and right, each on a directory, or on a file's with the cursor on it;\n"+
			"on the current directory where none is named. More arguments are ignored.\n"+
			"  -g  run in a desktop window rather than the terminal (-g=false: the terminal)\n\n"+
			"cd \"$(fm)\" leaves the shell in the active pane's directory at Ctrl+Q, where it was at Ctrl+C.")
	}
	flag.Parse()
	start, err := os.Getwd()
	if err != nil {
		fail(err.Error())
	}
	paths := []string{start, start}
	for i, arg := range flag.Args()[:min(flag.NArg(), 2)] {
		if paths[i], err = filepath.Abs(arg); err != nil {
			fail(err.Error())
		}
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
		term = terminal.New(terminal.ColorModeTrueColor)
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
	dir, err := fm.Run(term, paths[0], paths[1])
	close(done)
	if err != nil {
		fail(err.Error())
	}
	if dir == "" {
		dir = start
	}
	// A shell's $(...) catches it in a pipe, while fm drew on the terminal itself
	if fi, err := os.Stdout.Stat(); err == nil && (fi.Mode()&os.ModeNamedPipe != 0 || fi.Mode().IsRegular()) {
		fmt.Println(dir)
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "fm:", msg)
	os.Exit(1)
}
