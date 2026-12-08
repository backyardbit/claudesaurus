/* oxlint-disable eslint/no-restricted-imports -- Single styled adapter around Pierre's viewer. */
import {
  CodeView,
  type CodeViewProps,
  type ControlledCodeViewProps,
  type UncontrolledCodeViewProps,
  useWorkerPool,
  WorkerPoolContextProvider,
} from "@pierre/diffs/react";
/* oxlint-enable eslint/no-restricted-imports */
import DiffsWorker from "@pierre/diffs/worker/worker.js?worker";
import { useEffect, useMemo } from "react";
import { type DiffThemeName, useTheme } from "~/lib/diffRendering";

const DIFF_VIEW_UNSAFE_CSS = `
[data-diffs-header],[data-diff],[data-file],[data-error-wrapper],[data-virtualizer-buffer] {
  --diffs-header-font-family: var(--font-sans) !important; --diffs-font-family: var(--font-mono) !important;
  --diffs-bg: var(--code-background) !important; --diffs-light-bg: var(--code-background) !important; --diffs-dark-bg: var(--code-background) !important;
  --diffs-token-light-bg: transparent; --diffs-token-dark-bg: transparent;
  --diffs-bg-context-override: color-mix(in srgb, var(--code-background) 97%, var(--code-foreground));
  --diffs-bg-hover-override: color-mix(in srgb, var(--code-background) 94%, var(--code-foreground));
  --diffs-bg-separator-override: color-mix(in srgb, var(--code-background) 95%, var(--code-foreground));
  --diffs-bg-buffer-override: color-mix(in srgb, var(--code-background) 90%, var(--code-foreground));
  --diffs-bg-addition-override: light-dark(color-mix(in srgb, var(--code-background) 50%, var(--success)), color-mix(in srgb, var(--code-background) 70%, var(--success)));
  --diffs-bg-addition-number-override: light-dark(color-mix(in srgb, var(--code-background) 35%, var(--success)), color-mix(in srgb, var(--code-background) 60%, var(--success)));
  --diffs-bg-addition-hover-override: color-mix(in srgb, var(--code-background) 85%, var(--success));
  --diffs-bg-addition-emphasis-override: color-mix(in srgb, var(--code-background) 80%, var(--success));
  --diffs-bg-deletion-override: light-dark(color-mix(in srgb, var(--code-background) 50%, var(--destructive)), color-mix(in srgb, var(--code-background) 70%, var(--destructive)));
  --diffs-bg-deletion-number-override: light-dark(color-mix(in srgb, var(--code-background) 35%, var(--destructive)), color-mix(in srgb, var(--code-background) 60%, var(--destructive)));
  --diffs-bg-deletion-hover-override: color-mix(in srgb, var(--code-background) 85%, var(--destructive));
  --diffs-bg-deletion-emphasis-override: color-mix(in srgb, var(--code-background) 80%, var(--destructive));
  background-color: var(--diffs-bg) !important; color: var(--code-foreground) !important;
}
:is([data-line],[data-line-annotation],[data-merge-conflict],[data-merge-conflict-actions],[data-no-newline])[data-selected-line] {
  --diffs-line-bg: light-dark(color-mix(in lab, var(--code-background) 88%, color-mix(in srgb, var(--code-background) 50%, var(--diffs-modified-base))), color-mix(in lab, var(--code-background) 80%, color-mix(in srgb, var(--code-background) 70%, var(--diffs-modified-base)))) !important;
}
:is([data-gutter-buffer],[data-column-number])[data-selected-line] {
  --diffs-line-bg: light-dark(color-mix(in lab, var(--code-background) 91%, color-mix(in srgb, var(--code-background) 35%, var(--diffs-modified-base))), color-mix(in lab, var(--code-background) 85%, color-mix(in srgb, var(--code-background) 60%, var(--diffs-modified-base)))) !important;
}
[data-indicators="bars"] :is([data-column-number],[data-gutter-buffer="annotation"])[data-selected-line] {
  position: relative;
  &::before { position: absolute !important; inset-block: 0 !important; inset-inline-start: 0 !important; display: block !important; width: 4px !important; min-width: 4px !important; max-width: 4px !important; height: auto !important; padding: 0 !important; content: "" !important; background-color: var(--diffs-modified-base) !important; background-image: none !important; }
}
[data-file-info] { background-color: var(--code-background) !important; border-block-color: transparent !important; color: var(--code-foreground) !important; }
[data-diffs-header] {
  position: sticky !important; top: 0; z-index: 4; background-color: var(--code-background) !important; border-bottom-color: transparent !important; align-items: center !important;
  font-family: var(--font-sans) !important; font-size: 12px !important; line-height: 1 !important; min-height: 32px !important; padding-block: 6px !important; padding-inline: 8px 12px !important;
  &:hover { background-color: var(--code-background) !important; box-shadow: inset 3px 0 color-mix(in srgb, var(--code-foreground) 24%, transparent); }
  & [data-header-content], & [data-metadata] { align-items: center !important; line-height: 1 !important; }
  & [data-metadata] { font-variant-numeric: tabular-nums; }
  & [data-additions-count], & [data-deletions-count] { display: none !important; }
  & [data-change-icon], & [data-rename-icon] { display: block; flex-shrink: 0; }
}
:is([data-separator="line-info"],[data-separator="line-info-basic"]) {
  height: 24px !important; margin-block: 0 !important; background-color: var(--code-background) !important;
  & [data-separator-wrapper] { padding-inline: 8px 12px !important; background-color: transparent !important; }
  & [data-separator-content] { gap: 8px; padding-inline: 0 !important; background-color: transparent !important; color: color-mix(in srgb, var(--code-foreground) 52%, var(--code-background)) !important; font-family: var(--font-sans) !important; font-size: 11px !important; text-decoration: none !important; }
  & [data-unmodified-lines] {
    display: flex !important; min-width: 0; flex: 1 1 auto; align-items: center; gap: 8px;
    &::before, &::after { width: auto; height: 1px; flex: 1 1 auto; content: ""; background-color: color-mix(in srgb, var(--code-background) 92%, var(--code-foreground)); }
  }
  &[data-expand-index] {
    & [data-unmodified-lines] { cursor: pointer; }
    & [data-separator-wrapper] { grid-template-columns: 0 minmax(0, 1fr) !important; }
    & [data-separator-content] { grid-column: 2 !important; }
  }
  & [data-expand-button] { position: absolute !important; width: 1px !important; height: 1px !important; margin: -1px !important; padding: 0 !important; overflow: hidden !important; clip-path: inset(50%) !important; border: 0 !important; white-space: nowrap !important; }
  &:has([data-expand-button]) [data-separator-content] { cursor: pointer; }
  &:has([data-expand-button]):is(:hover,:focus-within) {
    & [data-separator-content] { color: color-mix(in srgb, var(--code-foreground) 76%, var(--code-background)) !important; }
    & [data-unmodified-lines]::before, & [data-unmodified-lines]::after { background-color: color-mix(in srgb, var(--code-background) 84%, var(--code-foreground)); }
  }
}
[data-title] {
  cursor: pointer; transition: color 120ms ease, text-decoration-color 120ms ease; text-decoration: underline; text-decoration-color: transparent; text-underline-offset: 2px; font-family: var(--font-sans) !important;
  &:hover { color: color-mix(in srgb, var(--code-foreground) 84%, var(--primary)) !important; text-decoration-color: currentColor; }
}
[data-diff],[data-file] { transition: opacity 200ms ease-out; }
@starting-style { [data-diff],[data-file] { opacity: 0; } }
@media (prefers-reduced-motion: reduce) { [data-diff],[data-file] { transition: none; } }
`;

