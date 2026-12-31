"""Regenerate the bundled Gio fonts with FontTools 4.69.1.

Run python scripts/subset-gio-font.py path/to/NotoSansSC.ttf from the root.
Source https://github.com/google/fonts/tree/main/ofl/notosanssc
The accompanying OFL.txt must stay with the modified fonts.
"""
import hashlib
import sys
from pathlib import Path

from fontTools import subset
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont

source = Path(sys.argv[1])
digest = hashlib.sha256(source.read_bytes()).hexdigest()
if digest != "a3041811a78c361b1de50f953c805e0244951c21c5bd412f7232ef0d899af0da":
    raise ValueError("Expected Google Fonts blob fb0637bafbcd804fe32152370a1225990745b4bc")

dest = Path("internal/nativeui/fonts")
dest.mkdir(exist_ok=True)
# Common Chinese characters, UI copy and punctuation. The OS remains the
# fallback for user-supplied names that need other scripts.
chars = set(range(32, 256))
for lo, hi in [(0x2000, 0x2070), (0x2190, 0x21FF), (0x3000, 0x3100), (0xFF01, 0xFF60)]:
    chars.update(range(lo, hi + 1))
for src in sorted(Path("internal").rglob("*.go")):
    if not src.name.endswith("_test.go"):
        chars.update(map(ord, src.read_text(encoding="utf-8")))
labels = chars.copy()
for first in range(0xB0, 0xF8):
    for second in range(0xA1, 0xFF):
        chars.update(map(ord, bytes((first, second)).decode("gb2312", errors="ignore")))

for name, weight in [("Regular", 400), ("Semibold", 600)]:
    font = TTFont(source, recalcTimestamp=False)
    opts = subset.Options()
    opts.layout_features = []
    opts.hinting = False
    opts.name_IDs += [13, 14]
    sub = subset.Subsetter(options=opts)
    # Most free-form text uses the regular weight. Keep a smaller face
    # for the bold controls and headings.
    sub.populate(unicodes=chars if weight == 400 else labels)
    sub.subset(font)
    instantiateVariableFont(font, {"wght": weight}, inplace=True)
    for idx in (1, 2, 3, 4, 6, 16, 17, 25):
        font["name"].removeNames(nameID=idx)
    family = "Proxy Box Sans"
    full = family + " " + name
    for idx, text in {1:family, 2:name, 3:full, 4:full, 6:"ProxyBoxSans-"+name, 16:family, 17:name}.items():
        font["name"].setName(text, idx, 3, 1, 0x409)
    font.save(dest / (name + ".ttf"))
    print(name, len(font.getBestCmap()), "codepoints")
