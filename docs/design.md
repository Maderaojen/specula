# Design

Every format is read in a different way, and some need an outside program.
Kept in one tool's screens, that would make them long and tangled, and no
other tool could use it. So it is in layers, and each one only knows those
below it:

```
browse     folders                         panel   lines for a box beside a list
   │                                         │
view       pager, picture gallery            │
   │              │                          │
preview        termimg      ◄────────────────┘
format→content   picture→terminal output
   │
deps       outside programs

ui (colours, widths, lists) and locale (language) serve all of them
```

- `preview` does not know what the screen looks like. It returns a `Result`:
  lines (and the same lines coloured), an `image.Image`, facts, or the
  programs that are missing. It can be tested alone and used without a
  screen.
- `termimg` does not know file formats. It turns one image into terminal
  output, and tells which protocol a terminal speaks.
- `view` only shows a `Result`. `browse` only knows folders, and hands files
  to `view`.
- `panel` never touches the terminal, so its caller stays in charge of the
  screen. It passes `preview.Limits.Lines`, so only what fits is read, and a
  context, so work stops when the selection moves on.
- None of them knows the tool it is part of. `view.Options.App` is the name
  shown in the install prompts, and gives the `<APP>_IMAGE` variable that
  overrides how pictures are drawn.

## Adding a format

Write a type in `preview/` that implements `Previewer`, and put it in
`registry` in `preview.go`:

```go
type Previewer interface {
	Name() string
	Match(f File) bool // by extension or by the first bytes, f.Head
	Deps() []Dep       // outside programs, and the apt package of each
	Preview(ctx context.Context, f File, lim Limits) (Result, error)
}
```

The first one that matches wins, so specific formats come first: a docx is
also a zip, so Office comes before archives. When something in `Deps` is
missing, `Open` returns `KindMissing` and the screens deal with it. When
`Preview` fails, `Open` falls back to facts about the file.

Open files with `openSource` or `openZip`, which stop when the context is
cancelled, and stop early when `lim.Lines` is set.

## Text and languages

What people read is in `internal/msg/<language>.json`. A test checks that the
languages have the same keys and arguments, that every key is used, and that
no text is written into the code.

## Files are not trusted

- Control characters in names and content (ESC, C0, C1, direction overrides)
  become � in `preview.Clean`. Code is coloured after that, so the only
  escape sequences are our own.
- A size a file gives (a cell's column, the length of a part, a number of
  values) is checked before room is made for it. Where a decoder does not do
  that itself (Photoshop, EXIF), the file is walked first.
- Limits: 4 MB of text; 200 columns of a table; pictures over 120 million
  pixels are not decoded; 32 MB from inside one Office file (its shared
  strings apart) and 1000 elements inside one another; 30 seconds and a capped
  output for an outside program. A panel, which previews whatever the cursor
  passes, stops at 50 million pixels and 8 MB, and does not run antiword.
  Devices and pipes are never read. A decoder that panics
  counts as a file that cannot be previewed.

## Why the gallery is outside Bubble Tea

Bubble Tea redraws by comparing lines of text, and a pixel picture does not
fit in a line. The gallery borrows the terminal with `tea.Exec`: it enters
the alternate screen itself, reads keys, and reports the picture it ended on
so the browser can move its cursor there. `panel` draws with half blocks,
which are text, and needs none of that.
