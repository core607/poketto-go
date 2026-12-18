import Link from "next/link";
import { useRouter } from "next/navigation";
import { Fragment, useState } from "react";
import {
  ArrowRight,
  Bookmark,
  Heart,
  MessageCircle,
  Repeat2,
  Share2,
  Shuffle,
  Sun,
  Ticket,
} from "lucide-react";
import { AccountName } from "@/components/Avatar";
import { api, useApp, useData } from "@/lib/client";
import type { Feed, Kind, Post } from "@/lib/community";
import {
  Art,
  Byline,
  Cover,
  Empty,
  Loading,
  Modal,
  Pager,
  Ribbon,
  kinds,
  labels,
  postPath,
  stamp,
  uniquePost,
  useAction,
  useBrowse,
} from "./Shared";

type Props = { post: Post; reload: () => void; detail?: boolean };
export function Actions({ post, reload, detail = false }: Props) {
  const { run, busy } = useAction();
  const router = useRouter();
  const { toast, user, login } = useApp();
  const { params, href } = useBrowse();
  const [opened, setModal] = useState<"share" | "remix" | "repost" | null>(
    null,
  );
  const { liked, saved, reposted, version } = post;
  const intent = detail && user ? params.get("resume") : null;
  const modal =
    opened ??
    ((intent === "like" && !liked) ||
    (intent === "save" && !saved) ||
    (intent === "remix" && post.allowRemix && !post.author.mine) ||
    (intent === "repost" && post.allowRepost && !post.author.mine && !reposted)
      ? intent
      : null);
  const dismiss = () => {
    setModal(null);
    if (intent) history.replaceState(null, "", href({ resume: "" }));
  };
  const url = "/api/posts/" + post.id + "/";
  const resume = (action: string) => postPath(post) + "?resume=" + action;
  const toggle = (action: string, enabled: boolean) =>
    run(async () => {
      await api(url + action, { version, enabled });
      dismiss();
      reload();
      if (action === "save") toast(enabled ? "已放入我的收藏" : "已取消收藏");
      if (action === "repost")
        toast(enabled ? "已署名转发到主页" : "已取消转发");
    }, resume(action));
  const shareURL = modal === "share" ? location.origin + postPath(post) : "";
  return (
    <div
      className={
        "between reactions " + (detail ? "fullActions" : "softActions")
      }
    >
      <div className="row actionsLeft">
        <button
          className={"act heart" + (liked ? " red" : "")}
          aria-pressed={liked}
          aria-label={liked ? "取消喜欢" : "喜欢"}
          disabled={busy}
          onClick={() => toggle("like", !liked)}
        >
          <Heart size={19} />
          {post.likes || "喜欢"}
        </button>
        {detail ? (
          <button
            className="act"
            aria-label="评论"
            onClick={() => {
              document.getElementById("discussion")?.scrollIntoView();
              document.querySelector<HTMLInputElement>("#reply input")?.focus();
            }}
          >
            <MessageCircle size={19} />
            {post.comments || "评论"}
          </button>
        ) : (
          <Link
            href={postPath(post) + "#discussion"}
            className="act"
            aria-label="评论"
          >
            <MessageCircle size={19} />
            {post.comments || "评论"}
          </Link>
        )}
        {detail && (
          <>
            <button
              className="icon"
              onClick={() => setModal("share")}
              aria-label="分享作品"
            >
              <Share2 size={18} />
            </button>
            {post.allowRepost && !post.author.mine && (
              <button
                className={"act" + (reposted ? " lit" : "")}
                disabled={busy}
                onClick={() =>
                  reposted
                    ? toggle("repost", false)
                    : user
                      ? setModal("repost")
                      : login(resume("repost"))
                }
                aria-pressed={reposted}
                aria-label={reposted ? "取消转发" : "署名转发"}
              >
                <Repeat2 size={19} />
                {post.reposts || "转发"}
              </button>
            )}
          </>
        )}
      </div>
      <button
        className={"icon" + (saved ? " lit" : "")}
        disabled={busy}
        onClick={() => toggle("save", !saved)}
        aria-label={saved ? "取消收藏" : "收藏"}
        aria-pressed={saved}
      >
        <Bookmark size={19} />
      </button>
      {detail &&
        (post.kind === "showcase" ? (
          <Link href="/steam/create" className="tryIt">
            制作我的展柜
          </Link>
        ) : post.allowRemix && !post.author.mine ? (
          <button
            onClick={() => (user ? setModal("remix") : login(resume("remix")))}
            className="tryIt"
          >
            从这篇改编
          </button>
        ) : null)}
      {(modal === "like" || modal === "save") && (
        <Modal
          title={modal === "save" ? "收藏作品" : "喜欢作品"}
          onClose={dismiss}
        >
          <p>
            <AccountName account={post.author} /> 的《{post.title}》
          </p>
          <button
            className="pill accent wide"
            disabled={busy}
            onClick={() => toggle(modal, true)}
          >
            {modal === "save" ? "确认收藏" : "确认喜欢"}
          </button>
        </Modal>
      )}
      {modal === "share" && (
        <Modal title="分享作品" onClose={() => setModal(null)}>
          <p>{post.title}</p>
          <div className="fakeURL">{shareURL}</div>
          <button
            className="pill accent wide"
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(shareURL);
                toast("已复制作品链接");
                setModal(null);
              } catch {
                toast("请选中上方链接复制");
              }
            }}
          >
            复制链接
          </button>
        </Modal>
      )}
      {modal === "repost" && (
        <Modal title="署名转发" onClose={dismiss}>
          <p>
            把 <AccountName account={post.author} /> 的《{post.title}
            》转发到你的公开主页。作者撤回作品后，转发也会隐藏。
          </p>
          <button
            className="pill accent wide"
            disabled={busy}
            onClick={() => toggle("repost", true)}
          >
            确认转发
          </button>
        </Modal>
      )}
      {modal === "remix" && (
        <Modal title="改编作品" onClose={dismiss}>
          <p>
            将《{post.title}
            》的公开版本复制到我的内容，保留原作者署名。你可以先私下修改，再决定是否发布。
          </p>
          <button
            className="pill accent wide"
            disabled={busy}
            onClick={() =>
              run(async () => {
                const copy = await api<{ id: string }>(url + "remix", {
                  version,
                });
                dismiss();
                router.push("/notes/" + copy.id + "/edit");
              })
            }
          >
            创建私人副本
          </button>
        </Modal>
      )}
    </div>
  );
}

