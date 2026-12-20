#!/bin/sh
# Builds Orb.app for iOS, with Xcode: the SwiftUI app (platforms/apple), the standalone orb core
# linked into it (cmd/orb as a static library, overlaid with platforms/ios/core/*.go), embedded
# iSH-ARM64 Linux + Alpine rootfs (platforms/ios/ish/), and the shared fonts and icon.
#   build.sh <version> [simulator|device]                           build/<sdk>/Orb.app
#   build.sh <version> dev <identity> <profile>                     signed build/iphoneos/Orb.app
#   build.sh <version> device <identity> <profile>                  signed build/Orb.ipa (App Store)
set -eu
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
res="$repo/platforms/desktop/assets"
version=$1 minimum=18.0
mode=${2:-simulator}
case $mode in
simulator) sdk=iphonesimulator triple=arm64-apple-ios$minimum-simulator platform=iPhoneSimulator ld_platform=ios-simulator ;;
device|dev) sdk=iphoneos triple=arm64-apple-ios$minimum platform=iPhoneOS ld_platform=ios ;;
*) echo "build.sh <version> [simulator|device|dev] [identity] [profile]" >&2 && exit 2 ;;
esac
out="$here/build/$sdk" app="$here/build/$sdk/Orb.app"
sysroot=$(xcrun --sdk $sdk --show-sdk-path)
sdkver=$(xcrun --sdk $sdk --show-sdk-version)
rm -rf "$app"
mkdir -p "$app"

# Optional embedded iSH-ARM64 Linux kernel + Alpine rootfs (enabled automatically when meson/ninja exist).
ish_tags="appshell"
ish_cflags=""
ish_ldflags=""
if [ "${ORB_IOS_NO_ISH:-0}" != "1" ]; then
	if command -v meson >/dev/null 2>&1 && command -v ninja >/dev/null 2>&1; then
		"$here/ish/build-ish.sh" "$sdk" "$out/ish"
		ish_tags="appshell ish"
		ish_cflags="-I$here/ish"
		ish_ldflags="-Xlinker $out/ish/liborb_ish.a -Xlinker $out/ish/libish.a -Xlinker $out/ish/libish_emu.a -Xlinker $out/ish/libfakefs.a -Xlinker -lsqlite3 -Xlinker -framework -Xlinker Foundation -Xlinker -framework -Xlinker UIKit"
	elif [ "${ORB_IOS_REQUIRE_ISH:-0}" = "1" ]; then
		echo "meson and ninja are required for embedded iSH (install via brew install meson ninja llvm lld)" >&2
		exit 1
	else
		echo "warning: meson/ninja not found; building iOS without embedded iSH Linux" >&2
	fi
fi

# The orb: cmd/orb with platforms/ios/core/*.go laid in, as a static library for the app to link.
cat >"$out/overlay.json" <<EOF
{"Replace":{
  "$repo/cmd/orb/ios_app.go":"$here/core/app.go",
  "$repo/cmd/orb/ios_ish.go":"$here/core/ish_ios.go",
  "$repo/cmd/orb/ios_ish_stub.go":"$here/core/ish_stub.go"
}}
EOF
(cd "$repo" && GOOS=ios GOARCH=arm64 CGO_ENABLED=1 \
	CGO_CFLAGS="$ish_cflags" \
	CC="$(xcrun --sdk $sdk -f clang) -target $triple -isysroot $sysroot" \
	go build -overlay "$out/overlay.json" -tags "$ish_tags" -trimpath -ldflags "-s -w -X main.version=$version" -buildmode=c-archive -o "$out/liborb.a" ./cmd/orb)

# Build SwiftUI app and link Go core + iSH static libraries.
# Explicitly stamp LC_BUILD_VERSION.sdk with the active Xcode iOS SDK version (e.g. 27.2):
# SwiftPM otherwise stamps the deployment target (18.0), which forces iOS 27 on iPhone Duo
# into legacy letterboxed 375x667 compatibility mode with black borders and disables fold APIs.
# shellcheck disable=SC2086
swift build -c release --package-path "$repo/platforms/apple" --product Orb --scratch-path "$out/swift" --triple $triple --sdk "$sysroot" \
	-Xlinker -platform_version -Xlinker "$ld_platform" -Xlinker "$minimum" -Xlinker "$sdkver" \
	-Xlinker "$out/liborb.a" $ish_ldflags \
	-Xlinker -framework -Xlinker CoreFoundation -Xlinker -framework -Xlinker Security -Xlinker -lresolv
