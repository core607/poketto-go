import Link from "next/link";
import { useSearchParams, usePathname, useRouter } from "next/navigation";
import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
  type KeyboardEventHandler,
} from "react";
import {
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronRight,
  ChevronLeft,
  Compass,
  Gamepad2,
  Plus,
  X,
} from "lucide-react";
import { AccountName, Avatar } from "@/components/Avatar";
import { api, useApp } from "@/lib/client";
import type { Author, Identity, Kind, Post } from "@/lib/community";

export const labels: Record<Kind, string> = {
  showcase: "展柜",
  album: "相册",
  note: "笔记",
  audio: "声音",
  interactive: "互动",
};
export const kinds = Object.keys(labels) as Kind[];
export const stamp = (value: string) =>
  new Date(value).toLocaleDateString("zh-CN", {
    month: "short",
    day: "numeric",
    year: "numeric",
  });
export const postPath = (p: Post) => "/p/" + p.id;
export const uniquePost = (p: Post) =>
  p.id + "-" + (p.reposter?.username || "");
export const minutes = (n: number) =>
  n < 60 ? n + " 分钟" : +(n / 60).toFixed(1) + " 小时";

// The sample library has matching illustrations in the site's art atlas.
// Other games receive a stable decorative illustration, never remote artwork.
export function gameArt(appId: number) {
  return [3, 12, 8, 6, 4, 5][appId - 4_000_000_001] ?? appId % 9;
}

export function Art({
  n = 0,
  className = "",
}: {
  n?: number;
  className?: string;
}) {
  return (
    <span
      aria-hidden="true"
      className={
        "pic p" + (n % 9) + " " + className + (n >= 9 ? " morepics" : "")
      }
    >
      <i />
    </span>
  );
}

export function Cover({
  post,
  className = "",
  index = 0,
}: {
  post: Post;
  className?: string;
  index?: number;
}) {
  const src = post.media[index];
  if (!src)
    return post.kind === "showcase" ? (
      <span className={"pic railway-cover " + className} />
    ) : (
      <Art
        n={
          { note: 6, album: 1, showcase: 0, audio: 12, interactive: 16 }[
            post.kind
          ]
        }
        className={className}
      />
    );
  return (
    <span className={"pic " + className}>
      <img src={src} loading="lazy" alt={post.title + " · 图 " + (index + 1)} />
    </span>
  );
}

export function Ribbon({
  post,
  open = false,
}: {
  post?: {
    demo: boolean;
    publishedAt?: string;
    games: { playtimeMinutes?: number | null }[];
  };
  open?: boolean;
}) {
  const games = post?.games || [];
  const time =
    games.length && games.every((g) => g.playtimeMinutes != null)
      ? minutes(games.reduce((total, g) => total + g.playtimeMinutes!, 0))
      : "";
  return (
    <span className="ribbonArt">
      <span className="railArt" />
      <span className="yearInfo">
        <span className="yearType">
          <Gamepad2 size={21} className="ic" /> 游戏展柜
          {post?.publishedAt
            ? " · " + new Date(post.publishedAt).getFullYear()
            : ""}
        </span>
        {post && (
          <span className="yearStats">
            <span>
              {post.demo && "示例游戏库 · "}
              {games.length} 款游戏
            </span>
            {time && <span>累计游玩 {time}</span>}
          </span>
        )}
      </span>
      {open && (
        <span className="nextSky">
          查看完整展柜 <ArrowRight size={19} />
        </span>
      )}
    </span>
  );
}

export function Mini({ post }: { post: Post }) {
  return (
    <Link href={postPath(post)} className="mini">
      <Cover post={post} className="thumb" />
      <span className="who">
        <b>{post.title}</b>
        <small>
          {post.reposter ? "转发自 " : ""}
          <AccountName account={post.author} /> ·{" "}
          {post.demo ? "示例展柜" : labels[post.kind]}
        </small>
      </span>
      <ChevronRight size={17} className="ic" />
    </Link>
  );
}

export function Byline({ author, hint }: { author: Identity; hint?: string }) {
  return (
    <Link href={"/u/" + author.username} className="byline">
      <Avatar username={author.username} />
      <span className="who">
        <b>
          <AccountName account={author} />
        </b>
        {hint && <small>{hint}</small>}
      </span>
    </Link>
  );
}

