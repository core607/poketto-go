import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowRight,
  ChevronRight,
  Ellipsis,
  Gamepad2,
  LockKeyhole,
  Shuffle,
  Trash2,
  Type,
} from "lucide-react";
import { api, useApp, useData } from "@/lib/client";
import {
  filterChoices,
  parseChoices,
  withLibraryTags,
  type Choice,
} from "@/lib/picker";
import { nextReads, sharedGames } from "@/lib/reading";
import type {
  Detail,
  Feed,
  Game,
  GamePage,
  Post,
  Profile,
} from "@/lib/community";
import { AccountName, Avatar } from "@/components/Avatar";
import Markdown from "@/components/Markdown";
import Sound from "@/components/Sound";
import { Actions } from "./Feed";
import {
  Art,
  Back,
  Byline,
  Cover,
  Empty,
  Follow,
  Loading,
  Mini,
  Modal,
  Pager,
  PhotoViewer,
  recentIds,
  Ribbon,
  gameArt,
  labels,
  minutes,
  stamp,
  uniquePost,
  useAction,
  useBrowse,
} from "./Shared";

function Gallery({ post }: { post: Post }) {
  const [index, setIndex] = useState<number | null>(null);
  return (
    <>
      <div className="album gallery">
        {post.media.map((_, i) => (
          <button
            key={i}
            aria-label={"放大第 " + (i + 1) + " 张照片"}
            onClick={() => setIndex(i)}
          >
            <Cover post={post} index={i} />
          </button>
        ))}
      </div>
      {index !== null && (
        <PhotoViewer
          position={index}
          count={post.media.length}
          title={post.title}
          url={post.media[index]}
          select={setIndex}
          onClose={() => setIndex(null)}
        />
      )}
    </>
  );
}