cp "$out/swift/release/Orb" "$app/Orb"
cp "$res"/font/iosevka_*.ttf "$res"/font/orb_sans_*.ttf "$res/raw/iosevka_license.txt" "$here/PrivacyInfo.xcprivacy" "$app/"
if [ -f "$out/ish/alpine-rootfs.tar.gz" ]; then
	cp "$out/ish/alpine-rootfs.tar.gz" "$app/alpine-rootfs.tar.gz"
fi

# The icon, opaque and full bleed: iOS rounds it.
# Emit both iPhone (120x120) and iPad (152x152) AppIcon PNGs + Assets.car so App Store validation
# (ITMS-90022 / ITMS-90023) passes for UIDeviceFamily [1, 2].
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/Assets.xcassets/AppIcon.appiconset"
"$repo/platforms/apple/icon.sh" "$tmp/Assets.xcassets/AppIcon.appiconset/icon-1024.png" 0
sips -z 120 120 "$tmp/Assets.xcassets/AppIcon.appiconset/icon-1024.png" --out "$tmp/Assets.xcassets/AppIcon.appiconset/icon-120.png" >/dev/null
sips -z 180 180 "$tmp/Assets.xcassets/AppIcon.appiconset/icon-1024.png" --out "$tmp/Assets.xcassets/AppIcon.appiconset/icon-180.png" >/dev/null
sips -z 152 152 "$tmp/Assets.xcassets/AppIcon.appiconset/icon-1024.png" --out "$tmp/Assets.xcassets/AppIcon.appiconset/icon-152.png" >/dev/null
sips -z 167 167 "$tmp/Assets.xcassets/AppIcon.appiconset/icon-1024.png" --out "$tmp/Assets.xcassets/AppIcon.appiconset/icon-167.png" >/dev/null
cat >"$tmp/Assets.xcassets/AppIcon.appiconset/Contents.json" <<'ICONJSON'
{
  "images": [
    {"filename":"icon-120.png","idiom":"iphone","scale":"2x","size":"60x60"},
    {"filename":"icon-180.png","idiom":"iphone","scale":"3x","size":"60x60"},
    {"filename":"icon-152.png","idiom":"ipad","scale":"2x","size":"76x76"},
    {"filename":"icon-167.png","idiom":"ipad","scale":"2x","size":"83.5x83.5"},
    {"filename":"icon-1024.png","idiom":"ios-marketing","scale":"1x","size":"1024x1024"}
  ],
  "info": {"author":"xcode","version":1}
}
ICONJSON
xcrun actool "$tmp/Assets.xcassets" --compile "$app" --platform $sdk --minimum-deployment-target $minimum --app-icon AppIcon \
	--target-device iphone --target-device ipad --output-partial-info-plist "$tmp/icon.plist" >/dev/null

