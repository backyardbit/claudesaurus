#include "shim.h"

#include <map>
#include <mutex>
#include <memory>
#include <string>
#include <vector>

#include "include/core/SkCanvas.h"
#include "include/core/SkImage.h"
#include "include/core/SkColorSpace.h"
#include "include/core/SkData.h"
#include "include/core/SkFont.h"
#include "include/core/SkFontArguments.h"
#include "include/core/SkFontMetrics.h"
#include "include/core/SkFontMgr.h"
#include "include/core/SkBlurTypes.h"
#include "include/core/SkMaskFilter.h"
#include "include/core/SkPaint.h"
#include "include/core/SkPath.h"
#include "include/core/SkPathMeasure.h"
#include "include/core/SkPathEffect.h"
#include "include/core/SkRRect.h"
#include "include/core/SkStream.h"
#include "include/core/SkShader.h"
#include "include/core/SkSurface.h"
#include "include/core/SkTextBlob.h"
#include "include/core/SkTypeface.h"
#include "include/effects/SkDashPathEffect.h"
#ifdef SK_GRAPHITE
#include "include/effects/SkGradient.h"
#include "../../skia/graphite.h"
#include "include/gpu/graphite/Image.h"
#else
#include "include/effects/SkGradientShader.h"
#include "include/gpu/ganesh/GrDirectContext.h"
#include "include/gpu/ganesh/SkSurfaceGanesh.h"
#include "include/gpu/ganesh/mtl/GrMtlBackendContext.h"
#include "include/gpu/ganesh/mtl/GrMtlDirectContext.h"
#endif
#include "include/ports/SkFontMgr_mac_ct.h"
#include "include/utils/SkParsePath.h"
#include "include/utils/SkPaintFilterCanvas.h"
#include "modules/skshaper/include/SkShaper.h"
#include "modules/skshaper/include/SkShaper_harfbuzz.h"
#include "modules/skshaper/include/SkShaper_skunicode.h"
#include "modules/skunicode/include/SkUnicode_icu.h"
#include "modules/svg/include/SkSVGDOM.h"

struct nui_surface {
#ifdef SK_GRAPHITE
  graphite::Context* gpu = nullptr;
  graphite::Recorder* recorder;
#else
  sk_sp<GrDirectContext> gpu;
#endif
  sk_sp<SkSurface> surface;
  SkCanvas* canvas;
  int width, height;
};

#ifndef SK_GRAPHITE
extern "C" int nui_metal_device(const void** device, const void** queue);

static sk_sp<GrDirectContext> metal_context() {
  static sk_sp<GrDirectContext> ctx = [] {
    const void* device = nullptr;
    const void* queue = nullptr;
    if (!nui_metal_device(&device, &queue)) return sk_sp<GrDirectContext>();
    GrMtlBackendContext backend;
    backend.fDevice.retain(device);
    backend.fQueue.retain(queue);
    return GrDirectContexts::MakeMetal(backend);
  }();
  return ctx;
}

#endif
extern "C" nui_surface* nui_surface_new(int width, int height, int backend) {
  auto info = SkImageInfo::Make(width, height, kRGBA_8888_SkColorType, kPremul_SkAlphaType,
                                SkColorSpace::MakeSRGB());
  auto* s = new nui_surface();
  s->width = width;
  s->height = height;
  if (backend == 1) {
#ifdef SK_GRAPHITE
    static auto context = make_context();
    if (!context) { delete s; return nullptr; }
    s->gpu = context.get();
    graphite::RecorderOptions recorderOptions;
    recorderOptions.fGpuBudgetInBytes = 256 << 20;
    static auto recorder = context->makeRecorder(recorderOptions);
    s->recorder = recorder.get();
    SkSurfaceProps props(0, kUnknown_SkPixelGeometry);
    s->surface = SkSurfaces::RenderTarget(s->recorder, info.makeColorType(kBGRA_8888_SkColorType),
                                          skgpu::Mipmapped::kNo, &props);
#else
    s->gpu = metal_context();
    if (!s->gpu) { delete s; return nullptr; }
    s->surface = SkSurfaces::RenderTarget(s->gpu.get(), skgpu::Budgeted::kNo, info, 0,
                                          kTopLeft_GrSurfaceOrigin, nullptr);
#endif
  } else {
    s->surface = SkSurfaces::Raster(info);
  }
  if (!s->surface) { delete s; return nullptr; }
  s->canvas = s->surface->getCanvas();
  return s;
}

