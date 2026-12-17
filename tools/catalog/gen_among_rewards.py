#!/usr/bin/env python3
"""Generate an OpenPak Rewards import JSON for Among Us (Switch) Bean-priced cosmetics.

Reads the user's own extracted Unity Addressables ReferenceData bundle
(referencedatagroup_assets_all_*.bundle) and catalog.json from a Switch dump.
Only emits items that cost Beans (> 0), cost 0 Stars, and whose Addressables
asset GUID is present in the local Switch catalog (deliverable: true).

Usage:
    python3 gen_among_rewards.py \
        --refdata referencedatagroup_assets_all_*.bundle \
        --catalog catalog.json \
        --rev switch-2026.18.0 \
        --out among-us-rewards-import.json
"""

import argparse
import base64
import json
import re
import struct
import UnityPy

SCRIPTS = {
    -4636570903856332553: "hat",
    -404793080908884843: "skin",
    -48973991181466335: "visor",
    -4334007703681172083: "nameplate",
    -6349916417402182770: "pet",
}

GUID_RE = re.compile(rb"[0-9a-f]{32}")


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
    return s[:1].upper() + s[1:] if s else product_id


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--refdata", required=True, help="Path to referencedatagroup_assets_all_*.bundle")
    ap.add_argument("--catalog", required=True, help="Path to Addressables catalog.json")
    ap.add_argument("--rev", default="switch-2026.18.0", help="catalog_rev value")
    ap.add_argument("--max-price", type=int, default=0, help="Optional cap on Bean price (0 = no cap)")
    ap.add_argument("--out", required=True, help="Output JSON path")
    args = ap.parse_args()

    cat = json.load(open(args.catalog, "r", encoding="utf-8"))
    key_bytes = base64.b64decode(cat["m_KeyDataString"])
    local_guids = {m.decode() for m in GUID_RE.findall(key_bytes)}

    env = UnityPy.load(args.refdata)
    items = []
    seen = set()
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
    with open(args.out, "w", encoding="utf-8") as f:
        json.dump(out, f, indent=2)
        f.write("\n")

    by_slot = {}
    for it in items:
        by_slot[it["slot"]] = by_slot.get(it["slot"], 0) + 1
    print(f"wrote {len(items)} items to {args.out}: {by_slot}")


if __name__ == "__main__":
    main()