function Preview({ post }: { post: Post }) {
  switch (post.kind) {
    case "showcase":
      return <Ribbon post={post} open />;
    case "album":
      return (
        <span className="riverAlbum">
          {post.media.slice(0, 3).map((_, index) => (
            <Cover key={index} post={post} index={index} />
          ))}
          <span className="nextSky">
            查看相册 · {post.media.length} 张 <ArrowRight size={17} />
          </span>
        </span>
      );
    case "audio":
      return (
        <span className="riverRecord">
          <Cover post={post} />
          <span className="recordline">
            {Array.from({ length: 65 }, (_, i) => (
              <i
                key={i}
                style={{
                  height:
                    Math.round(
                      12 + Math.abs(Math.sin(i * 1.5) * Math.cos(i * 0.1)) * 85,
                    ) + "%",
                }}
              />
            ))}
          </span>
          <span className="nextSky">
            打开声音作品 <ArrowRight size={17} />
          </span>
        </span>
      );
    case "interactive":
      return (
        <span className="riverPlayable">
          <Cover post={post} />
          <span>
            <Shuffle size={20} />
            今晚的游戏签
          </span>
          <span className="nextSky">
            去抽一款 <ArrowRight size={17} />
          </span>
        </span>
      );
    case "note":
      return (
        <span className="readFurther">
          阅读全文 <ArrowRight size={17} />
        </span>
      );
  }
}

