#!/bin/bash
set -euo pipefail
revision=232c47109c6ff4ef4749a2d67859435d68e6d155
cache="$HOME/.cache/claudesaurus-skia"
space() {
  df -h "$HOME"
  [[ $(df -k "$HOME" | awk 'END {print $4}') -ge 6291456 ]] || exit 1
}
space
repo=$(cd "$(dirname "$0")/../../.." && pwd)
target="$cache/$revision"
link() {
  mkdir -p "$repo/.tmp"
  ln -sfn "$target" "$repo/.tmp/skia158"
}
if [[ -f "$target/.complete" ]]; then
  link
  exit 0
fi
mkdir -p "$cache"
build=$(mktemp -d "$cache/build-158.XXXXXXXX")
cd "$build"
git init -q
git fetch --depth=1 https://skia.googlesource.com/skia.git "$revision"
git checkout -q FETCH_HEAD
if [[ ! -x ../tools160/bin/ninja ]]; then
  python3 -m venv ../tools160
  ../tools160/bin/pip install ninja==1.13.2 jinja2==3.1.6 markupsafe==3.0.4
fi
export PATH="$cache/tools160/bin:$PATH"
python3 - <<'PY'
import runpy
deps = runpy.run_path('DEPS', {'Var': lambda key: ''})['deps']
names = """abseil-cpp egl-registry glslang jinja2 markupsafe opengl-registry
spirv-headers spirv-tools vulkan-headers vulkan-utility-libraries webgpu-headers
swiftshader dawn expat harfbuzz icu""".split()
deps = {k:v for k,v in deps.items() if k.split('/')[-1] in names}
deps['third_party/externals/dawn'] = 'https://dawn.googlesource.com/dawn.git@9d8c987511586369a104a619f137b6700e9b05e2'
open('DEPS158','w').write('deps = '+repr(deps))
PY
GIT_SYNC_DEPS_PATH="$PWD/DEPS158" GIT_SYNC_DEPS_SKIP_EMSDK=1 tools/git-sync-deps
space
# Skia invokes Ninja directly for Dawn. Run that target alone first.
sed -i '' '/print("with environment", env)/d' third_party/dawn/build_dawn.py
sed -i '' 's/build_cmd = \[ninja_exe, "-C"/build_cmd = ["nice", "-n", "19", ninja_exe, "-j", "4", "-C"/' third_party/dawn/build_dawn.py
# Chromium enables A8 gamma adjustment only on Android.
sed -i '' 's/defines = \[ "SK_GAMMA_APPLY_TO_A8" \]/defines = []/' BUILD.gn
mkdir -p out/Release
cat > out/Release/args.gn <<'GN'
is_debug = false
is_official_build = true
cc = "clang"
cxx = "clang++"
skia_enable_tools = false
skia_enable_ganesh = false
skia_enable_graphite = true
skia_use_dawn = true
dawn_enable_metal = true
skia_use_metal = false
skia_enable_pdf = false
skia_enable_svg = true
skia_use_system_icu = false
skia_use_system_harfbuzz = false
skia_use_system_expat = false
skia_use_zlib = false
skia_use_partition_alloc = false
skia_use_perfetto = false
skia_use_libjpeg_turbo_decode = false
skia_use_libjpeg_turbo_encode = false
skia_use_libwebp_decode = false
skia_use_libwebp_encode = false
skia_use_libpng_decode = false
skia_use_libpng_encode = false
skia_use_wuffs = false
# Chromium 158.0.8127.18 skia/config/SkUserConfig.h
extra_cflags = [
  "-DSK_R32_SHIFT=16", "-DSK_GAMMA_SRGB", "-DSK_GAMMA_CONTRAST=0.0",
  "-DSK_CANVAS_SAVE_RESTORE_PREALLOC_COUNT=16",
  "-DSK_SUPPORT_LEGACY_CONIC_CHOP", "-DSK_USE_PADDED_BLUR_UPSCALE",
  "-DSK_LEGACY_INITWITHPREV_LAYER_SIZING", "-DSK_AVOID_SLOW_RASTER_PIPELINE_BLURS",
  "-DSK_SUPPORT_LEGACY_RRECT_TRANSFORM", "-DSK_USE_SAFE_INSET_FOR_TEXTURE_SAMPLING",
  "-DSK_SUPPORT_LEGACY_GRAPHITE_RRECT_BLUR",
  "-DSK_DISABLE_GRAPHITE_NONINTEGRAL_VARYINGS_FLAT_INTERPOLATION",
  "-DSK_GRAPHITE_USE_LEGACY_RRECT_CLIP_SHADER", "-DSK_SUPPORT_LEGACY_ANISOTROPIC_MIPMAP_SCALE",
]
GN
bin/gn gen out/Release --fail-on-unused-args
time nice -n 19 ninja -j 4 -C out/Release libdawn_combined.a
space
time nice -n 19 ninja -j 4 -C out/Release skia skshaper skparagraph skunicode svg
space

# Export only the public headers and archives. Keep the GN settings alongside them.
mkdir -p "$target/out/Release"
cp out/Release/{args.gn,*.a} "$target/out/Release/"
for dir in include src third_party/externals/harfbuzz/src third_party/externals/icu/source/{common,i18n}/unicode modules/{skcms,skresources,skshaper,skunicode,skparagraph,svg} third_party/externals/dawn/include out/Release/gen/third_party/dawn/include; do
  mkdir -p "$target/$dir"
  rsync -a --include='*/' --include='*.h' --include='*.inc' --exclude='*' "$dir/" "$target/$dir/"
done
touch "$target/.complete"
link
cd "$cache"
rm -rf "$build"
space
du -sh "$target"