function Picker({ post }: { post: Post }) {
  const { user, login } = useApp();
  const { params, href } = useBrowse();
  const { run, busy } = useAction();
  const [prompt, setPrompt] = useState(false);
  const [filter, setFilter] = useState("");
  const resumed = user && params.get("resume") === "picker";
  const grant = useRef(0);
  const [problem, setProblem] = useState("");
  function dismiss() {
    ++grant.current;
    setPrompt(false);
    setProblem("");
    if (resumed) history.replaceState(null, "", href({ resume: "" }));
  }
  const [personal, setPersonal] = useState<Game[] | null>(null);
  const [draw, setDraw] = useState<Choice | null>(null);
  const [budget, setBudget] = useState(0);
  const [mood, setMood] = useState("");
  const games = useMemo(() => {
    const choices = parseChoices(post.body);
    return personal ? withLibraryTags(personal, choices) : choices;
  }, [post.body, personal]);
  const hasMinutes = games.some((g) => g.minutes !== undefined);
  const hasMood = games.some((g) => g.mood !== undefined);
  const eligible = filterChoices(games, {
    minutes: budget,
    mood,
    query: filter,
  });
  function changePool(pool: Game[] | null) {
    setPersonal(pool);
    setBudget(0);
    setMood("");
    setFilter("");
    setDraw(null);
  }
  function pick() {
    const rest = eligible.filter((g) => g.name !== draw?.name);
    const pool = rest.length ? rest : eligible;
    setDraw(pool[Math.floor(Math.random() * pool.length)]);
  }
  return (
    <section className="drawBox">
      <Cover post={post} className="drawHead" />
      <h2>今晚的游戏签</h2>
      <p>
        {personal
          ? "从你的 " + personal.length + " 款游戏里抽取。"
          : "先从作者写下的 " + games.length + " 个选项里抽一签。"}
      </p>
      {personal ? (
        <button className="quiet" onClick={() => changePool(null)}>
          <LockKeyhole size={17} />
          结束本次授权
        </button>
      ) : (
        <button
          className="quiet"
          onClick={() =>
            user ? setPrompt(true) : login("/p/" + post.id + "?resume=picker")
          }
        >
          <Gamepad2 size={17} />
          换成我的游戏库
        </button>
      )}
      {(prompt || resumed) && (
        <Modal title="本次使用我的游戏库" onClose={dismiss}>
          <p>
            本页的内置抽签工具将读取已连接 Steam
            游戏库的游戏名和编号。抽签在浏览器内完成，作者看不到你的数据和结果。离开作品或结束授权后会清空本页的游戏列表。
          </p>
          {problem && (
            <p role="alert" className="red">
              {problem}
            </p>
          )}
          <Link href="/steam" className="tlink">
            管理游戏库连接 <ArrowRight size={16} />
          </Link>
          <div className="two">
            <button className="pill soft" onClick={dismiss} disabled={busy}>
              继续用作者的选项
            </button>
            <button
              className="pill accent"
              disabled={busy}
              onClick={() =>
                run(async () => {
                  const current = ++grant.current;
                  try {
                    const data = await api<{ games: Game[] }>(
                      "/api/steam/picker",
                      { confirm: true },
                    );
                    if (current !== grant.current) return;
                    if (!data.games.length)
                      throw new Error("游戏库为空，先去同步游戏吧。");
                    changePool(data.games);
                    dismiss();
                  } catch (e) {
                    if (current === grant.current)
                      setProblem(
                        e instanceof Error ? e.message : "游戏库暂时不可用。",
                      );
                  }
                })
              }
            >
              仅本次允许
            </button>
          </div>
        </Modal>
      )}
      <div className="picker-controls">
        <fieldset>
          <legend>今晚有多久？</legend>
          {[0, 20, 40, 90].map((n) => (
            <button
              type="button"
              key={n}
              className="chip"
              aria-pressed={budget === n}
              disabled={n !== 0 && !hasMinutes}
              onClick={() => {
                setBudget(n);
                setDraw(null);
              }}
            >
              {n ? n + " 分钟" : "不限"}
            </button>
          ))}
        </fieldset>
        <fieldset>
          <legend>想怎么玩？</legend>
          {["", "放松", "冒险"].map((value) => (
            <button
              type="button"
              key={value}
              className="chip"
              aria-pressed={mood === value}
              disabled={!!value && !hasMood}
              onClick={() => {
                setMood(value);
                setDraw(null);
              }}
            >
              {value || "不限"}
            </button>
          ))}
        </fieldset>
        <small>
          {personal
            ? "仅沿用作者为同名游戏写下的标签。"
            : "时长和心情由作者标注。"}
          {hasMinutes || hasMood
            ? "缺少相应标签的游戏只在该项不限时参与。"
            : "当前没有标签，可以直接抽签。"}
        </small>
      </div>
      {games.length > 1 && (
        <label className="searchinput">
          <input
            type="search"
            value={filter}
            aria-label="筛选抽签范围"
            placeholder="输入关键词缩小抽签范围"
            onChange={(e) => {
              setFilter(e.target.value);
              setDraw(null);
            }}
          />
          <small>{eligible.length} 项</small>
        </label>
      )}
      <button
        className="pill accent wide"
        disabled={!eligible.length}
        onClick={pick}
      >
        <Shuffle size={17} />
        {!eligible.length ? "没有匹配的选项" : draw ? "再抽一款" : "抽一款"}
      </button>
      <div aria-live="polite">
        {draw && (
          <div className="relatedGame">
            <Gamepad2 size={21} />
            <div>
              <b>{draw.name}</b>
              {(draw.minutes || draw.mood) && (
                <small className="picker-result">
                  作者推荐 ·{" "}
                  {[draw.minutes && draw.minutes + " 分钟", draw.mood]
                    .filter(Boolean)
                    .join(" · ")}
                </small>
              )}
            </div>
            {personal && (
              <Link className="tlink" href={"/steam/create?game=" + draw.appId}>
                放进我的展柜
              </Link>
            )}
          </div>
        )}
      </div>
    </section>
  );
}

function Collection({ post }: { post: Post }) {
  return (
    <section className="archiveGames">
      <Ribbon post={post} />
      <div className="entries">
        {post.games.map((game) => (
          <Link
            className="entryGame"
            key={game.appId}
            href={"/game/" + game.appId}
          >
            <Art n={gameArt(game.appId)} />
            <div>
              <div className="itemMeta">
                <h2>{game.name}</h2>
                {game.playtimeMinutes != null && (
                  <span>{minutes(game.playtimeMinutes)}</span>
                )}
              </div>
              {game.review && <p>{game.review}</p>}
              <span className="readFurther">
                相关作品 <ChevronRight size={15} />
              </span>
            </div>
          </Link>
        ))}
      </div>
    </section>
  );
}

