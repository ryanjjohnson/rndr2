#!/usr/bin/env python3
"""Generate the README demo animation for rndr2.

Runs the real rndr2 binary over a model, stepping through the five modes
and all three character styles while the model spins two full turns, and
draws every frame the way a terminal would render it. Braille and block
characters are drawn as shapes, because fonts draw them inconsistently;
every frame is quantised to one shared palette so the file stays small
and does not flicker.

The model is only ever read, never copied into the repository; the GIF
is a drawing of terminal output, not the model itself.

Usage:
    python3 demo/make_gif.py --binary ./rndr2 --model goose.stl

Writes demo/demo.gif by default. Requires Pillow.
"""

import argparse
import os
import re
import subprocess
import sys

from PIL import Image, ImageDraw, ImageFont

# Terminal look: near-black background, light grey text.
BG = (0, 0, 0)
FG = (218, 218, 218)
CAPTION_FG = (140, 140, 140)

COLS, ROWS = 56, 24
RX = -15  # a constant tilt; the spin is all in RY
CELL_W, CELL_H = 12, 24  # character cell, in pixels; aspect matches --aspect 2
PAD = 14
CAPTION_H = 34
FRAMES_PER_SCENE = 10  # 9 degrees of spin per frame
FRAME_MS = 100

# The 256-colour palette's 26 greys, dark to light: 16 is black,
# 232..255 the ramp, 231 white. rndr2 emits exactly these, or truecolor
# greys when COLORTERM says so; the script forces COLORTERM empty, so it
# always gets the 26.
def grey256(index):
    if index == 16:
        return (0, 0, 0)
    if index == 231:
        return (255, 255, 255)
    if 232 <= index <= 255:
        v = 8 + 10 * (index - 232)
        return (v, v, v)
    raise ValueError("not one of the 26 greys: %d" % index)

# Braille dot layout per the Unicode chart; dot n carries bit 1<<(n-1):
#
#   1 4
#   2 5
#   3 6
#   7 8
DOT_BIT = {
    (0, 0): 0x01, (1, 0): 0x08,
    (0, 1): 0x02, (1, 1): 0x10,
    (0, 2): 0x04, (1, 2): 0x20,
    (0, 3): 0x40, (1, 3): 0x80,
}

# (style, mode, spin start in degrees, command suffix for the caption)
SCENES = [
    ("ascii", "both", 0, ""),
    ("ascii", "wire", 90, "-m wire"),
    ("ascii", "mesh", 180, "-m mesh"),
    ("ascii", "xray", 270, "-m xray"),
    ("ascii", "shade", 360, "-m shade"),
    ("braille", "both", 450, "-c braille"),
    ("blocks", "both", 540, "-c blocks"),
    ("blocks", "wire", 630, "-c blocks -m wire"),
]

SGR = re.compile(r"\x1b\[([0-9;]*)m")


def run_frame(binary, model, style, mode, ry):
    """Run the real binary and return its stdout as text."""
    cmd = [binary, "-s", "%dx%d" % (COLS, ROWS)]
    if mode != "both":
        cmd += ["-m", mode]
    if style != "ascii":
        cmd += ["-c", style]
    cmd += [model, str(RX), str(ry), "0"]
    env = dict(os.environ, COLORTERM="")  # the 26-grey palette, not truecolor
    out = subprocess.run(cmd, capture_output=True, env=env, check=True)
    text = out.stdout.decode("utf-8")
    if not text.strip():
        sys.exit("rndr2 produced an empty frame for %r" % (cmd,))
    lines = text.split("\n")
    if lines and lines[-1] == "":
        lines.pop()
    # Print mode trims trailing blanks; pad back to the frame width.
    return [line.ljust(COLS) for line in lines[:ROWS]]


def parse_sgr(params, fg, bg):
    """Apply one SGR parameter list to the colour state."""
    i = 0
    while i < len(params):
        p = params[i]
        if p == "" or p == "0":
            fg = bg = None
        elif p == "39":
            fg = None
        elif p == "49":
            bg = None
        elif p == "38" and i + 2 < len(params) and params[i + 1] == "5":
            fg = grey256(int(params[i + 2]))
            i += 2
        elif p == "38" and i + 4 < len(params) and params[i + 1] == "2":
            fg = (int(params[i + 2]), int(params[i + 3]), int(params[i + 4]))
            i += 4
        elif p == "48" and i + 2 < len(params) and params[i + 1] == "5":
            bg = grey256(int(params[i + 2]))
            i += 2
        elif p == "48" and i + 4 < len(params) and params[i + 1] == "2":
            bg = (int(params[i + 2]), int(params[i + 3]), int(params[i + 4]))
            i += 4
        i += 1
    return fg, bg


def draw_ascii(draw, lines, font):
    for r, line in enumerate(lines):
        y = PAD + r * CELL_H
        for c, ch in enumerate(line):
            if ch != " ":
                x = PAD + c * CELL_W
                draw.text((x + CELL_W / 2, y + CELL_H / 2), ch,
                          font=font, fill=FG, anchor="mm")


