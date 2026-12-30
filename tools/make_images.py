#!/usr/bin/env python3
"""Generate PrintBridge GitHub display images: Homecoming look: light paper, ink, orange."""
from PIL import Image, ImageDraw, ImageFont
import os

OUT = os.path.join(os.path.dirname(__file__), "..", "assets")
os.makedirs(OUT, exist_ok=True)

PAPER = (244, 241, 234)
INK = (25, 24, 23)
MUTED = (95, 92, 88)
FAINT = (150, 145, 140)
LINE = (231, 227, 222)
RED = (228, 87, 46)
RED_DARK = (180, 60, 28)
WASH = (253, 232, 222)
WHITE = (255, 255, 255)

BOLD = "/usr/share/fonts/truetype/noto/NotoSans-Bold.ttf"
REG = "/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf"
REGB = "/usr/share/fonts/truetype/liberation/LiberationSans-Bold.ttf"
MONO = "/usr/share/fonts/truetype/liberation/LiberationMono-Regular.ttf"
MONOB = "/usr/share/fonts/truetype/liberation/LiberationMono-Bold.ttf"


def font(path, size):
    return ImageFont.truetype(path, size)


def circuit(d, x0, y0, scale=1.0, color=(238, 210, 196)):
    """Subtle techy circuit traces."""
    w = max(2, int(3 * scale))
    traces = [
        [(0, 0), (120, 0), (170, 50), (300, 50)],
        [(0, 70), (80, 70), (130, 120), (260, 120)],
        [(40, 140), (160, 140), (210, 90), (340, 90)],
        [(0, 210), (100, 210), (150, 160), (280, 160)],
    ]
    for tr in traces:
        pts = [(x0 + int(x * scale), y0 + int(y * scale)) for x, y in tr]
        d.line(pts, fill=color, width=w, joint="curve")
        for px, py in (pts[0], pts[-1]):
            r = int(6 * scale)
            d.ellipse([px - r, py - r, px + r, py + r], outline=color, width=w)
            d.ellipse([px - 2, py - 2, px + 2, py + 2], fill=color)


def logo_mark(d, x, y, s):
    """Red rounded square with white printer glyph."""
    d.rounded_rectangle([x, y, x + s, y + s], radius=int(s * 0.24), fill=RED)
    # paper sheet
    px, py, pw, ph = x + s * 0.28, y + s * 0.16, s * 0.44, s * 0.34
    d.rounded_rectangle([px, py, px + pw, py + ph], radius=int(s * 0.04), fill=WHITE)
    # printer body
    bx, by, bw, bh = x + s * 0.16, y + s * 0.42, s * 0.68, s * 0.26
    d.rounded_rectangle([bx, by, bx + bw, by + bh], radius=int(s * 0.07), fill=WHITE)
    d.ellipse([bx + bw * 0.78, by + bh * 0.3, bx + bw * 0.9, by + bh * 0.62], fill=RED)
    # output sheet
    ox, oy, ow, oh = x + s * 0.3, y + s * 0.62, s * 0.4, s * 0.24
    d.rounded_rectangle([ox, oy, ox + ow, oy + oh], radius=int(s * 0.03), fill=WHITE)
    for i in range(2):
        ly = oy + oh * (0.32 + i * 0.34)
        d.line([ox + ow * 0.16, ly, ox + ow * 0.84, ly], fill=RED, width=max(2, int(s * 0.035)))


def chip(d, x, y, text, f):
    tw = d.textlength(text, font=f)
    pad = 18
    d.rounded_rectangle([x, y, x + tw + pad * 2, y + 44], radius=22, fill=WASH, outline=(238, 205, 185), width=2)
    d.text((x + pad, y + 9), text, font=f, fill=RED_DARK)
    return x + tw + pad * 2 + 14


def banner():
    W, H = 1600, 520
    img = Image.new("RGB", (W, H), PAPER)
    d = ImageDraw.Draw(img)
    circuit(d, 1180, 40, 1.15)
    circuit(d, 1080, 300, 0.8, color=(242, 220, 205))
    d.rectangle([0, H - 8, W, H], fill=RED)
    logo_mark(d, 90, 92, 104)
    d.text((224, 100), "Print", font=font(BOLD, 84), fill=INK)
    w = d.textlength("Print", font=font(BOLD, 84))
    d.text((224 + w, 100), "Bridge", font=font(BOLD, 84), fill=RED)
    d.text((92, 232), "Print PDFs and photos to your Wi-Fi printer from Linux.", font=font(REG, 37), fill=INK)
    d.text((92, 286), "No ads. No cloud. Files are never stored.", font=font(REGB, 37), fill=MUTED)
    d.text((W - 90, 96), "Made by", font=font(REG, 26), fill=MUTED, anchor="ra")
    d.text((W - 90, 128), "Surya Alluri", font=font(BOLD, 34), fill=INK, anchor="ra")
    x = 92
    for t in ["Written in Go", "Graphical setup", "~12 MB RAM", "Open source"]:
        x = chip(d, x, 372, t, font(REGB, 25))
    img.save(os.path.join(OUT, "banner.png"))
    print("banner.png", img.size)


