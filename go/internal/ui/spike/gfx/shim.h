// A small C API over Skia for the native UI spike. Every coordinate is in device pixels.
#ifndef SPIKE_SHIM_H
#define SPIKE_SHIM_H
#include <stddef.h>
#include <stdint.h>
#ifdef __cplusplus
extern "C" {
#endif

typedef struct spk_surface spk_surface;

// backend: 0 = CPU raster, 1 = Ganesh or Graphite on Metal (offscreen).
spk_surface* spk_surface_new(int width, int height, int backend);
void spk_surface_free(spk_surface*);
// Pass translucent colours to the GPU as float uniforms (default off: it also turns off
// Ganesh's analytic blur and oval ops, which costs more pixels than it saves).
void spk_set_float_colors(int on);
// Copies the surface out as unpremultiplied RGBA8888 (width*height*4 bytes).
int spk_surface_read(spk_surface*, void* rgba);

void spk_clear(spk_surface*, const float rgba[4]);
void spk_save(spk_surface*);
void spk_restore(spk_surface*);
// Opens a layer that is composited with the given opacity on restore.
void spk_save_layer_alpha(spk_surface*, float alpha);
void spk_concat(spk_surface*, const float m[6]); // a b c d e f, as SVG matrix()
void spk_clip_rect(spk_surface*, const float rect[4], int aa);
void spk_clip_rrect(spk_surface*, const float rect[4], const float radii[8], int aa, int difference);

// rect = x, y, w, h; radii = (rx, ry) for top-left, top-right, bottom-right, bottom-left.
void spk_fill_rrect(spk_surface*, const float rect[4], const float radii[8], const float rgba[4], int aa);
void spk_fill_drrect(spk_surface*, const float outer[4], const float oradii[8], const float inner[4],
                     const float iradii[8], const float rgba[4], int aa);
// Fills rrect with a normal blur of the given sigma (a CSS box shadow's paint).
void spk_blur_rrect(spk_surface*, const float rect[4], const float radii[8], const float rgba[4], float sigma);

// An SVG path, filled and/or stroked. stroke_width 0 = no stroke. cap: 0 butt 1 round 2 square;
// join: 0 miter 1 round 2 bevel. dash: count pairs of on/off lengths (0 = none).
void spk_path(spk_surface*, const char* svg_d, const float fill[4], const float stroke[4], float stroke_width,
              int cap, int join, float miter, const float* dash, int dash_count, float dash_phase, int aa);
// Primitive shapes, as SVG draws them.
float spk_circle_length(float cx, float cy, float radius);
void spk_oval(spk_surface*, float cx, float cy, float rx, float ry, const float fill[4], const float stroke[4],
              float stroke_width, int cap, const float* dash, int dash_count, int aa);
// Draws an SVG document (for CSS background images) into the rect.
int spk_svg(spk_surface*, const char* svg, size_t len, const float rect[4]);

// Fonts: a typeface from font file bytes (woff2 is decoded by CoreText), instanced at a weight.
int spk_font_load(const void* data, size_t len);
int spk_font_axes(int font, char* out, int cap);
typedef struct {
  float ascent, descent, line_gap, x_height, cap_height;
} spk_metrics;
void spk_font_metrics(int font, float size, float wght, spk_metrics* out);
// Shapes utf8 with HarfBuzz; returns the advance width. features: "tnum,kern" style list or NULL.
float spk_text_width(int font, float size, float wght, const char* utf8, size_t len, const char* features);
// edging: 0 alias, 1 antialias, 2 subpixel (LCD). subpixel_pos: position glyphs at subpixel offsets.
void spk_text(spk_surface*, int font, float size, float wght, const char* utf8, size_t len, const char* features,
              float x, float baseline, const float rgba[4], int edging, int subpixel_pos, int hinting, float letter_spacing);

// Writes unpremultiplied RGBA8888 into the surface.
int spk_surface_write(spk_surface*, const void* rgba);
// Blends text into opaque RGBA8888 pixels glyph by glyph (see shim.cpp).
void spk_text_blend(unsigned char* pixels, int w, int h, int font, float size, float wght, const char* utf8,
                    size_t len, const char* features, float x, float baseline, const float rgba[4],
                    float letter_spacing);

#ifdef __cplusplus
}
#endif
#endif
