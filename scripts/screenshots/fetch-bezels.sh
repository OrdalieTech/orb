#!/usr/bin/env bash
# Fetches and caches Apple's official Design Resources transparent Product Bezel PNGs into
# .tools/apple-bezels/raw/ (gitignored) for pixel-exact hardware framing on macOS local & CI.
set -euo pipefail

repo_root=$(cd "$(dirname "$0")/../.." && pwd)
base="$repo_root/.tools/apple-bezels"
mkdir -p "$base/dmgs" "$base/raw"

fetch_bezel() {
    local key="$1"
    local url="$2"
    local out="$base/raw/$key"
    local dmg="$base/dmgs/${key}.dmg"

    if [ -d "$out" ] && [ -n "$(find "$out" -maxdepth 1 -name '*.png' | head -1)" ]; then
        return 0
    fi
    if [ ! -f "$dmg" ]; then
        echo "==> Downloading official Apple bezel: $key"
        curl -fSL "$url" -o "$dmg"
    fi
    local mnt
    mnt=$(mktemp -d /tmp/orb-bezel-mnt.XXXXXX)
    yes | hdiutil attach -nobrowse -readonly -mountpoint "$mnt" "$dmg" >/dev/null
    mkdir -p "$out"
    find "$mnt" -type f -iname '*.png' -exec cp {} "$out/" \;
    hdiutil detach "$mnt" -quiet || hdiutil detach "$mnt" -force -quiet || true
    rmdir "$mnt" 2>/dev/null || true
    # Remove large DMG once PNGs are extracted to keep CI/local disk slim.
    rm -f "$dmg"
}

fetch_bezel "iphone18"   "https://devimages-cdn.apple.com/design/resources/download/Bezel-iPhone-18.dmg"
fetch_bezel "duo"        "https://devimages-cdn.apple.com/design/resources/download/Bezel-iPhone-Duo.dmg"
fetch_bezel "ipadpro"    "https://devimages-cdn.apple.com/design/resources/download/Bezel-iPad-Pro-(M5).dmg"
fetch_bezel "macbookpro" "https://devimages-cdn.apple.com/design/resources/download/Bezel-MacBook-Pro-M5.dmg"
echo "Official Apple Product Bezels ready in $base/raw"
