#!/bin/sh
# Builds Orb's embedded iSH-ARM64 Linux kernel static libraries, freestanding PID-1 supervisor ELF,
# and pinned Alpine aarch64 fakefs rootfs tarball for iOS (simulator or device).
#   build-ish.sh <iphoneos|iphonesimulator> <out-dir>
set -eu

sdk=${1:?usage: build-ish.sh <iphoneos|iphonesimulator> <out-dir>}
out=${2:?usage: build-ish.sh <iphoneos|iphonesimulator> <out-dir>}

here=$(cd "$(dirname "$0")" && pwd)
ios_dir=$(cd "$here/.." && pwd)
build_root="$ios_dir/build"
ish_src="$build_root/ish-src"
host_build="$build_root/ish-host"
target_build="$build_root/ish-$sdk"

# Pinned revisions for reproducible builds.
ISH_REPO="https://github.com/dnakov/litter-ish.git"
ISH_COMMIT="c8e9dcb954963b0d9f359b3ad9da871f19b28652"
ALPINE_VERSION="3.21.3"
ALPINE_MAJOR="3.21"
ALPINE_URL="https://dl-cdn.alpinelinux.org/alpine/v${ALPINE_MAJOR}/releases/aarch64/alpine-minirootfs-${ALPINE_VERSION}-aarch64.tar.gz"
ALPINE_SHA256="ead8a4b37867bd19e7417dd078748e2312c0aea364403d96758d63ea8ff261ea"
ALPINE_PKGS="ca-certificates curl bash git jq"

export PATH="/opt/homebrew/opt/llvm/bin:/opt/homebrew/opt/lld/bin:/usr/local/opt/llvm/bin:/usr/local/opt/lld/bin:$PATH"
export PKG_CONFIG_PATH="/opt/homebrew/opt/libarchive/lib/pkgconfig:/usr/local/opt/libarchive/lib/pkgconfig:${PKG_CONFIG_PATH:-}"

mkdir -p "$build_root" "$out"

# 1. Fetch pinned iSH-ARM64 source tree if absent.
if [ ! -d "$ish_src/.git" ]; then
    git clone --depth 1 --recurse-submodules --shallow-submodules "$ISH_REPO" "$ish_src"
fi
if [ "$(git -C "$ish_src" rev-parse HEAD)" != "$ISH_COMMIT" ]; then
    git -C "$ish_src" fetch --depth 1 origin "$ISH_COMMIT"
    git -C "$ish_src" checkout -q "$ISH_COMMIT"
    git -C "$ish_src" submodule update --init --depth 1
fi

# 2. Build host fakefsify + ish tools (needed to convert Alpine tarball into iSH fakefs and pre-bake packages).
if [ ! -x "$host_build/tools/fakefsify" ] || [ ! -x "$host_build/ish" ]; then
    [ -f "$host_build/build.ninja" ] || meson setup "$host_build" "$ish_src" --buildtype=release --default-library=static
    ninja -C "$host_build" tools/fakefsify ish
fi

# 3. Cross-build iSH-ARM64 static libraries for target iOS SDK.
dev_dir=$(xcode-select -p)
sysroot=$(xcrun --sdk "$sdk" --show-sdk-path)
xctool="$dev_dir/Toolchains/XcodeDefault.xctoolchain/usr/bin"
case "$sdk" in
iphoneos)
    min_flag="-mios-version-min=18.0"
    triple="arm64-apple-ios18.0"
    ;;
iphonesimulator)
    min_flag="-mios-simulator-version-min=18.0"
    triple="arm64-apple-ios18.0-simulator"
    ;;
*)
    echo "unsupported sdk: $sdk" >&2
    exit 2
    ;;
esac

cross_ini="$build_root/cross-$sdk.ini"
cat >"$cross_ini" <<EOF
[constants]
sdk = '$sysroot'
xctool = '$xctool'
arch = '-arch'
cpu = 'arm64'
min = '$min_flag'

[binaries]
c     = [xctool + '/clang', '-isysroot', sdk, arch, cpu, min]
objc  = [xctool + '/clang', '-isysroot', sdk, arch, cpu, min]
ar    = xctool + '/ar'
strip = xctool + '/strip'

[built-in options]
c_link_args = ['-isysroot', sdk, '-arch', 'arm64', '$min_flag']

[project options]
apple_ui = true

[host_machine]
system = 'darwin'
cpu_family = 'aarch64'
cpu = 'aarch64'
endian = 'little'
EOF

