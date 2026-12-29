"""يرسم أيقونات البرنامج: قوس إعادة مع نقطة تسجيل."""
import math
from PIL import Image, ImageDraw

BLUE, RED, GREY = (124, 196, 255), (255, 98, 98), (150, 160, 172)

def draw(arc, dot, S=1024):
    im = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    d = ImageDraw.Draw(im)
    d.rounded_rectangle((24, 24, S - 24, S - 24), 230, fill=(10, 12, 16, 255), outline=(38, 46, 56, 255), width=14)
    c, r, w = S / 2, 290, 88
    d.arc((c - r, c - r, c + r, c + r), -50, 235, fill=arc, width=w)
    a, m = math.radians(-50), r - w / 2
    x, y = c + m * math.cos(a), c + m * math.sin(a)
    t = (math.sin(a), -math.cos(a))
    n = (math.cos(a), math.sin(a))
    L, W = 175, 125
    d.polygon([(x + t[0] * L, y + t[1] * L), (x + n[0] * W, y + n[1] * W), (x - n[0] * W, y - n[1] * W)], fill=arc)
    end = math.radians(235)
    ex, ey = c + m * math.cos(end), c + m * math.sin(end)
    d.ellipse((ex - w / 2, ey - w / 2, ex + w / 2, ey + w / 2), fill=arc)
    d.ellipse((c - 108, c - 108, c + 108, c + 108), fill=dot)
    return im

for name, arc, dot in [("app", BLUE, (255, 255, 255)), ("rec", RED, (255, 255, 255)), ("paused", GREY, GREY)]:
    im = draw(arc, dot)
    sizes = [(s, s) for s in (16, 20, 24, 32, 40, 48, 64, 128, 256)]
    im.resize((256, 256), Image.LANCZOS).save(f"{name}.ico", sizes=sizes, append_images=[im.resize(s, Image.LANCZOS) for s in sizes])
    if name == "app":
        im.resize((256, 256), Image.LANCZOS).save("../internal/server/ui/icon.png")