function Discussion({
  detail,
  reload,
}: {
  detail: Detail;
  reload: () => void;
}) {
  const { post, comments } = detail;
  const { user, login } = useApp();
  const { busy, run } = useAction();
  const [text, setText] = useState("");
  const [remove, setRemove] = useState("");
  const router = useRouter();
  const { page, href } = useBrowse();
  const endpoint = "/api/posts/" + post.id + "/comments";
  return (
    <section id="discussion">
      <h2 className="sectitle">评论 {post.comments}</h2>
      {user ? (
        <form
          id="reply"
          onSubmit={(e) => {
            e.preventDefault();
            if (!text.trim()) return;
            run(async () => {
              await api(endpoint, { version: post.version, body: text.trim() });
              setText("");
              if (page > 1) router.replace(href({ page: 1 }) + "#discussion");
              else reload();
            });
          }}
        >
          <Avatar {...user} />
          <input
            autoFocus={
              typeof location !== "undefined" && location.hash === "#discussion"
            }
            value={text}
            onChange={(e) => setText(e.target.value)}
            disabled={busy}
            aria-label="评论"
            placeholder="说说你想到的事…"
            maxLength={1000}
            required
          />
          <button className="pill accent" disabled={busy || !text.trim()}>
            发送
          </button>
        </form>
      ) : (
        <button
          className="pill soft wide"
          onClick={() => login("/p/" + post.id + "#discussion")}
        >
          登录后参与讨论
        </button>
      )}
      {comments.items.map((comment) => (
        <article key={comment.id}>
          <div className="between">
            <Byline author={comment.author} hint={stamp(comment.createdAt)} />
            {comment.canDelete && (
              <button
                className="icon"
                aria-label="删除评论"
                onClick={() => setRemove(comment.id)}
              >
                <Trash2 size={17} />
              </button>
            )}
          </div>
          <p>{comment.body}</p>
        </article>
      ))}
      <Pager more={comments.more} anchor="#discussion" />
      {remove && (
        <Modal title="删除这条评论？" onClose={() => setRemove("")}>
          <p>{comments.items.find((c) => c.id === remove)?.body}</p>
          <button
            className="pill soft wide red"
            disabled={busy}
            onClick={() =>
              run(async () => {
                await api(endpoint + "/" + remove + "/delete", {});
                setRemove("");
                reload();
              })
            }
          >
            确认删除
          </button>
        </Modal>
      )}
    </section>
  );
}

function Management({ post }: { post: Post }) {
  const [open, setOpen] = useState(false);
  const router = useRouter();
  const { busy, run } = useAction();
  const { toast } = useApp();
  return (
    <>
      <button
        className="icon"
        aria-label="管理作品"
        onClick={() => setOpen(true)}
      >
        <Ellipsis />
      </button>
      {open && (
        <Modal title="管理作品" onClose={() => setOpen(false)}>
          {post.kind === "showcase" ? (
            <Link className="pill accent wide" href="/steam/create">
              编辑我的展柜
            </Link>
          ) : (
            post.sourceId && (
              <Link
                className="pill accent wide"
                href={"/publish/" + post.sourceId}
              >
                管理公开版本
              </Link>
            )
          )}
          <p>
            撤回后，公开链接和转发将失效。已经被其他人保存的改编副本会保留。
          </p>
          <button
            className="pill soft red wide"
            disabled={busy}
            onClick={() =>
              run(async () => {
                await api("/api/posts/" + post.id + "/unpublish", {
                  version: post.version,
                });
                toast("已撤回作品");
                router.replace("/mine");
              })
            }
          >
            确认撤回作品
          </button>
        </Modal>
      )}
    </>
  );
}

export function GameView({ id }: { id: string }) {
  const { page } = useBrowse();
  const result = useData<GamePage>(
    "/api/games/" + encodeURIComponent(id) + "?page=" + page,
  );
  if (!result.data) return <Loading {...result} />;
  const { game, posts } = result.data;
  const moreGames = Array.from(
    new Map(
      posts.items.flatMap((p) => p.games).map((g) => [g.appId, g]),
    ).values(),
  )
    .filter((g) => g.appId !== game.appId)
    .slice(0, 3);
  return (
    <section className="thin">
      <div className="backline">
        <Back />
      </div>
      <div className="gameHeader">
        <Art n={gameArt(game.appId)} />
        <div>
          <small>游戏</small>
          <h1>{game.name}</h1>
          <Link
            className="pill accent"
            href={"/steam/create?game=" + game.appId}
          >
            放进我的展柜
          </Link>
        </div>
      </div>
      <h2 className="sectitle">相关作品</h2>
      {posts.items.map((post) => (
        <Mini post={post} key={uniquePost(post)} />
      ))}
      {!posts.items.length && <Empty title="还没人展示过它" />}
      <Pager more={posts.more} />
      {!!moreGames.length && (
        <>
          <h2 className="sectitle">这些展柜里还有</h2>
          <div className="sTitle">
            {moreGames.map((g) => (
              <Link className="gametag" href={"/game/" + g.appId} key={g.appId}>
                <Art n={gameArt(g.appId)} />
                {g.name}
              </Link>
            ))}
          </div>
        </>
      )}
    </section>
  );
}

