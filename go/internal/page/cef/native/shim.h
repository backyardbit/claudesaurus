// C interface between the Go page host and CEF, implemented in shim.mm. The Go binary is
// CEF's browser process; the render-process side of the bridge lives in helper.mm.
//
// Threads: cefp_init, cefp_run and cefp_shutdown run on the main thread. Every other cefp_*
// call is safe from any thread: it posts a task to CEF's UI thread (the main thread on macOS).
// Every go* callback runs on the UI thread and must not block.
#ifndef CEFP_SHIM_H_
#define CEFP_SHIM_H_

#ifdef __cplusplus
extern "C" {
#endif

typedef struct {
  int x, y, w, h;
} cefp_rect;

// Loads the framework, creates the NSApplication and calls CefInitialize. switches is a
// newline-separated list of "name" or "name=value" Chromium switches to add to the browser
// process. Returns 0 on success.
int cefp_init(int argc, char** argv, const char* cache_dir, const char* switches,
              const char* log_file, const char* locale);
void cefp_run(void);
void cefp_shutdown(void);
// Closes every browser, then ends cefp_run.
void cefp_quit(void);

// Browsers are named by an id the Go side picks. extra is a JSON object handed to the render
// process (the bridge script, init scripts, the initial theme).
void cefp_create(int id, const char* url, int width, int height, float scale,
                 unsigned int background_argb, const char* extra, int frame_rate,
                 int accelerated);
void cefp_close(int id);
void cefp_resize(int id, int width, int height, float scale);
void cefp_invalidate(int id);
void cefp_set_focus(int id, int focus);
void cefp_set_hidden(int id, int hidden);
void cefp_set_frame_rate(int id, int fps);
void cefp_set_zoom_level(int id, double level);
void cefp_load(int id, const char* url);

// Input. Coordinates are view (CSS) pixels; modifiers are cef_event_flags_t.
void cefp_mouse_move(int id, int x, int y, int modifiers, int leave);
void cefp_mouse_click(int id, int x, int y, int modifiers, int button, int up,
                      int count);
void cefp_mouse_wheel(int id, int x, int y, int modifiers, int dx, int dy);
void cefp_capture_lost(int id);

// A raw DevTools protocol message ({"id":..,"method":..,"params":..}); replies and events come
// back through goOnDevTools.
void cefp_devtools(int id, const char* json);
// Main-process message to the page's bridge: ipcRenderer listeners on channel get JSON.parse(json).
void cefp_deliver(int id, const char* channel, const char* json);
// Answer to an ipcRenderer.invoke: ok=1 resolves with JSON.parse(payload), ok=0 rejects with
// payload as the error message.
void cefp_reply(int id, int request, int ok, const char* payload);
// Adds a script that runs in every frame's main world as it is created; run_now also runs it
// at once in the frames that exist.
void cefp_add_init_script(int id, const char* js, int run_now);
// Runs a frame command on the focused frame: copy, cut, paste, selectAll, undo, redo, delete.
void cefp_frame_command(int id, const char* command);

// The backing scale of the screen under the mouse pointer (Electron's
// screen.getDisplayNearestPoint(getCursorScreenPoint()).scaleFactor) and its refresh rate.
double cefp_display_scale(void);
int cefp_display_hz(void);
int cefp_system_dark(void);
// Writes text to the system pasteboard (what Electron's clipboard.writeText does).
void cefp_pasteboard_write(const char* text);
// Reads the system pasteboard as text; the caller frees the result.
char* cefp_pasteboard_read(void);

// Implemented in Go.
extern void goOnCreated(int id);
extern void goOnClosed(int id);
extern void goOnAllClosed(void);
extern void goOnPaint(int id, int popup, void* pixels, int width, int height,
                      int stride, int nrects, cefp_rect* rects);
extern void goOnPopupShow(int id, int show);
extern void goOnPopupRect(int id, int x, int y, int w, int h);
extern void goOnCursor(int id, int type);
extern void goOnIPC(int id, int invoke, int request, char* channel, char* payload);
extern void goOnDevTools(int id, void* message, int size);
extern void goOnTitle(int id, char* title);
extern void goOnAddress(int id, char* url);
extern void goOnLoading(int id, int loading, int can_back, int can_forward);
extern void goOnLoadEnd(int id, int main_frame, int status);
// Returns 1 to cancel the navigation.
extern int goOnBeforeBrowse(int id, char* url, int main_frame, int user_gesture);
// Returns 1 to cancel the popup (window.open, target=_blank).
extern int goOnOpenWindow(int id, char* url, int disposition, int user_gesture);
extern void goOnContextMenu(int id, int x, int y, int editable, char* link,
                            char* selection, int edit_flags);
extern void goOnConsole(int id, int level, char* message, char* source, int line);
extern void goOnRenderGone(int id, int status);

#ifdef __cplusplus
}
#endif

#endif  // CEFP_SHIM_H_