export function useAction() {
  const { user, login, toast } = useApp();
  const [busy, setBusy] = useState(false);
  async function run(fn: () => Promise<void>, returnTo?: string) {
    if (!user) {
      login(returnTo);
      return;
    }
    if (busy) return;
    setBusy(true);
    try {
      await fn();
    } catch (e) {
      toast(e instanceof Error ? e.message : "操作失败，请重试");
    } finally {
      setBusy(false);
    }
  }
  return { busy, run };
}

export function Follow({
  author,
  reload,
}: {
  author: Author;
  reload: () => void;
}) {
  const { busy, run } = useAction();
  const { user } = useApp();
  const { params, href } = useBrowse();
  if (author.mine) return null;
  const resume =
    user && params.get("follow") === author.username && !author.followed;
  const dismiss = () => history.replaceState(null, "", href({ follow: "" }));
  const toggle = () =>
    run(
      async () => {
        await api("/api/users/" + author.username + "/follow", {
          enabled: !author.followed,
        });
        if (resume) dismiss();
        reload();
      },
      "/u/" +
        author.username +
        "?follow=" +
        encodeURIComponent(author.username),
    );
  return (
    <>
      <button
        className={"follow" + (author.followed ? " isFollowing" : "")}
        aria-pressed={author.followed}
        disabled={busy}
        onClick={toggle}
      >
        {author.followed ? (
          <>
            <Check size={15} />
            已关注
          </>
        ) : (
          <>
            <Plus size={15} />
            关注
          </>
        )}
      </button>
      {resume && (
        <Modal title="关注创作者" onClose={dismiss}>
          <p>
            关注 <AccountName account={author} />{" "}
            后，你可以在「关注」里看到这位作者的新作品。
          </p>
          <button className="pill accent wide" disabled={busy} onClick={toggle}>
            确认关注
          </button>
        </Modal>
      )}
    </>
  );
}

export function useBrowse() {
  const params = useSearchParams();
  const pathname = usePathname();
  const page = Math.max(1, Number.parseInt(params.get("page") || "1", 10) || 1);
  const href = (updates: Record<string, string | number>) => {
    const copy = new URLSearchParams(params);
    for (const [key, val] of Object.entries({ page: 1, ...updates })) {
      if (!val || (key === "page" && val === 1)) copy.delete(key);
      else copy.set(key, String(val));
    }
    return pathname + (copy.size ? "?" + copy : "");
  };
  return { params, page, href };
}

export function Pager({
  more,
  anchor = "",
}: {
  more: boolean;
  anchor?: string;
}) {
  const { page, href } = useBrowse();
  return page === 1 && !more ? null : (
    <nav className="pub-pager" aria-label="分页">
      {page > 1 && (
        <Link className="pill soft" href={href({ page: page - 1 }) + anchor}>
          上一页
        </Link>
      )}
      <span>第 {page} 页</span>
      {more && (
        <Link className="pill soft" href={href({ page: page + 1 }) + anchor}>
          下一页
        </Link>
      )}
    </nav>
  );
}

export function Empty({
  title,
  children,
}: {
  title: string;
  children?: ReactNode;
}) {
  return (
    <div className="pub-empty">
      <Compass size={35} />
      <h2>{title}</h2>
      {children ?? (
        <Link className="tlink" href="/discover">
          去发现 <ArrowRight size={16} />
        </Link>
      )}
    </div>
  );
}

export function Loading({
  error,
  reload,
}: {
  error: string;
  reload: () => void;
}) {
  if (!error)
    return (
      <div className="pub-loading" role="status">
        加载中…
      </div>
    );
  return (
    <Empty title={error}>
      <div className="row">
        <button onClick={reload} className="pill soft">
          重试
        </button>
        <Link href="/discover" className="pill accent">
          回到发现
        </Link>
      </div>
    </Empty>
  );
}

export function Back({ fallback = "/discover" }: { fallback?: string }) {
  const router = useRouter();
  return (
    <button
      type="button"
      className="quiet"
      onClick={() => {
        if (window.history.length > 1) router.back();
        else router.push(fallback);
      }}
    >
      <ArrowLeft size={18} />
      返回
    </button>
  );
}