if [ ! -f "$target_build/build.ninja" ]; then
    meson setup "$target_build" "$ish_src" --buildtype=release --default-library=static --cross-file "$cross_ini"
fi
ninja -C "$target_build" libish.a libish_emu.a libfakefs.a

# 4. Compile Orb's C FFI shim into liborb_ish.a for the target SDK.
"$xctool/clang" -target "$triple" -isysroot "$sysroot" -O2 -std=gnu11 -DGUEST_ARM64=1 -DAPPLE_UI=1 \
    -Wno-implicit-function-declaration \
    -I"$ish_src" -I"$target_build" -I"$here" \
    -c "$here/orb_ish.c" -o "$out/orb_ish.o"
"$xctool/ar" rcs "$out/liborb_ish.a" "$out/orb_ish.o"
cp "$target_build/libish.a" "$target_build/libish_emu.a" "$target_build/libfakefs.a" "$out/"

# 5. Cross-compile freestanding AArch64 Linux PID-1 supervisor ELF.
llvm_clang=$(command -v clang)
"$llvm_clang" -target aarch64-linux-gnu -fuse-ld=lld -nostdlib -static -O2 -ffreestanding -fno-stack-protector \
    -Wl,--build-id=none -Wl,-z,noexecstack \
    -o "$out/orb-supervisor" "$here/supervisor.c"

# 6. Prepare Alpine aarch64 fakefs tarball (cached by Alpine version + supervisor + package list digest).
sup_sha=$( (shasum -a 256 "$out/orb-supervisor"; printf '%s\n' "$ALPINE_PKGS") | shasum -a 256 | awk '{print substr($1,1,12)}')
rootfs_tgz="$build_root/alpine-rootfs-${ALPINE_VERSION}-${sup_sha}.tar.gz"
if [ ! -f "$rootfs_tgz" ]; then
    tarball="$build_root/alpine-minirootfs-${ALPINE_VERSION}-aarch64.tar.gz"
    if [ ! -f "$tarball" ]; then
        curl -fsSL -o "$tarball" "$ALPINE_URL"
    fi
    got_sha=$(shasum -a 256 "$tarball" | awk '{print $1}')
    if [ -n "$ALPINE_SHA256" ] && [ "$got_sha" != "$ALPINE_SHA256" ]; then
        echo "Alpine SHA-256 mismatch: got $got_sha, expected $ALPINE_SHA256" >&2
        exit 1
    fi
    fs_tmp=$(mktemp -d)
    trap 'rm -rf "$fs_tmp"' EXIT
    # Inject /sbin/orb-supervisor + basic profile into a modified tarball before fakefsify.
    stage="$fs_tmp/stage"
    mkdir -p "$stage"
    tar -xzf "$tarball" -C "$stage"
    mkdir -p "$stage/sbin" "$stage/workspace" "$stage/etc/profile.d" "$stage/root"
    cp "$out/orb-supervisor" "$stage/sbin/orb-supervisor"
    chmod 755 "$stage/sbin/orb-supervisor"
    printf 'nameserver 1.1.1.1\nnameserver 8.8.8.8\n' >"$stage/etc/resolv.conf"
    cat >"$stage/etc/profile.d/orb.sh" <<'EOF'
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
export HOME=/workspace
export TMPDIR=/tmp
export TERM=xterm-256color
export LANG=C.UTF-8
export SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt
export GIT_SSL_CAINFO=/etc/ssl/certs/ca-certificates.crt
EOF
    COPYFILE_DISABLE=1 tar -czf "$fs_tmp/staged.tar.gz" -C "$stage" .
    "$host_build/tools/fakefsify" "$fs_tmp/staged.tar.gz" "$fs_tmp/fs"
    # Pre-bake essential CLI tools + CA certs inside iSH so apk's installed DB and triggers are authentic.
    "$host_build/ish" -f "$fs_tmp/fs" /bin/sh -c "apk update && apk add --no-cache $ALPINE_PKGS"
    sqlite3 "$fs_tmp/fs/meta.db" "PRAGMA wal_checkpoint(TRUNCATE);" >/dev/null
    rm -f "$fs_tmp/fs/meta.db-shm" "$fs_tmp/fs/meta.db-wal"
    COPYFILE_DISABLE=1 tar -czf "$rootfs_tgz" -C "$fs_tmp" fs
fi
cp "$rootfs_tgz" "$out/alpine-rootfs.tar.gz"
echo "iSH ready in $out (supervisor $(wc -c <"$out/orb-supervisor" | tr -d ' ') bytes, rootfs $(du -h "$out/alpine-rootfs.tar.gz" | awk '{print $1}'))"
