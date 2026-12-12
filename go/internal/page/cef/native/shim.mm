// CEF browser-process side of the Go page host: windowless browsers, frames, input, the
// browser end of the page bridge, and DevTools protocol access. See shim.h.

#import <Cocoa/Cocoa.h>
#include <IOSurface/IOSurface.h>

#include <map>
#include <string>
#include <vector>

#include "include/base/cef_callback.h"
#include "include/cef_app.h"
#include "include/cef_application_mac.h"
#include "include/cef_browser.h"
#include "include/cef_client.h"
#include "include/cef_devtools_message_observer.h"
#include "include/cef_parser.h"
#include "include/wrapper/cef_closure_task.h"
#include "include/wrapper/cef_library_loader.h"

#include "shim.h"

// CEF requires an NSApplication that implements CefAppProtocol.
@interface CefpApplication : NSApplication <CefAppProtocol> {
  BOOL handlingSendEvent_;
}
@end

@implementation CefpApplication
- (BOOL)isHandlingSendEvent {
  return handlingSendEvent_;
}
- (void)setHandlingSendEvent:(BOOL)handlingSendEvent {
  handlingSendEvent_ = handlingSendEvent;
}
- (void)sendEvent:(NSEvent*)event {
  CefScopedSendingEvent sendingEventScoper;
  [super sendEvent:event];
}
@end

namespace {

CefScopedLibraryLoader* g_loader = nullptr;
std::vector<std::string> g_switches;
bool g_quitting = false;

class Client;

struct Entry {
  CefRefPtr<CefBrowser> browser;
  CefRefPtr<Client> client;
  CefRefPtr<CefRegistration> devtools;
  int width = 800, height = 600;
  float scale = 1;
};

std::map<int, Entry> g_entries;

Entry* Find(int id) {
  auto it = g_entries.find(id);
  return it == g_entries.end() ? nullptr : &it->second;
}

CefRefPtr<CefBrowserHost> Host(int id) {
  Entry* e = Find(id);
  if (!e || !e->browser) {
    return nullptr;
  }
  return e->browser->GetHost();
}

class App : public CefApp, public CefBrowserProcessHandler {
 public:
  CefRefPtr<CefBrowserProcessHandler> GetBrowserProcessHandler() override {
    return this;
  }

  void OnBeforeCommandLineProcessing(
      const CefString& process_type,
      CefRefPtr<CefCommandLine> command_line) override {
    if (!process_type.empty()) {
      return;
    }
    std::string disabled = command_line->GetSwitchValue("disable-features");
    for (const std::string& s : g_switches) {
      size_t eq = s.find('=');
      std::string name = eq == std::string::npos ? s : s.substr(0, eq);
      if (name == "disable-features") {
        // Merge with CEF's own value: replacing it breaks the GPU process launch.
        disabled += (disabled.empty() ? "" : ",") + s.substr(eq + 1);
      } else if (eq == std::string::npos) {
        command_line->AppendSwitch(name);
      } else {
        command_line->AppendSwitchWithValue(name, s.substr(eq + 1));
      }
    }
    if (!disabled.empty()) {
      command_line->AppendSwitchWithValue("disable-features", disabled);
    }
  }

 private:
  IMPLEMENT_REFCOUNTING(App);
};

class DevToolsObserver : public CefDevToolsMessageObserver {
 public:
  explicit DevToolsObserver(int id) : id_(id) {}
  bool OnDevToolsMessage(CefRefPtr<CefBrowser>, const void* message,
                         size_t size) override {
    goOnDevTools(id_, const_cast<void*>(message), (int)size);
    return true;
  }

