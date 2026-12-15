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
- fm asks for focus reports: while its screen is without focus no pane is drawn
  as having the keys, which still go where they went.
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
  - An image's cells take a cell for half as wide as it is tall on either host,
    ascimage's default; Hack's cells in the window are close to it.

## 2. The loop and the clock

- One goroutine draws a frame and handles an event, turn about. A clock posts
  `KeyNone`, which no key makes, every 100 ms while a job runs, a gesture is
  held, a toast shows, the find box is up or quick view waits on the cursor to
  rest, and every second otherwise.
- Each second, each pane stats its directory and reads it again where its mtime
  moved, and the viewer its file where its size or time moved: no inotify or
  kqueue. A directory gone climbs to the nearest left.

## 3. Panes

- A pane lists `..` first, but at the root, then the directories, then the rest,
  each in the order of `sorts` (F9: name, size largest first, time newest first).
- The cursor and the scroll are a `tui.ScrollState`, the rows a `tui.List` whose
  items carry a selection or a mark in their `RowStyle`, the scrollbar
  `tui.ScrollBar` driven by `tui.ScrollDrag`. A frame lays out only the rows the
  list shows, and nothing else it draws walks the entries, so it costs the same
  for ten entries or a million: 160 by 50 cells, both panes on 100 000 files, a
  seventh of them selected, draw in 0.18 ms with 374 allocations, where laying
  out every row took 320 ms and 2.1 million. Reading that directory takes 430
  ms, down from 710 ms with names lowered to compare, the rest the kernel's
  lstat.
- `fm [left [right]]`: each pane on the directory named, or on a file's with
  the cursor on it, else on the current one; arguments past the second are
  ignored. `~` takes the active pane home.
- A row is a `tui.ListItem` of spans: its sign, its name, and as the width
  allows its size in four cells, the unit yellow for K, orange for M and G and
  red past, and its date as `YY MM DD HH:MM`, or `YY MM DD` where room is short
  (`rowLayouts`); a cell of gutter is left before the scrollbar. A directory's
  size is blank: its color and its `/` say what it is, and counting what it
  holds would cost a read of each directory listed.
- The date is the modification time. A directory's moves when an entry comes,
  goes or is renamed in it, not when a file inside it is written; a creation
  time would need Linux's `statx`, which the standard library lacks.
- A date's color runs from bright to dark by the log of its age, between the
  newest and the oldest of the pane's dates, so one old file does not crowd the
  rest into one shade: green in the pane with the keys, blue in the other.
- The selection is kept by name, so a reload or a sort keeps it; `..` is never
  selected. An operation takes the selection, or the entry under the cursor
  where nothing is selected.
- The foot's first row counts the directories and files and sums the files'
  sizes, as the directory is read rather than each frame, then the
  selection's, summed as it changes, and the free space of the pane's file
  system, whole in the color of its share of the room there (`lowFree`):
  yellow under a fifth, orange under a tenth, red under a twentieth. The room
  is the bytes used and free, as df's Use% counts them, root's reserve aside.
  A unit's color tells a size's magnitude; the free space's tells how low it
  runs, which a unit cannot for a few bytes left.
- A pane eight rows tall or more graphs on a second row how its files' sizes
  and its dates spread: each a bin a cell on a log scale, of the size and of
  the age, between the least and the most, which it names at its ends; a bar
  is as high as the log of its count, so a lone file at an end shows, and an
  empty bin is blank (`tui.SparklineOpts.Gaps`). A size's bar takes its
  unit's color, an age's its dates'. A narrow pane graphs the sizes alone. The
  sizes and the dates are sorted as the directory is read, and a bin's count
  is found by a search, as ages move with the clock.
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
- The target pane shows the plan after the entries it leaves as they are, as
  the target held them when the plan was made, scrolled to its end, each row in
  its mark from `marks`: new green `>>`; a replaced file red `--` above its
  successor in yellow `>>`; a merge yellow `>>`; left out red `!!`. The arrows
  point the way the entries travel. A move marks its sources red, and the
  target's foot counts each change beside the free space.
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

- F3, or Enter on a file, reads it, through a link, up to 8 MiB, over the other
  pane, and takes the keys: as text, as hex where its first KiB holds a NUL or
  over three tenths controls, or as an image. F4 trades the viewer for the
  editor, and F5 reads the file again, as the viewer does on its own when the
  file changes; a view showing the end stays at the end, following a file
  written to. F3 or Esc closes it.
- Tab gives the keys back to the list, and the viewer then shows the file under
  the list's cursor once the cursor has rested 150 ms, so moving through a
  folder reads only where it stops (Midnight Commander's quick view); Tab or a
  click on the viewer gives it the keys again. A transfer closes it, so its
  target pane shows the plan.
- Text: line numbers, tabs to every fourth column, ← and → scroll by 8; a
  frame reads of each line no more than it shows: an 8 MiB file of one line
  draws 80 by 40 cells in 2 µs, where reading it whole took 62 ms.
- An image is one whose bytes make a PNG, JPEG or GIF, up to 64 Mi pixels, or an
  `.aimg` or `.aimgz`: `lixenwraith/ascimage` draws it in quadrant cells,
  converting only the cells shown, fit to the pane or at a zoom of 1:1 (`+ -`
  step, `0` 1:1, `f` fit, the arrows pan; the wheel pans, with Ctrl zooms).
- Hex, F6, again to the text or the image: the offset, then the bytes, each
  colored by its class, and their text. The layout is the first of `hexLayouts`
  that fits the pane, from 32 bytes a row spaced down to one byte; the offset,
  then the text, go last, and a pane too narrow for one byte says so. A hex
  digit sets the nibble under the cursor; after Shift+Tab, or a click on the
  text, a character sets the byte; Backspace puts the byte before back. A
  changed byte is orange, and F2 writes the changed bytes into the file in
  place, a run at a time, so a file past what was read, its links and its owner
  stay as they are; it refuses a file whose size or time moved since it was
  read. Changed bytes hold the viewer, its following and fm's quit until saved,
  or dropped by a second Esc or F5.
- F7 or `/` searches the bytes: hex digits as bytes (`0a1b`, spaces and `0x`
  aside), anything else as text. The first 5000 matches are kept; n and N step.
- F8, the statistics: size, mode, owner, mtime, kind (text, UTF-8, line endings,
  or an image's format and pixels), lines and the longest, entropy in bits a
  byte, a sparkline of the 256 byte values, and the share of printable, white
  space, control, high and NUL bytes.

## 8. Editor

- F4 opens a file of up to 4 MiB, through a link, as a `tui.EditorState` over
  the other pane, which it holds until it closes; the keys go to it. F6 shows
  its bytes in hex, edited as the viewer's are, and the text again; a binary
  file opens in hex.
- F2 or Ctrl+S saves to a part file renamed over the file, its mode and its owner
  kept where fm may set them, or in place where the file has other hard links,
  from which a rename would part it, the text or the bytes on screen whole. F4
  or Esc closes, and quitting quits, on the second press over unsaved changes.
- A tab shows as one cell.

## 9. Diff

- F10, `0` on the bar, selects in each pane what the other lacks, and each file later than its
  namesake there, or as old and of another size; a directory on both sides is
  not looked into. F5 then copies the difference.

## 10. Quitting

- A program cannot change its shell's directory, so fm prints it: with its
  output caught, as `cd "$(fm)"` does, it prints the active pane's directory at
  Ctrl+Q and the window's close, and the one it started in at Ctrl+C. It draws
  on the terminal itself meanwhile. A pipe or a file catches it; a terminal, a
  socket or `/dev/null` does not.