# Store builds carry the toolchain they were built with, as Xcode records it.
xcode=$(xcodebuild -version)
short=${version%%-*}
cat >"$app/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleIdentifier</key><string>tech.ordalie.orb</string>
	<key>CFBundleName</key><string>Orb</string>
	<key>CFBundleDisplayName</key><string>Orb</string>
	<key>CFBundleExecutable</key><string>Orb</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>$short</string>
	<key>CFBundleVersion</key><string>$(date -u +%Y%m%d.%H%M%S)</string>
	<key>CFBundleSupportedPlatforms</key><array><string>$platform</string></array>
	<key>CFBundleDevelopmentRegion</key><string>en</string>
	<key>MinimumOSVersion</key><string>$minimum</string>
	<key>UIDeviceFamily</key><array><integer>1</integer><integer>2</integer></array>
	<key>UIRequiredDeviceCapabilities</key><array><string>arm64</string></array>
	<key>UILaunchScreen</key><dict/>
	<key>UIFileSharingEnabled</key><true/>
	<key>LSSupportsOpeningDocumentsInPlace</key><true/>
	<key>UISupportedInterfaceOrientations</key><array>
		<string>UIInterfaceOrientationPortrait</string>
		<string>UIInterfaceOrientationLandscapeLeft</string>
		<string>UIInterfaceOrientationLandscapeRight</string>
	</array>
	<key>UISupportedInterfaceOrientations~ipad</key><array>
		<string>UIInterfaceOrientationPortrait</string>
		<string>UIInterfaceOrientationPortraitUpsideDown</string>
		<string>UIInterfaceOrientationLandscapeLeft</string>
		<string>UIInterfaceOrientationLandscapeRight</string>
	</array>
	<key>UIAppFonts</key><array>
		<string>iosevka_regular.ttf</string><string>iosevka_medium.ttf</string>
		<string>iosevka_semibold.ttf</string><string>iosevka_bold.ttf</string>
	</array>
	<key>CFBundleURLTypes</key><array><dict><key>CFBundleURLName</key><string>tech.ordalie.orb.pair</string><key>CFBundleURLSchemes</key><array><string>orb-mitosis</string></array></dict></array>
	<key>NSCameraUsageDescription</key><string>Orb reads the pairing code another of your devices shows.</string>
	<key>NSPhotoLibraryUsageDescription</key><string>Orb attaches photos you pick to your conversation.</string>
	<key>NSLocalNetworkUsageDescription</key><string>Orb reaches your paired devices directly when they are on this network.</string>
	<key>ITSAppUsesNonExemptEncryption</key><false/>
	<key>LSApplicationCategoryType</key><string>public.app-category.developer-tools</string>
	<key>DTPlatformName</key><string>$sdk</string>
	<key>DTPlatformVersion</key><string>$(xcrun --sdk $sdk --show-sdk-version)</string>
	<key>DTPlatformBuild</key><string>$(xcrun --sdk $sdk --show-sdk-build-version)</string>
	<key>DTSDKName</key><string>$sdk$(xcrun --sdk $sdk --show-sdk-version)</string>
	<key>DTSDKBuild</key><string>$(xcrun --sdk $sdk --show-sdk-build-version)</string>
	<key>DTXcode</key><string>$(echo "$xcode" | awk 'NR == 1 { split($2, v, "."); printf "%d%d%d%d", v[1] / 10, v[1] % 10, v[2], v[3] }')</string>
	<key>DTXcodeBuild</key><string>$(echo "$xcode" | awk 'NR == 2 { print $3 }')</string>
	<key>DTCompiler</key><string>com.apple.compilers.llvm.clang.1_0</string>
	<key>BuildMachineOSBuild</key><string>$(sw_vers -buildVersion)</string>
</dict>
</plist>
EOF
/usr/libexec/PlistBuddy -c "Merge $tmp/icon.plist" "$app/Info.plist" >/dev/null
plutil -lint "$app/Info.plist" >/dev/null
if [ $sdk = iphonesimulator ]; then
	codesign --force --sign - --timestamp=none "$app"
elif [ $# -eq 4 ]; then
	# Extract entitlements from the provisioning profile; expand wildcard application-identifier to bundle id.
	cp "$4" "$app/embedded.mobileprovision"
	security cms -D -i "$4" | plutil -extract Entitlements xml1 -o "$tmp/entitlements.plist" -
	app_id=$(/usr/libexec/PlistBuddy -c "Print :application-identifier" "$tmp/entitlements.plist")
	case "$app_id" in
	*".*")
		team_prefix=${app_id%.\*}
		/usr/libexec/PlistBuddy -c "Set :application-identifier ${team_prefix}.tech.ordalie.orb" "$tmp/entitlements.plist"
		;;
	esac
	codesign --force --sign "$3" --entitlements "$tmp/entitlements.plist" "$app"
	if [ "$mode" = "device" ]; then
		mkdir "$tmp/Payload"
		cp -R "$app" "$tmp/Payload/"
		rm -f "$here/build/Orb.ipa"
		(cd "$tmp" && zip -qry "$here/build/Orb.ipa" Payload)
		app="$here/build/Orb.ipa"
	fi
fi
echo "$app"
