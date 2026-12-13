import { Check, Copy, PencilLine } from "lucide-react";
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { z } from "zod";
import { useActions } from "../store";

const FrameSizeSchema = z.object({ claudesaurusFrame: z.string(), height: z.number() });
const BASE_STYLE =
  "<style>html{color-scheme:light;background:white}body{margin:12px;font:15px/1.5 system-ui,sans-serif}</style>";
const PREVIEWABLE = new Set(["html", "svg"]);

export function HtmlPreview({ html }: { html: string }) {
  const frameId = useId();
  const [height, setHeight] = useState(48);
  const frame = useRef<HTMLIFrameElement>(null);

  useEffect(() => {
    const onMessage = (e: MessageEvent) => {
      if (e.source !== frame.current?.contentWindow) return;
      const size = FrameSizeSchema.safeParse(e.data);
      if (size.success && size.data.claudesaurusFrame === frameId) {
        setHeight(Math.max(48, Math.min(640, Math.ceil(size.data.height))));
      }
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [frameId]);

  const reporter = `<script>(()=>{const r=()=>parent.postMessage({claudesaurusFrame:${JSON.stringify(frameId)},height:document.documentElement.scrollHeight},"*");new ResizeObserver(r).observe(document.documentElement);addEventListener("load",r);r()})();</script>`;
  return (
    <iframe
      ref={frame}
      className="html-frame"
      title="HTML preview"
      sandbox="allow-scripts allow-forms"
      srcDoc={`${BASE_STYLE}${html}${reporter}`}
      style={{ height }}
    />
  );
}

export function CopyButton({ text, label }: { text: string; label?: string }) {
  const actions = useActions();
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      className="icon-button"
      title="Copy"
      onClick={() => {
        actions.copy(text, label);
        setCopied(true);
        window.setTimeout(() => setCopied(false), 1500);
      }}
    >
      {copied ? <Check size={14} /> : <Copy size={14} />}
    </button>
  );
}

export function CodeBlock({
  language,
  source,
  children,
  writing,
}: {
  language: string | null;
  source: string;
  children: ReactNode;
  writing: boolean;
}) {
  const previewable = language !== null && PREVIEWABLE.has(language);
  const [view, setView] = useState<"rendered" | "source">("rendered");
  const preview = previewable && view === "rendered" ? language : null;
  const lines = preview && writing && source ? source.split("\n").length : 0;

  return (
    <div className="code-block">
      <div className="code-header">
        <span className="code-language">{language ?? "text"}</span>
        {previewable && (
          <div className="segmented">
            {(["rendered", "source"] as const).map((tab) => (
              <button
                key={tab}
                type="button"
                className={view === tab ? "active" : ""}
                onClick={() => setView(tab)}
              >
                {tab === "rendered" ? "Rendered" : "Source"}
              </button>
            ))}
          </div>
        )}
        <CopyButton text={source} />
      </div>
      {preview !== null && writing && (
        <div className="preview-pending">
          <PencilLine size={15} />
          <span>Writing {preview.toUpperCase()}…</span>
          <span className="preview-pending-lines">
            {lines} {lines === 1 ? "line" : "lines"}
          </span>
        </div>
      )}
      {preview === "html" && !writing && <HtmlPreview html={source} />}
      {preview === "svg" && !writing && (
        <div className="svg-preview">
          <img
            src={`data:image/svg+xml;charset=utf-8,${encodeURIComponent(source)}`}
            alt="SVG preview"
          />
        </div>
      )}
      {preview === null && <pre>{children}</pre>}
    </div>
  );
}
