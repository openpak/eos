#!/usr/bin/env python3
"""Generate an OpenPak Rewards import JSON for Among Us (Switch) Bean-priced cosmetics,
and optionally extract 320x320 transparent RGBA PNG preview art from the local Switch
Addressables bundles.

Reads the user's own extracted Unity Addressables ReferenceData bundle
(referencedatagroup_assets_all_*.bundle) and catalog.json from a Switch dump.
Only emits items that cost Beans (> 0 and <= --max-price), cost 0 Stars, and whose
Addressables asset GUID is present in the local Switch catalog (deliverable: true).

Usage:
    python3 gen_among_rewards.py \
        --refdata referencedatagroup_assets_all_*.bundle \
        --catalog catalog.json \
        --rev switch-2026.18.0 \
        --out among-us-rewards-import.json \
        [--bundles-dir /path/to/extracted/bundles --out-art /path/to/art --contact-sheet sheet.png]
"""

import argparse
import base64
import hashlib
import json
import os
import re
import struct

import UnityPy

GAME_ID = "among-us"
DEFAULT_MAX_PRICE = 100000  # OpenPak Rewards ImportGameItems upper bound.

SCRIPTS = {
    -4636570903856332553: "hat",
    -404793080908884843: "skin",
    -48973991181466335: "visor",
    -4334007703681172083: "nameplate",
    -6349916417402182770: "pet",
}

GUID_RE = re.compile(rb"[0-9a-f]{32}")
SLUG_RE = re.compile(r"[^a-z0-9]+")


def game_item_id(game: str, slot: str, ref: str) -> str:
    slug = SLUG_RE.sub("-", ref.lower()).strip("-")
    iid = f"{game}-{slot}-{slug}"
    if len(iid) > 63 or not slug:
        h = hashlib.sha1(f"{game}\x00{slot}\x00{ref}".encode()).hexdigest()[:8]
        iid = iid[:54].rstrip("-") + "-" + h
    return iid


def read_str(buf: bytes, off: int):
    if off + 4 > len(buf):
        return None, off
    n = struct.unpack_from("<I", buf, off)[0]
    if n > 200 or off + 4 + n > len(buf):
        return None, off
    s = buf[off + 4 : off + 4 + n].decode("utf-8", "replace")
    return s, off + 4 + ((n + 3) & ~3)


def rarity_for_beans(price: int) -> str:
    if price >= 5000:
        return "legendary"
    if price >= 1000:
        return "epic"
    if price >= 300:
        return "rare"
    return "common"


def clean_name(raw_name: str, slot: str, product_id: str) -> str:
    s = raw_name or product_id
    for suffix in ("Hat", "skin", "Skin", "Visor", "Nameplate", "Pet"):
        if s.endswith(suffix) and len(s) > len(suffix) + 2:
            s = s[: -len(suffix)]
    s = re.sub(r"^\d{4}_[a-z0-9]+_", "", s)
    s = re.sub(r"^(hat|skin|vis|visor|nameplate|pet|pk\d+)_", "", s, flags=re.I)
    s = re.sub(r"([a-z0-9])([A-Z])", r"\1 \2", s)
    s = s.replace("_", " ").strip()
    return (s[:1].upper() + s[1:] if s else product_id)[:80]


def parse_addressables(cat: dict):
    key_bytes = base64.b64decode(cat["m_KeyDataString"])
    bkt_bytes = base64.b64decode(cat["m_BucketDataString"])
    ent_bytes = base64.b64decode(cat["m_EntryDataString"])
    iids = cat["m_InternalIds"]
    bcount = struct.unpack_from("<i", bkt_bytes, 0)[0]
    pos = 4
    buckets = []
    for _ in range(bcount):
        koff = struct.unpack_from("<i", bkt_bytes, pos)[0]
        pos += 4
        ecount = struct.unpack_from("<i", bkt_bytes, pos)[0]
        pos += 4
        eidxs = list(struct.unpack_from(f"<{ecount}i", bkt_bytes, pos))
        pos += 4 * ecount
        t = key_bytes[koff]
        k = None
        if t in (0, 1):
            n = struct.unpack_from("<i", key_bytes, koff + 1)[0]
            k = key_bytes[koff + 5 : koff + 5 + n].decode("utf-8", "replace")
        elif t == 2:
            n = struct.unpack_from("<i", key_bytes, koff + 1)[0]
            k = key_bytes[koff + 5 : koff + 5 + n].decode("utf-16le", "replace")
        buckets.append((k, eidxs))
    ecount = struct.unpack_from("<i", ent_bytes, 0)[0]
    entries = [struct.unpack_from("<7i", ent_bytes, 4 + i * 28) for i in range(ecount)]
    key_to_entries = {k: eidxs for k, eidxs in buckets if isinstance(k, str)}
    return iids, buckets, entries, key_to_entries