extern "C" void nui_surface_free(nui_surface* s) { delete s; }

extern "C" int nui_surface_read(nui_surface* s, void* rgba, int first, int rows, int bgra) {
  auto info = SkImageInfo::Make(s->width, s->height, bgra ? kBGRA_8888_SkColorType : kRGBA_8888_SkColorType, kUnpremul_SkAlphaType,
                                SkColorSpace::MakeSRGB());
#ifdef SK_GRAPHITE
  if (s->gpu) return read_graphite(s->gpu, s->recorder, s->surface.get(), info, rgba, first, rows);
#else
  if (s->gpu) s->gpu->flushAndSubmit(GrSyncCpu::kYes);
#endif
  return s->surface->readPixels(info.makeWH(s->width, rows), rgba, s->width * 4, 0, first) ? 1 : 0;
}

static SkColor4f color(const float c[4]) { return {c[0], c[1], c[2], c[3]}; }
static SkRect rect(const float r[4]) { return SkRect::MakeXYWH(r[0], r[1], r[2], r[3]); }
static SkRRect rrect(const float r[4], const float radii[8]) {
  SkVector v[4] = {{radii[0], radii[1]}, {radii[2], radii[3]}, {radii[4], radii[5]}, {radii[6], radii[7]}};
  SkRRect rr;
  rr.setRectRadii(rect(r), v);
  return rr;
}
// Ganesh sends a paint's colour as an 8-bit premultiplied vertex attribute, which rounds
// translucent colours before blending; Graphite (what Chromium uses) keeps them float. A colour
// shader makes Ganesh take the colour as a float uniform too.
static int g_float_colors = 0;
extern "C" void nui_set_float_colors(int on) { g_float_colors = on; }
static SkPaint fill_paint(const float c[4], int aa) {
  SkPaint p(color(c));
  if (g_float_colors && c[3] < 1) p.setShader(SkShaders::Color(color(c), nullptr));
  p.setAntiAlias(aa != 0);
  return p;
}

extern "C" void nui_clear(nui_surface* s, const float c[4]) { s->canvas->clear(color(c)); }
extern "C" void nui_save(nui_surface* s) { s->canvas->save(); }
extern "C" void nui_restore(nui_surface* s) { s->canvas->restore(); }
extern "C" void nui_save_layer_alpha(nui_surface* s, float alpha) { s->canvas->saveLayerAlphaf(nullptr, alpha); }
extern "C" void nui_concat(nui_surface* s, const float m[6]) {
  s->canvas->concat(SkMatrix::MakeAll(m[0], m[2], m[4], m[1], m[3], m[5], 0, 0, 1));
}
extern "C" void nui_clip_rect(nui_surface* s, const float r[4], int aa) {
  s->canvas->clipRect(rect(r), aa != 0);
}
extern "C" void nui_clip_rrect(nui_surface* s, const float r[4], const float radii[8], int aa, int difference) {
  s->canvas->clipRRect(rrect(r, radii), difference ? SkClipOp::kDifference : SkClipOp::kIntersect, aa != 0);
}
extern "C" void nui_fill_rrect(nui_surface* s, const float r[4], const float radii[8], const float c[4], int aa) {
  s->canvas->drawRRect(rrect(r, radii), fill_paint(c, aa));
}
// Blink keeps the fractional channel values of a CSS gradient through dithering.
extern "C" void nui_step_gradient(nui_surface* s, const float r[4], const float a[4],
                                    const float b[4], float cut) {
  const SkPoint pts[] = {{r[0], r[1]}, {r[0] + r[2], r[1]}};
  const SkColor4f colors[] = {color(a), color(a), color(b), color(b)};
  const float stops[] = {0, cut, cut, 1};
  SkPaint paint;
  paint.setDither(true);
#ifdef SK_GRAPHITE
  SkGradient gradient({colors, stops, SkTileMode::kClamp}, {});
  paint.setShader(SkShaders::LinearGradient(pts, gradient));
#else
  paint.setShader(SkGradientShader::MakeLinear(pts, colors, nullptr, stops, 4, SkTileMode::kClamp));
#endif
  s->canvas->drawRect(rect(r), paint);
}
extern "C" void nui_fill_drrect(nui_surface* s, const float o[4], const float orad[8], const float i[4],
                                const float irad[8], const float c[4], int aa) {
  s->canvas->drawDRRect(rrect(o, orad), rrect(i, irad), fill_paint(c, aa));
}
extern "C" void nui_blur_rrect(nui_surface* s, const float r[4], const float radii[8], const float c[4], float sigma) {
  SkPaint p = fill_paint(c, 1);
  if (sigma > 0) p.setMaskFilter(SkMaskFilter::MakeBlur(kNormal_SkBlurStyle, sigma));
  s->canvas->drawRRect(rrect(r, radii), p);
}

