// CEF sub-process (renderer, GPU, utility) entry point, built into each "<app> Helper*.app".
//
// In the renderer it is the page end of the bridge, what Electron's preload does: the browser
// passes a config object with the browser ({"bridge": source, "init": [source...], "theme":
// json}). Every init script runs in every frame's main world before the page's own scripts. In
// the main frame the bridge source, a function expression, is called with a native object
// {send(channel, json), invoke(id, channel, json)} and the initial theme, and returns the
// function the browser's messages are delivered to: deliver("message", channel, json) and
// deliver("reply", id, ok, payload).

#include <map>
#include <string>
#include <vector>

#include "include/cef_app.h"
#include "include/cef_parser.h"
#include "include/cef_render_process_handler.h"
#include "include/cef_v8.h"
#include "include/wrapper/cef_library_loader.h"

namespace {

struct PageState {
  std::string bridge;
  std::string theme;
  std::vector<std::string> init;
  CefRefPtr<CefV8Context> context;  // the main frame's, once the bridge is in
  CefRefPtr<CefV8Value> deliver;
};

std::map<int, PageState> g_pages;

class Native : public CefV8Handler {
 public:
  bool Execute(const CefString& name, CefRefPtr<CefV8Value>,
               const CefV8ValueList& args, CefRefPtr<CefV8Value>& retval,
               CefString& exception) override {
    CefRefPtr<CefV8Context> context = CefV8Context::GetCurrentContext();
    CefRefPtr<CefFrame> frame = context ? context->GetFrame() : nullptr;
    if (!frame) {
      return true;
    }
    bool invoke = name == "invoke";
    size_t base = invoke ? 1 : 0;
    if (args.size() < base + 2 || !args[base]->IsString() ||
        !args[base + 1]->IsString() || (invoke && !args[0]->IsInt())) {
      exception = "bad bridge call";
      return true;
    }
    CefRefPtr<CefProcessMessage> m = CefProcessMessage::Create("ipc");
    CefRefPtr<CefListValue> list = m->GetArgumentList();
    list->SetInt(0, invoke ? 1 : 0);
    list->SetInt(1, invoke ? args[0]->GetIntValue() : 0);
    list->SetString(2, args[base]->GetStringValue());
    list->SetString(3, args[base + 1]->GetStringValue());
    frame->SendProcessMessage(PID_BROWSER, m);
    retval = CefV8Value::CreateUndefined();
    return true;
  }

 private:
  IMPLEMENT_REFCOUNTING(Native);
};

void Report(CefRefPtr<CefFrame> frame, CefRefPtr<CefV8Exception> exception,
            const char* what) {
  if (!exception) {
    return;
  }
  std::string message = std::string("[page bridge] ") + what + ": " +
                        exception->GetMessage().ToString();
  // console.error, so the host sees it through OnConsoleMessage.
  CefRefPtr<CefValue> v = CefValue::Create();
  v->SetString(message);
  std::string js =
      "console.error(" + CefWriteJSON(v, JSON_WRITER_DEFAULT).ToString() + ")";
  frame->ExecuteJavaScript(js, frame->GetURL(), 0);
}

class RenderApp : public CefApp, public CefRenderProcessHandler {
 public:
  CefRefPtr<CefRenderProcessHandler> GetRenderProcessHandler() override {
    return this;
  }

  void OnBrowserCreated(CefRefPtr<CefBrowser> browser,
                        CefRefPtr<CefDictionaryValue> extra_info) override {
    PageState& state = g_pages[browser->GetIdentifier()];
    if (!extra_info || !extra_info->HasKey("config")) {
      return;
    }
    CefRefPtr<CefValue> config =
        CefParseJSON(extra_info->GetString("config"), JSON_PARSER_RFC);
    if (!config || config->GetType() != VTYPE_DICTIONARY) {
      return;
    }
    CefRefPtr<CefDictionaryValue> d = config->GetDictionary();
    if (d->HasKey("bridge")) {
      state.bridge = d->GetString("bridge").ToString();
    }
    if (d->HasKey("theme")) {
      state.theme = d->GetString("theme").ToString();
    }
    if (d->HasKey("init")) {
      CefRefPtr<CefListValue> init = d->GetList("init");
      for (size_t i = 0; i < init->GetSize(); i++) {
        state.init.push_back(init->GetString(i).ToString());
      }
    }
  }

  void OnBrowserDestroyed(CefRefPtr<CefBrowser> browser) override {
    g_pages.erase(browser->GetIdentifier());
  }

