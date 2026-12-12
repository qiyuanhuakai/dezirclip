"""Build offline Unicode previews for both renderers from pinned artwork and fonts."""
import hashlib
import io
import json
import tarfile
from pathlib import Path
from urllib.request import urlopen

from fontTools import subset
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont
from PIL import Image

ROOT = Path(__file__).resolve().parents[2]
OUTPUT = ROOT / "assets/catalogs/character-previews"
TWEMOJI = "b6b55fef1e8636b540a6d016a4729ca8cdf2e60b"
GOOGLE_FONTS = "06bfe0d62a98375cb09c942fa18e68bd32cff057"
FONTS = (
    ("Symbols", "notosanssymbols2", "NotoSansSymbols2-Regular.ttf"),
    ("Music", "notomusic", "NotoMusic-Regular.ttf"),
    ("Math", "notosansmath", "NotoSansMath-Regular.ttf"),
    ("Text", "notosans", "NotoSans%5Bwdth%2Cwght%5D.ttf"),
)
UNIFONT = "17.0.03"
FALLBACK = (
    ("Basic", "unifont", "26071c5a97533cefdcbc6b0645e7ee279413049079f09f592b26916ca6c21bf5"),
    ("Extended", "unifont_upper", "fa308674dacccda2e7a3fbebf2597cad07fe5a722c89ccad416d06f1dbe054d1"),
)
COLUMNS, TILE = 16, 48


def download(url):
    with urlopen(url, timeout=60) as response:
        return response.read()


def write_license(filename, data):
    lines = data.decode("utf-8").splitlines()
    (OUTPUT / filename).write_text("\n".join(line.rstrip() for line in lines) + "\n", encoding="utf-8", newline="\n")


def build_flags(values):
    rows = (len(values) + COLUMNS - 1) // COLUMNS
    atlas = Image.new("RGBA", (COLUMNS * TILE, rows * TILE))
    archive = download(f"https://codeload.github.com/jdecked/twemoji/tar.gz/{TWEMOJI}")
    with tarfile.open(fileobj=io.BytesIO(archive), mode="r:gz") as twemoji:
        members = {
            Path(member.name).stem.replace("-fe0f", ""): member
            for member in twemoji.getmembers()
            if member.isfile() and "/assets/72x72/" in member.name and member.name.endswith(".png")
        }
        for index, value in enumerate(values):
            key = "-".join(f"{ord(char):x}" for char in value if char != "\ufe0f")
            with twemoji.extractfile(members[key]) as data, Image.open(data) as original:
                image = original.convert("RGBA").resize((TILE, TILE), Image.Resampling.LANCZOS)
                atlas.paste(image, (index % COLUMNS * TILE, index // COLUMNS * TILE))
        license_file = next(member for member in twemoji.getmembers() if member.name.endswith("/LICENSE-GRAPHICS"))
        with twemoji.extractfile(license_file) as data:
            write_license("TWEMOJI-LICENSE.txt", data.read())
    atlas.save(OUTPUT / "flags.png", optimize=True)


def preview_subset(font, label, points):
    chars = points.intersection(font.getBestCmap())
    points.difference_update(chars)
    options = subset.Options()
    options.name_IDs = ["*"]
    crop = subset.Subsetter(options=options)
    crop.populate(unicodes=chars)
    crop.subset(font)
    family = f"DezirClip {label} Preview"
    internal_name = family.replace(" ", "")
    names = font["name"]
    for name_id, value in {
        1: family, 2: "Regular", 3: internal_name + "-Regular",
        4: family, 6: internal_name, 16: family, 17: "Regular",
    }.items():
        names.removeNames(nameID=name_id)
        names.setName(value, name_id, 3, 1, 0x409)
        names.setName(value, name_id, 1, 0, 0)
    for name_id in (18, 20, 21, 22, 25):
        names.removeNames(nameID=name_id)
    asset = label.lower() + (".otf" if "CFF " in font else ".ttf")
    if "CFF " in font:
        cff = font["CFF "].cff
        cff.fontNames[0] = internal_name + "-Regular"
        cff.topDictIndex[0].FamilyName = family
        cff.topDictIndex[0].FullName = family
    font.recalcTimestamp = False
    font.save(OUTPUT / asset)
    return {"asset": asset, "family": family, "characters": "".join(map(chr, sorted(chars)))}


def fallback_fonts(points):
    # Only fill gaps left by the proportional Noto fonts.
    manifest = []
    for label, stem, digest in FALLBACK:
        data = download(f"https://unifoundry.com/pub/unifont/unifont-{UNIFONT}/font-builds/{stem}-{UNIFONT}.otf")
        if hashlib.sha256(data).hexdigest() != digest:
            raise ValueError(f"Unexpected font digest for {stem}")
        font = TTFont(io.BytesIO(data))
        if not points.intersection(font.getBestCmap()):
            continue
        notice = font["name"].getDebugName(0)
        manifest.append(preview_subset(font, label, points))
        # Preserve the upstream attribution with the same SIL OFL 1.1 terms.
        terms = (OUTPUT / "TEXT-OFL.txt").read_text(encoding="utf-8").split("\n\n", 1)[1]
        write_license(f"{label.upper()}-OFL.txt", (notice + "\n\n" + terms).encode("utf-8"))
    if points:
        raise ValueError(f"Missing previews for {len(points)} symbols")
    return manifest


def build_fonts(points):
    manifest = []
    for label, directory, filename in FONTS:
        base = f"https://raw.githubusercontent.com/google/fonts/{GOOGLE_FONTS}/ofl/{directory}"
        font = TTFont(io.BytesIO(download(f"{base}/{filename}")))
        if "fvar" in font:
            font = instantiateVariableFont(font, {axis.axisTag: axis.defaultValue for axis in font["fvar"].axes})
        manifest.append(preview_subset(font, label, points))
        write_license(f"{label.upper()}-OFL.txt", download(f"{base}/OFL.txt"))
    manifest.extend(fallback_fonts(points))
    return manifest


def main():
    catalog = json.loads((ROOT / "assets/catalogs/emoji.json").read_text(encoding="utf-8"))
    flags = [entry["value"] for group in catalog["emoji"] if group["id"] == "flags" for entry in group["entries"]]
    points = {ord(entry["value"]) for group in catalog["symbols"] for entry in group["entries"]}
    OUTPUT.mkdir(exist_ok=True)
    build_flags(flags)
    manifest = {"flags": flags, "columns": COLUMNS, "tile": TILE, "fonts": build_fonts(points)}
    (OUTPUT / "previews.json").write_text(json.dumps(manifest, ensure_ascii=False) + "\n", encoding="utf-8", newline="\n")


if __name__ == "__main__":
    main()
