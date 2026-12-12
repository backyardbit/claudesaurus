// C interface between the Go host and CEF. Implemented in shim.mm.
#ifndef CEFB_SHIM_H_
#define CEFB_SHIM_H_

#ifdef __cplusplus
extern "C" {
#endif

typedef struct {
  int x, y, w, h;
} cefb_rect;

// Loads the CEF framework, creates the NSApplication and calls CefInitialize.
// Must run on the main thread. Returns 0 on success.
int cefb_init(int argc, char** argv, const char* cache_dir, int frame_rate);

// Creates the windowless browser. accelerated selects OnAcceleratedPaint
// (IOSurface) instead of OnPaint (CPU buffer).
void cefb_create_browser(const char* url, int width, int height, float scale,
                         int accelerated, int frame_rate);

// Runs the CEF message loop on the main thread until cefb_close is done.
void cefb_run(void);
void cefb_shutdown(void);

// Safe from any thread: each posts a task to the CEF UI thread.
void cefb_close(void);
void cefb_wheel(int x, int y, int dx, int dy);
void cefb_eval(const char* js);

// Implemented in Go.
extern void goOnPaint(int accelerated, void* buf, int width, int height,
                      int stride, int nrects, cefb_rect* rects);
extern void goOnTitle(char* title);
extern void goOnScroll(double x, double y);
extern void goOnClosed(void);

#ifdef __cplusplus
}
#endif

#endif  // CEFB_SHIM_H_