 private:
  int id_;
  IMPLEMENT_REFCOUNTING(DevToolsObserver);
};

std::vector<cefp_rect> ToRects(const CefRenderHandler::RectList& in) {
  std::vector<cefp_rect> out;
  for (const CefRect& r : in) {
    out.push_back({r.x, r.y, r.width, r.height});
  }
  return out;
}

class Client : public CefClient,
               public CefRenderHandler,
               public CefDisplayHandler,
               public CefLifeSpanHandler,
               public CefLoadHandler,
               public CefRequestHandler,
               public CefContextMenuHandler,
               public CefJSDialogHandler,
               public CefDialogHandler,
               public CefDragHandler {
 public:
  explicit Client(int id) : id_(id) {}

  CefRefPtr<CefRenderHandler> GetRenderHandler() override { return this; }
  CefRefPtr<CefDisplayHandler> GetDisplayHandler() override { return this; }
  CefRefPtr<CefLifeSpanHandler> GetLifeSpanHandler() override { return this; }
  CefRefPtr<CefLoadHandler> GetLoadHandler() override { return this; }
  CefRefPtr<CefRequestHandler> GetRequestHandler() override { return this; }
  CefRefPtr<CefContextMenuHandler> GetContextMenuHandler() override {
    return this;
  }
  CefRefPtr<CefJSDialogHandler> GetJSDialogHandler() override { return this; }
  CefRefPtr<CefDialogHandler> GetDialogHandler() override { return this; }
  CefRefPtr<CefDragHandler> GetDragHandler() override { return this; }

  // Render handler.
  void GetViewRect(CefRefPtr<CefBrowser>, CefRect& rect) override {
    Entry* e = Find(id_);
    rect = e ? CefRect(0, 0, e->width, e->height) : CefRect(0, 0, 800, 600);
  }

  bool GetScreenInfo(CefRefPtr<CefBrowser> browser,
                     CefScreenInfo& info) override {
    Entry* e = Find(id_);
    if (!e) {
      return false;
    }
    info.device_scale_factor = e->scale;
    info.rect = CefRect(0, 0, e->width, e->height);
    info.available_rect = info.rect;
    return true;
  }

  bool GetScreenPoint(CefRefPtr<CefBrowser>, int viewX, int viewY, int& screenX,
                      int& screenY) override {
    screenX = viewX;
    screenY = viewY;
    return true;
  }

  void OnPopupShow(CefRefPtr<CefBrowser>, bool show) override {
    goOnPopupShow(id_, show ? 1 : 0);
  }

  void OnPopupSize(CefRefPtr<CefBrowser>, const CefRect& r) override {
    goOnPopupRect(id_, r.x, r.y, r.width, r.height);
  }

  void OnPaint(CefRefPtr<CefBrowser>, PaintElementType type,
               const RectList& dirty, const void* buffer, int width,
               int height) override {
    std::vector<cefp_rect> rects = ToRects(dirty);
    goOnPaint(id_, type == PET_POPUP ? 1 : 0, const_cast<void*>(buffer), width,
              height, width * 4, (int)rects.size(), rects.data());
  }

  void OnAcceleratedPaint(CefRefPtr<CefBrowser>, PaintElementType type,
                          const RectList& dirty,
                          const CefAcceleratedPaintInfo& info) override {
    // The IOSurface is only valid during this call: lock it and let Go copy
    // the damaged pixels out.
    IOSurfaceRef surface = (IOSurfaceRef)info.shared_texture_io_surface;
    if (!surface || IOSurfaceLock(surface, kIOSurfaceLockReadOnly, nullptr) !=
                        kIOReturnSuccess) {
      return;
    }
    std::vector<cefp_rect> rects = ToRects(dirty);
    goOnPaint(id_, type == PET_POPUP ? 1 : 0, IOSurfaceGetBaseAddress(surface),
              (int)IOSurfaceGetWidth(surface), (int)IOSurfaceGetHeight(surface),
              (int)IOSurfaceGetBytesPerRow(surface), (int)rects.size(),
              rects.data());
    IOSurfaceUnlock(surface, kIOSurfaceLockReadOnly, nullptr);
  }

  bool StartDragging(CefRefPtr<CefBrowser>, CefRefPtr<CefDragData>,
                     DragOperationsMask, int, int) override {
    // No native drag sessions: they would need a window.
    return false;
  }

  // Display handler.
  void OnTitleChange(CefRefPtr<CefBrowser>, const CefString& title) override {
    std::string s = title.ToString();
    goOnTitle(id_, const_cast<char*>(s.c_str()));
  }

  void OnAddressChange(CefRefPtr<CefBrowser>, CefRefPtr<CefFrame> frame,
                       const CefString& url) override {
    if (!frame->IsMain()) {
      return;
    }
    std::string s = url.ToString();
    goOnAddress(id_, const_cast<char*>(s.c_str()));
  }

  bool OnCursorChange(CefRefPtr<CefBrowser>, CefCursorHandle,
                      cef_cursor_type_t type, const CefCursorInfo&) override {
    goOnCursor(id_, (int)type);
    return true;  // never touch the native cursor
  }

  bool OnConsoleMessage(CefRefPtr<CefBrowser>, cef_log_severity_t level,
                        const CefString& message, const CefString& source,
                        int line) override {
    std::string m = message.ToString(), s = source.ToString();
    goOnConsole(id_, (int)level, const_cast<char*>(m.c_str()),
                const_cast<char*>(s.c_str()), line);
    return true;
  }

  // Life span.
  void OnAfterCreated(CefRefPtr<CefBrowser> browser) override {
    Entry* e = Find(id_);
    if (!e) {
      browser->GetHost()->CloseBrowser(true);
      return;
    }
    e->browser = browser;
    e->devtools =
        browser->GetHost()->AddDevToolsMessageObserver(new DevToolsObserver(id_));
    browser->GetHost()->WasHidden(false);
    goOnCreated(id_);
  }

  bool OnBeforePopup(CefRefPtr<CefBrowser>, CefRefPtr<CefFrame>, int,
                     const CefString& target_url, const CefString&,
                     WindowOpenDisposition disposition, bool user_gesture,
                     const CefPopupFeatures&, CefWindowInfo&,
                     CefRefPtr<CefClient>&, CefBrowserSettings&,
                     CefRefPtr<CefDictionaryValue>&, bool*) override {
    std::string url = target_url.ToString();
    goOnOpenWindow(id_, const_cast<char*>(url.c_str()), (int)disposition,
                   user_gesture ? 1 : 0);
    return true;  // never a native window; Go decides what to do instead
  }

  void OnBeforeClose(CefRefPtr<CefBrowser>) override {
    Entry* e = Find(id_);
    if (e) {
      e->devtools = nullptr;
      e->browser = nullptr;
    }
    g_entries.erase(id_);
    goOnClosed(id_);
    if (g_entries.empty()) {
      goOnAllClosed();
      if (g_quitting) {
        CefQuitMessageLoop();
      }
    }
  }

  // Load handler.
  void OnLoadingStateChange(CefRefPtr<CefBrowser>, bool loading,
                            bool can_back, bool can_forward) override {
    goOnLoading(id_, loading, can_back, can_forward);
  }

  void OnLoadEnd(CefRefPtr<CefBrowser>, CefRefPtr<CefFrame> frame,
                 int status) override {
    goOnLoadEnd(id_, frame->IsMain() ? 1 : 0, status);
  }

  // Request handler.
  bool OnBeforeBrowse(CefRefPtr<CefBrowser>, CefRefPtr<CefFrame> frame,
                      CefRefPtr<CefRequest> request, bool user_gesture,
                      bool) override {
    std::string url = request->GetURL().ToString();
    return goOnBeforeBrowse(id_, const_cast<char*>(url.c_str()),
                            frame->IsMain() ? 1 : 0, user_gesture ? 1 : 0) != 0;
  }

  void OnRenderProcessTerminated(CefRefPtr<CefBrowser>, TerminationStatus status,
                                 int, const CefString&) override {
    goOnRenderGone(id_, (int)status);
  }

  // Context menu: never a native menu; Go draws its own.
  bool RunContextMenu(CefRefPtr<CefBrowser>, CefRefPtr<CefFrame>,
                      CefRefPtr<CefContextMenuParams> params,
                      CefRefPtr<CefMenuModel>,
                      CefRefPtr<CefRunContextMenuCallback> callback) override {
    std::string link = params->GetLinkUrl().ToString();
    std::string selection = params->GetSelectionText().ToString();
    goOnContextMenu(id_, params->GetXCoord(), params->GetYCoord(),
                    params->IsEditable() ? 1 : 0, const_cast<char*>(link.c_str()),
                    const_cast<char*>(selection.c_str()),
                    (int)params->GetEditStateFlags());
    callback->Cancel();
    return true;
  }

  // Dialogs are suppressed, as Electron's disableDialogs does.
  bool OnJSDialog(CefRefPtr<CefBrowser>, const CefString&, JSDialogType,
                  const CefString&, const CefString&,
                  CefRefPtr<CefJSDialogCallback>,
                  bool& suppress_message) override {
    suppress_message = true;
    return false;
  }
  bool OnBeforeUnloadDialog(CefRefPtr<CefBrowser>, const CefString&, bool,
                            CefRefPtr<CefJSDialogCallback> callback) override {
    callback->Continue(true, CefString());
    return true;
  }
  bool OnFileDialog(CefRefPtr<CefBrowser>, FileDialogMode, const CefString&,
                    const CefString&, const std::vector<CefString>&,
                    const std::vector<CefString>&,
                    const std::vector<CefString>&,
                    CefRefPtr<CefFileDialogCallback> callback) override {
    callback->Cancel();
    return true;
  }

  // The bridge: ipcRenderer.send / invoke from the page's main frame.
  bool OnProcessMessageReceived(CefRefPtr<CefBrowser>, CefRefPtr<CefFrame> frame,
                                CefProcessId,
                                CefRefPtr<CefProcessMessage> message) override {
    if (message->GetName() != "ipc") {
      return false;
    }
    if (!frame || !frame->IsMain()) {
      return true;  // as main.ts: only the page's own frame may talk
    }
    CefRefPtr<CefListValue> args = message->GetArgumentList();
    std::string channel = args->GetString(2).ToString();
    std::string payload = args->GetString(3).ToString();
    goOnIPC(id_, args->GetInt(0), args->GetInt(1),
            const_cast<char*>(channel.c_str()),
            const_cast<char*>(payload.c_str()));
    return true;
  }

 private:
  int id_;
  IMPLEMENT_REFCOUNTING(Client);
};

void SendToRenderer(int id, CefRefPtr<CefProcessMessage> message) {
  Entry* e = Find(id);
  if (!e || !e->browser) {
    return;
  }
  CefRefPtr<CefFrame> frame = e->browser->GetMainFrame();
  if (frame) {
    frame->SendProcessMessage(PID_RENDERER, message);
  }
}

void DoCreate(int id, std::string url, int width, int height, float scale,
              unsigned int bg, std::string extra, int frame_rate,
              int accelerated) {
  Entry& e = g_entries[id];
  e.width = width;
  e.height = height;
  e.scale = scale;
  e.client = new Client(id);
  CefWindowInfo window_info;
  window_info.SetAsWindowless(nullptr);
  window_info.shared_texture_enabled = accelerated ? 1 : 0;
  CefBrowserSettings settings;
  settings.windowless_frame_rate = frame_rate;
  settings.background_color = bg;
  CefRefPtr<CefDictionaryValue> extra_info = CefDictionaryValue::Create();
  extra_info->SetString("config", extra);
  CefBrowserHost::CreateBrowser(window_info, e.client, url, settings,
                                extra_info, nullptr);
}

void DoQuit() {
  g_quitting = true;
  if (g_entries.empty()) {
    CefQuitMessageLoop();
    return;
  }
  for (auto& [id, e] : g_entries) {
    if (e.browser) {
      e.browser->GetHost()->CloseBrowser(true);
    }
  }
}

void DoClose(int id) {
  if (CefRefPtr<CefBrowserHost> h = Host(id)) {
    h->CloseBrowser(true);
  }
}

void DoResize(int id, int width, int height, float scale) {
  Entry* e = Find(id);
  if (!e) {
    return;
  }
  bool rescale = e->scale != scale;
  e->width = width;
  e->height = height;
  e->scale = scale;
  if (!e->browser) {
    return;
  }
  if (rescale) {
    e->browser->GetHost()->NotifyScreenInfoChanged();
  }
  e->browser->GetHost()->WasResized();
}

void DoInvalidate(int id) {
  if (CefRefPtr<CefBrowserHost> h = Host(id)) {
    h->Invalidate(PET_VIEW);
  }
}

void DoFocus(int id, int focus) {
  if (CefRefPtr<CefBrowserHost> h = Host(id)) {
    h->SetFocus(focus != 0);
  }
}

void DoHidden(int id, int hidden) {
  if (CefRefPtr<CefBrowserHost> h = Host(id)) {
    h->WasHidden(hidden != 0);
  }
}

void DoFrameRate(int id, int fps) {
  if (CefRefPtr<CefBrowserHost> h = Host(id)) {
    h->SetWindowlessFrameRate(fps);
  }
}

void DoZoom(int id, double level) {
  if (CefRefPtr<CefBrowserHost> h = Host(id)) {
    h->SetZoomLevel(level);
  }
}

void DoLoad(int id, std::string url) {
  Entry* e = Find(id);
  if (e && e->browser) {
    e->browser->GetMainFrame()->LoadURL(url);
  }
}

CefMouseEvent MouseEvent(int x, int y, int modifiers) {
  CefMouseEvent ev;
  ev.x = x;
  ev.y = y;
  ev.modifiers = (uint32_t)modifiers;
  return ev;
}

void DoMouseMove(int id, int x, int y, int modifiers, int leave) {
  if (CefRefPtr<CefBrowserHost> h = Host(id)) {
    h->SendMouseMoveEvent(MouseEvent(x, y, modifiers), leave != 0);
  }
}

void DoMouseClick(int id, int x, int y, int modifiers, int button, int up,
                  int count) {
  if (CefRefPtr<CefBrowserHost> h = Host(id)) {
    h->SendMouseClickEvent(MouseEvent(x, y, modifiers),
                           (cef_mouse_button_type_t)button, up != 0, count);
  }
}

void DoMouseWheel(int id, int x, int y, int modifiers, int dx, int dy) {
  if (CefRefPtr<CefBrowserHost> h = Host(id)) {
    h->SendMouseWheelEvent(MouseEvent(x, y, modifiers), dx, dy);
  }
}

void DoCaptureLost(int id) {
  if (CefRefPtr<CefBrowserHost> h = Host(id)) {
    h->SendCaptureLostEvent();
  }
}

void DoDevTools(int id, std::string json) {
  if (CefRefPtr<CefBrowserHost> h = Host(id)) {
    h->SendDevToolsMessage(json.data(), json.size());
  }
}

void DoDeliver(int id, std::string channel, std::string json) {
  CefRefPtr<CefProcessMessage> m = CefProcessMessage::Create("deliver");
  m->GetArgumentList()->SetString(0, channel);
  m->GetArgumentList()->SetString(1, json);
  SendToRenderer(id, m);
}

void DoReply(int id, int request, int ok, std::string payload) {
  CefRefPtr<CefProcessMessage> m = CefProcessMessage::Create("reply");
  m->GetArgumentList()->SetInt(0, request);
  m->GetArgumentList()->SetBool(1, ok != 0);
  m->GetArgumentList()->SetString(2, payload);
  SendToRenderer(id, m);
}

void DoInit(int id, std::string js, int run_now) {
  CefRefPtr<CefProcessMessage> m = CefProcessMessage::Create("init");
  m->GetArgumentList()->SetString(0, js);
  m->GetArgumentList()->SetBool(1, run_now != 0);
  SendToRenderer(id, m);
}

void DoFrameCommand(int id, std::string command) {
  Entry* e = Find(id);
  if (!e || !e->browser) {
    return;
  }
  CefRefPtr<CefFrame> f = e->browser->GetFocusedFrame();
  if (!f) {
    f = e->browser->GetMainFrame();
  }
  if (command == "copy") f->Copy();
  else if (command == "cut") f->Cut();
  else if (command == "paste") f->Paste();
  else if (command == "selectAll") f->SelectAll();
  else if (command == "undo") f->Undo();
  else if (command == "redo") f->Redo();
  else if (command == "delete") f->Delete();
}

NSScreen* ScreenUnderMouse() {
  NSPoint mouse = [NSEvent mouseLocation];
  for (NSScreen* screen in [NSScreen screens]) {
    if (NSPointInRect(mouse, [screen frame])) {
      return screen;
    }
  }
  return [NSScreen mainScreen];
}

template <typename T>
T OnMain(T (^block)(void)) {
  if ([NSThread isMainThread]) {
    return block();
  }
  __block T result;
  dispatch_sync(dispatch_get_main_queue(), ^{
    result = block();
  });
  return result;
}

}  // namespace

