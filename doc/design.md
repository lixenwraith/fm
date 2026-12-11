# fm design

How fm works and why, by part. Where this disagrees with the code, the code
decides.

## 1. Hosts

- One program, `Run` over a `terminal.Terminal`: `terminal.New`'s in true color
  for the terminal fm runs in, or `terminal.NewWithHost` over a `window.Window`
  for `-g`.
  `cmd/fm` alone picks. Its `gui.go`, in every Linux and FreeBSD build but
  `fm_nogui`'s, alone imports the window, and `fm_gui` makes `-g` the default.
  The window opens at 120 by 40 cells.
- Both hosts report keys alike, Shift folded into a rune and Ctrl with a letter
  its control key, so one table of chords matches on either.
- A modifier counts from the moment it goes down: a host reports one pressed or
  let go while a button is held as a drag where the pointer is. fm asks for key
  releases, which brings a lone Ctrl through a terminal's key protocol; it acts
  on a key as it goes down.
- Differences a host forces:
  - Many terminals keep Shift+click for their own text selection, and tmux gets
    none from the terminal it runs in (Ghostty sends it with
    `mouse-shift-capture = true`): a right click adds a range everywhere, and a
    middle click toggles an entry where a terminal takes Ctrl+click (xterm).
  - A terminal without the key protocol (tmux, VTE, xterm) reports no lone
    Ctrl: a drag turns to a copy at the pointer's next move, or at the release,
    whose modifiers decide.
  - A desktop or a terminal may take an F-key (F1 for its help, F10 for its
    menu): Alt with a digit is that F-key, as Esc and a digit are in MC.
  - Ctrl+Z gives a terminal back to its shell until `fg`, and minimizes the
    window; a terminal no shell can continue says so.
  - The window zooms with Ctrl and `=`, `-` or the wheel; Ctrl+0 goes back.

## 2. The loop and the clock

- One goroutine draws a frame and handles an event, turn about. A clock posts
  `KeyNone`, which no key makes, every 100 ms while a job runs, a gesture is
  held, a toast shows or the find box is up, and every second otherwise.
- Each second, each pane stats its directory and reads it again where its mtime
  moved, and the viewer its file where its size or time moved: no inotify or
  kqueue. A directory gone climbs to the nearest left.

## 3. Panes

- A pane lists `..` first, but at the root, then the directories, then the rest,
  each in the order of `sorts` (F9: name, size largest first, time newest first).
- The cursor and the scroll are a `tui.ScrollState`, the rows a `tui.List` whose
  items carry a selection or a mark in their `Bg`, the scrollbar `tui.ScrollBar`
  driven by `tui.ScrollDrag`.
- A row is its sign, its name, and as the width allows its size in four cells
  (`DIR` for a directory, `UP` for `..`) and its time, the day and hour, or
  where room is short the hour today, the day this year, else the year.
- The selection is kept by name, so a reload or a sort keeps it; `..` is never
  selected. An operation takes the selection, or the entry under the cursor
  where nothing is selected.
- The foot counts the directories and files, sums their sizes and the
  selection's, and shows the free space of the pane's file system.
- ← or the back button goes up, the cursor on the directory left; → or Enter
  goes into the one under the cursor, and the forward button back down the way
  the pane came up, a level a press. A click on a directory of the path on the
  pane's top border goes up to it.

## 4. Selection

- Click: the entry alone, which becomes the anchor; twice in 400 ms opens it.
- Press on an unselected entry and drag: the entries from it to the pointer are
  the selection, the list scrolling while the pointer is past its edge.
- Press on a selected entry: the selection stays. A release in place leaves that
  entry selected alone; a move drags the selection.
- Ctrl+click, or a middle click: selects an entry, the new anchor; on a selected
  one, Ctrl unselects it at the release, and a move drags the selection, that
  entry with it.
- Shift+click, or a right click: adds the entries from the anchor to it, in the
  pane's order. The anchor is the entry a click or a key last selected.
- The release's modifiers decide a press in place: Ctrl unselects an entry
  found selected, none keeps it alone. Ctrl or Shift held during a paint keeps
  what was selected before it.
- Keys: Space selects or unselects, Insert or Ctrl+T does and steps down, Shift
  with an arrow adds from the anchor, Ctrl+A selects all, `*` inverts, Esc
  clears.