export default function Reader({ id }: { id: string }) {
  const { page } = useBrowse();
  const detail = useData<Detail>(
    "/api/posts/" + encodeURIComponent(id) + "?page=" + page,
  );
  const { prefs, setPrefs, user } = useApp();
  const visited = detail.data?.post.id;
  // Reader mounts per post, after the session resolves. An empty username
  // is reserved for guests. The library shows only the most recent 12.
  const key = "poketto:seen:" + (user?.username ?? "");
  const [seen, setSeen] = useState(() => recentIds(key));
  useEffect(() => {
    if (!visited) return;
    try {
      const ids = [visited, ...seen.filter((id) => id !== visited)].slice(
        0,
        12,
      );
      sessionStorage.setItem(key, JSON.stringify(ids));
    } catch {
      /* History is optional. */
    }
    function restore(event: PageTransitionEvent) {
      if (event.persisted) setSeen(recentIds(key));
    }
    window.addEventListener("pageshow", restore);
    return () => window.removeEventListener("pageshow", restore);
  }, [visited, key, seen]);
  const author = useData<Profile>(
    detail.data
      ? "/api/users/" +
          encodeURIComponent(detail.data.post.author.username) +
          "?kind=original"
      : null,
  );
  const related = useData<Feed>(
    detail.data ? "/api/feed?kind=" + detail.data.post.kind : null,
  );
  if (!detail.data) return <Loading {...detail} />;
  const { post } = detail.data;
  const { shared, others } = nextReads(
    post,
    seen,
    author.data?.posts.items ?? [],
    author.loading ? [] : (related.data?.items ?? []),
  );
  return (
    <div className="container readpage readerNarrow">
      <article className={"article" + (prefs.large ? " larger" : "")}>
        <div className="backline">
          <Back />
          <div className="row">
            <button
              className="icon"
              aria-label="调整字号"
              aria-pressed={prefs.large}
              onClick={() => setPrefs({ ...prefs, large: !prefs.large })}
            >
              <Type size={18} />
            </button>
            {post.author.mine && <Management post={post} />}
          </div>
        </div>
        <div className="between">
          <Byline
            author={post.author}
            hint={stamp(post.publishedAt) + " · " + labels[post.kind]}
          />
          <Follow author={post.author} reload={detail.reload} />
        </div>
        <h1>{post.title}</h1>
        <p className="subtitle">
          {post.description || (post.kind === "showcase" ? post.body : "")}
        </p>
        {post.credit && (
          <div className="source">
            <Markdown body={post.credit} />
          </div>
        )}
        {post.source && (
          <Link className="source" href={"/p/" + post.source}>
            查看原作 <ChevronRight size={15} />
          </Link>
        )}
        {post.media.length > 0 && <Gallery post={post} />}
        {post.kind === "showcase" && <Collection post={post} />}
        {post.kind === "interactive" && (
          <Picker key={post.version + ":" + user?.username} post={post} />
        )}
        {post.kind === "audio" && <Sound title={post.title} body={post.body} />}
        {post.body &&
          post.kind !== "interactive" &&
          post.kind !== "showcase" && (
            <div className="prose">
              <Markdown body={post.body} />
            </div>
          )}
        <div className="tags">
          {post.topic && (
            <Link className="topiclink" href="/topic">
              # 坐慢车去看海
            </Link>
          )}
        </div>
        <div className="detailActions">
          <Actions detail post={post} reload={detail.reload} />
        </div>
        {!!shared.length && (
          <details className="sameGames">
            <summary>
              看看谁也玩过这些游戏 <ChevronRight className="i-next" size={16} />
            </summary>
            {shared.map((other) => (
              <Link
                className="alsoReads"
                href={"/p/" + other.id}
                key={other.id}
              >
                <Avatar {...other.author} />
                <span className="who">
                  <small>
                    <AccountName account={other.author} /> ·{" "}
                    {sharedGames(post, other)
                      .map((g) => g.name)
                      .join("、")}
                  </small>
                  <b>{other.title}</b>
                </span>
                <span>
                  看展柜 <ArrowRight size={16} />
                </span>
              </Link>
            ))}
          </details>
        )}
        <Discussion detail={detail.data} reload={detail.reload} />
        {!!others.length && (
          <>
            <h2 className="sectitle">接着逛逛</h2>
            {others.map((p) => (
              <Mini key={uniquePost(p)} post={p} />
            ))}
          </>
        )}
      </article>
    </div>
  );
}