static void stroke_setup(SkPaint& p, float width, int cap, int join, float miter, const float* dash, int n, float phase) {
  p.setStyle(SkPaint::kStroke_Style);
  p.setStrokeWidth(width);
  p.setStrokeCap(cap == 1 ? SkPaint::kRound_Cap : cap == 2 ? SkPaint::kSquare_Cap : SkPaint::kButt_Cap);
  p.setStrokeJoin(join == 1 ? SkPaint::kRound_Join : join == 2 ? SkPaint::kBevel_Join : SkPaint::kMiter_Join);
  p.setStrokeMiter(miter);
  if (n > 0) p.setPathEffect(SkDashPathEffect::Make(SkSpan<const SkScalar>(dash, n), phase));
}

extern "C" void nui_clip_path(nui_surface* s, const char* d) {
  if (auto path = SkParsePath::FromSVGString(d)) s->canvas->clipPath(*path, true);
}

extern "C" void nui_path(nui_surface* s, const char* d, const float fill[4], const float stroke[4], float width,
                         int cap, int join, float miter, const float* dash, int n, float phase, int aa) {
  auto path = SkParsePath::FromSVGString(d);
  if (!path) return;
  if (fill && fill[3] > 0) s->canvas->drawPath(*path, fill_paint(fill, aa));
  if (stroke && width > 0 && stroke[3] > 0) {
    SkPaint p = fill_paint(stroke, aa);
    stroke_setup(p, width, cap, join, miter, dash, n, phase);
    s->canvas->drawPath(*path, p);
  }
}

extern "C" float nui_circle_length(float cx, float cy, float radius) {
  return SkPathMeasure(SkPath::Circle(cx, cy, radius), false).getLength();
}

extern "C" void nui_oval(nui_surface* s, float cx, float cy, float rx, float ry, const float fill[4],
                         const float stroke[4], float width, int cap, const float* dash, int n, int aa) {
  SkRect r = SkRect::MakeLTRB(cx - rx, cy - ry, cx + rx, cy + ry);
  if (fill && fill[3] > 0) s->canvas->drawOval(r, fill_paint(fill, aa));
  if (stroke && width > 0 && stroke[3] > 0) {
    SkPaint p = fill_paint(stroke, aa);
    stroke_setup(p, width, cap, 0, 4, dash, n, 0);
    s->canvas->drawOval(r, p);
  }
}

static sk_sp<SkFontMgr> font_mgr() {
  static sk_sp<SkFontMgr> mgr = SkFontMgr_New_CoreText(nullptr);
  return mgr;
}

extern "C" void nui_bitmap(nui_surface* s, const void* rgba, int width, int height, int stride,
                           const float r[4]) {
  auto info = SkImageInfo::Make(width, height, kRGBA_8888_SkColorType, kUnpremul_SkAlphaType);
  auto image = SkImages::RasterFromPixmapCopy(SkPixmap(info, rgba, stride));
#ifdef SK_GRAPHITE
  if (s->gpu && image) image = SkImages::TextureFromImage(s->recorder, image.get());
#endif
  if (image) s->canvas->drawImageRect(image, rect(r), SkSamplingOptions(SkFilterMode::kLinear), nullptr);
}

