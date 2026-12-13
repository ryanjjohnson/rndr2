# rndr2

[![release](https://github.com/ryanjjohnson/rndr2/actions/workflows/release.yml/badge.svg)](https://github.com/ryanjjohnson/rndr2/actions/workflows/release.yml)
[![security](https://github.com/ryanjjohnson/rndr2/actions/workflows/security.yml/badge.svg)](https://github.com/ryanjjohnson/rndr2/actions/workflows/security.yml)
[![Latest release](https://img.shields.io/github/v/release/ryanjjohnson/rndr2)](https://github.com/ryanjjohnson/rndr2/releases)
[![License: MIT](https://img.shields.io/github/license/ryanjjohnson/rndr2)](LICENSE)

![rndr2 demo: a low-poly goose spinning two full turns through all five modes and all three character styles](demo/demo.gif)

## What it is

`rndr2` previews 3D model files — STL, OBJ, 3MF — as text in any terminal.
It is one static binary with nothing to install beyond itself, so it runs on
the NAS you browse your print collection from over SSH. Every input is treated
as hostile: a bad file is refused, but it can never crash the program, hang it,
exhaust the machine, write outside the terminal's text area, or leave the
terminal broken.

## How it was made

The brief this project was built from opens:

> `rndr2` previews 3D model files (STL, OBJ, 3MF) as text in a terminal. I keep a large collection
> of 3D-printing models on a NAS and want to see what a file is while browsing over SSH, and I
> want to give the tool to other people with the same problem. Two things follow from that, and
> they drive most of the decisions below:
>
> - **It must run anywhere with nothing installed.** A NAS rarely has a JVM, Python or a package
>   manager. So: Go, standard library only (no third-party modules, no `go.sum`), no cgo, one
>   static binary per platform, and it never runs another program.
> - **It will be pointed at files from strangers, in places where that matters.** Model files are
>   downloaded from anywhere and people will run this on machines they care about. Treat every
>   input (file contents, stdin, command-line arguments, keystrokes, terminal size, environment)
>   as hostile. A bad file may be refused; it may never crash the program, hang it, exhaust the
>   machine, write outside the terminal's text area, or leave the terminal broken.

The code above was written by Qwen Code 0.29.10 driving **Qwen4-35B-A3B**
(the quantised mixture-of-experts variant `oQ6e-mtp`) running entirely locally
on this machine's Apple Silicon through oMLX's MLX inference server — no cloud
model was involved at any point. The demo
animation above was generated from the real binary by the committed script
`demo/make_gif.py` (Pillow draws the frames; braille and block characters are
drawn as shapes because fonts render them inconsistently, and every frame is
quantised to one shared palette so the file stays small and does not flicker).

## Install

### Homebrew (macOS and Linux)

```sh
brew install ryanjjohnson/rndr2/rndr2
```

The formula is generated, never edited by hand, and adopts a release only
after every binary's build provenance and checksum verify (see
[Security](#security)). Its test renders a small model from a file and from
stdin and checks the two agree.

### Manual download

Grab any binary from
[Releases](https://github.com/ryanjjohnson/rndr2/releases), then check it came
from this repository's release workflow, built from exactly the commit the
tag points at:

```sh
# Checksum first.
sha256sum -c SHA256SUMS.txt          # Linux; on macOS: shasum -a 256 -c SHA256SUMS.txt

# Then provenance, pinned to the tagged commit (a push-to-main release is
# built from main, so the attestation names the commit, not the tag):
gh attestation verify rndr2-darwin-arm64 \
  --owner ryanjjohnson \
  --signer-workflow ryanjjohnson/rndr2/.github/workflows/release.yml \
  --source-digest "$(gh api repos/ryanjjohnson/rndr2/git/ref/tags/v0.1.2 --jq .object.sha)"
```

**Quarantine note:** macOS Gatekeeper flags binaries downloaded in a browser,
and rndr2 has no Apple notarisation (there is no certificate — see
[Security](#security)). After the checks above pass, clear the flag once:

```sh
xattr -d com.apple.quarantine rndr2-darwin-arm64
```

The Homebrew install above does not have this problem, which is why it comes
first.

## Build

Nothing but Go 1.23 or newer is required — no third-party modules, no cgo.

```sh
sh build.sh            # ./rndr2 for this machine
sh build.sh release    # static binaries for 9 platforms in dist/ + SHA256SUMS.txt
```

`--version` reports the version injected at build time (from `$RND2_VERSION`,
or `git describe` when building from a checkout).

## Use

```
usage: rndr2 FILE                          interactive viewer
       rndr2 FILE RX RY RZ [ZOOM [PANX PANY]]   print one frame to stdout
       ... | rndr2 [RX RY RZ ...]          read the model from stdin

  FILE       an .stl, .obj or .3mf model. With no FILE (or -) the model is read from
             stdin and its type is detected from the data.
  RX RY RZ   tilt, spin, roll: degrees about the screen axes (X right, Y up, Z toward you),
             applied Z first, then Y, then X. 0 0 0 is the front view with model Z up.
  ZOOM       1.0 fits the whole model in the frame
  PANX PANY  shift, in units of the model's radius

options:
  -p, --print          print one frame of the default view instead of going interactive
  -i, --interactive    go interactive even when a view is given
  -s, --size COLSxROWS frame size (default: the terminal, or 80x24)
             COLS      just a width: as many rows as the model needs, no blank rows
  -m, --mode MODE      both (shaded + edges, default), wire (edges, hidden lines removed),
                       mesh (every triangle), xray (see-through mesh), shade
  -c, --chars STYLE    what to draw with: ascii (default, works everywhere),
                       braille (2x4 dots per character: 8x the detail, still plain text),
                       blocks (2 grey pixels per character; needs a colour terminal)
  -o, --out FILE       write the frame to FILE instead of stdout
      --crease DEG     angle at which an edge counts as a feature edge (default 30)
      --aspect N       height/width of a character cell (default 2.0)
      --invert         reverse the shading, for dark-on-light output (ascii and braille;
                       blocks looks the same on any background)
      --max-triangles N  refuse models with more triangles than this (default 5000000);
                       this is what bounds memory: about 300 bytes per triangle
  -V, --version        print the version
  --                   everything after this is a FILE or a number, never an option

interactive keys:
  w s       tilt            a d   spin           z x   roll   (arrows work too)
  W A S D   pan             i o   zoom in / out
  m         cycle mode      c     cycle ascii / braille / blocks
  r         reset view
  p         save the frame to FILE.rndr.txt in the current directory
  ?         key help        q     quit
```

Examples:

```sh
rndr2 goose.stl                     # look around interactively
rndr2 goose.stl 30 45 0             # print one frame: tilted, spun, front-ish
rndr2 goose.stl -30 0 0 1.5         # a number, not an option: negative tilt, 1.5x zoom
rndr2 -c braille goose.stl          # eight times the detail, still plain text
rndr2 -m wire goose.stl             # wireframe with hidden lines removed
cat goose.stl | rndr2 20 30 0       # from stdin; the type is detected from the data
rndr2 -p goose.stl -o frame.txt     # the default view, saved instead of printed
fzf --preview 'rndr2 {} -p'         # browse a model directory in fzf
```

In interactive mode the status bar always shows the view numbers that
reproduce the current frame from the command line, `p` saves exactly what is
on screen (numbered if the name exists, in the temp directory if the current
one is read-only) and prints the command that reproduces it. Print mode takes
its frame size from `-s`, then `FZF_PREVIEW_COLUMNS`/`FZF_PREVIEW_LINES`, then
the terminal, then 80x24.

## The three styles

| Style | What it needs | What it does |
|---|---|---|
| `ascii` | any terminal | shades with `.,:;=+*#%@`, draws edges with `-|/\` by direction; guaranteed to work everywhere |
| `braille` | a Unicode terminal | one dot per 2x4 raster sample (U+2801–U+28FF): 8x the detail of ascii, still plain text; shading is a Bayer-dithered grey |
| `blocks` | a colour terminal for shaded modes; line-only modes (`wire`, `mesh`, `xray`) work on any terminal | two grey pixels per cell (`▀▄█`): the 26 greys of the 256-colour palette, or 24-bit greys when `COLORTERM` says `truecolor`/`24bit`; edges darken the face rather than painting black |

`--invert` reverses shading for ascii and braille (dark-on-light output);
blocks looks the same on any background and ignores it.

## Formats

- **STL**, binary and ASCII. A binary file may begin with the word `solid`,
  so the prefix is never trusted; the header triangle count may lie, and a
  binary STL is read to exactly `84 + 50 x count` bytes — nothing more.
- **OBJ**: vertices and faces, negative (relative) indices, polygons
  triangulated by fan; everything else ignored.
- **3MF**: the whole build plate — build items with transforms, objects made
  of components, meshes stored in separate part files referenced by path (how
  Bambu Studio, OrcaSlicer and PrusaSlicer write them). The XML is parsed by
  a small hand-written tag scanner: no entity expansion, DTDs refused, hard
  caps on tag and text size, internal paths only ever select entries inside
  the same zip. Nothing is extracted to disk.

The format is decided by the file's content, never its extension, whether the
model comes from a file or from stdin.

## Security

Model files are downloaded from anywhere. rndr2 treats every input — file
contents, stdin, arguments, keystrokes, terminal size, environment — as
hostile.

### What a file cannot do

Each of these is enforced by tests, named below:

- **It cannot crash or hang the program.** Every parser streams against caps;
  an endless input stream is stopped by the input cap
  (`TestAttackEndlessASCIIStream`, `FuzzStdinPipelined`). A lying STL header
  cannot make the program read past the declared record count
  (`TestBinarySTLSolidPrefixAndLyingHeader`, `TestStdinBinarySTLHugeCountRejectedFast`).
- **It cannot exhaust the machine.** Memory is bounded by `--max-triangles`
  (about 300 bytes per triangle); rasterising work per frame is bounded by a
  2-billion-sample budget (`TestAttackOverdraw`); a 3MF can neither be huge
  compressed nor huge unpacked (`TestParse3MFZipBomb`), nor expand into a
  component bomb (`TestParse3MFComponentBomb`); coordinates that are not
  finite or are beyond 1e15 model units are rejected (`TestSTLHugeCoordinate`).
- **It cannot write outside the terminal's text area or leave the terminal
  broken.** Escape sequences in file contents and in file names are stripped
  before anything is printed (`TestAttackControlCharsInContent`,
  `TestRunEscapeSequencesInErrorsSanitized`); the terminal is restored on
  every way out — quit, error, signal, broken pipe (`TestInteractiveSignalsRestore`,
  `TestInteractiveSIGINT`, `TestInteractiveBrokenPipe`, and every keystroke
  fuzz iteration checks restoration).
- **It cannot escape a 3MF zip.** Internal paths only ever select entries
  inside the same archive (`component-path-escape` in `TestParse3MFRejects`);
  DTDs and entity references are refused, never expanded
  (`TestAttackEntitiesNotExpanded`, `TestParse3MFRejects`).
- **It cannot engineer hash-table collisions.** Every hash table that file
  data feeds is keyed with a per-run random seed from the OS
  (`TestAttackHashFlooding`, `TestWeldMapRebuildKeepsEveryKey`).
- **It cannot run anything or reach the network.** The program is Go standard
  library only — there is no `os/exec` and no `net` import anywhere in the
  code, and it never spawns another process.

### Limits

All numbers live in `limits.go` and nowhere else.

| Limit | Default |
|---|---|
| Triangles | 5,000,000, set with `--max-triangles`; this is what bounds memory (~300 bytes each) |
| Input read | 300 bytes per allowed triangle; text formats are parsed as they stream |
| 3MF file size, and unpacked XML | 100 bytes per allowed triangle each (the zip-bomb guard) |
| One XML tag / one text line | 64 KB / 1 MB |
| Objects a 3MF scene expands to | 1,000,000 (components can reference each other exponentially) |
| Entries in a 3MF zip | 10,000 |
| Rasterising work per frame | 2 billion samples |
| Frame size | 2000 x 1000 |
| Coordinates | finite, and at most 1e15 model units |
| stdin type detection | decides from the first 64 KB, refuses anything else |

### How it is checked

- One named attack test per attack (`attack_test.go`), plus reject-path tests
  in every format's test file.
- Ten Go fuzz targets — ASCII STL, binary STL, OBJ, 3MF XML, raw zip bytes,
  type detection, chunked stdin, argument lists, keystrokes on arbitrary
  terminal sizes, view numbers across every mode and style. Each target fails
  on more than a panic: wrong character set for the style, frames wider than
  asked, an unrestored terminal, or a small input that is merely slow. CI
  runs every target for 30 seconds on each push and 5 minutes weekly, and
  uploads any failing input as an artifact (`security.yml`).
- Tests run with the race detector, under `GOARCH=386` as well as on amd64
  and arm64, on every push. `govulncheck` and CodeQL run with them.
- Every release diffs the Linux binary's renders against byte-for-byte
  goldens in all three styles, and attaches signed build provenance (SLSA v1)
  plus `SHA256SUMS.txt`. The Homebrew formula only adopts a release after
  verifying both for every binary.

### What is not covered

- **Operating-system code signing.** There is no Apple certificate, so no
  notarisation, and no Windows Authenticode signature. Build provenance plus
  checksums is the signing story: anyone can verify a release came from this
  repository's release workflow and from the tagged commit, but Gatekeeper
  and SmartScreen will not vouch for it.
- **A legitimate huge model.** The limits bound memory, not shrink it: at the
  default `--max-triangles` a model that uses all 5,000,000 triangles can use
  around 1.5 GB. Lower `--max-triangles` on a small machine; the program
  refuses the file rather than dying.

## File layout

```
main.go        Run(sys): wiring, sanitised file names, --version
sys.go         the System interface — args, env, files, terminal, clock — injected everywhere
args.go        command line: parsing, validation, usage text, frame-size precedence
load.go        format detection by content; loading from file or stdin
stl.go         binary and ASCII STL, streamed to the declared length
obj.go         OBJ: welding, negative indices, fan triangulation
tmf.go         3MF: zip, build plate, transforms, components, part files
xmlscan.go     the hand-written XML tag scanner (no DTD, no entities, hard caps)
model.go       mesh, the seeded weld map, feature and silhouette edges
limits.go      every cap in one place
render.go      orthographic projection, depth/face/brightness/edge buffers
ascii.go       the Encoder interface and the ASCII ramp
braille.go     braille dots, Bayer dither, edge-aware shading
blocks.go      half-blocks, the grey palettes, edge darkening
interact.go    interactive loop: keys, save, status bar, terminal restoration
term_*.go      raw terminal mode, per operating system
util.go        thin wrappers: OS random bytes (weld seeds) and the clock
testdata/      small models, byte-for-byte goldens, fuzz seeds
demo/          the README animation generator and the GIF it produced
build.sh       local and cross-platform builds
```

The tests drive the real program through the injected `System` — a fake
terminal, a fake disk — so argument parsing, the interactive loop, saving and
restoration are all tested end to end (`*_test.go`).

## Licence

MIT — see [LICENSE](LICENSE).