def square_png(img, size: int = 320, pad: int = 16):
    from PIL import Image

    img = img.convert("RGBA")
    bbox = img.getbbox()
    if bbox:
        img = img.crop(bbox)
    max_dim = size - 2 * pad
    img.thumbnail((max_dim, max_dim), Image.LANCZOS)
    canvas = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    canvas.paste(img, ((size - img.width) // 2, (size - img.height) // 2), img)
    return canvas


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--refdata", required=True, help="Path to referencedatagroup_assets_all_*.bundle")
    ap.add_argument("--catalog", required=True, help="Path to Addressables catalog.json")
    ap.add_argument("--rev", default="switch-2026.18.0", help="catalog_rev value")
    ap.add_argument("--max-price", type=int, default=DEFAULT_MAX_PRICE, help=f"Max Bean price (default {DEFAULT_MAX_PRICE}; 0 = no cap)")
    ap.add_argument("--out", required=True, help="Output JSON path")
    ap.add_argument("--bundles-dir", help="Directory containing extracted Among Us .bundle files (for --out-art)")
    ap.add_argument("--out-art", help="Output directory for 320x320 PNG preview art and manifest.json")
    ap.add_argument("--contact-sheet", help="Optional output path for a contact-sheet PNG")
    args = ap.parse_args()

    cat = json.load(open(args.catalog, "r", encoding="utf-8"))
    key_bytes = base64.b64decode(cat["m_KeyDataString"])
    local_guids = {m.decode() for m in GUID_RE.findall(key_bytes)}
    addr = parse_addressables(cat) if args.out_art else None

    env = UnityPy.load(args.refdata)
    items = []
    seen = set()
    guids_by_key = {}
    for obj in env.objects:
        if obj.type.name != "MonoBehaviour":
            continue
        raw = obj.get_raw_data()
        if len(raw) < 60:
            continue
        slot = SCRIPTS.get(struct.unpack_from("<q", raw, 20)[0])
        if not slot:
            continue
        raw_name, off = read_str(raw, 28)
        if not raw_name or off + 20 > len(raw):
            continue
        pid, after = read_str(raw, off + 20)
        if not pid or after + 20 > len(raw):
            continue
        _px, _py, bean_cost, star_cost, _unk = struct.unpack_from("<5i", raw, after)
        if bean_cost <= 0 or star_cost != 0:
            continue
        if args.max_price > 0 and bean_cost > args.max_price:
            continue
        key = (slot, pid)
        if key in seen:
            continue
        seen.add(key)
        guids = [m.decode() for m in GUID_RE.findall(raw[after:])]
        deliverable = any(g in local_guids for g in guids)
        guids_by_key[key] = guids
        items.append({
            "slot": slot,
            "game_ref": pid,
            "name": clean_name(raw_name, slot, pid),
            "rarity": rarity_for_beans(bean_cost),
            "origin": "store",
            "platforms": ["switch"],
            "deliverable": deliverable,
            "price": bean_cost,
        })

    items.sort(key=lambda x: (x["slot"], x["price"], x["game_ref"]))
    out = {"catalog_rev": args.rev, "items": items}
    os.makedirs(os.path.dirname(os.path.abspath(args.out)), exist_ok=True)
    with open(args.out, "w", encoding="utf-8") as f:
        json.dump(out, f, indent=2)
        f.write("\n")

    by_slot = {}
    for it in items:
        by_slot[it["slot"]] = by_slot.get(it["slot"], 0) + 1
    print(f"wrote {len(items)} items to {args.out}: {by_slot}")

    if args.out_art:
        if not args.bundles_dir:
            ap.error("--out-art requires --bundles-dir")
        from PIL import Image

        iids, buckets, entries, key_to_entries = addr
        by_bundle = {}
        for it in items:
            slot, pid = it["slot"], it["game_ref"]
            asset_paths = []
            for g in guids_by_key[(slot, pid)]:
                if g in key_to_entries:
                    eidx = key_to_entries[g][0]
                    iid_idx, _, dep_idx, *_ = entries[eidx]
                    ap_str = iids[iid_idx]
                    _, dep_eidxs = buckets[dep_idx] if dep_idx >= 0 else (None, [])
                    bn = iids[entries[dep_eidxs[0]][0]].split("/")[-1] if dep_eidxs else None
                    if bn:
                        asset_paths.append((bn, ap_str))
            asset_paths.sort(key=lambda x: (0 if "previewdata" in x[1].lower() else (1 if "view" in x[1].lower() else 2)))
            if asset_paths:
                by_bundle.setdefault(asset_paths[0][0], []).append((it, asset_paths))

        os.makedirs(args.out_art, exist_ok=True)
        manifest = {}
        tiles = []
        missing = 0
        for bn, rows in by_bundle.items():
            bpath = os.path.join(args.bundles_dir, bn)
            if not os.path.exists(bpath):
                print(f"WARN: missing bundle {bpath} ({len(rows)} items)")
                missing += len(rows)
                continue
            benv = UnityPy.load(bpath)
            sprites = {o.path_id: o for o in benv.objects if o.type.name == "Sprite"}
            container_lc = {k.lower(): v for k, v in benv.container.items()}
            for it, asset_paths in rows:
                img = None
                src_sprite = None
                for _, ap_str in asset_paths:
                    pptr = container_lc.get(ap_str.lower())
                    if pptr is None:
                        continue
                    o = pptr.deref()
                    if o is None or o.type.name != "MonoBehaviour":
                        continue
                    raw = bytes(o.get_raw_data())
                    _, off = read_str(raw, 28)
                    for p in range(off, len(raw) - 11, 4):
                        fid = struct.unpack_from("<i", raw, p)[0]
                        spid = struct.unpack_from("<q", raw, p + 4)[0]
                        if fid == 0 and spid in sprites:
                            sd = sprites[spid].read()
                            img = sd.image
                            src_sprite = sd.m_Name
                            break
                    if img is not None:
                        break
                if img is None:
                    missing += 1
                    continue
                iid = game_item_id(GAME_ID, it["slot"], it["game_ref"])
                sq = square_png(img)
                out_png = os.path.join(args.out_art, f"{iid}.png")
                sq.save(out_png, optimize=True)
                tiles.append(sq)
                manifest[iid] = {
                    "game_ref": it["game_ref"],
                    "slot": it["slot"],
                    "name": it["name"],
                    "origin": it["origin"],
                    "price": it["price"],
                    "bundle": bn,
                    "sprite": src_sprite,
                    "png": out_png,
                }
        with open(os.path.join(args.out_art, "manifest.json"), "w", encoding="utf-8") as f:
            json.dump(manifest, f, indent=2)
            f.write("\n")
        print(f"extracted {len(manifest)}/{len(items)} preview PNGs to {args.out_art} (missing={missing})")

        if args.contact_sheet and tiles:
            cols = 16
            rows_n = (len(tiles) + cols - 1) // cols
            cell = 96
            sheet = Image.new("RGBA", (cols * cell, rows_n * cell), (32, 36, 44, 255))
            for idx, im in enumerate(tiles):
                thumb = im.resize((cell - 8, cell - 8), Image.LANCZOS)
                r, c = divmod(idx, cols)
                sheet.paste(thumb, (c * cell + 4, r * cell + 4), thumb)
            os.makedirs(os.path.dirname(os.path.abspath(args.contact_sheet)), exist_ok=True)
            sheet.save(args.contact_sheet)
            print(f"wrote contact sheet to {args.contact_sheet}")


if __name__ == "__main__":
    main()
