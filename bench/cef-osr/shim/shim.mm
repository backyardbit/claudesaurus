// CEF windowless-rendering shim for the Go host. Runs in the browser process
// (the Go binary); helper processes are a separate executable (helper/).

#import <Cocoa/Cocoa.h>
#include <IOSurface/IOSurface.h>

#include <string>
#include <vector>

#include "include/base/cef_callback.h"
#include "include/cef_app.h"
#include "include/cef_application_mac.h"
#include "include/cef_browser.h"
#include "include/cef_client.h"
#include "include/wrapper/cef_closure_task.h"
#include "include/wrapper/cef_library_loader.h"

#include "shim.h"

// CEF requires an NSApplication that implements CefAppProtocol.
@interface CefbApplication : NSApplication <CefAppProtocol> {
  BOOL handlingSendEvent_;
}
@end

@implementation CefbApplication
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
CefRefPtr<CefBrowser> g_browser;
int g_width = 800, g_height = 600;
float g_scale = 1;
std::vector<cefb_rect> g_rects;

void ToRects(const CefRenderHandler::RectList& in) {
  g_rects.clear();
  for (const CefRect& r : in) {
    g_rects.push_back({r.x, r.y, r.width, r.height});
  }
}

class App : public CefApp {
 public:
  void OnBeforeCommandLineProcessing(
      const CefString& process_type,
      CefRefPtr<CefCommandLine> command_line) override {
    if (!process_type.empty()) {
      return;
    }
    // No keychain prompt, no background traffic, and wheel events scroll at
    // once so the scroll test measures input-to-frame, not an animation.
    command_line->AppendSwitch("use-mock-keychain");
    command_line->AppendSwitch("disable-background-networking");
    command_line->AppendSwitch("disable-component-update");
    command_line->AppendSwitch("disable-smooth-scrolling");
    command_line->AppendSwitch("no-first-run");
    // Pages are file:// URLs; without this, CORS blocks their @font-face
    // loads (KaTeX fonts) because every file:// page is a unique origin.
    command_line->AppendSwitch("allow-file-access-from-files");
    // Chromium otherwise clones the signed app bundle and leaves a
    // code-sign-clone-cleanup process running after exit.
    std::string disabled = command_line->GetSwitchValue("disable-features");
    disabled += disabled.empty() ? "" : ",";
    command_line->AppendSwitchWithValue("disable-features",
                                        disabled + "MacAppCodeSignClone");
  }

 private:
  IMPLEMENT_REFCOUNTING(App);
};

class Client : public CefClient,
               public CefRenderHandler,
               public CefDisplayHandler,
               public CefLifeSpanHandler {
 public:
  CefRefPtr<CefRenderHandler> GetRenderHandler() override { return this; }
  CefRefPtr<CefDisplayHandler> GetDisplayHandler() override { return this; }
  CefRefPtr<CefLifeSpanHandler> GetLifeSpanHandler() override { return this; }

  void GetViewRect(CefRefPtr<CefBrowser>, CefRect& rect) override {
    rect = CefRect(0, 0, g_width, g_height);
  }

  bool GetScreenInfo(CefRefPtr<CefBrowser>, CefScreenInfo& info) override {
    info.device_scale_factor = g_scale;
    info.rect = CefRect(0, 0, g_width, g_height);
    info.available_rect = info.rect;
    return true;
  }

  void OnPaint(CefRefPtr<CefBrowser>,
               PaintElementType type,
               const RectList& dirty,
               const void* buffer,
               int width,
               int height) override {
    if (type != PET_VIEW) {
      return;
    }
    ToRects(dirty);
    goOnPaint(0, const_cast<void*>(buffer), width, height, width * 4,
              (int)g_rects.size(), g_rects.data());
  }

  void OnAcceleratedPaint(CefRefPtr<CefBrowser>,
                          PaintElementType type,
                          const RectList& dirty,
                          const CefAcceleratedPaintInfo& info) override {
    if (type != PET_VIEW) {
      return;
    }
    // The IOSurface is only valid during this call: lock it and let Go read
    // the pixels.
    IOSurfaceRef surface = (IOSurfaceRef)info.shared_texture_io_surface;
    if (IOSurfaceLock(surface, kIOSurfaceLockReadOnly, nullptr) !=
        kIOReturnSuccess) {
      return;
    }
    ToRects(dirty);
    goOnPaint(1, IOSurfaceGetBaseAddress(surface),
              (int)IOSurfaceGetWidth(surface), (int)IOSurfaceGetHeight(surface),
              (int)IOSurfaceGetBytesPerRow(surface), (int)g_rects.size(),
              g_rects.data());
    IOSurfaceUnlock(surface, kIOSurfaceLockReadOnly, nullptr);
  }

  void OnScrollOffsetChanged(CefRefPtr<CefBrowser>, double x,
                             double y) override {
    goOnScroll(x, y);
  }

  void OnTitleChange(CefRefPtr<CefBrowser> browser,
                     const CefString& title) override {
    std::string s = title.ToString();
    // The page may be static by the time it says it is ready; ask for one
    // more frame so the host gets a frame that follows the title.
    if (s == "ready") {
      browser->GetHost()->Invalidate(PET_VIEW);
    }
    goOnTitle(const_cast<char*>(s.c_str()));
  }

  void OnAfterCreated(CefRefPtr<CefBrowser> browser) override {
    g_browser = browser;
    browser->GetHost()->WasHidden(false);
    browser->GetHost()->SetFocus(true);
  }

  void OnBeforeClose(CefRefPtr<CefBrowser>) override {
    g_browser = nullptr;
    goOnClosed();
    CefQuitMessageLoop();
  }

 private:
  IMPLEMENT_REFCOUNTING(Client);
};

