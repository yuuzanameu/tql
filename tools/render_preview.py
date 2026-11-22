#!/usr/bin/env python3
"""Draw the app's screen as a PNG, to judge colours and contrast without a terminal.

    TQL_PREVIEW=/tmp/screen.json go test ./internal/app -run Preview      # dump the cells
    TQL_PREVIEW_STATE=modal|tooltip|collapsed|focused  (optional, picks a state)
    python3 tools/render_preview.py /tmp/screen.json /tmp/screen.png [font.ttf]

Needs Pillow. Symbols the font lacks (the rail glyphs, for one) show as boxes;
that is the preview's font, not the app.
"""
import json, sys, subprocess
from PIL import Image, ImageDraw, ImageFont
src, dst = sys.argv[1], sys.argv[2]
rows = json.load(open(src))
CW, CH = 12, 24
def find_font(bold=False):
    try:
        out = subprocess.run(['fc-match', '-f', '%{file}', 'monospace:bold' if bold else 'monospace'],
                             capture_output=True, text=True).stdout.strip()
        return out or None
    except Exception:
        return None
reg = sys.argv[3] if len(sys.argv) > 3 else find_font()
bold = sys.argv[3] if len(sys.argv) > 3 else find_font(True)
f, fb = ImageFont.truetype(reg, 20), ImageFont.truetype(bold or reg, 20)
im = Image.new('RGB', (CW*len(rows[0]), CH*len(rows)), '#000000')
d = ImageDraw.Draw(im)
for y, row in enumerate(rows):
    for x, c in enumerate(row):
        bg = c['bg'] or '#000000'
        d.rectangle([x*CW, y*CH, (x+1)*CW-1, (y+1)*CH-1], fill=bg)
for y, row in enumerate(rows):
    for x, c in enumerate(row):
        ch = c['c']
        if ch.strip() == '' : continue
        if ch == '▀':
            d.rectangle([x*CW, y*CH, (x+1)*CW-1, y*CH+CH//2-1], fill=c['fg'] or '#fff'); continue
        if ch == '▎':
            d.rectangle([x*CW, y*CH, x*CW+CW//4, (y+1)*CH-1], fill=c['fg'] or '#fff'); continue
        d.text((x*CW, y*CH+1), ch, fill=c['fg'] or '#eee8d5', font=fb if c['b'] else f)
im.save(dst); print(dst, im.size)
