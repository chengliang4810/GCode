#!/usr/bin/env python3
"""Measure the phone screenshots used by device-pair.md.

Run against a 1080x2400 capture from the OPPO (3x, 360x800 DIP) or a 2400x1080
one from the landscape run. Every number printed is DIP unless it says px.

    python measure_device.py settings 01-settings-device.png
    python measure_device.py empty    02-conversations-device.png
    python measure_device.py footer   01-settings-device.png
    python measure_device.py landscape 07-files-landscape-device.png

The corner fit is r = inset + dy + sqrt(2*inset*dy), the circle through
(inset, dy); a run of rows agreeing on one r is the radius.
"""
import collections
import math
import sys

from PIL import Image

SCALE = 3.0  # 480 dpi on this device


def dip(v):
    return round(v / SCALE, 2)


def hexc(c):
    return "#%02X%02X%02X" % c


def near(c, ref, tol=6):
    return all(abs(c[i] - ref[i]) <= tol for i in range(3))


def runs(pred):
    out, start = [], None
    for i, on in enumerate(pred):
        if on and start is None:
            start = i
        elif not on and start is not None:
            out.append((start, i - 1))
            start = None
    if start is not None:
        out.append((start, len(pred) - 1))
    return out


def open_image(path):
    img = Image.open(path).convert("RGB")
    return img, img.size[0], img.size[1]


def settings(path):
    img, w, h = open_image(path)
    at = img.getpixel
    print("page     ", hexc(at((8, 200))))
    # card edge: first all-but-one row of white wider than 200 px
    top = None
    for y in range(150, h):
        if all(all(v >= 250 for v in at((x, y))) for x in (540, 541, 542)):
            top = y
            break
    print("card top ", top, "dp", dip(top))
    for d in range(0, 8):
        y = top + d
        first = next((x for x in range(40, w) if all(v >= 250 for v in at((x, y)))), None)
        if first is None or d == 0:
            continue
        inset = first - 48
        print("  corner dy %5.2f inset %5.2f -> r %4.1f" % (
            dip(d), dip(inset), dip(inset) + dip(d) + math.sqrt(2 * dip(inset) * dip(d))))
    # hairline inside the card
    for y in range(200, min(h, 2200)):
        if near(at((540, y)), (227, 227, 227), 2):
            xs = [x for x in range(40, w) if near(at((x, y)), (227, 227, 227), 2)]
            if xs and max(xs) - min(xs) > 500:
                print("hairline ", "dp x", dip(min(xs)), dip(max(xs)), hexc(at((540, y))))
                break
    # primary button: green bbox
    heavy = []
    for y in range(300, h - 320):
        row = [x for x in range(0, w, 2)
               if at((x, y))[1] - at((x, y))[0] > 80 and at((x, y))[1] - at((x, y))[2] > 60]
        if len(row) > 150:
            heavy.extend((x, y) for x in row)
    pts = heavy
    if pts:
        xs = [p[0] for p in pts]
        ys = [p[1] for p in pts]
        x0, y0 = min(xs), min(ys)
        print("primary  ", "dp x", dip(x0), dip(max(xs)), "y", dip(y0), dip(max(ys)),
              "size", dip(max(xs) - x0 + 1), dip(max(ys) - y0 + 1), hexc(at((x0 + 40, y0 + 40))))
        for d in range(1, 6):
            first = next((x for x in range(x0 - 4, x0 + 80)
                          if at((x, y0 + d))[1] - at((x, y0 + d))[0] > 80
                          and at((x, y0 + d))[1] - at((x, y0 + d))[2] > 60), None)
            if first is not None:
                inset = first - x0
                print("  button dy %5.2f inset %5.2f -> r %4.1f" % (
                    dip(d), dip(inset), dip(inset) + dip(d) + math.sqrt(2 * dip(inset) * dip(d))))


def empty(path):
    img, w, h = open_image(path)
    at = img.getpixel
    col = [near(at((540, y)), (110, 110, 110), 6) for y in range(600, 1400)]
    spans = [s for s in runs(col) if s[1] - s[0] > 40]
    y0 = spans[0][0] + 600
    row = [near(at((x, y0 + 100)), (110, 110, 110), 6) for x in range(0, w)]
    xs = [s for s in runs(row) if s[1] - s[0] > 40][0]
    x0 = xs[0]
    print("mark     ", hexc(at((x0 + 30, y0 + 30))), "dp x", dip(x0), "y", dip(y0))
    for d in range(1, 10):
        first = next((x for x in range(x0 - 4, x0 + 150) if near(at((x, y0 + d)), (110, 110, 110), 6)), None)
        if first is not None:
            inset = first - x0
            print("  corner dy %5.2f inset %5.2f -> r %4.1f" % (
                dip(d), dip(inset), dip(inset) + dip(d) + math.sqrt(2 * dip(inset) * dip(d))))
    # button
    pts = [(x, y) for y in range(y0 + 220, min(h, 2000)) for x in range(0, w)
           if at((x, y))[1] - at((x, y))[0] > 80 and at((x, y))[1] - at((x, y))[2] > 60]
    if pts:
        xs = [p[0] for p in pts]
        ys = [p[1] for p in pts]
        print("action   ", "dp x", dip(min(xs)), dip(max(xs)), "y", dip(min(ys)), dip(max(ys)),
              "size", dip(max(xs) - min(xs) + 1), dip(max(ys) - min(ys) + 1))


def footer(path):
    img, w, h = open_image(path)
    at = img.getpixel
    for y in range(h - 300, h):
        if near(at((w // 2, y)), (227, 227, 227), 2) and near(at((200, y)), (227, 227, 227), 2):
            print("nav line y", y, "dp", dip(y))
            break
    line = None
    for y in range(h - 300, h):
        if near(at((w // 2, y)), (227, 227, 227), 2):
            line = y
            break
    for name, x0, x1 in (("tab1", 60, 300), ("tab2", 420, 660), ("tab3", 780, 1020)):
        pts = [(x, y) for y in range((line or h - 290) + 3, min(h, 2250)) for x in range(x0, x1)
               if not near(at((x, y)), (245, 245, 245), 8) and not near(at((x, y)), (255, 255, 255), 6)]
        if not pts:
            continue
        ys = [p[1] for p in pts]
        xs = [p[0] for p in pts]
        cnt = collections.Counter(at((x, y)) for x, y in pts
                                  if max(at((x, y))) - min(at((x, y))) > 50)
        print(name, "ink dp x", dip(min(xs)), dip(max(xs)), "y", dip(min(ys)), dip(max(ys)),
              "h", dip(max(ys) - min(ys) + 1),
              [(hexc(c), n) for c, n in cnt.most_common(2)])


def landscape(path):
    img, w, h = open_image(path)
    at = img.getpixel
    for y in range(h - 1, 0, -1):
        if near(at((w // 2, y)), (227, 227, 227), 2) and near(at((200, y)), (227, 227, 227), 2):
            print("nav line y", y, "of", h, "| room under it", h - y, "px", dip(h - y), "dp")
            break


if __name__ == "__main__":
    {"settings": settings, "empty": empty, "footer": footer, "landscape": landscape}[sys.argv[1]](sys.argv[2])
