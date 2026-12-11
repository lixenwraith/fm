# To do

What fm owes, an item a gap, with the smallest change that would close it.

- **Drop into a directory.** A drop lands in the other pane's directory alone. A
  release over a directory's row could land in it: the plan's `dst` becomes
  that row's path, and the preview marks the row.
- **Link times.** A copied link takes the copy's time; keeping the source's
  needs `lutimes`, which the standard library lacks (`unix.Lutimes` in
  `golang.org/x/sys`, outside the imports fm allows itself).
- **Trash.** F8 deletes outright. A move into the XDG trash (`files/` and a
  `.trashinfo` under the user's data directory) would make it undoable there.
- **Watching.** A pane polls its directory's mtime once a second, and the viewer
  its file; inotify or kqueue would see a change at once.
- **Following a long file.** The viewer reads a file's first 8 MiB, so it follows
  one larger no further; reading the last 8 MiB of one viewed at its end would.
- **Editor.** No undo, no search, and a tab shows as one cell: `tui`'s
  `EditorState` has none of them.
- **Hex.** Typing overwrites: a byte inserted or removed, and an undo past the
  byte Backspace puts back, would need an edit list over the bytes read.
- **Images.** PNG, JPEG and GIF alone, the standard library's; WebP, BMP and
  TIFF are in `golang.org/x/image`, outside fm's imports. Cells take ascimage's
  default aspect, a half; the host's own, which the window knows from its font,
  would draw an image to scale.
- **Creation time.** A row's date is the modification time; a creation time
  needs `statx` on Linux, in `golang.org/x/sys` alone.
- **Colors and consoles.** True color alone, and Unicode glyphs; 256 colors, 16
  and a text console's glyphs come with a render of their own in terminal.
- **Desktop entry.** `fm-gui` has no `.desktop` file or icon to install.
- **Settings.** The sort, the dot files and the window's size are not kept
  between runs.
