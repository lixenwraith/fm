//go:build (linux || freebsd) && !fm_nogui

package main

import (
	"github.com/lixenwraith/terminal"
	"github.com/lixenwraith/terminal/atlas"
	"github.com/lixenwraith/terminal/glyph"
	"github.com/lixenwraith/terminal/window"
)

// The window is in every Linux and FreeBSD build, Xlib, EGL and GL loaded as it
// opens so cgo stays off; fm_nogui leaves it out
func init() {
	openWindow = func() (terminal.Terminal, error) {
		win, err := window.Open(window.Config{Title: "fm", Font: atlas.Hack(), Cols: 120, Rows: 40,
			Zoom: glyph.Zoom{Least: 4, Most: 40, Step: 0.5}})
		if err != nil {
			return nil, err
		}
		return terminal.NewWithHost(win), nil
	}
}