def social():
    W, H = 1280, 640
    img = Image.new("RGB", (W, H), PAPER)
    d = ImageDraw.Draw(img)
    circuit(d, 880, 30, 1.1)
    circuit(d, 820, 420, 0.85, color=(242, 220, 205))
    d.rectangle([0, H - 10, W, H], fill=RED)
    logo_mark(d, 84, 84, 96)
    d.text((208, 92), "Print", font=font(BOLD, 76), fill=INK)
    w = d.textlength("Print", font=font(BOLD, 76))
    d.text((208 + w, 92), "Bridge", font=font(BOLD, 76), fill=RED)
    d.text((86, 232), "Printing without", font=font(BOLD, 64), fill=INK)
    d.text((86, 308), "ads or cloud.", font=font(BOLD, 64), fill=RED)
    d.text((86, 408), "PDFs and photos to Wi-Fi printers, from Linux", font=font(REG, 31), fill=MUTED)
    d.text((86, 452), "and any device on your network.", font=font(REG, 31), fill=MUTED)
    d.text((W - 84, 84), "Made by Surya Alluri", font=font(REGB, 27), fill=MUTED, anchor="ra")
    x = 86
    for t in ["Go", "Linux", "Never stored"]:
        x = chip(d, x, 530, t, font(REGB, 24))
    img.save(os.path.join(OUT, "social-preview.png"))
    print("social-preview.png", img.size)


def app_preview():
    W, H = 1600, 1020
    img = Image.new("RGB", (W, H), (250, 248, 245))
    d = ImageDraw.Draw(img)
    # window card
    d.rounded_rectangle([70, 60, W - 70, H - 60], radius=22, fill=WHITE, outline=LINE, width=2)
    logo_mark(d, 120, 108, 54)
    d.text((192, 116), "Print", font=font(BOLD, 40), fill=INK)
    w = d.textlength("Print", font=font(BOLD, 40))
    d.text((192 + w, 116), "Bridge", font=font(BOLD, 40), fill=RED)
    d.text((W - 430, 124), "Canon printer · Idle", font=font(REG, 27), fill=MUTED)
    d.line([120, 196, W - 120, 196], fill=LINE, width=2)
    d.text((120, 228), "exam-notes.pdf", font=font(REGB, 34), fill=INK)
    d.text((120, 276), "PDF · 6 pages · select pages to print only those", font=font(REG, 26), fill=MUTED)
    # page thumbnails, 2 and 5 selected
    tx, ty, tw, th, gap = 120, 340, 168, 224, 26
    for i in range(6):
        x = tx + i * (tw + gap)
        sel = i in (1, 4)
        d.rounded_rectangle([x, ty, x + tw, ty + th], radius=14, fill=WHITE,
                            outline=RED if sel else LINE, width=4 if sel else 2)
        for j in range(6):
            ly = ty + 34 + j * 26
            lw = tw - 48 if j % 2 == 0 else tw - 78
            d.rounded_rectangle([x + 24, ly, x + 24 + lw, ly + 9], radius=4,
                                fill=(238, 205, 185) if sel else LINE)
        d.text((x + tw / 2, ty + th - 42), f"Page {i + 1}", font=font(REGB, 24),
               fill=RED_DARK if sel else MUTED, anchor="ma")
        if sel:
            cx, cy = x + tw - 6, ty - 6
            d.ellipse([cx - 21, cy - 21, cx + 21, cy + 21], fill=RED)
            d.line([cx - 9, cy, cx - 2, cy + 8], fill=WHITE, width=5)
            d.line([cx - 2, cy + 8, cx + 11, cy - 8], fill=WHITE, width=5)
    # settings rows
    rows = [("Pages", "2, 5"), ("Text", "Bold on paper"), ("Colour", "Black and white"),
            ("Summary", "2 pages · 2 sheets")]
    y = 624
    for k, v in rows:
        d.text((120, y), k, font=font(REG, 28), fill=MUTED)
        d.text((W - 120, y), v, font=font(REGB, 28), fill=INK, anchor="ra")
        y += 56
        d.line([120, y - 12, W - 120, y - 12], fill=LINE, width=2)
    # print button
    d.rounded_rectangle([120, H - 168, W - 120, H - 96], radius=14, fill=RED)
    d.text((W / 2, H - 150), "Print 2 pages", font=font(BOLD, 32), fill=WHITE, anchor="ma")
    img.save(os.path.join(OUT, "app-preview.png"))
    print("app-preview.png", img.size)


def how_it_works():
    W, H = 1600, 560
    img = Image.new("RGB", (W, H), PAPER)
    d = ImageDraw.Draw(img)
    d.text((90, 64), "How it works", font=font(BOLD, 46), fill=INK)
    d.text((90, 128), "Everything stays inside your home network.", font=font(REG, 29), fill=MUTED)
    boxes = [
        ("Your devices", "Browser, no install"),
        ("PrintBridge", "Small Go app on Linux"),
        ("Your printer", "IPP, AirPrint or CUPS"),
    ]
    bw, bh, y = 400, 190, 238
    xs = [90, 600, 1110]
    for (title, sub), x in zip(boxes, xs):
        d.rounded_rectangle([x, y, x + bw, y + bh], radius=18, fill=WHITE, outline=LINE, width=2)
        d.rectangle([x, y, x + bw, y + 8], fill=RED)
        d.text((x + bw / 2, y + 52), title, font=font(BOLD, 36), fill=INK, anchor="ma")
        d.text((x + bw / 2, y + 112), sub, font=font(REG, 26), fill=MUTED, anchor="ma")
    for x in (490, 1000):
        d.line([x + 14, y + bh / 2, x + 96, y + bh / 2], fill=RED, width=5)
        d.polygon([(x + 96, y + bh / 2 - 13), (x + 96, y + bh / 2 + 13), (x + 118, y + bh / 2)], fill=RED)
    d.text((90, 478), "No server in between. No storage. No account.", font=font(REGB, 28), fill=RED_DARK)
    img.save(os.path.join(OUT, "how-it-works.png"))
    print("how-it-works.png", img.size)


if __name__ == "__main__":
    banner()
    social()
    app_preview()
    how_it_works()