extern "C" int nui_svg(nui_surface* s, const char* svg, size_t len, const float r[4]) {
  SkMemoryStream stream(svg, len, false);
  auto dom = SkSVGDOM::Builder().setFontManager(font_mgr()).make(stream);
  if (!dom) return 0;
  s->canvas->save();
  s->canvas->translate(r[0], r[1]);
  dom->setContainerSize(SkSize::Make(r[2], r[3]));
#ifdef SK_GRAPHITE
  // Blink dithers SVG gradients when painting into an 8-bit target.
  class SVGCanvas final : public SkPaintFilterCanvas {
   public:
    using SkPaintFilterCanvas::SkPaintFilterCanvas;
    bool onFilter(SkPaint& paint) const override {
      if (paint.getShader()) paint.setDither(true);
      return true;
    }
  };
  SVGCanvas canvas(s->canvas);
  dom->render(&canvas);
#else
  dom->render(s->canvas);
#endif
  s->canvas->restore();
  return 1;
}

static std::mutex font_lock;
static std::vector<sk_sp<SkTypeface>> g_fonts;
static std::map<std::pair<int, float>, sk_sp<SkTypeface>> g_instances;

extern "C" int nui_font_load(const void* data, size_t len) {
  auto tf = font_mgr()->makeFromData(SkData::MakeWithCopy(data, len));
  if (!tf) return -1;
  std::lock_guard guard(font_lock);
  g_fonts.push_back(tf);
  return (int)g_fonts.size() - 1;
}

extern "C" int nui_font_axes(int font, char* out, int cap) {
  std::lock_guard guard(font_lock);
  auto tf = g_fonts[font];
  int n = tf->getVariationDesignParameters({});
  if (n <= 0) return 0;
  std::vector<SkFontParameters::Variation::Axis> axes(n);
  tf->getVariationDesignParameters(SkSpan(axes.data(), n));
  std::string s;
  for (auto& a : axes) {
    char buf[96];
    snprintf(buf, sizeof buf, "%c%c%c%c %g..%g def %g; ", (char)(a.tag >> 24), (char)(a.tag >> 16),
             (char)(a.tag >> 8), (char)a.tag, a.min, a.max, a.def);
    s += buf;
  }
  snprintf(out, cap, "%s", s.c_str());
  return n;
}

static sk_sp<SkTypeface> instance(int font, float wght) {
  std::lock_guard guard(font_lock);
  auto key = std::make_pair(font, wght);
  auto it = g_instances.find(key);
  if (it != g_instances.end()) return it->second;
  SkFontArguments::VariationPosition::Coordinate coord = {SkSetFourByteTag('w', 'g', 'h', 't'), wght};
  SkFontArguments args;
  args.setVariationDesignPosition({&coord, 1});
  auto tf = g_fonts[font]->makeClone(args);
  g_instances[key] = tf;
  return tf;
}

static SkFont make_font(int font, float size, float wght, int edging, int subpixel, int hinting) {
  SkFont f(instance(font, wght), size);
  f.setEdging(edging == 0 ? SkFont::Edging::kAlias
                          : edging == 2 ? SkFont::Edging::kSubpixelAntiAlias : SkFont::Edging::kAntiAlias);
  f.setSubpixel(subpixel != 0);
  f.setHinting((SkFontHinting)hinting);
  return f;
}

extern "C" void nui_font_metrics(int font, float size, float wght, nui_metrics* out) {
  SkFont f = make_font(font, size, wght, 1, 1, 0);
  SkFontMetrics m;
  f.getMetrics(&m);
  out->ascent = -m.fAscent;
  out->descent = m.fDescent;
  out->line_gap = m.fLeading;
  out->x_height = m.fXHeight;
  out->cap_height = m.fCapHeight;
}

