//go:build fm_gui && (linux || freebsd) && !fm_nogui

package main

// An fm_gui build is a desktop's: it opens the window unless -g=false
func init() { windowByDefault = true }