void DoClose() {
  if (g_browser) {
    g_browser->GetHost()->CloseBrowser(true);
  } else {
    CefQuitMessageLoop();
  }
}

void DoWheel(int x, int y, int dx, int dy) {
  if (!g_browser) {
    return;
  }
  CefMouseEvent ev;
  ev.x = x;
  ev.y = y;
  ev.modifiers = 0;
  g_browser->GetHost()->SendMouseWheelEvent(ev, dx, dy);
}

void DoEval(std::string js) {
  if (g_browser) {
    CefRefPtr<CefFrame> frame = g_browser->GetMainFrame();
    frame->ExecuteJavaScript(js, frame->GetURL(), 0);
  }
}

}  // namespace

extern "C" {

int cefb_init(int argc, char** argv, const char* cache_dir, int frame_rate) {
  g_loader = new CefScopedLibraryLoader();
  if (!g_loader->LoadInMain()) {
    return 1;
  }
  [CefbApplication sharedApplication];
  // Never show a Dock icon or a window.
  [NSApp setActivationPolicy:NSApplicationActivationPolicyProhibited];

  CefMainArgs main_args(argc, argv);
  CefSettings settings;
  settings.no_sandbox = true;
  settings.windowless_rendering_enabled = true;
  settings.log_severity = LOGSEVERITY_ERROR;
  CefString(&settings.root_cache_path) = cache_dir;
  CefString(&settings.cache_path) = std::string(cache_dir) + "/default";
  if (!CefInitialize(main_args, settings, new App(), nullptr)) {
    return 2;
  }
  return 0;
}

void cefb_create_browser(const char* url, int width, int height, float scale,
                         int accelerated, int frame_rate) {
  g_width = width;
  g_height = height;
  g_scale = scale;
  CefWindowInfo window_info;
  window_info.SetAsWindowless(nullptr);
  window_info.shared_texture_enabled = accelerated ? 1 : 0;
  CefBrowserSettings browser_settings;
  browser_settings.windowless_frame_rate = frame_rate;
  browser_settings.background_color = CefColorSetARGB(255, 255, 255, 255);
  CefBrowserHost::CreateBrowser(window_info, new Client(), url,
                                browser_settings, nullptr, nullptr);
}

void cefb_run(void) {
  CefRunMessageLoop();
}

void cefb_shutdown(void) {
  CefShutdown();
  delete g_loader;
  g_loader = nullptr;
}

void cefb_close(void) {
  CefPostTask(TID_UI, base::BindOnce(&DoClose));
}

void cefb_wheel(int x, int y, int dx, int dy) {
  CefPostTask(TID_UI, base::BindOnce(&DoWheel, x, y, dx, dy));
}

void cefb_eval(const char* js) {
  CefPostTask(TID_UI, base::BindOnce(&DoEval, std::string(js)));
}

}  // extern "C"
