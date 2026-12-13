import type { Element } from "hast";
import { CircleAlert } from "lucide-react";
import {
  Children,
  type ComponentProps,
  createContext,
  isValidElement,
  memo,
  type ReactNode,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import ReactMarkdown, { defaultUrlTransform } from "react-markdown";
import rehypeHighlight from "rehype-highlight";
import rehypeKatex from "rehype-katex";
import rehypeRaw from "rehype-raw";
import rehypeSanitize, { defaultSchema } from "rehype-sanitize";
import remarkGfm from "remark-gfm";
import remarkMath from "remark-math";
import { markOpenFence } from "../fence";
import { normalizeMath } from "../math";
import { useActions, useAppState } from "../store";
import { isVideo, videoName, videoUrl } from "../video";
import { CodeBlock } from "./CodeBlock";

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
  const source = videoUrl(src, cwd);
  const [loaded, setLoaded] = useState<{ source: string; url: string } | null>(null);
  const [progress, setProgress] = useState<number | null>(null);
  const request = useRef<AbortController | null>(null);
  const local = source?.startsWith("file:") && window.loadVideo;
  const url = local ? (loaded?.source === source ? loaded.url : null) : source;
  useEffect(
    () => () => {
      request.current?.abort();
      if (loaded) URL.revokeObjectURL(loaded.url);
    },
    [loaded],
  );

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

  if (local && source && !url && failed === null) {
    return (
      <button
        type="button"
        className="chip"
        onClick={async () => {
          if (progress !== null) {
            request.current?.abort();
            setProgress(null);
            return;
          }
          const transfer = new AbortController();
          request.current = transfer;
          setProgress(0);
          try {
            const data = await local(source, transfer.signal, (amount) => {
              if (!transfer.signal.aborted) setProgress(amount);
            });
            if (!transfer.signal.aborted) setLoaded({ source, url: URL.createObjectURL(data) });
          } catch (error) {
            if (!transfer.signal.aborted)
              setFailed(error instanceof Error ? error.message : "Video transfer failed");
          }
        }}
      >
        {progress === null ? `Load video · ${videoName(src)}` : `Cancel transfer · ${progress}%`}
      </button>
    );
  }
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
  return (
    <CodeBlock
      language={codeLanguage(node)}
      source={textOf(children).replace(/\n$/, "")}
      writing={streaming && node?.properties.dataFence === "open"}
    >
      {children}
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

const remarkPlugins = [remarkGfm, remarkMath];
const rehypePlugins: ComponentProps<typeof ReactMarkdown>["rehypePlugins"] = [
  markOpenFence,
  rehypeRaw,
  [rehypeSanitize, sanitizeSchema],
  rehypeKatex,
  [rehypeHighlight, { detect: false }],
];

export const Markdown = memo(function Markdown({
  text,
  streaming = false,
}: {
  text: string;
  streaming?: boolean;
}) {
  return (
    <StreamingContext.Provider value={streaming}>
      <div className="markdown">
        <ReactMarkdown
          remarkPlugins={remarkPlugins}
          rehypePlugins={rehypePlugins}
          components={components}
          urlTransform={(url, key) =>
            key === "src" && /^file:\/\//i.test(url) ? url : defaultUrlTransform(url)
          }
        >
          {normalizeMath(text)}
        </ReactMarkdown>
      </div>
    </StreamingContext.Provider>
  );
});
