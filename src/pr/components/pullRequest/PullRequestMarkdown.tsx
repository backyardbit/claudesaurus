import type { Element } from "hast";
import { CheckIcon, CopyIcon, ExternalLinkIcon, PlayIcon, WrapTextIcon } from "lucide-react";
import {
  Children,
  type ComponentProps,
  isValidElement,
  memo,
  type ReactNode,
  useState,
} from "react";
import ReactMarkdown from "react-markdown";
import rehypeHighlight from "rehype-highlight";
import rehypeRaw from "rehype-raw";
import rehypeSanitize, { defaultSchema } from "rehype-sanitize";
import remarkGfm from "remark-gfm";
import { Button, cn, openLink, Textarea, TipButton, useCopyToClipboard } from "../ui";

const SANITIZE_SCHEMA = {
  ...defaultSchema,
  tagNames: [...(defaultSchema.tagNames ?? []), "details", "summary", "picture", "source"],
  attributes: {
    ...defaultSchema.attributes,
    code: [["className", /^language-./]],
    source: ["srcSet", "media"],
    details: ["open"],
  },
};

const FENCE_RE = /^\s{0,3}(`{3,}|~{3,})(.*)$/u;
const VIDEO_URL_RE =
  /\.(?:mp4|webm|mov|m4v|ogv)(?:$|[?#])|^https:\/\/github\.com\/user-attachments\/assets\/[\w-]+$/iu;
const VIDEO_SRC_RE = /<(?:video|source)\b[^>]*\bsrc\s*=\s*["']([^"']+)["']/iu;

function isWebUrl(url: string) {
  try {
    const { protocol } = new URL(url);
    return protocol === "https:" || protocol === "http:";
  } catch {
    return false;
  }
}

type BodySegment =
  | { readonly id: string; readonly kind: "markdown"; readonly text: string }
  | { readonly id: string; readonly kind: "video"; readonly url: string };

function splitPullRequestBody(body: string): BodySegment[] {
  const segments: BodySegment[] = [];
  const markdown: string[] = [];
  let openFence: string | null = null;
  const flush = () => {
    const text = markdown.join("\n").replace(/^\n+/u, "").replace(/\s+$/u, "");
    markdown.length = 0;
    if (text.trim()) segments.push({ id: `m:${segments.length}`, kind: "markdown", text });
  };
  const lines = body.split("\n");
  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i]!;
    const fence = FENCE_RE.exec(line);
    if (fence) {
      const m = fence[1]!;
      if (!openFence) openFence = m;
      else if (m[0] === openFence[0] && m.length >= openFence.length && !fence[2]!.trim())
        openFence = null;
      markdown.push(line);
      continue;
    }
    if (openFence || /^(?: {4}|\t)/u.test(line)) {
      markdown.push(line);
      continue;
    }
    const bare = /^<?(https?:\/\/\S+?)>?$/u.exec(line.trim())?.[1];
    if (bare && isWebUrl(bare) && VIDEO_URL_RE.test(bare)) {
      flush();
      segments.push({ id: `v:${segments.length}`, kind: "video", url: bare });
      continue;
    }
    if (/^\s*<video\b/iu.test(line)) {
      const limit = Math.min(i + 8, lines.length) - 1;
      let end = i;
      while (end < limit && !/<\/video>\s*$/iu.test(lines[end]!)) end += 1;
      const src = /<\/video>\s*$/iu.test(lines[end]!)
        ? VIDEO_SRC_RE.exec(lines.slice(i, end + 1).join("\n"))?.[1]
        : undefined;
      if (src && isWebUrl(src)) {
        flush();
        segments.push({ id: `v:${segments.length}`, kind: "video", url: src });
        i = end;
        continue;
      }
    }
    markdown.push(line);
  }
  flush();
  return segments;
}

const textOf = (node: ReactNode): string =>
  Children.toArray(node)
    .map((c) =>
      isValidElement<{ children?: ReactNode }>(c) ? textOf(c.props.children) : String(c),
    )
    .join("");

function codeLanguage(node: Element | undefined) {
  const code = node?.children.find(
    (c): c is Element => c.type === "element" && c.tagName === "code",
  );
  const cls = code?.properties.className;
  const lang = Array.isArray(cls)
    ? cls.map(String).find((n) => n.startsWith("language-"))
    : undefined;
  return lang ? lang.slice("language-".length) : null;
}

function CodeBlock({ node, children }: ComponentProps<"pre"> & { node?: Element }) {
  const [wrapped, setWrapped] = useState(false);
  const { copyToClipboard, isCopied } = useCopyToClipboard(1600);
  return (
    <div
      className="chat-markdown-codeblock my-[0.65rem] overflow-hidden rounded-[var(--radius)] border border-border/70 bg-secondary leading-snug dark:border-transparent dark:bg-input/32"
      data-wrap={wrapped ? "true" : "false"}
    >
      <div className="chat-markdown-codeblock-header flex select-none items-center justify-between gap-2 pt-1.5 pr-1.5 pb-0 pl-3">
        <span className="font-mono text-[0.6875rem]">{codeLanguage(node) ?? "text"}</span>
        <span className="flex items-center gap-0.5" role="toolbar" aria-label="Code block actions">
          <TipButton
            label={wrapped ? "Disable line wrapping" : "Wrap lines"}
            variant="ghost"
            size="icon-xs"
            className="chat-markdown-chrome-action"
            aria-pressed={wrapped}
            onClick={() => setWrapped((v) => !v)}
          >
            <WrapTextIcon className="size-3" />
          </TipButton>
          <TipButton
            label={isCopied ? "Copied" : "Copy code"}
            variant="ghost"
            size="icon-xs"
            className="chat-markdown-chrome-action"
            onClick={() => copyToClipboard(textOf(children).replace(/\n$/, ""))}
          >
            {isCopied ? <CheckIcon className="size-3" /> : <CopyIcon className="size-3" />}
          </TipButton>
        </span>
      </div>
      <pre>{children}</pre>
    </div>
  );
}

const Anchor = ({ href, children }: ComponentProps<"a">) => (
  <a
    href={href}
    title={href}
    onClick={(e) => {
      e.preventDefault();
      if (href) openLink(href);
    }}
  >
    {children}
  </a>
);

const COMPONENTS = { pre: CodeBlock, a: Anchor };
const REMARK_PLUGINS = [remarkGfm];
const REHYPE_PLUGINS: ComponentProps<typeof ReactMarkdown>["rehypePlugins"] = [
  rehypeRaw,
  [rehypeSanitize, SANITIZE_SCHEMA],
  [rehypeHighlight, { detect: false }],
];

const ChatMarkdown = memo(function ChatMarkdown({ text }: { text: string }) {
  return (
    <div className="chat-markdown w-full min-w-0 text-sm leading-relaxed text-foreground/80 [overflow-wrap:anywhere] [word-break:break-word]">
      <ReactMarkdown
        remarkPlugins={REMARK_PLUGINS}
        rehypePlugins={REHYPE_PLUGINS}
        components={COMPONENTS}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
});

export const PullRequestMarkdown = ({ text, className }: { text: string; className?: string }) => (
  <div className={cn("space-y-3", className)}>
    {splitPullRequestBody(text).map((seg) =>
      seg.kind === "markdown" ? (
        <ChatMarkdown key={seg.id} text={seg.text} />
      ) : (
        <a
          key={seg.id}
          href={seg.url}
          onClick={(e) => {
            e.preventDefault();
            openLink(seg.url);
          }}
          className="flex items-center gap-2 rounded-lg border border-border/60 bg-muted/30 px-3 py-2 text-sm hover:bg-muted/60"
        >
          <PlayIcon aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />
          <span className="min-w-0 flex-1 truncate">Copy the video's link</span>
          <ExternalLinkIcon aria-hidden className="size-3 shrink-0 text-muted-foreground" />
        </a>
      ),
    )}
  </div>
);

export function PullRequestMarkdownEditor({
  value,
  placeholder,
  label,
  saving,
  allowEmpty = false,
  className,
  onSave,
  onCancel,
}: {
  readonly value: string;
  readonly placeholder?: string;
  readonly label: string;
  readonly saving: boolean;
  readonly allowEmpty?: boolean;
  readonly className?: string;
  readonly onSave: (next: string) => void;
  readonly onCancel: () => void;
}) {
  const [draft, setDraft] = useState(value);
  const [preview, setPreview] = useState(false);
  const [seed, setSeed] = useState(value);
  if (seed !== value) {
    setSeed(value);
    setDraft(value);
  }
  const empty = !draft.trim();
  return (
    <div
      className={cn("space-y-2", className)}
      onKeyDown={(e) => {
        if (e.key === "Escape" && !saving) {
          e.preventDefault();
          onCancel();
        }
      }}
    >
      <div className="flex items-center gap-1">
        {(["Write", "Preview"] as const).map((tab, i) => (
          <Button
            key={tab}
            size="xs"
            variant={preview === (i === 1) ? "outline" : "ghost"}
            disabled={saving}
            onClick={() => setPreview(i === 1)}
          >
            {tab}
          </Button>
        ))}
      </div>
      {preview ? (
        <div className="rounded-lg border border-border/60 px-3 py-2">
          {empty ? (
            <p className="text-xs text-muted-foreground">Nothing to preview.</p>
          ) : (
            <PullRequestMarkdown text={draft} />
          )}
        </div>
      ) : (
        <Textarea
          autoFocus
          disabled={saving}
          value={draft}
          rows={6}
          placeholder={placeholder}
          aria-label={label}
          onChange={(e) => setDraft(e.target.value)}
        />
      )}
      <div className="flex justify-end gap-2">
        <Button size="xs" variant="ghost" disabled={saving} onClick={onCancel}>
          Cancel
        </Button>
        <Button
          size="xs"
          variant="outline"
          disabled={saving || (empty && !allowEmpty)}
          onClick={() => onSave(draft)}
        >
          {saving ? "Saving..." : "Save"}
        </Button>
      </div>
    </div>
  );
}
