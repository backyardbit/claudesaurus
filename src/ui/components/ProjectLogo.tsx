import { FolderKanban } from "lucide-react";
import { useSyncExternalStore } from "react";
import {
  DEFAULT_PROJECT_ICON,
  PROJECT_COLORS,
  PROJECT_ICON_FONT,
  PROJECT_ICON_GLYPHS,
} from "../../shared/projectIcons";

let loaded = false;
let asked: string | null = null;
const listeners = new Set<() => void>();

export function loadProjectIconFont(url: string | null) {
  if (url === null || asked === url) return;
  asked = url;
  const face = new FontFace(PROJECT_ICON_FONT, `url(${JSON.stringify(url)})`);
  face.load().then(
    () => {
      document.fonts.add(face);
      loaded = true;
      for (const listener of listeners) listener();
    },
    () => {},
  );
}

function useIconFont() {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => loaded,
  );
}

export function projectColor(color: string | null) {
  return (color !== null && PROJECT_COLORS.get(color)) || "var(--muted)";
}

export function ProjectLogo({
  icon,
  color,
  size,
}: {
  icon: string | null;
  color: string | null;
  size: number;
}) {
  const hasFont = useIconFont();
  const glyph = PROJECT_ICON_GLYPHS.get(icon ?? DEFAULT_PROJECT_ICON) ?? null;
  return (
    <span
      className="project-logo"
      style={{ width: size, height: size, fontSize: size * 0.58, color: projectColor(color) }}
    >
      {hasFont && glyph !== null ? (
        <span style={{ fontFamily: `"${PROJECT_ICON_FONT}"` }}>{String.fromCodePoint(glyph)}</span>
      ) : (
        <FolderKanban size={size * 0.56} />
      )}
    </span>
  );
}
