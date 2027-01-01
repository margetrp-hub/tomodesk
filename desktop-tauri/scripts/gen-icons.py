#!/usr/bin/env python3
"""从 icons-src/app.svg（内嵌 tomodesk app.ico 的 256x256 PNG 原图）生成 Tauri 图标。

为什么图标不入仓：GitHub snapshot push 只支持 UTF-8，二进制 png/ico 入不了仓。
仓内只放文本源图 icons-src/app.svg + 本脚本；构建前本地生成 src-tauri/icons/
（32x32.png / 128x128.png / 128x128@2x.png / icon.ico）。
等价替代：装了 tauri-cli 时 `cargo tauri icon icons-src/app.svg` 亦可（输出到 src-tauri/icons/）。

依赖：python3 + Pillow（pip install Pillow）。
"""
import base64
import pathlib
import re
import sys
from io import BytesIO

ROOT = pathlib.Path(__file__).resolve().parent.parent
SVG = ROOT / "icons-src" / "app.svg"
OUT = ROOT / "src-tauri" / "icons"


def main() -> int:
    try:
        from PIL import Image
    except ImportError:
        print("缺 Pillow：pip install Pillow（或改用 cargo tauri icon icons-src/app.svg）",
              file=sys.stderr)
        return 1
    svg = SVG.read_text(encoding="utf-8")
    m = re.search(r"data:image/png;base64,([A-Za-z0-9+/=]+)", svg)
    if not m:
        print(f"{SVG} 内未找到内嵌 PNG", file=sys.stderr)
        return 1
    src = Image.open(BytesIO(base64.b64decode(m.group(1)))).convert("RGBA")
    OUT.mkdir(parents=True, exist_ok=True)
    for name, size in [("32x32.png", 32), ("128x128.png", 128), ("128x128@2x.png", 256)]:
        src.resize((size, size), Image.LANCZOS).save(OUT / name)
        print(f"icons/{name} {size}x{size}")
    ico_sizes = [(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)]
    src.save(OUT / "icon.ico", format="ICO", sizes=ico_sizes)
    print(f"icons/icon.ico sizes={[s[0] for s in ico_sizes]}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
