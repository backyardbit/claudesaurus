import type { Element } from "hast";
import { CircleAlert } from "lucide-react";
import {
  Children,
  type ComponentProps,
  createContext,
  Fragment,
  isValidElement,
  memo,
  type ReactNode,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import ReactMarkdown, { defaultUrlTransform } from "react-markdown";
import rehypeKatex from "rehype-katex";
import rehypeRaw from "rehype-raw";
import rehypeSanitize, { defaultSchema } from "rehype-sanitize";
import remarkGfm from "remark-gfm";
import remarkMath from "remark-math";
import { markOpenFence } from "../fence";
import { hasMath, normalizeMath } from "../math";
import { useActions, useAppState } from "../store";
import { isVideo, videoName, videoUrl } from "../video";
import { CodeBlock } from "./CodeBlock";
import { Source } from "./Source";

const CONVERT = "Convert it to MP4 with H.264 video, or to WebM.";
const sanitizeSchema = {
  ...defaultSchema,
  attributes: {
    ...defaultSchema.attributes,
    code: [["className", /^language-./, "math-inline", "math-display"]],
    pre: [["dataFence", "open"]],
  },
  protocols: { ...defaultSchema.protocols, src: [...(defaultSchema.protocols?.src ?? []), "file"] },
};
const StreamingContext = createContext(false);

function Video({ src, title }: { src: string; title: string }) {
  const cwd = useAppState((s) => s.session?.cwd ?? null);
  const url = videoUrl(src, cwd);
  const [failed, setFailed] = useState<string | null>(null);
  const video = useRef<HTMLVideoElement>(null);

  useEffect(() => {
    const el = url !== null && failed === null ? video.current : null;
    if (!el) return;
    const observer = new IntersectionObserver(([entry]) => {
      if (entry && !entry.isIntersecting) el.pause();
    });
    observer.observe(el);
    return () => observer.disconnect();
  }, [url, failed]);

  if (url !== null && failed === null) {
    return (
      // biome-ignore lint/a11y/useMediaCaption: an agent's recording comes without captions
      <video
        ref={video}
        className="video"
        src={url}
        title={title || undefined}
        controls
        playsInline
        preload="metadata"
        onLoadedMetadata={(e) => {
          if (e.currentTarget.videoWidth === 0) {
            setFailed(
              `It has sound but no video this player can decode, as with ProRes. ${CONVERT}`,
            );
          }
        }}
        onError={(e) =>
          setFailed(
            e.currentTarget.error?.message.startsWith("PipelineStatus")
              ? `It is not a video this player can decode. ${CONVERT}`
              : "The file could not be opened. Check that it exists.",
          )
        }
      />
    );
  }
  return (
    <span className="card video-problem">
      <CircleAlert size={16} className="video-problem-icon" />
      <span>
        <span className="video-problem-title">Cannot play {videoName(src)}</span>
        <span>{failed ?? "Give the full path to the file."}</span>
        <span className="mono dim">{src}</span>
      </span>
    </span>
  );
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
  const classes = code?.properties.className;
  if (!Array.isArray(classes)) return null;
  const lang = classes.map(String).find((s) => s.startsWith("language-"));
  return lang ? lang.slice(9) : null;
}

function Pre({ node, children }: ComponentProps<"pre"> & { node?: Element }) {
  const streaming = useContext(StreamingContext);
  const language = codeLanguage(node);
  const source = textOf(children);
  const writing = streaming && node?.properties.dataFence === "open";
  return (
    <CodeBlock language={language} source={source.replace(/\n$/, "")} writing={writing}>
      {language ? <Source language={language} source={source} writing={writing} /> : children}
    </CodeBlock>
  );
}

function Anchor({ href, children }: ComponentProps<"a">) {
  const actions = useActions();
  return (
    <a
      href={href}
      title={href ? `${href} (click to copy)` : undefined}
      onClick={(e) => {
        e.preventDefault();
        if (href) actions.openLink(href);
      }}
    >
      {children}
    </a>
  );
}

const components = {
  pre: Pre,
  a: Anchor,
  img({ src, alt, title }: ComponentProps<"img">) {
    return src !== undefined && isVideo(src) ? (
      <Video src={src} title={title ?? alt ?? ""} />
    ) : (
      <img src={src} alt={alt} title={title} />
    );
  },
};

const EMPTY_REMARK_PLUGINS: NonNullable<ComponentProps<typeof ReactMarkdown>["remarkPlugins"]> = [];
const gfmRemarkPlugins = [remarkGfm];
const mathOnlyRemarkPlugins = [remarkMath];
const gfmMathRemarkPlugins = [remarkGfm, remarkMath];
const sanitizePlugin: NonNullable<ComponentProps<typeof ReactMarkdown>["rehypePlugins"]>[number] = [
  rehypeSanitize,
  sanitizeSchema,
];
const EMPTY_REHYPE_PLUGINS: NonNullable<ComponentProps<typeof ReactMarkdown>["rehypePlugins"]> = [];
const fenceRehypePlugins = [markOpenFence];
const footnoteRehypePlugins = [markOpenFence, sanitizePlugin];
const htmlRehypePlugins = [markOpenFence, rehypeRaw, sanitizePlugin];
const mathRehypePlugins = [markOpenFence, sanitizePlugin, rehypeKatex];
const htmlMathRehypePlugins = [markOpenFence, rehypeRaw, sanitizePlugin, rehypeKatex];
const GFM_HINT = /[~|@]|https?:|www\.|mailto:|xmpp:|\[[xX ]\]|\[\^/i;

const urlTransform = (url: string, key: string) =>
  key === "src" && /^file:\/\//i.test(url) ? url : defaultUrlTransform(url);

const Body = memo(function Body({ text }: { text: string }) {
  const math = hasMath(text);
  const gfm = GFM_HINT.test(text);
  const html = text.includes("<");
  const remark = math
    ? gfm
      ? gfmMathRemarkPlugins
      : mathOnlyRemarkPlugins
    : gfm
      ? gfmRemarkPlugins
      : EMPTY_REMARK_PLUGINS;
  const rehype = html
    ? math
      ? htmlMathRehypePlugins
      : htmlRehypePlugins
    : math
      ? mathRehypePlugins
      : text.includes("[^")
        ? footnoteRehypePlugins
        : text.includes("```") || text.includes("~~~")
          ? fenceRehypePlugins
          : EMPTY_REHYPE_PLUGINS;
  return (
    <ReactMarkdown
      remarkPlugins={remark}
      rehypePlugins={rehype}
      components={components}
      urlTransform={urlTransform}
    >
      {math ? normalizeMath(text) : text}
    </ReactMarkdown>
  );
});

const UNSAFE_SPLIT = /[\r\0]|^[ \t]{0,3}\[[^\]]+\]:|<!--|<script|<style|<pre|\\\[/im;
const FENCE_OPEN = /^ {0,3}(`{3,}|~{3,})(.*)$/;
const LIST_OR_INDENT = /^(?: {2,}|\t| ?[-*+] |\d{1,9}[.)] )/;
const BLOCK_CONTINUATION = /^(?: {2,}|\t| ?[-*+] |\d{1,9}[.)] |>|\|)/;

type SplitState = {
  text: string;
  blocks: string[] | null;
  tailStart: number;
};

function renderLoneOpenFence(text: string) {
  const opener = /^`{3}([a-zA-Z0-9_+-]+)\n/.exec(text);
  const language = opener?.[1];
  if (!opener || !language || language === "math" || text.includes("```", 3)) return null;
  const code = text.slice(opener[0].length).replace(/\n$/, "");
  const source = code ? `${code}\n` : "";
  return (
    <CodeBlock language={language} source={code} writing>
      <Source language={language} source={source} writing />
    </CodeBlock>
  );
}

function splitBlocksWithOffset(text: string): { blocks: string[]; tailStart: number } | null {
  if (UNSAFE_SPLIT.test(text)) return null;
  const blocks: string[] = [];
  let blockStart = 0;
  let fenceChar = "";
  let fenceLen = 0;
  let inMath = false;
  let inList = false;
  let sawBlank = false;
  let pos = 0;
  const len = text.length;

  while (pos <= len) {
    const nl = text.indexOf("\n", pos);
    const end = nl === -1 ? len : nl;
    const line = text.slice(pos, end);
    const blank = line.trim() === "";

    if (fenceLen > 0) {
      const trimmed = line.trim();
      if (
        trimmed.length >= fenceLen &&
        trimmed[0] === fenceChar &&
        trimmed === fenceChar.repeat(trimmed.length) &&
        line.search(/\S/) <= 3
      ) {
        fenceLen = 0;
        fenceChar = "";
      }
    } else if (inMath) {
      if (/^ {0,3}\$\$[ \t]*$/.test(line)) inMath = false;
    } else if (blank) {
      sawBlank = true;
    } else {
      if (sawBlank && pos > blockStart) {
        const startsFence = !inList || !/^[ \t]/.test(line) ? FENCE_OPEN.exec(line) : null;
        const validFence =
          startsFence !== null &&
          (startsFence[1]?.[0] !== "`" || !(startsFence[2] ?? "").includes("`"));
        const canSplit =
          validFence || (!BLOCK_CONTINUATION.test(line) && (!inList || !LIST_OR_INDENT.test(line)));
        if (canSplit) {
          const piece = text.slice(blockStart, pos).replace(/\n+$/, "");
          if (piece) blocks.push(piece);
          blockStart = pos;
          inList = false;
        }
      }
      sawBlank = false;
      const open = FENCE_OPEN.exec(line);
      if (open && (open[1]?.[0] !== "`" || !(open[2] ?? "").includes("`"))) {
        fenceChar = open[1]?.[0] ?? "";
        fenceLen = open[1]?.length ?? 0;
      } else if (/^ {0,3}\$\$[ \t]*$/.test(line)) {
        inMath = true;
      } else if (pos === blockStart && LIST_OR_INDENT.test(line)) {
        inList = true;
      }
    }
    if (nl === -1) break;
    pos = nl + 1;
  }

  const tail = text.slice(blockStart).replace(/\n+$/, "");
  if (tail) blocks.push(tail);
  return { blocks, tailStart: blockStart };
}

export function splitStreamingBlocks(text: string): string[] | null {
  return splitBlocksWithOffset(text)?.blocks ?? null;
}

export function advanceSplitState(prev: SplitState | null, text: string): SplitState {
  if (prev && text === prev.text) return prev;
  if (prev && text.startsWith(prev.text)) {
    if (prev.blocks === null) return { text, blocks: null, tailStart: 0 };
    const tail = splitBlocksWithOffset(text.slice(prev.tailStart));
    if (!tail) return { text, blocks: null, tailStart: 0 };
    if (
      prev.blocks.length > 0 &&
      tail.blocks.length === 1 &&
      tail.blocks[0] === prev.blocks.at(-1)
    ) {
      return { text, blocks: prev.blocks, tailStart: prev.tailStart };
    }
    const prefix = prev.blocks.length > 0 ? prev.blocks.slice(0, -1) : [];
    return {
      text,
      blocks: [...prefix, ...tail.blocks],
      tailStart: prev.tailStart + tail.tailStart,
    };
  }
  const fresh = splitBlocksWithOffset(text);
  return fresh
    ? { text, blocks: fresh.blocks, tailStart: fresh.tailStart }
    : { text, blocks: null, tailStart: 0 };
}

function renderChunks(text: string, streaming: boolean, blocks: string[] | null) {
  if (streaming && text.startsWith("```") && !/[\r\0]/.test(text)) {
    const lone = renderLoneOpenFence(text);
    if (lone) return lone;
  }

  if (!blocks || blocks.length <= 1) {
    return (
      <StreamingContext.Provider value={streaming}>
        <Body text={text} />
      </StreamingContext.Provider>
    );
  }

  return blocks.map((chunk, index) => {
    const isLast = index === blocks.length - 1;
    const openFence = streaming && isLast ? renderLoneOpenFence(chunk) : null;
    const content = openFence ?? <Body text={chunk} />;
    return (
      // biome-ignore lint/suspicious/noArrayIndexKey: completed chunks keep their position while the tail streams
      <Fragment key={index}>
        {index > 0 && "\n"}
        <StreamingContext.Provider value={streaming && isLast}>{content}</StreamingContext.Provider>
      </Fragment>
    );
  });
}

export const Markdown = memo(function Markdown({
  text,
  streaming = false,
}: {
  text: string;
  streaming?: boolean;
}) {
  const streamed = useRef(streaming);
  const split = useRef<SplitState | null>(null);
  if (streaming) streamed.current = true;
  if (streamed.current) split.current = advanceSplitState(split.current, text);
  return (
    <div className="markdown">
      {streamed.current ? (
        renderChunks(text, streaming, split.current?.blocks ?? null)
      ) : (
        <Body text={text} />
      )}
    </div>
  );
});
