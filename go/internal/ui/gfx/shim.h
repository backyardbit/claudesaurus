// A small C API over Skia for the native UI spike. Every coordinate is in device pixels.
#ifndef SPIKE_SHIM_H
#define SPIKE_SHIM_H
#include <stddef.h>
#include <stdint.h>
#ifdef __cplusplus
extern "C" {
#endif

typedef struct nui_surface nui_surface;

// backend: 0 = CPU raster, 1 = Ganesh or Graphite on Metal (offscreen).
nui_surface* nui_surface_new(int width, int height, int backend);
void nui_surface_free(nui_surface*);
// Pass translucent colours to the GPU as float uniforms (default off: it also turns off
// Ganesh's analytic blur and oval ops, which costs more pixels than it saves).
void nui_set_float_colors(int on);
// Copies the surface out as unpremultiplied RGBA8888 (width*height*4 bytes).
int nui_surface_read(nui_surface*, void* rgba, int first, int rows, int bgra);

void nui_bitmap(nui_surface*, const void*, int, int, int, const float rect[4]);
void nui_bgra(nui_surface*, const void* pixels, int w, int h, const float dst[4]);
void nui_clear(nui_surface*, const float rgba[4]);
void nui_save(nui_surface*);
void nui_restore(nui_surface*);
// Opens a layer that is composited with the given opacity on restore.
void nui_save_layer_alpha(nui_surface*, float alpha);
void nui_draw_tile(nui_surface* dst, nui_surface* tile, int y, int inset);
void nui_concat(nui_surface*, const float m[6]); // a b c d e f, as SVG matrix()
void nui_clip_rect(nui_surface*, const float rect[4], int aa);
void nui_clip_rrect(nui_surface*, const float rect[4], const float radii[8], int aa, int difference);

// rect = x, y, w, h; radii = (rx, ry) for top-left, top-right, bottom-right, bottom-left.
void nui_fill_rrect(nui_surface*, const float rect[4], const float radii[8], const float rgba[4], int aa);
void nui_step_gradient(nui_surface*, const float rect[4], const float a[4], const float b[4], float cut);
void nui_fill_drrect(nui_surface*, const float outer[4], const float oradii[8], const float inner[4],
                     const float iradii[8], const float rgba[4], int aa);
// Fills rrect with a normal blur of the given sigma (a CSS box shadow's paint).
void nui_blur_rrect(nui_surface*, const float rect[4], const float radii[8], const float rgba[4], float sigma);

// An SVG path, filled and/or stroked. stroke_width 0 = no stroke. cap: 0 butt 1 round 2 square;
// join: 0 miter 1 round 2 bevel. dash: count pairs of on/off lengths (0 = none).
void nui_clip_path(nui_surface*, const char* svg_d);
void nui_path(nui_surface*, const char* svg_d, const float fill[4], const float stroke[4], float stroke_width,
              int cap, int join, float miter, const float* dash, int dash_count, float dash_phase, int aa);
// Primitive shapes, as SVG draws them.
float nui_circle_length(float cx, float cy, float radius);
void nui_oval(nui_surface*, float cx, float cy, float rx, float ry, const float fill[4], const float stroke[4],
              float stroke_width, int cap, const float* dash, int dash_count, int aa);
// Draws an SVG document (for CSS background images) into the rect.
int nui_svg(nui_surface*, const char* svg, size_t len, const float rect[4]);

// Fonts: a typeface from font file bytes (woff2 is decoded by CoreText), instanced at a weight.
int nui_font_load(const void* data, size_t len);
int nui_font_axes(int font, char* out, int cap);
typedef struct {
  float ascent, descent, line_gap, x_height, cap_height;
} nui_metrics;
void nui_font_metrics(int font, float size, float wght, nui_metrics* out);
// Shapes utf8 with HarfBuzz; returns the advance width. features: "tnum,kern" style list or NULL.
float nui_text_width(int font, float size, float wght, const char* utf8, size_t len, const char* features);
// edging: 0 alias, 1 antialias, 2 subpixel (LCD). subpixel_pos: position glyphs at subpixel offsets.
void nui_text(nui_surface*, int font, float size, float wght, const char* utf8, size_t len, const char* features,
              float x, float baseline, const float rgba[4], int edging, int subpixel_pos, int hinting, float letter_spacing);

// Writes unpremultiplied RGBA8888 into the surface.
int nui_surface_write(nui_surface*, const void* rgba);
// Blends text into opaque RGBA8888 pixels glyph by glyph (see shim.cpp).
int nui_breaks(const char*, int, int, int*);
void nui_text_blend(unsigned char* pixels, int w, int h, int font, float size, float wght, const char* utf8,
                    size_t len, const char* features, float x, float baseline, const float rgba[4],
                    float letter_spacing, int left, int top, int right, int bottom);

#ifdef __cplusplus
}
#endif
#endif
