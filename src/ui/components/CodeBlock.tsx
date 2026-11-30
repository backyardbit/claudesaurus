import { Check, Copy, PencilLine } from "lucide-react";
import { type ReactNode, useState } from "react";
import { useActions } from "../store";
import { HtmlPreview } from "./HtmlPreview";

export function CopyButton({ text }: { text: string }) {
  const actions = useActions();
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      className="icon-button"
      title="Copy"
      onClick={() => {
        actions.copy(text);
        setCopied(true);
        window.setTimeout(() => setCopied(false), 1500);
      }}
    >
      {copied ? <Check size={14} /> : <Copy size={14} />}
    </button>
  );
}

const PREVIEWABLE = new Set(["html", "svg"]);

function svgDataUrl(source: string) {
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(source)}`;
}

type CodeBlockProps = {
  language: string | null;
  source: string;
  children: ReactNode;
  writing: boolean;
};

function PreviewPending({ language, source }: { language: string; source: string }) {
  const lines = source === "" ? 0 : source.split("\n").length;
  return (
    <div className="preview-pending">
      <PencilLine size={15} />
      <span>Writing {language.toUpperCase()}…</span>
      <span className="preview-pending-lines">
        {lines} {lines === 1 ? "line" : "lines"}
      </span>
    </div>
  );
}

export function CodeBlock({ language, source, children, writing }: CodeBlockProps) {
  const previewable = language !== null && PREVIEWABLE.has(language);
  const [view, setView] = useState<"rendered" | "source">("rendered");
  const preview = previewable && view === "rendered" ? language : null;

  return (
    <div className="code-block">
      <div className="code-header">
        <span className="code-language">{language ?? "text"}</span>
        {previewable && (
          <div className="segmented">
            <button
              type="button"
              className={view === "rendered" ? "active" : ""}
              onClick={() => setView("rendered")}
            >
              Rendered
            </button>
            <button
              type="button"
              className={view === "source" ? "active" : ""}
              onClick={() => setView("source")}
            >
              Source
            </button>
          </div>
        )}
        <CopyButton text={source} />
      </div>
      {preview !== null && writing && <PreviewPending language={preview} source={source} />}
      {preview === "html" && !writing && <HtmlPreview html={source} />}
      {preview === "svg" && !writing && (
        <div className="svg-preview">
          <img src={svgDataUrl(source)} alt="SVG preview" />
        </div>
      )}
      {preview === null && <pre>{children}</pre>}
    </div>
  );
}
