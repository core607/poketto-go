import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { ArrowRight, Search as Magnifier } from "lucide-react";
import { api, useApp, useData } from "@/lib/client";
import type { Author, Inbox, Notice, Page, Search } from "@/lib/community";
import { AccountName, Avatar } from "@/components/Avatar";
import { Doors } from "./Landing";
import {
  Art,
  Byline,
  Empty,
  Follow,
  Loading,
  Mini,
  Pager,
  gameArt,
  stamp,
  uniquePost,
  useAction,
  useBrowse,
} from "./Shared";

export function Authors() {
  const { page, params } = useBrowse();
  const following = params.get("following") === "1";
  const { user, ready, login } = useApp();
  const authors = useData<Page<Author>>(
    following && !user
      ? null
      : "/api/authors?page=" + page + (following ? "&following=1" : ""),
  );
  if (following && ready && !user)
    return (
      <Empty title="登录后管理关注">
        <button className="pill accent" onClick={() => login()}>
          登录
        </button>
      </Empty>
    );
  if (!authors.data) return <Loading {...authors} />;
  const { more } = authors.data;
  const items = authors.data.items.filter(
    (author) => following || author.works > 0,
  );
  return (
    <section className="authorWrap directory">
      <div className="between">
        <h1>{following ? "管理关注" : "创作者"}</h1>
        <Link href="/search?tab=authors" className="tlink">
          找人 <ArrowRight size={16} />
        </Link>
      </div>
      {!following && page === 1 && items.length > 0 && (
        <Doors authors={items} />
      )}
      {items.length ? (
        <div className="artistRows">
          {items.map((author) => (
            <div key={author.username} className="between artistRow">
              <Byline
                author={author}
                hint={author.bio || "@" + author.username}
              />
              <Follow author={author} reload={authors.reload} />
            </div>
          ))}
        </div>
      ) : (
        <Empty title={following ? "还没有关注的人" : "还没有公开作品的创作者"}>
          <Link
            href={following ? "/authors" : "/create"}
            className="pill accent"
          >
            {following ? "去认识创作者" : "开始创作"}
          </Link>
        </Empty>
      )}
      <Pager more={more} />
    </section>
  );
}

const categories = [
  ["", "全部"],
  ["posts", "作品"],
  ["authors", "创作者"],
  ["games", "游戏"],
];
export function Lookup() {
  const { page, params, href } = useBrowse();
  const q = params.get("q") || "",
    tab = params.get("tab") || "";
  const [typed, setTyped] = useState(q);
  const [composing, setComposing] = useState(false);
  useEffect(() => {
    const restore = () =>
      setTyped(new URLSearchParams(location.search).get("q") || "");
    window.addEventListener("popstate", restore);
    return () => window.removeEventListener("popstate", restore);
  }, []);
  const next = href({ q: typed.trim() });
  useEffect(() => {
    if (composing || q === typed.trim()) return;
    const timer = setTimeout(() => history.replaceState(null, "", next), 240);
    return () => clearTimeout(timer);
  }, [q, next, typed, composing]);
  const result = useData<Search>(
    "/api/search?q=" + encodeURIComponent(q) + "&page=" + page,
  );
  const hits = result.data;
  const people = hits && (!tab || tab === "authors") ? hits.authors.items : [];
  const games = hits && (!tab || tab === "games") ? hits.games.items : [];
  const posts = hits && (!tab || tab === "posts") ? hits.posts.items : [];
  const more =
    hits &&
    Object.entries(hits).some(
      ([key, value]) => (!tab || tab === key) && value.more,
    );
  return (
    <section className="thin">
      <h1 className="pageHeading">想找些什么？</h1>
      <form
        role="search"
        onSubmit={(e) => {
          e.preventDefault();
          history.replaceState(null, "", next);
        }}
      >
        <label className="searchinput">
          <Magnifier size={19} />
          <input
            type="search"
            maxLength={200}
            autoComplete="off"
            autoFocus
            aria-label="搜索作品、创作者和游戏"
            placeholder="搜索作品、创作者和游戏"
            value={typed}
            onCompositionStart={() => setComposing(true)}
            onCompositionEnd={() => setComposing(false)}
            onChange={(e) => setTyped(e.target.value)}
          />
        </label>
      </form>
      <div className="filters">
        {categories.map(([k, name]) => (
          <Link
            key={k}
            className={"chip" + (tab === k ? " selected" : "")}
            aria-current={tab === k ? "page" : undefined}
            href={href({ tab: k, q: typed.trim() })}
          >
            {name}
          </Link>
        ))}
      </div>
      {!hits ? (
        <Loading {...result} />
      ) : (
        <>
          {!!people.length && (
            <>
              <h2 className="sectitle">创作者</h2>
              <div className="people">
                {people.map((author) => (
                  <Link key={author.username} href={"/u/" + author.username}>
                    <Avatar {...author} />
                    <b>
                      <AccountName account={author} />
                    </b>
                  </Link>
                ))}
              </div>
            </>
          )}
          {!!games.length && (
            <>
              <h2 className="sectitle">游戏</h2>
              <div className="sTitle">
                {games.map((game) => (
                  <Link
                    key={game.appId}
                    href={"/game/" + game.appId}
                    className="gametag"
                  >
                    <Art n={gameArt(game.appId)} />
                    {game.name}
                  </Link>
                ))}
              </div>
            </>
          )}
          {!!posts.length && (
            <>
              <h2 className="sectitle">作品</h2>
              {posts.map((post) => (
                <Mini key={uniquePost(post)} post={post} />
              ))}
            </>
          )}
          {!people.length && !games.length && !posts.length && (
            <Empty title="没找到相关结果">
              <button
                className="pill soft"
                onClick={() => {
                  setTyped("");
                  history.replaceState(null, "", "/search");
                }}
              >
                清除搜索
              </button>
            </Empty>
          )}
          <Pager more={!!more} />
        </>
      )}
    </section>
  );
}

