# fm

A two-pane file manager for Linux and FreeBSD: one program in the terminal it
runs in and in a desktop window of its own. A selection dragged to the other
pane, or sent there with F5 or F6, shows in that pane what it will do before it
runs, as a diff shows a change: a new entry green, a file it replaces red above
its yellow successor, a directory it merges into yellow, a clash red and left
out. A move marks what leaves the source red, a rename its row orange.

## Build and run

    make release          # bin/fm: the terminal, and the window with -g
    bin/fm [left [right]] # both panes on the current directory if none is named
    bin/fm -g             # in a desktop window

- `make gui` builds `bin/fm-gui`, which opens the window unless `-g=false`.
- `make cli` builds `bin/fm-cli`, the terminal alone, for a machine with no X.
- `make install` installs what was built under `/usr/local`, or `~/.local` for a
  user who cannot write there; `make help` lists the rest.

Go 1.27, cgo off. The window loads Xlib, EGL and GLES 2 or desktop OpenGL as it
opens. Colors are true color; a terminal that has fewer shows the nearest.

## Keys and the mouse

F1 lists them all. The bar at the foot is Midnight Commander's, clickable, with
Alt and a digit for a terminal or a desktop that keeps the F-keys:

    1 Help  2 Rename  3 View  4 Edit  5 Copy  6 Move  7 Mkdir  8 Delete  9 Sort  10 Compare

- Press and drag over entries to select them; Ctrl+click adds or removes one;
  Shift+click or a right click adds the entries from the last one selected.
- Drag the selection to the other pane: a release there moves it, with Ctrl
  held it copies.
- Typing a name's first letters moves the cursor to it. A pane reads its
  directory again when it changes, and Ctrl+R at any time.
- Ctrl+Q or Ctrl+C quits.

How it works, and what each gesture does exactly, is in
[doc/design.md](doc/design.md); what is owed, in [doc/todo.md](doc/todo.md).

## License

BSD 3-Clause, in [LICENSE](LICENSE). The window draws with the Hack font, under
the MIT and Bitstream Vera licenses, which `make release` puts beside the binary
as `LICENSE.font`.
