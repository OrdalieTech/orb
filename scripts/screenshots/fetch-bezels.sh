#!/usr/bin/env bash
# Fetches and caches Apple's official Design Resources transparent Product Bezel PNGs into
# .tools/apple-bezels/raw/ (gitignored) for pixel-exact hardware framing on macOS local & CI.
# Pass an optional screenshots directory to download only the bezels needed for those captures.
set -euo pipefail

repo_root=$(cd "$(dirname "$0")/../.." && pwd)
base="$repo_root/.tools/apple-bezels"
shots_dir="${1:-}"
mkdir -p "$base/dmgs" "$base/raw"

extract_dmg_pngs() {
    local dmg="$1"
    local out="$2"
    mkdir -p "$out"
    # Prefer 7zz / 7z: extracts PNGs straight out of Apple SLA DMGs with zero mount or TTY prompt.
    local seven=""
    if command -v 7zz >/dev/null 2>&1; then seven="7zz"
    elif command -v 7z >/dev/null 2>&1; then seven="7z"
    fi
    if [ -n "$seven" ]; then
        local tmp
        tmp=$(mktemp -d /tmp/orb-bezel-7z.XXXXXX)
        "$seven" x -y -o"$tmp" "$dmg" >/dev/null
        find "$tmp" -type f -iname '*.png' -exec cp {} "$out/" \;
        rm -rf "$tmp"
        if [ -n "$(find "$out" -maxdepth 1 -name '*.png' | head -1)" ]; then
            return 0
        fi
    fi
    # macOS fallback when 7zz is not installed locally.
    local mnt
    mnt=$(mktemp -d /tmp/orb-bezel-mnt.XXXXXX)
    PAGER=cat hdiutil attach -nobrowse -readonly -mountpoint "$mnt" "$dmg" < <(yes) >/dev/null
    find "$mnt" -type f -iname '*.png' -exec cp {} "$out/" \;
    hdiutil detach "$mnt" -quiet || hdiutil detach "$mnt" -force -quiet || true
    rmdir "$mnt" 2>/dev/null || true
}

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
        curl -fSL --retry 3 "$url" -o "$dmg"
    fi
    extract_dmg_pngs "$dmg" "$out"
    rm -f "$dmg"
}

needs() {
    [ -z "$shots_dir" ] && return 0
    for d in "$@"; do
        [ -d "$shots_dir/$d" ] && return 0
    done
    return 1
}

needs iphone-6.9 web                    && fetch_bezel "iphone18"   "https://devimages-cdn.apple.com/design/resources/download/Bezel-iPhone-18.dmg"
needs iphone-duo-outer iphone-duo-inner && fetch_bezel "duo"        "https://devimages-cdn.apple.com/design/resources/download/Bezel-iPhone-Duo.dmg"
needs ipad-13                           && fetch_bezel "ipadpro"    "https://devimages-cdn.apple.com/design/resources/download/Bezel-iPad-Pro-(M5).dmg"
needs desktop web                       && fetch_bezel "macbookpro" "https://devimages-cdn.apple.com/design/resources/download/Bezel-MacBook-Pro-M5.dmg"
echo "Official Apple Product Bezels ready in $base/raw"