namespace {
struct Collect : SkShaper::RunHandler {
  std::vector<SkGlyphID> glyphs;
  std::vector<SkPoint> positions;
  SkPoint advance = {0, 0};
  std::vector<SkFont> fonts;
  std::vector<SkGlyphID> run_glyphs;
  std::vector<SkPoint> run_positions;
  void beginLine() override {}
  void runInfo(const RunInfo&) override {}
  void commitRunInfo() override {}
  Buffer runBuffer(const RunInfo& info) override {
    fonts.insert(fonts.end(), info.glyphCount, info.fFont);
    run_glyphs.assign(info.glyphCount, 0);
    run_positions.assign(info.glyphCount, {0, 0});
    return {run_glyphs.data(), run_positions.data(), nullptr, nullptr, advance};
  }
  void commitRunBuffer(const RunInfo& info) override {
    glyphs.insert(glyphs.end(), run_glyphs.begin(), run_glyphs.end());
    positions.insert(positions.end(), run_positions.begin(), run_positions.end());
    advance.fX += info.fAdvance.fX;
  }
  void commitLine() override {}
};

std::vector<SkShaper::Feature> parse_features(const char* features, size_t len) {
  std::vector<SkShaper::Feature> out;
  if (!features) return out;
  std::string s(features);
  size_t start = 0;
  while (start < s.size()) {
    size_t end = s.find(',', start);
    if (end == std::string::npos) end = s.size();
    std::string tag = s.substr(start, end - start);
    uint32_t value = 1;
    if (!tag.empty() && tag[0] == '-') { value = 0; tag = tag.substr(1); }
    if (tag.size() == 4)
      out.push_back({SkSetFourByteTag(tag[0], tag[1], tag[2], tag[3]), value, 0, len});
    start = end + 1;
  }
  return out;
}

Collect shape(const SkFont& font, const char* utf8, size_t len, const char* features) {
  static thread_local auto unicode = SkUnicodes::ICU::Make();
  static thread_local auto shaper = SkShapers::HB::ShapeThenWrap(unicode, font_mgr());
  Collect c;
  if (!len) return c;
  SkFont base = font;
  if (features && std::string(features).find("italic") != std::string::npos)
    base.setSkewX(-0.25f);
  auto fonts = SkShaper::MakeFontMgrRunIterator(utf8, len, base, font_mgr());
  auto bidi = SkShapers::unicode::BidiRunIterator(unicode, utf8, len, 0);
  auto script = SkShapers::HB::ScriptRunIterator(utf8, len);
  SkShaper::TrivialLanguageRunIterator lang("en-US", len);
  auto feats = parse_features(features, len);
  shaper->shape(utf8, len, *fonts, *bidi, *script, lang, feats.data(), feats.size(), 1e9f, &c);
  return c;
}
}  // namespace

extern "C" float nui_text_width(int font, float size, float wght, const char* utf8, size_t len, const char* features) {
  return shape(make_font(font, size, wght, 1, 1, 0), utf8, len, features).advance.fX;
}

extern "C" void nui_text(nui_surface* s, int font, float size, float wght, const char* utf8, size_t len,
                         const char* features, float x, float baseline, const float c[4], int edging,
                         int subpixel, int hinting, float letter_spacing) {
  SkFont f = make_font(font, size, wght, edging, subpixel, hinting);
  f.setLinearMetrics(true);
  f.setEmbeddedBitmaps(false);
  Collect run = shape(f, utf8, len, features);
  if (run.glyphs.empty()) return;
  SkTextBlobBuilder builder;

  for (size_t i = 0; i < run.glyphs.size(); i++) {
    const auto& buf = builder.allocRunPos(run.fonts[i], 1);
    buf.glyphs[0] = run.glyphs[i];
    buf.points()[0] = run.positions[i];
    buf.points()[0].fX += letter_spacing * i;
  }
  SkPaint p(color(c));
  p.setAntiAlias(true);
  s->canvas->drawTextBlob(builder.make(), x, baseline, p);
}

extern "C" int nui_surface_write(nui_surface* s, const void* rgba) {
  auto info = SkImageInfo::Make(s->width, s->height, kRGBA_8888_SkColorType, kUnpremul_SkAlphaType,
                                SkColorSpace::MakeSRGB());
  s->surface->writePixels(SkPixmap(info, rgba, s->width * 4), 0, 0);
  return 1;
}