function Card({ post, reload }: Props) {
  const thumbnail = post.kind === "note" && post.media.length > 0;
  const desc =
    post.description ||
    (post.kind !== "interactive"
      ? post.body
          .replace(/<!--[\s\S]*?(?:-->|$)/g, "")
          .replace(/<[^>\n]*>/g, "")
          .replace(/^ {0,3}\[[^\]\n]*\]:[^\n]*$/gm, "")
          .replace(/!?\[([^\]\n]*)\]\([^\n)]*\)/g, "$1")
          .replace(/^#{1,6}\s+/gm, "")
          .trim()
          .slice(0, 240)
      : "");
  const story = (
    <>
      <h2 className="riverTitle">{post.title}</h2>
      <span className="riverDesc">{desc}</span>
      <Preview post={post} />
    </>
  );
  return (
    <article className="riverPost">
      {post.reposter && (
        <Link className="quiet" href={"/u/" + post.reposter.username}>
          <Repeat2 size={16} />
          <AccountName account={post.reposter} /> 转发
        </Link>
      )}
      <div className="riverAuthor">
        <Byline author={post.author} hint={stamp(post.publishedAt)} />
        {post.sourceId && post.kind !== "showcase" && (
          <Link className="tlink" href={"/publish/" + post.sourceId}>
            管理
          </Link>
        )}
      </div>
      <Link
        href={postPath(post)}
        className={"riverStory" + (thumbnail ? " riverNote" : "")}
      >
        {thumbnail ? (
          <>
            <div className="noteShape">{story}</div>
            <Cover post={post} />
          </>
        ) : (
          story
        )}
      </Link>
      <Actions post={post} reload={reload} />
    </article>
  );
}

export function TopicTicket({ data, join }: { data: Feed; join?: boolean }) {
  return (
    <section className="ticket topicTicket">
      <span className="pan railpan ticketScenery" />
      <div className="ticketText">
        <span className="ticketLabel">
          <Ticket size={17} /> 本期共创题
        </span>
        {join ? <h1>坐慢车去看海</h1> : <h2>坐慢车去看海</h2>}
        <div className="participants">
          {data.topicAuthors} 位作者 · {data.topicWorks} 件作品
        </div>
      </div>
      <Link href={join ? "/create?topic=1" : "/topic"} className="pill white">
        {join ? "参与创作" : "翻开这期"}
        <ArrowRight size={16} />
      </Link>
    </section>
  );
}

const firstWork: Record<Kind, [string, string]> = {
  note: ["还没有公开笔记", "写一篇笔记"],
  album: ["还没有公开相册", "整理一本相册"],
  showcase: ["还没有公开展柜", "布置游戏展柜"],
  audio: ["还没有人分享声音作品", "做一段旋律"],
  interactive: ["还没有人分享互动作品", "做个游戏抽签器"],
};