const verbs: Record<Notice["kind"], string> = {
  comment: "评论了你的作品",
  like: "喜欢了你的作品",
  follow: "关注了你",
  remix: "改编了你的作品",
  repost: "转发了你的作品",
};
const noticeTabs = [
  ["", "全部"],
  ["comment", "评论"],
  ["like", "喜欢"],
  ["follow", "关注"],
  ["remix", "二创"],
  ["repost", "转发"],
];

export function Messages() {
  const router = useRouter();
  const { page, params, href } = useBrowse();
  const { run, busy } = useAction();
  const { refresh } = useApp();
  const kind = params.get("kind") || "";
  const notices = useData<Inbox>(
    "/api/inbox?kind=" + encodeURIComponent(kind) + "&page=" + page,
  );
  if (!notices.data) return <Loading {...notices} />;
  const { items, more, unread } = notices.data;
  function read(notice?: Notice) {
    run(async () => {
      if (!notice?.read) {
        await api("/api/inbox/read", { id: notice?.id || "" });
        notices.reload();
        await refresh();
      }
      if (notice)
        router.push(
          notice.postId
            ? "/p/" +
                notice.postId +
                (notice.kind === "comment" ? "#discussion" : "")
            : "/u/" + notice.actor.username,
        );
    });
  }
  return (
    <section className="thin">
      <div className="between pageHeading">
        <h1>消息</h1>
        <button
          className="quiet"
          disabled={!unread || busy}
          onClick={() => read()}
        >
          {unread ? "全部已读" : "没有未读消息"}
        </button>
      </div>
      <div className="filters inboxTabs">
        {noticeTabs.map(([k, name]) => (
          <Link
            key={k}
            href={href({ kind: k })}
            className={"chip" + (kind === k ? " selected" : "")}
            aria-current={kind === k ? "page" : undefined}
          >
            {name}
          </Link>
        ))}
      </div>
      {items.map((n) => (
        <button
          key={n.id}
          disabled={busy}
          onClick={() => read(n)}
          className="notification"
        >
          <Avatar {...n.actor} />
          <span className="who">
            <b>
              <AccountName account={n.actor} /> <em>{verbs[n.kind]}</em>
            </b>
            <span>
              {n.title && "《" + n.title + "》"} {n.body}
            </span>
            <small>{stamp(n.createdAt)}</small>
          </span>
          {!n.read && <i className="dot" aria-label="未读" />}
        </button>
      ))}
      {!items.length && <Empty title="还没有新消息" />}
      <Pager more={more} />
    </section>
  );
}