  void OnContextCreated(CefRefPtr<CefBrowser> browser,
                        CefRefPtr<CefFrame> frame,
                        CefRefPtr<CefV8Context> context) override {
    auto it = g_pages.find(browser->GetIdentifier());
    if (it == g_pages.end()) {
      return;
    }
    PageState& state = it->second;
    CefString url = frame->GetURL();
    for (const std::string& js : state.init) {
      CefRefPtr<CefV8Value> ret;
      CefRefPtr<CefV8Exception> exception;
      if (!context->Eval(js, "pixel://init", 1, ret, exception)) {
        Report(frame, exception, "init script");
      }
    }
    if (!frame->IsMain() || state.bridge.empty()) {
      return;
    }
    CefRefPtr<CefV8Value> factory;
    CefRefPtr<CefV8Exception> exception;
    if (!context->Eval(state.bridge, "pixel://bridge", 1, factory, exception) ||
        !factory->IsFunction()) {
      Report(frame, exception, "bridge");
      return;
    }
    CefRefPtr<CefV8Handler> handler = new Native();
    CefRefPtr<CefV8Value> native = CefV8Value::CreateObject(nullptr, nullptr);
    native->SetValue("send", CefV8Value::CreateFunction("send", handler),
                     V8_PROPERTY_ATTRIBUTE_READONLY);
    native->SetValue("invoke", CefV8Value::CreateFunction("invoke", handler),
                     V8_PROPERTY_ATTRIBUTE_READONLY);
    CefV8ValueList args = {native, CefV8Value::CreateString(state.theme)};
    CefRefPtr<CefV8Value> deliver = factory->ExecuteFunction(nullptr, args);
    if (!deliver || !deliver->IsFunction()) {
      Report(frame, factory->GetException(), "bridge setup");
      return;
    }
    state.context = context;
    state.deliver = deliver;
  }

  void OnContextReleased(CefRefPtr<CefBrowser> browser, CefRefPtr<CefFrame>,
                         CefRefPtr<CefV8Context> context) override {
    auto it = g_pages.find(browser->GetIdentifier());
    if (it != g_pages.end() && it->second.context &&
        it->second.context->IsSame(context)) {
      it->second.context = nullptr;
      it->second.deliver = nullptr;
    }
  }

  bool OnProcessMessageReceived(CefRefPtr<CefBrowser> browser,
                                CefRefPtr<CefFrame>, CefProcessId,
                                CefRefPtr<CefProcessMessage> message) override {
    auto it = g_pages.find(browser->GetIdentifier());
    if (it == g_pages.end()) {
      return false;
    }
    PageState& state = it->second;
    std::string name = message->GetName().ToString();
    CefRefPtr<CefListValue> args = message->GetArgumentList();
    if (name == "init") {
      std::string js = args->GetString(0).ToString();
      state.init.push_back(js);
      if (!args->GetBool(1)) {
        return true;
      }
      std::vector<CefString> ids;
      browser->GetFrameIdentifiers(ids);
      for (const CefString& id : ids) {
        if (CefRefPtr<CefFrame> f = browser->GetFrameByIdentifier(id)) {
          f->ExecuteJavaScript(js, "pixel://init", 1);
        }
      }
      return true;
    }
    if (name != "deliver" && name != "reply") {
      return false;
    }
    if (!state.deliver || !state.context) {
      return true;  // no page listening: dropped, as Electron drops it
    }
    CefV8ValueList call;
    if (name == "deliver") {
      call = {CefV8Value::CreateString("message"),
              CefV8Value::CreateString(args->GetString(0)),
              CefV8Value::CreateString(args->GetString(1))};
    } else {
      call = {CefV8Value::CreateString("reply"),
              CefV8Value::CreateInt(args->GetInt(0)),
              CefV8Value::CreateBool(args->GetBool(1)),
              CefV8Value::CreateString(args->GetString(2))};
    }
    CefRefPtr<CefV8Context> context = state.context;
    CefRefPtr<CefV8Value> deliver = state.deliver;
    if (context->Enter()) {
      deliver->ExecuteFunction(nullptr, call);
      context->Exit();
    }
    return true;
  }

 private:
  IMPLEMENT_REFCOUNTING(RenderApp);
};

}  // namespace

int main(int argc, char* argv[]) {
  CefScopedLibraryLoader library_loader;
  if (!library_loader.LoadInHelper()) {
    return 1;
  }
  CefMainArgs main_args(argc, argv);
  return CefExecuteProcess(main_args, new RenderApp(), nullptr);
}