const titles: Record<string, string> = {
  following: "关注动态",
  topic: "坐慢车去看海",
  discover: "发现",
  edition: "今日精选",
  saved: "我的收藏",
};
export default function Stream({ mode }: { mode: string }) {
  const { page, href, params } = useBrowse();
  const kind = params.get("kind") || "";
  const feed = useData<Feed>(
    "/api/feed?mode=" +
      mode +
      "&kind=" +
      encodeURIComponent(kind) +
      "&page=" +
      page,
  );
  const { data, reload } = feed;
  const emptyKind =
    mode === "discover" && page === 1
      ? kinds.find((k) => k === kind)
      : undefined;
  if (!data) return <Loading {...feed} />;
  return (
    <div className="river">
      {mode === "topic" ? (
        <>
          <TopicTicket data={data} join />
          <p className="topicdesc">
            同一段旅途，可以是相册、游戏或一首曲子。挑一种方式，留下一段你和海的故事。
          </p>
        </>
      ) : mode === "edition" ? (
        <div className="editionTop">
          <small>
            {new Intl.DateTimeFormat("zh-CN", {
              month: "long",
              day: "numeric",
              timeZone: "Asia/Hong_Kong",
            }).format(new Date())}
            　/　{data.items.length} 件作品
          </small>
          <h1>今日精选</h1>
          <p>顺着喜欢的那一篇，去看看作者的主页。明天这里会换一批作品。</p>
          <Link href="/discover" className="tlink">
            回到发现 <ArrowRight size={16} />
          </Link>
        </div>
      ) : (
        <h1 className={mode === "saved" ? "pageHeading" : "visuallyHidden"}>
          {titles[mode]}
        </h1>
      )}
      {mode !== "edition" && (
        <div className="riverNav">
          <div className="streamTabs">
            {["", ...kinds].map((k) => (
              <Link
                href={href({ kind: k })}
                className={"tab" + (k === kind ? " chosen" : "")}
                key={k}
                aria-current={kind === k ? "page" : undefined}
              >
                {k ? labels[k as Kind] : "全部"}
              </Link>
            ))}
          </div>
          {mode === "following" ? (
            <Link className="tlink" href="/authors?following=1">
              管理关注
            </Link>
          ) : mode === "discover" ? (
            <Link href="/edition" className="themeLink">
              <Sun size={17} /> 今日精选
            </Link>
          ) : null}
        </div>
      )}
      {data.items.map((post, index) => (
        <Fragment key={uniquePost(post)}>
          <Card post={post} reload={reload} />
          {mode === "discover" && index === 1 && !kind && page === 1 && (
            <Link className="riverTopic" href="/topic">
              <span className="pan railpan" />
              <span>
                <small>本期共创 · {data.topicWorks} 件作品</small>
                <b>坐慢车去看海</b>
              </span>
              <span>
                看看大家的作品 <ArrowRight className="ic" size={17} />
              </span>
            </Link>
          )}
        </Fragment>
      ))}
      {!data.items.length && !kind && mode === "discover" && page === 1 ? (
        <>
          <TopicTicket data={data} />
          <section className="riverPost firstPost">
            <h2>今天，想留下什么？</h2>
            <p>社区还没有公开作品。先存一份私人草稿，准备好再分享。</p>
            <Link href="/create?type=album" className="mini">
              <Art className="thumb" n={0} />
              <span className="who">
                <b>整理一次旅行</b>
                <small>选几张路上的照片，做成一本相册。</small>
              </span>
              <ArrowRight size={18} />
            </Link>
            <Link href="/steam/create" className="mini">
              <Art className="thumb" n={3} />
              <span className="who">
                <b>布置游戏展柜</b>
                <small>用自己的 Steam 游戏库，或先试试示例库。</small>
              </span>
              <ArrowRight size={18} />
            </Link>
          </section>
        </>
      ) : !data.items.length && emptyKind ? (
        <Empty title={firstWork[emptyKind][0]}>
          <Link
            className="pill warm"
            href={
              emptyKind === "showcase"
                ? "/steam/create"
                : "/create?type=" + emptyKind
            }
          >
            {firstWork[emptyKind][1]}
          </Link>
          <Link className="tlink" href={href({ kind: "" })}>
            查看全部
          </Link>
        </Empty>
      ) : (
        !data.items.length && (
          <Empty
            title={
              kind
                ? "这里还没有这种作品"
                : mode === "following"
                  ? "还没有关注动态"
                  : mode === "saved"
                    ? "还没有收藏作品"
                    : "还没有公开作品"
            }
          >
            {kind ? (
              <Link className="pill soft" href={href({ kind: "" })}>
                查看全部
              </Link>
            ) : mode === "following" ? (
              <Link href="/authors" className="pill soft">
                认识创作者
              </Link>
            ) : mode === "saved" ? (
              <Link className="pill soft" href="/discover">
                去发现
              </Link>
            ) : (
              <Link
                className="pill warm"
                href={mode === "topic" ? "/create?topic=1" : "/create"}
              >
                发布第一件作品
              </Link>
            )}
          </Empty>
        )
      )}
      <Pager more={data.more} />
      {mode === "edition" && data.items.length > 0 && (
        <div className="editionEnd">
          <Sun size={32} />
          <h2>今天的精选看完了</h2>
          <Link className="tlink" href="/following">
            看看我关注的人 <ArrowRight size={16} />
          </Link>
        </div>
      )}
      <footer className="streamTail">
        <Link className="tlink" href="/authors">
          认识创作者
        </Link>
        <Link className="tlink" href="/topic">
          本期共创
        </Link>
        <Link
          className="tlink"
          href={mode === "edition" ? "/discover" : "/edition"}
        >
          {mode === "edition" ? "回到发现" : "今日精选"}
        </Link>
      </footer>
    </div>
  );
}
