# fm design

How fm works and why, by part. Where this disagrees with the code, the code
decides.

## 1. Hosts

- One program, `Run` over a `terminal.Terminal`: `terminal.New()`'s for the
  terminal fm runs in, or `terminal.NewWithHost` over a `window.Window` for `-g`.
  `cmd/fm` alone picks. Its `gui.go`, in every Linux and FreeBSD build but
  `fm_nogui`'s, alone imports the window, and `fm_gui` makes `-g` the default.
  The window opens at 120 by 40 cells.
- Both hosts report keys alike, Shift folded into a rune and Ctrl with a letter
  its control key, so one table of chords matches on either.
- Differences a host forces:
  - Most terminals keep Shift+click for their own text selection and never
    report it: there a right click adds a range, as Shift+click does in the
    window.
  - A desktop or a terminal may take an F-key (F1 for its help, F10 for its
    menu): Alt with a digit is that F-key, as Esc and a digit are in MC.
  - The window zooms with Ctrl and `=`, `-` or the wheel; Ctrl+0 goes back.
  - A terminal with fewer colors than true color shows the nearest it has.

## 2. The loop and the clock

- One goroutine draws a frame and handles an event, turn about. A clock posts
  `KeyNone`, which no key makes, every 100 ms while a job runs, a gesture is
  held or a toast shows, and every second otherwise.
- Each second, each pane stats its directory and reads it again where its mtime
  moved: no inotify or kqueue. A directory gone climbs to the nearest left.

## 3. Panes

- A pane lists `..` first, but at the root, then the directories, then the rest,
  each in the order of `sorts` (F9: name, size largest first, time newest first).
- The cursor and the scroll are a `tui.ScrollState`, the rows a `tui.List` whose
  items carry a selection or a mark in their `Bg`, the scrollbar `tui.ScrollBar`
  driven by `tui.ScrollDrag`.
- The selection is kept by name, so a reload or a sort keeps it; `..` is never
  selected. An operation takes the selection, or the entry under the cursor
  where nothing is selected.

## 4. Selection

- Click: the entry alone, which becomes the anchor; twice in 400 ms opens it.
- Press on an unselected entry and drag: the entries from it to the pointer are
  the selection, the list scrolling while the pointer is past its edge.
- Press on a selected entry: the selection stays. A release in place leaves that
  entry selected alone; a move drags the selection.
- Ctrl+click: selects an entry, the new anchor; on a selected one, unselects it
  at the release, and a move drags the selection, that entry with it.
- Shift+click, or a right click: adds the entries from the anchor to it, in the
  pane's order. The anchor is the entry a click or a key last selected.
- Keys: Insert or Ctrl+T selects or unselects and steps down, Shift with an
  arrow adds from the anchor, Ctrl+A selects all, `*` inverts, Esc clears.

## 5. Transfers

- A plan (`makePlan`) holds, for each entry, what it does to its namesake in the
  target, read with `Lstat`, never through a link:
  - add: none there;
  - replace: a file or a link over a file or a link;
  - merge: a directory into a directory;
  - conflict: a directory against anything else, left out;
  - inside: a directory into itself or below it, links resolved, left out.
- The target pane shows the plan above its other entries, each row in its mark
  from `marks`: new green `>>`; a replaced file red `--` above its successor in
  yellow `>>`; a merge yellow `>>`; left out red `!!`. The arrows point the way
  the entries travel. A move marks its sources red, and the target's foot
  counts each change.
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
  first KiB holds a NUL or over three tenths controls. F4 swaps the two.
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

## 9. Compare

- F10 selects in each pane what the other lacks, and each file later than its
  namesake there, or as old and of another size; a directory on both sides is
  not looked into. F5 then copies the difference.