// Text as Chromium's macOS GPU raster gives it (the text spike's method, go/cmd/text-spike):
// grayscale coverage masks with no hinting, subpixel positions, linear metrics and neutral
// contrast/gamma, each glyph blended on its own into opaque 8-bit pixels, rounding once.
extern "C" void nui_text_blend(unsigned char* pixels, int w, int h, int font, float size, float wght,
                               const char* utf8, size_t len, const char* features, float x, float y,
                               const float c[4], float letter_spacing, int left, int top, int right, int bottom) {
  SkFont f = make_font(font, size, wght, 1, 1, 0);
  f.setLinearMetrics(true);
  f.setEmbeddedBitmaps(false);
  Collect run = shape(f, utf8, len, features);
  SkSurfaceProps props(0, kUnknown_SkPixelGeometry, 0, 1);
  float col[3] = {c[0] * 255, c[1] * 255, c[2] * 255};
  const SkTypeface* lastFace = nullptr;
  bool colorGlyph = false;
  for (size_t k = 0; k < run.glyphs.size(); ++k) {
    const SkFont& f = run.fonts[k];
    if (lastFace != f.getTypeface()) {
      lastFace = f.getTypeface();
      colorGlyph = lastFace && lastFace->getTableSize(SkSetFourByteTag('s','b','i','x')) != 0;
    }
    SkGlyphID id = run.glyphs[k];
    SkPoint pt = run.positions[k];
    pt.fX += letter_spacing * k;  // CSS letter-spacing follows every character (one glyph each here)
    auto bounds = f.getBounds(id, nullptr);
    if (bounds.isEmpty()) continue;
    bounds.offset(x + pt.x(), y + pt.y());
    bounds.outset(1, 1);
    auto box = bounds.roundOut();
    if (!box.intersect(SkIRect::MakeWH(w, h)) || !box.intersect(SkIRect::MakeLTRB(left,top,right,bottom))) continue;
    auto info = SkImageInfo::Make(box.width(), box.height(), kRGBA_8888_SkColorType, kPremul_SkAlphaType);
    auto surface = SkSurfaces::Raster(info, &props);
    auto canvas = surface->getCanvas();
    canvas->clear(0);
    SkPaint paint;
    paint.setColor(SK_ColorWHITE);
    canvas->drawGlyphs({&id, 1}, {&pt, 1}, {x - box.left(), y - box.top()}, f, paint);
    SkPixmap mask;
    if (!surface->peekPixels(&mask)) return;
    for (int j = 0; j < box.height(); j++) {
      auto dst = pixels + 4 * ((j + box.top()) * w + box.left());
      auto src = (const unsigned char*)mask.addr(0, j);
      for (int i = 0; i < box.width(); i++, src += 4, dst += 4) {
        int a = (int)(src[3] * c[3] + 0.5f);
        if (!a) continue;
        for (int ch = 0; ch < 3; ch++) {
          const float ink = colorGlyph ? src[ch] * 255.f / src[3] : col[ch];
          dst[ch] = (unsigned char)((ink * a + dst[ch] * (255 - a)) / 255 + 0.5f);
        }
      }
    }
  }
}

extern "C" int nui_breaks(const char* text, int len, int graphemes, int* out) {
  static thread_local auto unicode = SkUnicodes::ICU::Make();
  auto iter = unicode->makeBreakIterator("en-US", graphemes ? SkUnicode::BreakType::kGraphemes : SkUnicode::BreakType::kLines);
  if (!iter || !iter->setText(text, len)) return 0;
  int count = 0;
  for (int pos = iter->first(); !iter->isDone(); pos = iter->next())
    if (pos > 0 && pos <= len) out[count++] = pos;
  return count;
}

extern "C" void nui_bgra(nui_surface* s, const void* pixels, int w, int h, const float dst[4]) {
  auto info = SkImageInfo::Make(w, h, kBGRA_8888_SkColorType, kPremul_SkAlphaType);
  // The producer may recycle its buffer before the GPU submits this draw.
  auto image = SkImages::RasterFromPixmapCopy(SkPixmap(info, pixels, w * 4));
#ifdef SK_GRAPHITE
  if (s->gpu && image) image = SkImages::TextureFromImage(s->recorder, image);
#endif
  if (image) s->canvas->drawImageRect(image, rect(dst), SkSamplingOptions(), nullptr);
}
// Composite from the same recorder without a readback.
extern "C" void nui_draw_tile(nui_surface* dst, nui_surface* tile, int y, int inset) {
  dst->canvas->save();
  dst->canvas->clipRect(SkRect::MakeXYWH(0, y + inset, tile->width, tile->height - inset - 1));
  tile->surface->draw(dst->canvas, 0, y, SkSamplingOptions(), nullptr);
  dst->canvas->restore();
}
