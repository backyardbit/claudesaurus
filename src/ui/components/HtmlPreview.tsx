import { CodeXml, Maximize2, Minimize2 } from "lucide-react";
import { useEffect, useId, useRef, useState } from "react";
import { z } from "zod";
import motion from "../previewMotion.js?raw";
import { trackPreviewMotion } from "../previewVisibility";

const report = z.object({
  claudesaurusFrame: z.string(),
  height: z.number().optional(),
  escape: z.boolean().optional(),
});
const maxHeight = 20_000;

const base = `<!doctype html><style>
:root{--background:var(--bg);--foreground:var(--fg);--border:var(--line);--card:var(--well);--primary:var(--blue);--radius:10px;--font-sans:system-ui,sans-serif;--font-mono:ui-monospace,monospace}
html{background:var(--background);color:var(--foreground);font:15px/1.55 var(--font-sans);-webkit-font-smoothing:antialiased;scrollbar-width:none}
body{margin:0}
code,kbd,pre,samp{font-family:var(--font-mono)}
button,input,textarea,select{font:inherit}
html[data-chat-paused],html[data-chat-paused] *,html[data-chat-paused] *::before,html[data-chat-paused] *::after{animation-play-state:paused!important}
</style>`;

function documentSource(id: string, html: string) {
  return `${base}<script>${motion}
(()=>{
    const root=document.documentElement;
    const send=data=>parent.postMessage({claudesaurusFrame:${JSON.stringify(id)},...data},"*");
    addEventListener("message",e=>{
      if(e.source!==parent)return;
      if(e.data?.claudesaurusMeasure){last=undefined;measure();return}
      if(!e.data?.claudesaurusTheme)return;
      const {scheme,colors}=e.data.claudesaurusTheme;
      root.style.colorScheme=scheme;
      for(const [key,value] of Object.entries(colors))root.style.setProperty(key,value);
    });
    addEventListener("keydown",e=>{if(e.key==="Escape"&&!e.defaultPrevented)send({escape:true})});
    let last,previousTime=0,feedback=0;
    function measure(){
      const height=Math.ceil(root.scrollHeight>root.clientHeight?root.scrollHeight:root.getBoundingClientRect().height);
      if(height===last||!root.clientWidth)return;
      const now=performance.now();
      feedback=height>last&&Math.abs(root.clientHeight-last)<=1&&now-previousTime<100?feedback+1:0;
      previousTime=now;
      if(feedback>=5)return;
      last=height;
      send({height});
    }
    const observer=new ResizeObserver(measure);
    observer.observe(root);
    addEventListener("DOMContentLoaded",()=>{observer.observe(document.body);measure()});
    addEventListener("load",measure);
    send({});
  })()</script>${html}`;
}

function sendTheme(frame: HTMLIFrameElement) {
  const style = getComputedStyle(document.documentElement);
  const colors = Object.fromEntries(
    [
      "--bg",
      "--fg",
      "--line",
      "--well",
      "--muted",
      "--faint",
      "--accent",
      "--blue",
      "--red",
      "--green",
      "--yellow",
    ].map((name) => [name, style.getPropertyValue(name)]),
  );
  frame.contentWindow?.postMessage(
    { claudesaurusTheme: { scheme: style.colorScheme, colors } },
    "*",
  );
}

export function HtmlPreview({
  html,
  onSource,
  hidden,
}: {
  html: string;
  onSource?: () => void;
  hidden?: boolean;
}) {
  const id = useId();
  const frame = useRef<HTMLIFrameElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const [height, setHeight] = useState(48);
  const [expanded, setExpanded] = useState(false);

  useEffect(() => {
    const element = frame.current;
    if (!element) return;
    const stopMotion = trackPreviewMotion(element);
    const message = (event: MessageEvent) => {
      if (event.source !== element.contentWindow) return;
      const parsed = report.safeParse(event.data);
      if (!parsed.success || parsed.data.claudesaurusFrame !== id) return;
      const { height, escape: dismissed } = parsed.data;
      if (dismissed) setExpanded(false);
      else if (height === undefined) sendTheme(element);
      else if (!panel.current?.matches(":popover-open"))
        setHeight(Math.max(1, Math.min(maxHeight, Math.ceil(height))));
    };
    window.addEventListener("message", message);
    const theme = new MutationObserver(() => sendTheme(element));
    theme.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["style", "data-scheme"],
    });
    sendTheme(element);
    return () => {
      stopMotion();
      theme.disconnect();
      window.removeEventListener("message", message);
    };
  }, [id]);

  useEffect(() => {
    const box = panel.current;
    if (!box) return;
    if (!expanded) {
      if (!hidden) frame.current?.contentWindow?.postMessage({ claudesaurusMeasure: true }, "*");
      return;
    }
    box.popover = "manual";
    box.showPopover();
    frame.current?.focus({ preventScroll: true });
    const onEscape = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      event.preventDefault();
      event.stopPropagation();
      setExpanded(false);
    };
    window.addEventListener("keydown", onEscape, true);
    return () => {
      window.removeEventListener("keydown", onEscape, true);
      box.hidePopover();
      box.removeAttribute("popover");
      box.querySelector<HTMLButtonElement>("button:last-child")?.focus({ preventScroll: true });
    };
  }, [expanded, hidden]);

  const title = expanded ? "Exit full screen" : "Open full screen";
  return (
    <div className="inline-html" hidden={hidden} style={{ height }}>
      <div className="html-panel" ref={panel}>
        <iframe
          ref={frame}
          className="html-frame"
          title="HTML preview"
          sandbox="allow-scripts allow-forms"
          srcDoc={documentSource(id, html)}
          onLoad={(e) => sendTheme(e.currentTarget)}
        />
        <div className="html-actions">
          {onSource && !expanded && (
            <button
              type="button"
              className="icon-button"
              aria-label="Show source"
              title="Show source"
              onClick={onSource}
            >
              <CodeXml size={15} />
            </button>
          )}
          <button
            type="button"
            className="icon-button"
            title={title}
            aria-label={title}
            onClick={() => setExpanded(!expanded)}
          >
            {expanded ? <Minimize2 size={15} /> : <Maximize2 size={15} />}
          </button>
        </div>
      </div>
    </div>
  );
}
