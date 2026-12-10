#!/usr/bin/env python3
"""Helpers for the publisher demo seed (seed.sh), python3 standard library only.

  seed.py images OUTDIR CONTENT   write one PNG per CONTENT "media" entry into OUTDIR

The image generator is copied from the publisher site type's seed generator: flat, deterministic
illustrations (a diagonal gradient plus a pattern), invented here, so no third-party licence applies.
"""
import json
import struct
import sys
import zlib


def hexrgb(h):
    h = h.lstrip("#")
    return tuple(int(h[i:i + 2], 16) for i in (0, 2, 4))


def png(path, w, h, colours, style):
    """A flat, deterministic illustration: a diagonal gradient plus a pattern."""
    a, b = hexrgb(colours[0]), hexrgb(colours[1 % len(colours)])
    c = hexrgb(colours[2 % len(colours)])
    rows = []
    for y in range(h):
        row = bytearray(b"\x00")
        for x in range(w):
            t = (x / w + y / h) / 2
            px = [int(a[i] + (b[i] - a[i]) * t) for i in range(3)]
            on = False
            if style == "stripes":
                on = ((x + y) // max(8, w // 40)) % 2 == 0
            elif style == "dots":
                g = max(16, w // 24)
                on = (x % g - g / 2) ** 2 + (y % g - g / 2) ** 2 < (g / 6) ** 2
            elif style == "arcs":
                r = ((x - w * 0.7) ** 2 + (y - h * 1.1) ** 2) ** 0.5
                on = int(r / max(10, w // 30)) % 2 == 0
            elif style == "grid":
                g = max(20, w // 16)
                on = x % g < 2 or y % g < 2
            if on:
                px = [int(px[i] * 0.78 + c[i] * 0.22) for i in range(3)]
            row += bytes(px)
        rows.append(bytes(row))
    raw = zlib.compress(b"".join(rows), 9)

    def chunk(t, d):
        return struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d) & 0xFFFFFFFF)

    with open(path, "wb") as f:
        f.write(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0))
                + chunk(b"IDAT", raw) + chunk(b"IEND", b""))


def cmd_images(outdir, content):
    with open(content, encoding="utf-8") as f:
        media = json.load(f)["media"]
    for m in media:
        png("%s/%s" % (outdir, m["name"]), m["w"], m["h"], m["colours"], m["style"])
    print("%d images written" % len(media))


if __name__ == "__main__":
    cmds = {"images": cmd_images}
    if len(sys.argv) < 2 or sys.argv[1] not in cmds:
        sys.exit("usage: seed.py images OUTDIR CONTENT")
    cmds[sys.argv[1]](*sys.argv[2:])