function DiffWorkerThemeSync({ themeName }: { themeName: DiffThemeName }) {
  const pool = useWorkerPool();
  useEffect(() => {
    if (!pool) return;
    void (async () => {
      try {
        const cur = pool.getDiffRenderOptions();
        if (cur.theme !== themeName) await pool.setRenderOptions({ ...cur, theme: themeName });
      } catch (cause) {
        console.error(`The diff worker could not switch to ${themeName}`, cause);
      }
    })();
  }, [themeName, pool]);
  return null;
}

type StyledDiffCodeViewProps<LAnnotation> = (
  | Omit<ControlledCodeViewProps<LAnnotation>, "options">
  | Omit<UncontrolledCodeViewProps<LAnnotation>, "options">
) & {
  readonly options?: Omit<
    NonNullable<CodeViewProps<LAnnotation>["options"]>,
    "unsafeCSS" | "itemMetrics" | "layout"
  >;
};

export function StyledDiffCodeView<LAnnotation = undefined>({
  options,
  className,
  ...props
}: StyledDiffCodeViewProps<LAnnotation>) {
  const { syntaxThemeName } = useTheme();
  const poolSize = useMemo(() => {
    const cores =
      typeof navigator === "undefined" ? 4 : Math.max(1, navigator.hardwareConcurrency || 4);
    return Math.max(2, Math.min(6, Math.floor(cores / 2)));
  }, []);
  return (
    <WorkerPoolContextProvider
      poolOptions={{ workerFactory: () => new DiffsWorker(), poolSize, totalASTLRUCacheSize: 240 }}
      highlighterOptions={{
        theme: syntaxThemeName,
        tokenizeMaxLineLength: 1_000,
        useTokenTransformer: true,
      }}
    >
      <DiffWorkerThemeSync themeName={syntaxThemeName} />
      <CodeView<LAnnotation>
        {...props}
        className={`diff-render-surface [--code-background:var(--background)] outline-none${className ? ` ${className}` : ""}`}
        options={{
          ...options,
          unsafeCSS: DIFF_VIEW_UNSAFE_CSS,
          itemMetrics: {
            diffHeaderHeight: 32,
            hunkSeparatorHeight: 24,
            spacing: 0,
            paddingTop: 0,
            paddingBottom: 8,
          },
          layout: { paddingTop: 0, paddingBottom: 0, gap: 0 },
        }}
      />
    </WorkerPoolContextProvider>
  );
}
