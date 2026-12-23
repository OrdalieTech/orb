#!/usr/bin/env bash
# Programmatic multi-platform screenshot generator using Orb's deterministic synthetic demo data
# (zero personal or client data). Re-run on any release to refresh App Store / Play Store / docs.
#
# Usage:
#   scripts/screenshots/capture.sh [all|ios-sim|ios-duo|web|desktop] [--out <dir>] [--device <udid>]
set -euo pipefail

repo_root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$repo_root"

target="${1:-all}"
shift || true
out_dir="$repo_root/dist/screenshots"
duo_udid="${ORB_IOS_DEVICE:-}"

while [ $# -gt 0 ]; do
    case "$1" in
    --out) out_dir="$2"; shift 2 ;;
    --device) duo_udid="$2"; shift 2 ;;
    *) echo "unknown arg: $1" >&2; exit 2 ;;
    esac
done

mkdir -p "$out_dir"

SCENES="chat model home terminal files overview usage"

capture_ios_sim_device() {
    local label="$1"
    local udid="$2"
    local app_path="$3"
    local dir="$out_dir/$label"
    mkdir -p "$dir"

    echo "==> Booting simulator $label ($udid)..."
    xcrun simctl boot "$udid" 2>/dev/null || true
    xcrun simctl bootstatus "$udid" -b
    # Apple App Store clean status bar (9:41, full battery, full Wi-Fi & cellular).
    xcrun simctl status_bar "$udid" override \
        --time "9:41" \
        --dataNetwork wifi \
        --wifiMode active \
        --wifiBars 3 \
        --cellularMode active \
        --cellularBars 4 \
        --batteryState charged \
        --batteryLevel 100
    xcrun simctl install "$udid" "$app_path"

    for appearance in dark light; do
        xcrun simctl ui "$udid" appearance "$appearance"
        sleep 0.6
        idx=1
        for scene in $SCENES; do
            # Overview grid is a compact-phone scene; skip on iPad split layout.
            if [ "$label" = "ipad-13" ] && [ "$scene" = "overview" ]; then
                continue
            fi
            xcrun simctl terminate "$udid" tech.ordalie.orb 2>/dev/null || true
            xcrun simctl launch "$udid" tech.ordalie.orb --demo "$scene" >/dev/null
            if [ "$appearance" = "dark" ] && [ "$idx" -eq 1 ]; then
                sleep 5.5
            else
                sleep 2.5
            fi
            local out="$dir/${appearance}-0${idx}-${scene}.png"
            xcrun simctl io "$udid" screenshot "$out" >/dev/null
            # A slow simulator still shows the launch screen, one flat colour that compresses to
            # well under the smallest scene: wait for the app to draw, and fail if it never does.
            local tries=0
            while [ "$(stat -f %z "$out")" -lt 150000 ]; do
                tries=$((tries + 1))
                if [ "$tries" -gt 20 ]; then
                    echo "$label $appearance $scene never drew" >&2
                    return 1
                fi
                sleep 3
                xcrun simctl io "$udid" screenshot "$out" >/dev/null
            done
            echo "  Captured $out${tries:+ after $tries retries}"
            idx=$((idx + 1))
        done
    done
    # The next one boots far slower beside it.
    xcrun simctl shutdown "$udid" 2>/dev/null || true
}