export function Modal({
  title,
  onClose,
  children,
  className,
  onKeyDown,
}: {
  title: string;
  onClose: () => void;
  children: ReactNode;
  className?: string;
  onKeyDown?: KeyboardEventHandler<HTMLDialogElement>;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    return () => dialog.close();
  }, []);
  return (
    <dialog
      ref={ref}
      className={className}
      aria-label={title}
      onKeyDown={onKeyDown}
      onCancel={onClose}
      onClick={(e) => {
        if (e.target === ref.current) onClose();
      }}
    >
      <div className="sheethead">
        <h2>{title}</h2>
        <button
          type="button"
          className="icon"
          aria-label="关闭"
          onClick={onClose}
        >
          <X size={20} />
        </button>
      </div>
      <div className="inside">{children}</div>
    </dialog>
  );
}

export function recentIds(key: string, limit = 12): string[] {
  try {
    const ids: unknown = JSON.parse(sessionStorage.getItem(key) ?? "[]");
    if (Array.isArray(ids))
      return ids
        .filter((id) => typeof id === "string" && /^[a-f0-9]+$/.test(id))
        .slice(0, limit);
  } catch {
    /* Storage may be disabled in private browsing. */
  }
  return [];
}

export function PhotoViewer({
  position,
  count,
  title,
  url,
  select,
  onClose,
  children,
}: {
  position: number;
  count: number;
  title: string;
  url: string;
  select: (index: number) => void;
  onClose: () => void;
  children?: ReactNode;
}) {
  const start = useRef({ x: 0, y: 0 });
  const step = (by: number) => select((position + by + count) % count);
  return (
    <Modal
      className="viewer"
      title={title}
      onClose={onClose}
      onKeyDown={(e) => {
        if (e.key === "ArrowLeft") step(-1);
        if (e.key === "ArrowRight") step(1);
      }}
    >
      <div
        className="lightbox"
        onTouchStart={(e) => {
          start.current = { x: e.touches[0].clientX, y: e.touches[0].clientY };
        }}
        onTouchEnd={(e) => {
          const dx = e.changedTouches[0].clientX - start.current.x,
            dy = e.changedTouches[0].clientY - start.current.y;
          if (Math.abs(dx) > 46 && Math.abs(dx) > Math.abs(dy) * 1.4)
            step(dx > 0 ? -1 : 1);
        }}
      >
        <span className="pic">
          <img src={url} alt={title + " · 图 " + (position + 1)} />
        </span>
      </div>
      {(count > 1 || children) && (
        <div className="row viewerCount">
          {count > 1 && (
            <button
              className="icon"
              aria-label="上一张"
              onClick={() => step(-1)}
            >
              <ChevronLeft />
            </button>
          )}
          <div>
            <span aria-live="polite">
              {position + 1} / {count}
            </span>
            {children}
          </div>
          {count > 1 && (
            <button
              className="icon"
              aria-label="下一张"
              onClick={() => step(1)}
            >
              <ChevronRight />
            </button>
          )}
        </div>
      )}
    </Modal>
  );
}

// The browser can restore a scroll offset before the feed's request returns.
// Keep only numeric positions in memory, one per recent history entry.
const offsets = new Map<string, number>();
export function useReadingPosition() {
  const pathname = usePathname();
  const search = useSearchParams().toString();
  useLayoutEffect(() => {
    const main = document.querySelector("main");
    if (!main) return;
    const url = location.href;
    const key = window.navigation?.currentEntry?.key;
    const previous = key ? offsets.get(key) : undefined;
    const anchor = location.hash.slice(1);
    let waiting = previous !== undefined || !!anchor;
    const remember = () => {
      if (
        !waiting &&
        key &&
        location.href === url &&
        !main.querySelector(".pub-loading")
      ) {
        offsets.set(key, scrollY);
        if (offsets.size > 64) offsets.delete(offsets.keys().next().value!);
      }
    };
    const observer = new MutationObserver(restore);
    function restore() {
      if (
        !waiting ||
        location.href !== url ||
        main!.querySelector(".pub-loading")
      )
        return;
      waiting = false;
      observer.disconnect();
      if (previous !== undefined) window.scrollTo(0, previous);
      else document.getElementById(anchor)?.scrollIntoView();
    }
    if (waiting) {
      observer.observe(main, { subtree: true, childList: true });
      restore();
    }
    window.addEventListener("scroll", remember, { passive: true });
    return () => {
      observer.disconnect();
      window.removeEventListener("scroll", remember);
    };
  }, [pathname, search]);
}