def draw_braille(draw, lines):
    cw, ch = CELL_W / 2, CELL_H / 4
    radius = min(cw, ch) * 0.32
    for r, line in enumerate(lines):
        for c, ch_char in enumerate(line):
            if ch_char == " ":
                continue
            bits = ord(ch_char) - 0x2800
            if not 0 < bits <= 0xFF:
                sys.exit("unexpected braille character %r" % ch_char)
            for (dx, dy), bit in DOT_BIT.items():
                if bits & bit:
                    cx = PAD + c * CELL_W + (dx + 0.5) * cw
                    cy = PAD + r * CELL_H + (dy + 0.5) * ch
                    draw.ellipse([cx - radius, cy - radius,
                                  cx + radius, cy + radius], fill=FG)


def draw_blocks(draw, lines):
    for r, line in enumerate(lines):
        fg = bg = None
        i = 0  # index into the stream...
        c = 0  # ...and the cell index; escape codes advance i but not c
        while i < len(line):
            m = SGR.match(line, i)
            if m:
                fg, bg = parse_sgr(m.group(1).split(";"), fg, bg)
                i = m.end()
                continue
            ch = line[i]
            i += 1
            x = PAD + c * CELL_W
            y = PAD + r * CELL_H
            c += 1
            if ch == " ":
                # A blank with a background still paints the cell, so fills
                # have no seams; a plain blank shows the terminal.
                if bg is not None:
                    draw.rectangle([x, y, x + CELL_W, y + CELL_H], fill=bg)
                continue
            ch_fg = fg if fg is not None else FG
            ch_bg = bg if bg is not None else BG
            if ch == "\u2588":  # full block: both halves foreground
                top = bot = ch_fg
            elif ch == "\u2580":  # upper half block
                top, bot = ch_fg, ch_bg
            elif ch == "\u2584":  # lower half block
                top, bot = ch_bg, ch_fg
            else:
                sys.exit("unexpected blocks character %r" % ch)
            draw.rectangle([x, y, x + CELL_W, y + CELL_H / 2], fill=top)
            draw.rectangle([x, y + CELL_H / 2, x + CELL_W, y + CELL_H],
                           fill=bot)


def load_font(size):
    candidates = [
        "/System/Library/Fonts/Menlo.ttc",
        "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf",
        "/System/Library/Fonts/Supplemental/Courier New.ttf",
    ]
    for path in candidates:
        if os.path.exists(path):
            try:
                return ImageFont.truetype(path, size)
            except OSError:
                pass
    return ImageFont.load_default(size=size)


def main():
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--binary", default="rndr2", help="path to the rndr2 binary")
    ap.add_argument("--model", required=True, help="path to a model file")
    ap.add_argument("--out", default=os.path.join(os.path.dirname(__file__),
                                                  "demo.gif"))
    args = ap.parse_args()

    if not os.path.exists(args.binary):
        sys.exit("no binary at %r (build it with: sh build.sh)" % args.binary)
    if not os.path.exists(args.model):
        sys.exit("no model at %r" % args.model)

    font = load_font(17)
    caption_font = load_font(13)
    width = 2 * PAD + COLS * CELL_W
    height = 2 * PAD + ROWS * CELL_H + CAPTION_H

    frames = []
    for style, mode, start, suffix in SCENES:
        for f in range(FRAMES_PER_SCENE):
            ry = start + 9 * f
            lines = run_frame(args.binary, args.model, style, mode, ry)
            img = Image.new("RGB", (width, height), BG)
            draw = ImageDraw.Draw(img)
            if style == "ascii":
                draw_ascii(draw, lines, font)
            elif style == "braille":
                draw_braille(draw, lines)
            else:
                draw_blocks(draw, lines)
            caption = "rndr2 -s %dx%d %s goose.stl %d %d 0" % (
                COLS, ROWS, suffix, RX, ry)
            cy = PAD + ROWS * CELL_H + CAPTION_H / 2
            draw.text((PAD, cy), caption, font=caption_font,
                      fill=CAPTION_FG, anchor="lm")
            frames.append(img)
        print("scene %s/%s done" % (style, mode), file=sys.stderr)

    # One shared palette for every frame: the base colours plus the 26
    # greys rndr2's blocks style uses. Font antialiasing blends toward the
    # nearest of these, so every frame quantises to the same table exactly
    # and the GIF carries no per-frame palette flicker.
    colors = [BG, FG, CAPTION_FG]
    colors += [grey256(i) for i in
               [16] + list(range(232, 256)) + [231]]
    palette = Image.new("P", (1, 1))
    flat = []
    for c in colors:
        flat.extend(c)
    flat.extend([0] * (768 - len(flat)))
    palette.putpalette(flat)

    quantised = [img.quantize(palette=palette, dither=Image.Dither.NONE)
                 for img in frames]
    quantised[0].save(args.out, save_all=True, append_images=quantised[1:],
                      duration=FRAME_MS, loop=0, optimize=False)
    print("%s: %d frames, %d bytes" % (args.out, len(quantised),
                                       os.path.getsize(args.out)),
          file=sys.stderr)


if __name__ == "__main__":
    main()