run_ios_sim() {
    local app_path="$repo_root/platforms/ios/build/iphonesimulator/Orb.app"
    if [ ! -d "$app_path" ]; then
        platforms/ios/build.sh 0.0.0-demo simulator
    fi

    local iphone_udid ipad_udid
    iphone_udid=$(xcrun simctl list devices available -j | python3 -c '
import json, sys
d = json.load(sys.stdin).get("devices", {})
cands = [dev for devs in d.values() for dev in devs if dev.get("isAvailable") and "iPhone" in dev.get("name", "")]
for pref in ("Pro Max", "Plus", "Pro", "iPhone"):
    hit = next((c for c in cands if pref in c["name"]), None)
    if hit: print(hit["udid"]); break
')
    ipad_udid=$(xcrun simctl list devices available -j | python3 -c '
import json, sys
d = json.load(sys.stdin).get("devices", {})
cands = [dev for devs in d.values() for dev in devs if dev.get("isAvailable") and "iPad" in dev.get("name", "")]
for pref in ("13-inch", "12.9-inch", "Pro", "iPad"):
    hit = next((c for c in cands if pref in c["name"]), None)
    if hit: print(hit["udid"]); break
')

    if [ -z "$iphone_udid" ] && [ -z "$ipad_udid" ]; then
        echo "No iOS Simulators available locally; run .github/workflows/screenshots.yml or download an iOS runtime." >&2
        return 1
    fi
    [ -n "$iphone_udid" ] && capture_ios_sim_device "iphone-6.9" "$iphone_udid" "$app_path"
    [ -n "$ipad_udid" ] && capture_ios_sim_device "ipad-13" "$ipad_udid" "$app_path"
}

run_ios_duo() {
    if [ -z "$duo_udid" ]; then
        duo_udid=$(xcrun devicectl list devices 2>/dev/null | awk '/iPhone19,4|iPhone Duo/ { for (i=1;i<=NF;i++) if ($i ~ /^[0-9A-F]{8}-[0-9A-F]{16}$/) { print $i; exit } }' || true)
    fi
    if [ -z "$duo_udid" ]; then
        duo_udid="00008160-0011092A00A1400A"
    fi
    local active_disp
    active_disp=$(xcrun devicectl device info displays --device "$duo_udid" | awk '/active: true/{f=1} f && /uniqueId:/{print $3; exit}')
    if [ -z "$active_disp" ]; then
        echo "Physical iPhone Duo ($duo_udid) not reachable or has no active display." >&2
        return 1
    fi
    local tag="ios-duo-${active_disp}"
    if [ "$active_disp" = "987-654-321" ]; then tag="iphone-duo-outer"; fi
    if [ "$active_disp" = "123-456-789" ]; then tag="iphone-duo-inner"; fi
    local dir="$out_dir/$tag"
    mkdir -p "$dir"
    echo "==> Capturing synthetic demo scenes on physical iPhone Duo ($tag, display $active_disp)..."
    local idx=1
    # Every posture arranges these itself (flat, book, tabletop, outer); set the posture first and
    # give each its own --out.
    for scene in home chat failed table long running started ask overview usage model settings search terminal files editor note; do
        xcrun devicectl device process launch --device "$duo_udid" --terminate-existing tech.ordalie.orb --demo "$scene" >/dev/null
        sleep 2.2
        local out="$dir/$(printf '%02d' "$idx")-${scene}.png"
        xcrun devicectl device capture screenshot --device "$duo_udid" --display-unique-id "$active_disp" --destination "$out" >/dev/null
        echo "  Captured $out"
        idx=$((idx + 1))
    done
    # Restore normal personal Orb session on the device.
    xcrun devicectl device process launch --device "$duo_udid" --terminate-existing tech.ordalie.orb >/dev/null
}

run_web() {
    # Always build fresh Vite assets when sources are newer so screenshots use current fonts & UI.
    if [ ! -f "$repo_root/.tools/browser/index.html" ] || [ -n "$(find "$repo_root/platforms/browser/web/src" -newer "$repo_root/.tools/browser/index.html" 2>/dev/null | head -1)" ]; then
        (cd "$repo_root/platforms/browser/web" && (test -d node_modules || npm ci --no-audit --no-fund --loglevel=error) && npx vite build --outDir "$repo_root/.tools/browser" --emptyOutDir=false)
    fi
    node "$repo_root/scripts/screenshots/capture-web.mjs" "$out_dir/web"
}

run_desktop() {
    local dir="$out_dir/desktop"
    mkdir -p "$dir"
    dir=$(cd "$dir" && pwd)
    echo "==> Capturing headless Retina Desktop showcase screenshots..."
    (cd "$repo_root/platforms/desktop" && ORB_SHOWCASE_SHOT_DIR="$dir" go test -count=1 . -run '^TestDesktopShowcaseScreenshots$') >/dev/null
    ls -lh "$dir"
}

run_frame() {
    echo "==> Ensuring official Apple Product Bezels are cached..."
    "$repo_root/scripts/screenshots/fetch-bezels.sh" "$out_dir"
    echo "==> Compositing official Apple hardware-framed studio cards..."
    node "$repo_root/scripts/screenshots/frame.mjs" "$out_dir"
}

case "$target" in
ios-sim) run_ios_sim ;;
ios-duo) run_ios_duo ;;
web) run_web ;;
desktop) run_desktop ;;
frame) run_frame ;;
all)
    run_web
    run_desktop
    run_ios_sim || echo "(skipped ios-sim: no local simulator runtime)"
    run_frame
    ;;
*)
    echo "usage: $0 [all|ios-sim|ios-duo|web|desktop|frame] [--out <dir>] [--device <udid>]" >&2
    exit 2
    ;;
esac

echo "Screenshots ready in $out_dir"
