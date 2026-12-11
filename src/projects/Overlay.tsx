import { X } from "lucide-react";
import { type ReactNode, useEffect } from "react";
import { Problem } from "./Conversation";
import { useProjectView } from "./context";
import { projects, useLoad } from "./data";

export type OverlayTarget =
  | { kind: "file"; path: string }
  | { kind: "output"; id: string; filename: string }
  | { kind: "settings" };

function Sheet({
  title,
  onClose,
  children,
}: {
  title: string;
  onClose: () => void;
  children: ReactNode;
}) {
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      event.preventDefault();
      onClose();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [onClose]);
  return (
    <div className="overlay">
      <div className="sheet">
        <header className="pane-head">
          <span className="pane-title">{title}</span>
          <span className="spacer" />
          <button type="button" className="icon-button" title="Close (Esc)" onClick={onClose}>
            <X size={16} />
          </button>
        </header>
        <div className="sheet-body">{children}</div>
      </div>
    </div>
  );
}

function Preview({
  target,
  onClose,
}: {
  target: Exclude<OverlayTarget, { kind: "settings" }>;
  onClose: () => void;
}) {
  const { project } = useProjectView();
  const projectId = project.id;
  const key = target.kind === "file" ? `file:${target.path}` : `output:${target.id}`;
  const preview = useLoad(
    `${projectId}:${key}`,
    () =>
      target.kind === "file"
        ? projects().call("openFile", { projectId, path: target.path })
        : projects().call("openOutput", { projectId, outputId: target.id }),
    0,
  );
  const name =
    target.kind === "file" ? (target.path.split("/").at(-1) ?? target.path) : target.filename;
  return (
    <Sheet title={name} onClose={onClose}>
      {preview.error && <Problem text={preview.error} />}
      {preview.loading && <div className="empty">Loading…</div>}
      {preview.data?.kind === "unsupported" && (
        <div className="empty">This file can’t be shown here. Open it in the Claude app.</div>
      )}
      {preview.data?.kind === "text" && (
        <>
          <pre className="preview">{preview.data.content}</pre>
          {preview.data.truncated && <div className="empty">The rest of the file isn’t shown.</div>}
        </>
      )}
    </Sheet>
  );
}

function Settings({ onClose }: { onClose: () => void }) {
  const { project } = useProjectView();
  const projectId = project.id;
  const settings = useLoad(
    `settings:${projectId}`,
    () => projects().call("settings", { projectId }),
    0,
  );
  return (
    <Sheet title={`${project.name} settings`} onClose={onClose}>
      {settings.error && <Problem text={settings.error} />}
      {settings.loading && <div className="empty">Loading…</div>}
      {settings.data && (
        <dl className="settings">
          <dt>Instructions</dt>
          <dd>
            <div className="dim">Instructions are sent to each new thread in this project.</div>
            {settings.data.instructions ? (
              <pre className="preview">{settings.data.instructions}</pre>
            ) : (
              <div className="empty">None</div>
            )}
          </dd>
          <dt>Model</dt>
          <dd>{settings.data.model ?? "Default"}</dd>
          <dt>Repositories</dt>
          <dd>
            {settings.data.repositories.length === 0
              ? "None"
              : settings.data.repositories.map((url) => <div key={url}>{url}</div>)}
          </dd>
          <dt>Memory</dt>
          <dd>{settings.data.memoryEnabled ? "On" : "Off"}</dd>
        </dl>
      )}
    </Sheet>
  );
}

export function Overlay({ target, onClose }: { target: OverlayTarget; onClose: () => void }) {
  return target.kind === "settings" ? (
    <Settings onClose={onClose} />
  ) : (
    <Preview target={target} onClose={onClose} />
  );
}
