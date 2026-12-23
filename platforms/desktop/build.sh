#!/bin/sh
# Builds Orb for the desktop with MyGo: this app, the orb it runs (built from this checkout for each
# platform), the font licence and the mark on its icon. On macOS the app is
# signed with the certificate ORB_SIGN_IDENTITY names, and put in a disk image. Without one it is
# signed ad hoc, and macOS asks again for every access the user gave the last build. It is not signed
# for the hardened runtime, which would keep the programs agents run from other apps and the microphone.
#   build.sh <version> [platforms]   dist/<os>-<arch>/…; platforms as `mygo build -platform` takes
#                                    them, comma separated (default: this machine's)
set -eu
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
version=$1 platforms=${2:-$(go env GOOS)/$(go env GOARCH)}

# The orb each app runs sits in its platform's resources (bin/), where
# the app looks first.
rm -rf "$here/resources"
for p in $(echo "$platforms" | tr , ' '); do
	os=${p%/*} arch=${p#*/} exe=
	[ "$os" = windows ] && exe=.exe
	[ "$arch" = universal ] && { echo "build.sh: one platform per architecture (darwin/arm64, darwin/amd64)" >&2; exit 2; }
	(cd "$repo" && CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" \
		-o "$here/resources/$os-$arch/bin/orb$exe" ./cmd/orb)
done
"$repo/platforms/apple/icon.sh" "$here/icon.png" 100

# The version and the certificate are mygo.json's while the build runs.
cp "$here/mygo.json" "$here/mygo.json.orig"
trap 'mv "$here/mygo.json.orig" "$here/mygo.json"' EXIT
sign=
[ -z "${ORB_SIGN_IDENTITY:-}" ] || sign='"signCommand": "codesign --force --sign \\"$ORB_SIGN_IDENTITY\\" %1/Contents/Resources/libghostty-vt.dylib %1/Contents/Resources/bin/orb %1", '
sed -e "s/\"version\": \"[^\"]*\"/\"version\": \"$version\"/" -e "s|\"macos\": { |&$sign|" "$here/mygo.json.orig" >"$here/mygo.json"
cd "$here" && go tool mygo build -platform "$platforms"
