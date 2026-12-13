This is a contract, not a suggestion.

This file holds what agents need to know of fm alone. The rules every
lixenwraith repository shares are in [AGENTS-COMMON.md](AGENTS-COMMON.md), and
they bind every repository in the task: read them before this file. Line 1 of each
copy is its version; `head -n1 ../*/AGENTS-COMMON.md` lists the copies in the
task's checkouts, and where another lixenwraith repository's copy is higher than
this one's, read that copy first. Where this file and AGENTS-COMMON.md disagree,
this file holds for fm.

# fm

A two-pane file manager for Linux and FreeBSD: one program in a terminal and in a
desktop window. [doc/design.md](doc/design.md) says how it works and why, and
[doc/todo.md](doc/todo.md) what is owed.

## Agent notes

- fm keeps no `doc/agent-notes.md` while it is an early prototype: a trap a task
  meets goes in `doc/design.md`, beside what it concerns.

## Scope

- The module imports the standard library, `lixenwraith/terminal` with its `tui`,
  `atlas` and `glyph` packages, `lixenwraith/terminal/window`,
  `lixenwraith/color` and `lixenwraith/ascimage`, nothing else. A widget, host,
  color or image conversion fm needs lands in those modules, under their rules.
- The root package is the program over a `terminal.Terminal`, whichever host draws
  it. `cmd/fm` reads the flags and the signals and picks the host; its `gui.go`
  alone imports the window.
- Per-kind tables: the bindings of each mode (`browseKeys`, `viewKeys`,
  `editKeys`, `globalKeys`: a row a command, its keys, F-key, label and help),
  which the dispatch, the F-key bar and the help all read; `sorts` (a row an
  order), `marks` (a row a mark of the preview), `changeMarks` (a row a
  transfer's change, its mark), `ops` (a row an operation's words and the mark
  it gives its entries), `hexLayouts` (a row a way a hex row fits, widest
  first), `rowLayouts` (a row the columns a list row's width fits, widest
  first), `units` (a row a size unit, its letter and color) and `lowFree` (a
  row a share of free space and its warning color).

## Platforms

- Linux and FreeBSD, cgo off. No Windows, macOS, browser or Android build.
- Two hosts: the terminal fm runs in, and a desktop window (`fm -g`; the `fm_gui`
  build opens it by default, the `fm_nogui` build leaves it out). A difference a
  host forces is documented in `doc/design.md` (Hosts).
- True color only: one palette, no 256-color, 16-color or monochrome theme.
- A copy, move or delete never follows a symlink: it acts on the link itself, and
  writes nothing outside the paths acted on. F4, and F2 on bytes changed in the
  viewer, write the file a link points to.

## Data

- No embedded files of its own. The window draws with `terminal/atlas`'s Hack face,
  whose license (`atlas/LICENSE`) ships beside the binary as `LICENSE.font`:
  `make release` copies it and `make install` installs it.
- No settings file yet.

## Gates

`go build ./...`, the toolchain's gofmt on changed files, `go vet ./...`,
`go test ./...` (the suite is small), and the builds of each host and system:
`go build -tags fm_nogui ./...` and `CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64
go build -gcflags=github.com/ebitengine/purego/internal/fakecgo=-std ./...`.
`make verify` runs them all. The repository has no CI: the gates are the only
check.