extern "C" {

int cefp_init(int argc, char** argv, const char* cache_dir, const char* switches,
              const char* log_file, const char* locale) {
  g_loader = new CefScopedLibraryLoader();
  if (!g_loader->LoadInMain()) {
    return 1;
  }
  std::string all = switches ? switches : "";
  size_t start = 0;
  while (start < all.size()) {
    size_t end = all.find('\n', start);
    if (end == std::string::npos) end = all.size();
    if (end > start) g_switches.push_back(all.substr(start, end - start));
    start = end + 1;
  }
  [CefpApplication sharedApplication];
  // Never a Dock icon, a menu bar or a window.
  [NSApp setActivationPolicy:NSApplicationActivationPolicyProhibited];

  CefMainArgs main_args(argc, argv);
  CefSettings settings;
  settings.no_sandbox = true;
  settings.windowless_rendering_enabled = true;
  settings.log_severity = LOGSEVERITY_ERROR;
  if (log_file && *log_file) {
    CefString(&settings.log_file) = log_file;
  } else {
    settings.log_severity = LOGSEVERITY_DISABLE;
  }
  if (locale && *locale) {
    CefString(&settings.locale) = locale;
    CefString(&settings.accept_language_list) = locale;
  }
  CefString(&settings.root_cache_path) = cache_dir;
  CefString(&settings.cache_path) = std::string(cache_dir) + "/default";
  if (!CefInitialize(main_args, settings, new App(), nullptr)) {
    return 2;
  }
  return 0;
}

void cefp_run(void) { CefRunMessageLoop(); }

void cefp_shutdown(void) {
  CefShutdown();
  delete g_loader;
  g_loader = nullptr;
}

void cefp_quit(void) { CefPostTask(TID_UI, base::BindOnce(&DoQuit)); }

void cefp_create(int id, const char* url, int width, int height, float scale,
                 unsigned int background_argb, const char* extra, int frame_rate,
                 int accelerated) {
  CefPostTask(TID_UI, base::BindOnce(&DoCreate, id, std::string(url), width,
                                     height, scale, background_argb,
                                     std::string(extra ? extra : "{}"),
                                     frame_rate, accelerated));
}

void cefp_close(int id) { CefPostTask(TID_UI, base::BindOnce(&DoClose, id)); }

void cefp_resize(int id, int width, int height, float scale) {
  CefPostTask(TID_UI, base::BindOnce(&DoResize, id, width, height, scale));
}

void cefp_invalidate(int id) {
  CefPostTask(TID_UI, base::BindOnce(&DoInvalidate, id));
}

void cefp_set_focus(int id, int focus) {
  CefPostTask(TID_UI, base::BindOnce(&DoFocus, id, focus));
}

void cefp_set_hidden(int id, int hidden) {
  CefPostTask(TID_UI, base::BindOnce(&DoHidden, id, hidden));
}

void cefp_set_frame_rate(int id, int fps) {
  CefPostTask(TID_UI, base::BindOnce(&DoFrameRate, id, fps));
}

void cefp_set_zoom_level(int id, double level) {
  CefPostTask(TID_UI, base::BindOnce(&DoZoom, id, level));
}

void cefp_load(int id, const char* url) {
  CefPostTask(TID_UI, base::BindOnce(&DoLoad, id, std::string(url)));
}

void cefp_mouse_move(int id, int x, int y, int modifiers, int leave) {
  CefPostTask(TID_UI, base::BindOnce(&DoMouseMove, id, x, y, modifiers, leave));
}

void cefp_mouse_click(int id, int x, int y, int modifiers, int button, int up,
                      int count) {
  CefPostTask(TID_UI, base::BindOnce(&DoMouseClick, id, x, y, modifiers, button,
                                     up, count));
}

void cefp_mouse_wheel(int id, int x, int y, int modifiers, int dx, int dy) {
  CefPostTask(TID_UI,
              base::BindOnce(&DoMouseWheel, id, x, y, modifiers, dx, dy));
}

void cefp_capture_lost(int id) {
  CefPostTask(TID_UI, base::BindOnce(&DoCaptureLost, id));
}

void cefp_devtools(int id, const char* json) {
  CefPostTask(TID_UI, base::BindOnce(&DoDevTools, id, std::string(json)));
}

void cefp_deliver(int id, const char* channel, const char* json) {
  CefPostTask(TID_UI, base::BindOnce(&DoDeliver, id, std::string(channel),
                                     std::string(json)));
}

void cefp_reply(int id, int request, int ok, const char* payload) {
  CefPostTask(TID_UI, base::BindOnce(&DoReply, id, request, ok,
                                     std::string(payload)));
}

void cefp_add_init_script(int id, const char* js, int run_now) {
  CefPostTask(TID_UI, base::BindOnce(&DoInit, id, std::string(js), run_now));
}

void cefp_frame_command(int id, const char* command) {
  CefPostTask(TID_UI,
              base::BindOnce(&DoFrameCommand, id, std::string(command)));
}

double cefp_display_scale(void) {
  return OnMain<double>(^double {
    NSScreen* screen = ScreenUnderMouse();
    return screen ? [screen backingScaleFactor] : 1.0;
  });
}

int cefp_system_dark(void) {
  return OnMain<int>(^int {
    NSString* match = [NSApp.effectiveAppearance bestMatchFromAppearancesWithNames:
        @[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]];
    return [match isEqualToString:NSAppearanceNameDarkAqua];
  });
}

int cefp_display_hz(void) {
  return OnMain<int>(^int {
    NSScreen* screen = ScreenUnderMouse();
    return screen ? (int)[screen maximumFramesPerSecond] : 60;
  });
}

void cefp_pasteboard_write(const char* text) {
  NSString* s = [NSString stringWithUTF8String:text];
  NSPasteboard* board = [NSPasteboard generalPasteboard];
  [board clearContents];
  [board setString:s forType:NSPasteboardTypeString];
}

char* cefp_pasteboard_read(void) {
  NSString* s =
      [[NSPasteboard generalPasteboard] stringForType:NSPasteboardTypeString];
  return strdup(s ? [s UTF8String] : "");
}

}  // extern "C"
