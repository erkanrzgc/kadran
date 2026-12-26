"""Kadran Taksimat çizimlerini desktop altında yeniden üretir."""
import hashlib
import io
import json
import struct
from pathlib import Path

import PIL
from PIL import Image, ImageChops, ImageDraw

ROOT = Path(__file__).resolve().parents[1]
ASSETS = ROOT / "assets"
DOCS = ROOT.parent / "docs/assets"
INK, BG = "#F3F3F5", "#101012"
FINE, COARSE = (6, 3.6), (12, 9.6)
GAPS = (3, 4, 4, 3, 4)
SIZES = (16, 24, 32, 48, 64, 128, 256)
W, STEM = 105.6, 33.6
K = [(0, 0), (STEM, 0), (STEM, 27), (58.6, 0), (101.6, 0), (62.2, 42.4),
     (W, 100), (62.6, 100), (STEM, 61.5), (STEM, 100), (0, 100)]


def polygon(points):
    return "M" + "L".join(f"{x:g} {y:g}" for x, y in points) + "Z"


def save(path, text):
    path.write_bytes((text.rstrip() + "\n").encode())


def wordmark():
    wedge = ("M0 100L42 0L75.6 0L117.6 100L80.8 100L58.8 47.62L36.8 100Z", 117.6)
    letters = [
        (polygon(K), W), wedge,
        ("M0 0H55.6A50 50 0 0 1 55.6 100H0ZM33.6 25H50A22 25 0 0 1 50 75H33.6Z", W),
        ("M0 0H67.6A33 33 0 0 1 77 64.63L105.6 100H63.6L34.8 66H33.6V100H0Z"
         "M33.6 20H54A13 13 0 0 1 54 46H33.6Z", W),
        wedge, ("M0 0L39 0L72 49.5L72 0L105.6 0L105.6 100L66.6 100L33.6 50.5L33.6 100L0 100Z", W),
    ]
    pitch, bar = FINE
    x, paths = 0, []
    for i, (path, width) in enumerate(letters):
        paths.append(f'<path transform="translate({x:g} 0)" d="{path}"/>')
        x += width
        if i < len(GAPS):
            x += pitch - bar + GAPS[i] * pitch
    view = f'viewBox="0 0 {x:g} 100"'
    shapes = "\n      ".join(paths)
    save(ROOT / "src/renderer/components/BrandWordmark.tsx", f"""// scripts/taksimat.py üretir. Kenar çubuğunda 200 px altındaki dolu sürüm kullanılır.
export function BrandWordmark({{ label }}: {{ label: string }}) {{
  return (
    <svg className="marka" role="img" aria-label={{label}} data-testid="brand-logo"
      {view} fill="currentColor" fillRule="evenodd">
      {shapes}
    </svg>
  );
}}""")
    # Harici SVG'nin medya sorguları kendi görüntü alanının genişliğini izler.
    standalone = f"""<svg xmlns="http://www.w3.org/2000/svg" {view}>
  <title>KΛDRΛN</title>
  <style>
    @media (min-width: 200px) {{ #letters {{ fill: url(#coarse) }} }}
    @media (min-width: 480px) {{ #letters {{ fill: url(#fine) }} }}
  </style>
  <defs>
    {pattern("coarse", COARSE)}
    {pattern("fine", FINE)}
  </defs>
  <g id="letters" fill="currentColor" fill-rule="evenodd">
      {shapes}
  </g>
</svg>"""
    save(ASSETS / "taksimat.svg", standalone)
    # README bunları <img> ile açar: currentColor orada hep siyah olurdu.
    for name, color in {"kadran-wordmark": INK, "kadran-wordmark-dark": BG}.items():
        save(DOCS / f"{name}.svg", standalone.replace("currentColor", color))


def pattern(name, ticks):
    pitch, bar = ticks
    return (f'<pattern id="{name}" patternUnits="userSpaceOnUse" width="{pitch}" height="100">'
            f'<rect width="{bar}" height="100" fill="currentColor"/></pattern>')


def placement(size):
    scale = size * 0.62 / W
    return (size - W * scale) / 2, (size - 100 * scale) / 2, scale


def icon(size):
    # Her kare kendi 16 katı çözünürlükte çizilir.
    side = size * 16
    canvas = Image.new("RGBA", (side, side))
    ImageDraw.Draw(canvas).rounded_rectangle((0, 0, side-1, side-1), side * .22, fill=BG)
    x, y, scale = placement(side)
    mask = Image.new("L", canvas.size)
    ImageDraw.Draw(mask).polygon([(round(x+a*scale), round(y+b*scale)) for a, b in K], fill=255)
    if size >= 48:
        ticks = Image.new("L", canvas.size)
        draw = ImageDraw.Draw(ticks)
        pitch, bar = COARSE
        for start in range(0, int(W), pitch):
            draw.rectangle((round(x+start*scale), 0, round(x+(start+bar)*scale)-1, side-1), fill=255)
        mask = ImageChops.multiply(mask, ticks)
    canvas.paste(INK, mask=mask)
    out = io.BytesIO()
    canvas.resize((size, size), Image.Resampling.BOX).save(out, "PNG")
    return out.getvalue()


def digest(data):
    return hashlib.sha256(data).hexdigest()


def icons():
    x, y, scale = placement(256)
    master = ASSETS / "kadran-icon.svg"
    save(master, f"""<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256" width="256" height="256">
  <rect width="256" height="256" rx="56.32" fill="{BG}"/>
  <g transform="translate({x} {y}) scale({scale})">
    <clipPath id="k"><path d="{polygon(K)}"/></clipPath>
    <path clip-path="url(#k)" fill="{INK}" d="{stripes()}"/>
  </g>
</svg>""")
    # ICO dizini doğrudan bağımsız PNG karelerini gösterir.
    directory = bytearray(struct.pack("<HHH", 0, 1, len(SIZES)))
    offset = 6 + 16 * len(SIZES)
    frames, records = [], []
    for size in SIZES:
        data = icon(size)
        dimension = size % 256
        directory.extend(struct.pack("<BBBBHHII", dimension, dimension, 0, 0, 1, 32, len(data), offset))
        offset += len(data)
        frames.append(data)
        records.append({"size": size, "variant": "solid" if size < 48 else "coarse", "sha256": digest(data)})
    ico = directory + b"".join(frames)
    (ASSETS / "kadran.ico").write_bytes(ico)
    (ROOT / "public/kadran-icon.png").write_bytes(frames[-1])
    save(ASSETS / "icon-provenance.json", json.dumps({
        "design": "Taksimat", "glyph": "K", "fill": INK, "background": BG,
        "master": master.name, "master_sha256": digest(master.read_bytes()),
        "source": "../public/kadran-icon.png", "source_sha256": digest(frames[-1]),
        "ico_sha256": digest(ico), "encoder": f"Pillow {PIL.__version__}",
        "frames": records,
    }, indent=2))


def installer_side():
    # NSIS'in yan görseli 164×314; iki katı çizilir ki yüksek DPI'da bulanmasın.
    width, height = 328, 628
    mark = Image.open(io.BytesIO(icon(256))).convert("RGBA")
    canvas = Image.new("RGBA", (width, height), BG)
    canvas.alpha_composite(mark, ((width - 256) // 2, (height - 256) // 2))
    canvas.convert("L").save(ASSETS / "installer-side.bmp")


def stripes():
    pitch, bar = COARSE
    return "".join(f"M{x} 0h{bar}v100H{x}Z" for x in range(0, int(W), pitch))


if __name__ == "__main__":
    wordmark()
    icons()
    installer_side()
