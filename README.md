# fm

A two-pane file manager for Linux and FreeBSD: one program in the terminal it
runs in and in a desktop window of its own. A selection dragged to the other
pane, or sent there with F5 or F6, shows in that pane what it will do before it
runs, as a diff shows a change: a new entry green, a file it replaces red above
its yellow successor, a directory it merges into yellow, a clash red and left
out. A move marks what leaves the source red, a rename its row orange.

## Build and run

    make release          # bin/fm: the terminal, and the window with -g
    bin/fm [left [right]] # each pane on the current directory where none is named
    bin/fm -g             # in a desktop window

- A file named for a pane opens its directory with the cursor on it; arguments
  past the second are ignored.
- `make gui` builds `bin/fm-gui`, which opens the window unless `-g=false`.
- `make cli` builds `bin/fm-cli`, the terminal alone, for a machine with no X.
- `make install` installs what was built under `/usr/local`, or `~/.local` for a
  user who cannot write there; `make help` lists the rest.

Go 1.27, cgo off. The window loads Xlib, EGL and GLES 2 or desktop OpenGL as it
opens. Colors are true color.

## cd on exit

```bash
alias f='cd "$(fm)"'
```

`f` leaves the shell in the active pane's directory at Ctrl+Q, and where it was
at Ctrl+C: fm draws on the terminal itself and prints the directory only to a
pipe. An alias passes no arguments into `$(...)`; to name the panes as well, use
a function instead: `f() { cd "$(fm "$@")"; }`.

## Keys and the mouse

F1 lists them all. The bar at the foot is Midnight Commander's, clickable, with
Alt and a digit for a terminal or a desktop that keeps the F-keys:

    1 Help  2 Rename  3 View  4 Edit  5 Copy  6 Move  7 Mkdir  8 Delete  9 Sort  0 Diff

- Press and drag over entries to select them; Ctrl+click or a middle click adds
  or removes one; Shift+click or a right click adds the entries from the last
  one selected; Space selects the entry under the cursor.
- Drag the selection to the other pane: a release there moves it, with Ctrl
  held it copies; Ctrl counts the moment it goes down. Delete deletes, as F8.
- Typing opens a find box: the cursor goes to the first name it starts, Up and
  Down to the others, Enter opens it, Esc closes the box.
- ← and → go up and into directories, as the mouse's back and forward buttons
  do; a click on a directory of a pane's path goes to it; `~` goes home.
- F3 views a file over the other pane: text, an image (PNG, JPEG, GIF, `.aimg`),
  or with F6 its bytes in hex, which typing edits and F2 writes in place; F8
  its statistics. Tab gives the keys back to the list, where the viewer shows
  the file under the cursor. F4 edits, F6 there in hex too.
- Ctrl+Z sends fm to the background: the shell until `fg`, the window
  minimized. Ctrl+Q quits; Ctrl+C quits too, as above.

A row's date is when the entry was last modified, as `YY MM DD HH:MM`, brighter
the newer; a size's unit is yellow for K, orange for M and red past. Each
pane's foot graphs how its files' sizes and its dates spread. The pane with the
keys has the bright border, and neither has while fm's terminal or window is
without focus.

How it works, and what each gesture does exactly, is in
[doc/design.md](doc/design.md); what is owed, in [doc/todo.md](doc/todo.md).

## License

BSD 3-Clause, in [LICENSE](LICENSE). The window draws with the Hack font, under
the MIT and Bitstream Vera licenses, which `make release` puts beside the binary
as `LICENSE.font`.
