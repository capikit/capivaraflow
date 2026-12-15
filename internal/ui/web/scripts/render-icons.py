# Renders the llmflow mark ("Lf", slanted) to PNG without any SVG library.
import math, struct, zlib, sys
import numpy as np

BG, INK, ACC = (0x0b, 0x12, 0x20), (255, 255, 255), (0x38, 0xbd, 0xf8)
K = math.tan(math.radians(-11))

def tr(p):  # the group's transform: translate(3 0) skewX(-11)
    x, y = p
    return (x + K * y + 3, y)

def arc(cx, cy, r, a0, a1, n=24):
    return [(cx + r * math.cos(math.radians(a0 + (a1 - a0) * i / n)), cy + r * math.sin(math.radians(a0 + (a1 - a0) * i / n))) for i in range(n + 1)]

L = [(8.5, 8), (8.5, 23.5), (14.5, 23.5)]
F = [(25, 8.5), (23.5, 8.5)] + arc(23.5, 12.5, 4, -90, -180) + [(19.5, 24)]
BAR = [(16.5, 15.5), (24, 15.5)]
STROKES = [(L, 3.6, INK), (F, 3.6, INK), (BAR, 3.6, ACC)]

def dist(px, py, pts):
    d = np.full(px.shape, 1e9)
    for (ax, ay), (bx, by) in zip(pts, pts[1:]):
        vx, vy = bx - ax, by - ay
        ll = vx * vx + vy * vy or 1e-9
        t = np.clip(((px - ax) * vx + (py - ay) * vy) / ll, 0, 1)
        d = np.minimum(d, np.hypot(px - (ax + t * vx), py - (ay + t * vy)))
    return d

def render(size, scale=1.0, radius=0.0, ss=4):
    n = size * ss
    c = (np.arange(n) + 0.5) / n * 32
    X, Y = np.meshgrid(c, c)
    # the mark, scaled around the centre
    mx, my = (X - 16) / scale + 16, (Y - 16) / scale + 16
    img = np.zeros((n, n, 4))
    img[..., :3] = BG
    if radius:
        qx, qy = np.abs(X - 16) - (16 - radius), np.abs(Y - 16) - (16 - radius)
        inside = np.hypot(np.maximum(qx, 0), np.maximum(qy, 0)) <= radius
        img[..., 3] = inside * 255
    else:
        img[..., 3] = 255
    for pts, w, col in STROKES:
        m = dist(mx, my, [tr(p) for p in pts]) <= w / 2
        img[m, :3] = col
    img = img.reshape(size, ss, size, ss, 4).mean(axis=(1, 3))
    return np.clip(img + 0.5, 0, 255).astype(np.uint8)

def png(path, a):
    h, w, _ = a.shape
    raw = b''.join(b'\x00' + a[y].tobytes() for y in range(h))
    def chunk(t, d):
        return struct.pack('>I', len(d)) + t + d + struct.pack('>I', zlib.crc32(t + d) & 0xffffffff)
    open(path, 'wb').write(b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', w, h, 8, 6, 0, 0, 0)) + chunk(b'IDAT', zlib.compress(raw, 9)) + chunk(b'IEND', b''))

out = sys.argv[1]  # usage: python3 scripts/render-icons.py static
# Full-bleed squares: phones cut their own corners (maskable safe zone = 80%).
png(out + '/icon-512.png', render(512, scale=0.74))
png(out + '/icon-192.png', render(192, scale=0.74))
png(out + '/apple-touch-icon.png', render(180, scale=0.78))
