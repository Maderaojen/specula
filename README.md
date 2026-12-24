# specula

Look at files in a terminal: text, pictures, PDF, Office documents, archives
and more. Linux, macOS and Windows.

```sh
go install github.com/Maderaojen/specula@latest

specula              # browse this folder
specula photos       # browse a folder
specula report.pdf   # show one file
```

Some formats need another program. Open such a file and specula asks whether to
install it.

## In your own program

The same as Go packages: turn a file into text or a picture, page through it,
browse folders, or preview what is selected in a panel beside a list.

Two tools use it: [instrumenta](https://github.com/Maderaojen/instrumenta)
(host tools: USB drives, a file viewer) and
lsgr (a grouped `ls`, not public yet).

```sh
go get github.com/Maderaojen/specula@latest
```

| Package | What it does |
|---|---|
| [`panel`](panel) | A file or folder in a box of w×h cells, as coloured lines. Takes over nothing; safe to run in the background |
| [`browse`](browse) | A full-screen file browser ([Bubble Tea](https://github.com/charmbracelet/bubbletea) model) |
| [`view`](view) | A full-screen pager (scroll, search, wrap) and a picture gallery |
| [`preview`](preview) | A file's content as lines of text, an image, or facts about it. No screen |
| [`termimg`](termimg) | A picture as terminal output: iTerm2, kitty, or half blocks (▀) |
| [`ui`](ui) | Colours, text widths that count Chinese correctly, a paged list, key hints, a progress bar |
| [`deps`](deps) | Finds outside programs, and installs missing ones |
| [`locale`](locale) | The language of all of the above: English (default) or Traditional Chinese |

```go
locale.Use(locale.TraditionalChinese)

// Beside a list: cancel ctx when the selection moves on.
lines, err := panel.Render(ctx, "photos/cat.jpg", 40, 20)

// Over the whole screen, inside a Bubble Tea program.
m := browse.New(dir, "Downloads", view.Options{App: "mytool"}, width, height)
```

## Formats

| Kind | Shown as | Needs |
|---|---|---|
| Text, code, JSON | UTF-8, UTF-16, Big5 or GB18030, recognised by itself; code coloured, JSON indented | — |
| CSV, TSV | A table | — |
| JPEG, PNG, GIF, WebP, BMP, TIFF, PSD | The picture, upright; date, camera and place | — |
| HEIC | The same | `heif-convert` |
| Word, PowerPoint, Excel, OpenDocument | Their text | — |
| PDF | Its text | `pdftotext`, `pdfinfo` |
| Word 97–2003 (.doc) | Its text | `antiword` |
| Audio, video | Length, resolution, codecs | `ffprobe` |
| zip, tar, tar.gz | What is inside | — |
| Anything else | The first 512 bytes in hexadecimal | — |

A missing program is installed with apt-get, dnf, pacman, Homebrew or winget,
after asking. Where none of them has it (HEIC and .doc on Windows), specula
says what is missing. On a Mac, .doc needs nothing extra.

How it is put together, and how to add a format: [docs/design.md](docs/design.md).

## Other tools by the same maker

- [Tessera Janus](https://github.com/Maderaojen/tessera-janus): several accounts of Claude Code, Codex or Copilot CLI
  side by side on one computer.
- [Tessera Hestia](https://github.com/Maderaojen/tessera-hestia): use the AI tools in
  your computer's terminal from your phone.
- [Foruli](https://github.com/Maderaojen/foruli): groups the folders in your terminal
  without moving them.
- [instrumenta](https://github.com/Maderaojen/instrumenta): looks after USB drives on
  Linux: mount, check, back up, format, and make one that installs an operating system.

Foruli and instrumenta show files with specula.

## Licence

MIT, see [LICENSE](LICENSE).