- Typing a letter no key takes opens the find box on the status line: the cursor
  goes to the first name that starts with what it holds, case aside. The box
  takes the keys that edit it, Backspace and the arrows among them, ↑ and ↓
  stepping through the names; Enter opens the one found and Esc closes the box
  at once. It stays 1.5 s after its last key, then blinks for 0.5 s and goes.

## 5. Transfers

- A plan (`makePlan`) holds, for each entry, what it does to its namesake in the
  target, read with `Lstat`, never through a link:
  - add: none there;
  - replace: a file or a link over a file or a link;
  - merge: a directory into a directory;
  - conflict: a directory against anything else, left out;
  - inside: a directory into itself or below it, links resolved, left out.
- The target pane shows the plan after the entries it leaves as they are,
  scrolled to its end, each row in its mark from `marks`: new green `>>`; a
  replaced file red `--` above its successor in yellow `>>`; a merge yellow
  `>>`; left out red `!!`. The arrows point the way the entries travel. A move
  marks its sources red, and the target's foot counts each change beside the
  free space.
- A drag previews while the pointer is over the other pane: a move, or a copy
  while Ctrl is held, as each report's modifiers say; the release's decide. F5
  and F6 preview the same and wait for Enter; F8 marks its entries red `--` and
  waits alike.
- A job runs the plan on a goroutine of its own. The status line shows its
  count, a copy's bytes against its total, and a gauge; Esc cancels it at the
  next 4 MiB or the next entry.
  - A file is written to a part file beside its target (`.fm-*`) and renamed
    over it, so a target is whole or untouched; a canceled or failed part file
    is removed. Its permission bits (not setuid, setgid or sticky) and its mtime
    are kept.
  - A link is copied as a link, taking the copy's time.
  - A directory merges: a conflict below it is left out and reported, the rest
    copied.
  - A move renames. Across file systems it copies, then removes the source once
    the copy is whole; a merge moves each entry and removes the source directory
    once empty.
  - A delete removes the tree, never through a link.
- The job's end reads both panes again, puts the target's cursor on the first
  entry that came, clears the source's selection, and says how it went.

## 6. Rename and mkdir

- F2 types an entry's new name in its row, orange `==`; F7 the name of a new
  directory in a green `++` row under `..`. Enter refuses a slash, `.`, `..` and
  a name taken; Esc or a click elsewhere drops it.

## 7. Viewer

- F3 reads a file, through a link, up to 8 MiB: as text, or as hex where its
  first KiB holds a NUL or over three tenths controls. F6 swaps the two, F4
  trades the viewer for the editor, and F5 reads the file again, as the viewer
  does on its own when the file changes; a view showing the end stays at the
  end, following a file written to.
- Text: line numbers, tabs to every fourth column, ← and → scroll by 8. Hex: the
  offset, 16 or 8 bytes a row as the width allows, each colored by its class, and
  the cursor's byte on the status line in hex, decimal, binary and as a
  character.
- F7 or `/` searches the bytes: hex digits as bytes (`0a1b`, spaces and `0x`
  aside), anything else as text. The first 5000 matches are kept; n and N step.
- Statistics, beside the bytes where the screen is 100 columns or wider: size,
  mode, owner, mtime, kind (text, UTF-8, line endings), lines and the longest,
  entropy in bits a byte, a sparkline of the 256 byte values, and the share of
  printable, white space, control, high and NUL bytes.

## 8. Editor

- F4 opens a text file of up to 4 MiB, through a link, as a `tui.EditorState`
  over the other pane, which it holds until it closes; the keys go to it.
- F2 or Ctrl+S saves to a part file renamed over the file, its mode and its owner
  kept where fm may set them, or in place where the file has other hard links,
  from which a rename would part it. F4 or Esc closes, and quitting quits, on
  the second press over unsaved changes.
- A tab shows as one cell.

## 9. Diff

- F10 selects in each pane what the other lacks, and each file later than its
  namesake there, or as old and of another size; a directory on both sides is
  not looked into. F5 then copies the difference.

## 10. Quitting

- A program cannot change its shell's directory, so fm prints it: with its
  output caught, as `cd "$(fm)"` does, it prints the active pane's directory at
  Ctrl+Q and the window's close, and the one it started in at Ctrl+C. It draws
  on the terminal itself meanwhile. A pipe or a file catches it; a terminal, a
  socket or `/dev/null` does not.
