# Pixel comparison on Apple Silicon

From the repository root, with Skia m144 in `~/.cache/claudesaurus-skia/m144` and the
golden suite's full Chromium installed, run

```sh
pnpm install --frozen-lockfile
tools=$(mktemp -d)
out=$(mktemp -d)
npm install --prefix "$tools" --no-audit --no-fund playwright-core@1.66.0 wawoff2@2.0.1
NODE_PATH="$tools/node_modules" node go/cmd/text-spike/capture.mjs "$out"
sh go/cmd/text-spike/run.sh "$out"
```

Capture saves self-contained HTML, reference PNGs, fixture inputs and decompressed
font data. Only the comparator reads the reference pixels. The command saves
`*-go.png`, prints differing pixel counts and maximum absolute 8-bit channel
differences, and exits nonzero for any mismatch. Row bands cover the entire
1600 × 1200 image, including both visual lines in the wrap case.

## Scope

Chromium 160.0.8195.19 and m144 matched for all nine fixtures on light and dark
backgrounds at both CSS zoom values. The shim uses CoreText through Skia and
HarfBuzz with Skia advances. The Go layout handles plain space-separated Latin
paragraphs, explicit styled runs and explicit emoji fallback on one line.
It assumes positive dimensions, a fixed line height and opaque grayscale
backgrounds. Production use needs itemization, fallback, general line breaking,
bidirectional layout and caching. This benchmark favors isolation over speed.

## Details to preserve

- Multiply CSS zoom by two **before** applying Blink's font cache precision
  (floor to hundredths), 1/64 layout units, integer font metrics and floored
  half-leading. Snap each line top separately. Keep fractional glyph origins.
- Match the app's antialiased style with grayscale masks, no hinting, subpixel
  positions, linear metrics, no embedded bitmaps and real variable weight or
  italic faces. The emoji run uses Apple Color Emoji.
- Chromium's macOS Skia build uses zero contrast and sRGB. For the CPU mask
  pass we explicitly request neutral coverage (zero contrast, gamma one)
  and blend in encoded byte space. This is an equivalent path for this sample.
  A black-on-white control matched even when direct Metal color drawing was
  off by one. With mask coverage 11, foreground 34 and background 255,
  direct m144 Metal gave 246 and Chromium gave 245, the nearest integer to
  (34 × 11 + 255 × 244) / 255. Round once per glyph. Flattening coverage
  into one run mask left one changed pixel in each fractional body sample.
