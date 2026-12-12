#!/bin/bash
# Builds a Go program that uses the CEF page host into a macOS app bundle:
#
#   go/internal/page/cef/build.sh [NAME [PACKAGE]]     # default: page-demo ./cmd/page-demo
#
# gives go/internal/page/cef/out/NAME.app/Contents/MacOS/NAME, plus the CEF framework and the five
# helper apps CEF needs, laid out as cefclient's bundle is. Run the binary inside the bundle
# directly from a terminal; it never shows a window or a Dock icon.
#
# CEF comes from $CEF_ROOT, else third_party/ (a directory or a symlink to one, e.g. the
# bench-cef-off-screen worktree's bench/cef-osr/third_party), else it is downloaded there.
set -euo pipefail
cd "$(dirname "$0")"
HERE=$PWD
GOMOD=$(cd ../../.. && pwd)
NAME=${1:-page-demo}
PKG=${2:-./cmd/page-demo}

CEF_VERSION="158.0.7+g8900448+chromium-158.0.8127.108"
CEF_NAME="cef_binary_${CEF_VERSION}_macosarm64_minimal"
CEF_SHA1="065a3f6ef3b792f634a000043e66904435a40b9f"
CEF=${CEF_ROOT:-$HERE/third_party/$CEF_NAME}
JOBS=4 # the laptop overheats with more
NICE=(nice -n 19)

# 1. CEF binary distribution (~140 MB download, 400 MB unpacked).
if [ ! -d "$CEF" ]; then
  mkdir -p third_party/dl
  url="https://cef-builds.spotifycdn.com/${CEF_NAME//+/%2B}.tar.bz2"
  echo "downloading $url"
  curl -sSfL -o third_party/dl/cef.tar.bz2 "$url"
  echo "$CEF_SHA1  third_party/dl/cef.tar.bz2" | shasum -c -
  tar -xjf third_party/dl/cef.tar.bz2 -C third_party
  rm -rf third_party/dl
fi

# 2. libcef_dll_wrapper, CEF's C++ wrapper over its C API.
WRAPPER="$(dirname "$CEF")/build/libcef_dll_wrapper/libcef_dll_wrapper.a"
if [ ! -f "$WRAPPER" ]; then
  mkdir -p "$(dirname "$CEF")/build"
  (cd "$(dirname "$CEF")/build" &&
    cmake -G "Unix Makefiles" -DPROJECT_ARCH=arm64 -DCMAKE_BUILD_TYPE=Release "$CEF" >/dev/null &&
    "${NICE[@]}" make -j"$JOBS" libcef_dll_wrapper >/dev/null)
fi

CXXFLAGS=(-arch arm64 -mmacosx-version-min=13.0 -std=c++20 -O2 -fno-exceptions -fno-rtti
  -fobjc-arc -fvisibility=hidden -DNDEBUG -DCEF_USE_SANDBOX -Wall -Wno-unused-parameter -I"$CEF")

mkdir -p out/lib out/obj
cp "$WRAPPER" out/lib/

# 3. The shim the Go package links (cgo: -L${SRCDIR}/out/lib -lcefpshim -lcef_dll_wrapper).
if [ ! -f out/lib/libcefpshim.a ] || [ native/shim.mm -nt out/lib/libcefpshim.a ] ||
  [ native/shim.h -nt out/lib/libcefpshim.a ]; then
  "${NICE[@]}" clang++ "${CXXFLAGS[@]}" -c native/shim.mm -o out/obj/shim.o
  rm -f out/lib/libcefpshim.a
  ar rcs out/lib/libcefpshim.a out/obj/shim.o
fi

# 4. The helper executable (render-process end of the bridge).
if [ ! -f out/obj/helper ] || [ native/helper.mm -nt out/obj/helper ]; then
  "${NICE[@]}" clang++ "${CXXFLAGS[@]}" native/helper.mm out/lib/libcef_dll_wrapper.a \
    -framework Cocoa -o out/obj/helper
fi

# 5. The Go program. Go's build cache doesn't see the .a files change, so key the link on them.
libhash=$(cat out/lib/*.a | shasum | cut -c1-16)
(cd "$GOMOD" && CGO_ENABLED=1 "${NICE[@]}" go build -tags "${GO_TAGS:-cef}" -p "$JOBS" \
  -ldflags "-X github.com/backyardbit/claudesaurus/go/internal/page/cef.libHash=$libhash" \
  -o "$HERE/out/obj/$NAME" "$PKG")

# 6. The bundle.
APP="out/$NAME.app"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Frameworks"
cp "out/obj/$NAME" "$APP/Contents/MacOS/$NAME"
# A symlink keeps one copy of the 340 MB framework on disk; PACKAGING.md covers shipping.
ln -s "$CEF/Release/Chromium Embedded Framework.framework" "$APP/Contents/Frameworks/"

plist() { # id name executable
  cat <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleDevelopmentRegion</key><string>en</string>
  <key>CFBundleExecutable</key><string>$3</string>
  <key>CFBundleIdentifier</key><string>$1</string>
  <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
  <key>CFBundleName</key><string>$2</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>1.0</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>LSUIElement</key><true/>
  <key>LSBackgroundOnly</key><true/>
  <key>NSSupportsAutomaticGraphicsSwitching</key><true/>
</dict></plist>
EOF
}
plist "dev.claudesaurus.$NAME" "$NAME" "$NAME" >"$APP/Contents/Info.plist"

for variant in "" " (GPU)" " (Renderer)" " (Plugin)" " (Alerts)"; do
  helper="$NAME Helper$variant"
  suffix=$(echo "$variant" | tr -d ' ()' | tr 'A-Z' 'a-z')
  dir="$APP/Contents/Frameworks/$helper.app/Contents"
  mkdir -p "$dir/MacOS"
  cp out/obj/helper "$dir/MacOS/$helper"
  plist "dev.claudesaurus.$NAME.helper${suffix:+.$suffix}" "$helper" "$helper" >"$dir/Info.plist"
done

echo "$HERE/$APP/Contents/MacOS/$NAME"
