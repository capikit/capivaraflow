"""Cut a generated mascot picture out of its white background.

    python3 brand/tools/cut.py generated.png brand/mascot/<pose>.webp [--gaps]

The picture is a sticker: a capybara with a dark outline on a white page. Light
pixels connected to the border become transparent (the pale glow around a
sparkle fades instead of being cut). --gaps also clears enclosed white areas
larger than a few hundred pixels (between a raised paw and the face); leave it
off when the picture has white shapes of its own (icons, check marks). The
result is cropped to the drawing, centred on a square and saved at 1024 px as
lossless WebP, the size of the masters. Needs Pillow.
"""

import sys
from collections import deque

from PIL import Image, ImageFilter

MASTER = 1024


def light(p, level):
    return p[0] >= level and p[1] >= level and p[2] >= level


def cut(im):
    w, h = im.size
    px = im.load()
    seen = bytearray(w * h)
    mask = Image.new("L", (w, h), 255)
    m = mask.load()
    q = deque([(x, y) for x in range(w) for y in (0, h - 1)] + [(x, y) for y in range(h) for x in (0, w - 1)])
    while q:
        x, y = q.popleft()
        if seen[y * w + x]:
            continue
        seen[y * w + x] = 1
        p = px[x, y]
        if not light(p, 200):
            continue
        m[x, y] = 0 if light(p, 235) else int(255 * (1 - (min(p[:3]) - 200) / 35))
        for nx, ny in ((x + 1, y), (x - 1, y), (x, y + 1), (x, y - 1)):
            if 0 <= nx < w and 0 <= ny < h and not seen[ny * w + nx]:
                q.append((nx, ny))
    im.putalpha(mask.filter(ImageFilter.GaussianBlur(0.6)))
    return im


def clear_gaps(im, min_area=1500):
    w, h = im.size
    px = im.load()
    seen = bytearray(w * h)
    for y in range(h):
        for x in range(w):
            if seen[y * w + x]:
                continue
            seen[y * w + x] = 1
            if not (px[x, y][3] > 200 and light(px[x, y], 235)):
                continue
            area, q = [], deque([(x, y)])
            while q:
                a, b = q.popleft()
                area.append((a, b))
                for c, d in ((a + 1, b), (a - 1, b), (a, b + 1), (a, b - 1)):
                    if 0 <= c < w and 0 <= d < h and not seen[d * w + c]:
                        if px[c, d][3] > 200 and light(px[c, d], 235):
                            seen[d * w + c] = 1
                            q.append((c, d))
            if len(area) < min_area:
                continue
            for a, b in area:
                px[a, b] = (0, 0, 0, 0)
            for a, b in area:  # soften the light ring around the hole
                for c, d in ((a + 1, b), (a - 1, b), (a, b + 1), (a, b - 1)):
                    if 0 <= c < w and 0 <= d < h and px[c, d][3] and light(px[c, d], 200):
                        p = px[c, d]
                        px[c, d] = p[:3] + (int(255 * (1 - (min(p[:3]) - 200) / 55)),)
    return im


def main():
    src, dst = sys.argv[1], sys.argv[2]
    im = cut(Image.open(src).convert("RGBA"))
    if "--gaps" in sys.argv:
        im = clear_gaps(im)
    im = im.crop(im.getbbox())
    side = max(im.size)
    square = Image.new("RGBA", (side, side), (0, 0, 0, 0))
    square.paste(im, ((side - im.width) // 2, (side - im.height) // 2))
    square.resize((MASTER, MASTER), Image.LANCZOS).save(dst, lossless=True, method=6)
    print(dst)


if __name__ == "__main__":
    main()
