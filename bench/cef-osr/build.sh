#!/bin/bash
# Builds out/cefbench.app: the Go host (CEF browser process) plus the CEF
# framework and the helper app bundles CEF needs on macOS.
set -euo pipefail
cd "$(dirname "$0")"
HERE=$PWD

CEF_VERSION="158.0.7+g8900448+chromium-158.0.8127.108"
CEF_NAME="cef_binary_${CEF_VERSION}_macosarm64_minimal"
CEF_SHA1="065a3f6ef3b792f634a000043e66904435a40b9f"
CEF="$HERE/third_party/$CEF_NAME"

# 1. CEF binary distribution.
if [ ! -d "$CEF" ]; then
  mkdir -p third_party/dl
  url="https://cef-builds.spotifycdn.com/${CEF_NAME//+/%2B}.tar.bz2"
  echo "downloading $url"
  curl -sSfL -o third_party/dl/cef.tar.bz2 "$url"
  echo "$CEF_SHA1  third_party/dl/cef.tar.bz2" | shasum -c -
  tar -xjf third_party/dl/cef.tar.bz2 -C third_party
  rm -rf third_party/dl
fi

# 2. libcef_dll_wrapper (the C++ wrapper around CEF's C API).
WRAPPER="$HERE/third_party/build/libcef_dll_wrapper/libcef_dll_wrapper.a"
if [ ! -f "$WRAPPER" ]; then
  mkdir -p third_party/build
  (cd third_party/build &&
    cmake -G "Unix Makefiles" -DPROJECT_ARCH=arm64 -DCMAKE_BUILD_TYPE=Release "$CEF" >/dev/null &&
    make -j"$(sysctl -n hw.ncpu)" libcef_dll_wrapper >/dev/null)
fi

CXXFLAGS=(-arch arm64 -mmacosx-version-min=13.0 -std=c++20 -O2 -fno-exceptions -fno-rtti
  -fobjc-arc -fvisibility=hidden -DNDEBUG -DCEF_USE_SANDBOX -Wall -Wno-unused-parameter -I"$CEF")

mkdir -p out/lib out/obj
cp "$WRAPPER" out/lib/

# 3. The shim the Go host links (C API over CEF's C++ API).
clang++ "${CXXFLAGS[@]}" -c shim/shim.mm -o out/obj/shim.o
rm -f out/lib/libcefshim.a
ar rcs out/lib/libcefshim.a out/obj/shim.o

# 4. The Go host.
# Go's build cache does not see changes to out/lib/*.a, so key the link on them.
libhash=$(cat out/lib/*.a | shasum | cut -c1-16)
CGO_ENABLED=1 go build -ldflags "-X main.libHash=$libhash" -o out/obj/cefbench .

# 5. The helper executable.
clang++ "${CXXFLAGS[@]}" helper/helper.mm out/lib/libcef_dll_wrapper.a -framework Cocoa \
  -o out/obj/helper

# 6. The app bundle, laid out as cefclient's.
APP=out/cefbench.app
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Frameworks"
cp out/obj/cefbench "$APP/Contents/MacOS/cefbench"
# Symlink, not copy: keeps one copy of the ~300 MB framework on disk.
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
plist dev.claudesaurus.cefbench cefbench cefbench >"$APP/Contents/Info.plist"

for variant in "" " (GPU)" " (Renderer)" " (Plugin)" " (Alerts)"; do
  name="cefbench Helper$variant"
  suffix=$(echo "$variant" | tr -d ' ()' | tr 'A-Z' 'a-z')
  id="dev.claudesaurus.cefbench.helper${suffix:+.$suffix}"
  dir="$APP/Contents/Frameworks/$name.app/Contents"
  mkdir -p "$dir/MacOS"
  cp out/obj/helper "$dir/MacOS/$name"
  plist "$id" "$name" "$name" >"$dir/Info.plist"
done

echo "built $HERE/$APP"
