#include <vector>

#include "include/core/SkCanvas.h"
#include "include/core/SkData.h"
#include "include/core/SkFont.h"
#include "include/core/SkFontMetrics.h"
#include "include/core/SkFontMgr.h"
#include "include/core/SkSurface.h"
#include "include/core/SkTypeface.h"
#include "include/ports/SkFontMgr_mac_ct.h"
#include "third_party/externals/harfbuzz/src/hb-ot.h"

static hb_blob_t* table(hb_face_t*, hb_tag_t tag, void* ctx) {
  auto data = static_cast<SkTypeface*>(ctx)->copyTableData(tag);
  if (!data) return nullptr;
  auto blob = hb_blob_create((const char*)data->data(), data->size(),
                             HB_MEMORY_MODE_DUPLICATE, nullptr, nullptr);
  return blob;
}

static hb_position_t advance(hb_font_t*, void* ctx, hb_codepoint_t id, void*) {
  return lround(static_cast<SkFont*>(ctx)->getWidth(id) * 65536);
}

extern "C" float run(unsigned char* pixels, int w, int h, const char* path,
                     const char* text, float size, int weight, float x, float y,
                     int gray, float* height) {
  static auto mgr = SkFontMgr_New_CoreText(nullptr);
  auto face = *path ? mgr->makeFromFile(path)
                    : mgr->matchFamilyStyle("Apple Color Emoji", SkFontStyle());
  if (!face) return -1;
  SkFontArguments::VariationPosition::Coordinate axis{
      HB_TAG('w', 'g', 'h', 't'), float(weight)};
  if (*path)
    face = face->makeClone(
        SkFontArguments().setVariationDesignPosition({&axis, 1}));
  if (!face) return -1;
  SkFont font(face, size);
  font.setSubpixel(true);
  font.setLinearMetrics(true);
  font.setEmbeddedBitmaps(false);
  font.setEdging(SkFont::Edging::kAntiAlias);
  font.setHinting(SkFontHinting::kNone);
  SkFontMetrics metrics;
  font.getMetrics(&metrics);
  *height = round(-metrics.fAscent) - round(metrics.fDescent);

  auto hbface = hb_face_create_for_tables(table, face.get(), nullptr);
  auto base = hb_font_create(hbface);
  hb_ot_font_set_funcs(base);
  hb_font_set_scale(base, round(size * 65536), round(size * 65536));
  hb_variation_t variation{axis.axis, axis.value};
  hb_font_set_variations(base, &variation, 1);
  auto f = hb_font_create_sub_font(base);
  auto funcs = hb_font_funcs_create();
  hb_font_funcs_set_glyph_h_advance_func(funcs, advance, nullptr, nullptr);
  hb_font_set_funcs(f, funcs, &font, nullptr);
  auto buf = hb_buffer_create();
  hb_buffer_add_utf8(buf, text, -1, 0, -1);
  hb_buffer_guess_segment_properties(buf);
  hb_shape(f, buf, nullptr, 0);
  unsigned n;
  auto info = hb_buffer_get_glyph_infos(buf, &n);
  auto pos = hb_buffer_get_glyph_positions(buf, &n);
  std::vector<SkGlyphID> ids(n);
  std::vector<SkPoint> points(n);
  float pen = 0;
  for (unsigned i = 0; i < n; i++) {
    ids[i] = info[i].codepoint;
    points[i] = {pen + pos[i].x_offset / 65536.f, -pos[i].y_offset / 65536.f};
    pen += pos[i].x_advance / 65536.f;
  }
  hb_buffer_destroy(buf);
  hb_font_destroy(f);
  hb_font_funcs_destroy(funcs);
  hb_font_destroy(base);
  hb_face_destroy(hbface);
  if (pixels) {
    SkSurfaceProps props(0, kUnknown_SkPixelGeometry, 0, 1);
    // Blend each glyph independently. Flattening overlapping coverage
    // into one 8-bit run mask causes a second rounding step.
    for (unsigned k = 0; k < n; ++k) {
      auto bounds = font.getBounds(ids[k], nullptr);
      if (bounds.isEmpty()) continue;
      bounds.offset(x + points[k].x(), y + points[k].y());
      bounds.outset(1, 1);  // allow for subpixel phase
      auto box = bounds.roundOut();
      if (!box.intersect(SkIRect::MakeWH(w, h))) continue;
      auto image =
          SkImageInfo::Make(box.width(), box.height(), kRGBA_8888_SkColorType,
                            kPremul_SkAlphaType);
      auto surface = SkSurfaces::Raster(image, &props);
      auto canvas = surface->getCanvas();
      canvas->clear(0);
      SkPaint paint;
      paint.setColor(SK_ColorWHITE);
      canvas->drawGlyphs({&ids[k], 1}, {&points[k], 1},
                         {x - box.left(), y - box.top()}, font, paint);
      SkPixmap mask;
      if (!surface->peekPixels(&mask)) return -1;
      for (int j = 0; j < box.height(); j++) {
        auto dst = pixels + 4 * ((j + box.top()) * w + box.left());
        auto src = (const unsigned char*)mask.addr(0, j);
        for (int i = 0; i < box.width(); i++, src += 4, dst += 4) {
          int a = src[3];
          if (!a) continue;
          for (int c = 0; c < 3; c++) {
            int color = *path ? gray * a : src[c] * 255;
            dst[c] = (color + dst[c] * (255 - a) + 127) / 255;
          }
        }
      }
    }
  }
  return pen;
}
