import { Check, Copy, PencilLine } from "lucide-react";
import { type ReactNode, useState } from "react";
import { useActions } from "../store";
import { HtmlPreview } from "./HtmlPreview";

const PREVIEWABLE = new Set(["html", "svg"]);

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

  const pending =
    preview && writing ? (
      <div className="preview-pending">
        <PencilLine size={15} />
        <span>Writing {preview.toUpperCase()}…</span>
        <span className="preview-pending-lines">
          {lines} {lines === 1 ? "line" : "lines"}
        </span>
      </div>
    ) : null;

  return (
    <>
      {language === "html" && !writing && (
        <HtmlPreview hidden={view === "source"} html={source} onSource={() => setView("source")} />
      )}
      {preview === "html" ? (
        pending
      ) : (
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
          {pending}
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
      )}
    </>
  );
}
