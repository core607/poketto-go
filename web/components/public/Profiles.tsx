import Link from "next/link";
import { useState } from "react";
import {
  ArrowDown,
  ArrowRight,
  ChevronRight,
  Pencil,
  Share2,
  Shuffle,
  Sun,
  Waves,
} from "lucide-react";
import { AccountName, Avatar, Logo } from "@/components/Avatar";
import { useData } from "@/lib/client";
import type { Post, Profile } from "@/lib/community";
import {
  Art,
  Back,
  Cover,
  Empty,
  Follow,
  Loading,
  Mini,
  Pager,
  gameArt,
  kinds,
  labels,
  uniquePost,
  useBrowse,
} from "./Shared";

function Highlights({ items }: { items: Post[] }) {
  const [lead, ...rest] = items;
  const shelf = rest.find((p) => p.kind === "showcase" && !p.reposter);
  const side = rest.find((p) => p !== shelf);
  return (
    <>
      <div className={"highlights" + (rest.length ? "" : " solo")}>
        <Link className="spotlight" href={"/p/" + lead.id}>
          <Cover post={lead} />
          <span>
            <span className="tag">{kindName(lead)}</span>
            <b>{lead.title}</b>
          </span>
        </Link>
        {rest.length > 0 && (
          <div className="smHighlights">
            {shelf && (
              <Link href={"/p/" + shelf.id} className="cartLink">
                <span className="between">
                  <b>
                    游戏展柜 <ChevronRight size={17} />
                  </b>
                  <small>{shelf.games.length} 款游戏</small>
                </span>
                <span className="cartPreview">
                  {shelf.games.slice(0, 3).map((g) => (
                    <span key={g.appId}>
                      <Art n={gameArt(g.appId)} />
                      <b>{g.name}</b>
                    </span>
                  ))}
                </span>
              </Link>
            )}
            {side && (
              <Link href={"/p/" + side.id} className="lowHighlight">
                <Cover post={side} />
                <span>
                  <span className="tag">{kindName(side)}</span>
                  <b>{side.title}</b>
                </span>
                <ChevronRight size={18} className="ic" />
              </Link>
            )}
          </div>
        )}
      </div>
      {rest
        .filter((p) => p !== shelf && p !== side)
        .map((p) => (
          <Mini key={uniquePost(p)} post={p} />
        ))}
    </>
  );
}

type ProfileProps = {
  profile: Profile;
  reload: () => void;
  world?: boolean;
  catalogue?: boolean;
};
function Tools({ profile: p, reload }: ProfileProps) {
  return p.mine ? (
    <>
      <Link className="pill soft" href="/profile">
        <Pencil size={15} />
        编辑主页
      </Link>
      <Link className="pill warm" href="/profile?share=1">
        <Share2 size={15} />
        分享名片
      </Link>
    </>
  ) : (
    <>
      <Follow author={p} reload={reload} />
      {p.worldEnabled && (
        <Link className="tlink" href={"/world/" + p.username}>
          查看名片
        </Link>
      )}
    </>
  );
}

function Coast({ profile: p, catalogue, reload }: ProfileProps) {
  const home = "/u/" + p.username;
  const { params, href } = useBrowse();
  const kind = params.get("kind") || "";
  const tabs: Record<string, string> = {
    original: "原创",
    ...labels,
    repost: "转发",
  };
  const { items, more } = p.posts;
  return (
    <article className={"coastUser" + (catalogue ? " catalogue" : "")}>
      {catalogue ? (
        <div className="shelfHead">
          <Link className="quiet" href={home}>
            返回主页
          </Link>
        </div>
      ) : (
        <div className="seaCover">
          <span className="pan railpan" />
        </div>
      )}
      <div className="profileBody">
        <div className="profileLine">
          <div className="portrait">
            <Avatar {...p} />
            <i>
              <Sun size={18} />
            </i>
          </div>
          <div className="bioLine">
            <div>
              <h1>
                <AccountName account={p} />
              </h1>
              <small>@{p.username}</small>
            </div>
            <p>{p.bio}</p>
          </div>
          <div className="tallies">
            <span>
              <b>{p.works}</b>作品
            </span>
            <span>
              <b>{p.following}</b>关注
            </span>
            <span>
              <b>{p.followers}</b>关注者
            </span>
          </div>
        </div>
        <div className="between profileActions">
          {!catalogue && <Back />}
          <div className="row">
            <Tools profile={p} reload={reload} />
          </div>
        </div>
        <div className="streamTabs" id="works">
          <Link
            href={catalogue ? home : href({ kind: "" }) + "#works"}
            aria-current={!catalogue && !kind ? "page" : undefined}
            className={"tab" + (!catalogue && !kind ? " chosen" : "")}
          >
            精选
          </Link>
          <Link
            href={home + "/all#works"}
            aria-current={catalogue && !kind ? "page" : undefined}
            className={"tab" + (catalogue && !kind ? " chosen" : "")}
          >
            全部作品
          </Link>
          {["original", "repost", ...kinds].map((key) => (
            <Link
              key={key}
              href={href({ kind: key }) + "#works"}
              aria-current={kind === key ? "page" : undefined}
              className={"tab" + (kind === key ? " chosen" : "")}
            >
              {tabs[key]}
            </Link>
          ))}
        </div>
        {!items.length ? (
          <Empty title="还没有这类公开作品" />
        ) : !kind && !catalogue ? (
          <Highlights items={items} />
        ) : (
          items.map((post) => <Mini post={post} key={uniquePost(post)} />)
        )}
        <Pager more={more} anchor="#works" />
      </div>
    </article>
  );
}

const drinks = [
  "柚子气泡水",
  "冰拿铁",
  "蜜桃乌龙",
  "薄荷柠檬茶",
  "热可可",
  "抹茶牛奶",
];
function Workshop() {
  const [cup, setCup] = useState(-1);
  return (
    <section className="workshop">
      <small>01 / 随机抽取</small>
      <h2>今天喝什么？</h2>
      <div className={"paperCup cup" + cup}>
        <Waves size={28} />
      </div>
      <div className="between">
        <strong aria-live="polite">{drinks[cup] || "试试手气"}</strong>
        <button
          className="pill"
          onClick={() =>
            setCup(
              (cup + 1 + Math.floor(Math.random() * (drinks.length - 1))) %
                drinks.length,
            )
          }
        >
          <Shuffle size={16} />
          换一杯
        </button>
      </div>
    </section>
  );
}

const number = (n: number) => String(n).padStart(2, "0");
const kindName = (p: Post) =>
  p.reposter ? (
    <>
      转发自 <AccountName account={p.author} />
    </>
  ) : (
    labels[p.kind]
  );
export function Custom({ profile: p, reload, world = false }: ProfileProps) {
  const home = "/u/" + p.username;
  const posts = p.posts.items;
  const intro = (world && p.worldIntro) || p.bio;
  const visit = !world && (
    <nav className="visit" aria-label="访客导航">
      <Back />
      <Link className="showAll" href={home + "/all"}>
        <Avatar {...p} />
        全部作品
      </Link>
      <Tools profile={p} reload={reload} />
    </nav>
  );
  const tail = (
    <>
      <Pager more={p.posts.more} anchor="#collection" />
      <footer className="endPersonal">
        <Logo />
        {!world && (
          <Link href={home + "/all"}>
            查看全部作品 <ArrowRight size={18} />
          </Link>
        )}
      </footer>
    </>
  );
  const empty = !posts.length && <p className="noWork">暂时没有展示的作品</p>;
  switch (p.worldTheme) {
    case "night":
      return (
        <article className="railUser">
          {visit}
          <header className="nightCover">
            <div>
              <div className="railSign">
                <span />
                {p.username.toUpperCase()}　/　NIGHT LINE　23:48
              </div>
              <h1>
                <AccountName account={p} />
                的夜班车
              </h1>
              <p>{intro}</p>
              {!!posts.length && (
                <a className="nightGo" href="#collection">
                  往下看作品 <ArrowDown size={17} />
                </a>
              )}
            </div>
          </header>
          <section id="collection" className="nightItems">
            <h2>沿途停靠</h2>
            {posts.map((post, i) => (
              <Link
                className="nightEntry"
                href={"/p/" + post.id}
                key={uniquePost(post)}
              >
                <em>{number(i + 1)}</em>
                <Cover post={post} />
                <span>
                  <small>{kindName(post)}</small>
                  <b>{post.title}</b>
                  <span>{post.description.slice(0, 50)}</span>
                </span>
                <ArrowRight size={22} className="ic" />
              </Link>
            ))}
            {empty}
            {tail}
          </section>
        </article>
      );
    case "print":
      return (
        <article className="albumUser">
          {visit}
          <header>
            <div>
              <small>{p.username.toUpperCase()}　/　PHOTO STUDIO</small>
              <h1>
                <AccountName account={p} />
                照相馆
              </h1>
              <p>{intro}</p>
            </div>
            <figure>
              {posts[0]?.media.length ? (
                <Cover post={posts[0]} />
              ) : (
                <Art n={6} />
              )}
            </figure>
          </header>
          <div className="prints" id="collection">
            <h2>最近冲洗</h2>
            {posts.map((post, i) => (
              <Link
                className="filmPost"
                key={uniquePost(post)}
                href={"/p/" + post.id}
              >
                <span className="rollLabel">
                  <small>ROLL　{number(i + 1)}</small>
                  <b>{post.title}</b>
                  <span>
                    {kindName(post)} <ArrowRight size={18} />
                  </span>
                </span>
                {post.kind === "album" ? (
                  <span className="filmRoll">
                    {post.media.slice(0, 5).map((_, i) => (
                      <Cover key={i} post={post} index={i} />
                    ))}
                  </span>
                ) : (
                  <span className="rollWriting">
                    <Cover post={post} />
                    <span>{post.description.slice(0, 100)}</span>
                  </span>
                )}
              </Link>
            ))}
            {empty}
          </div>
          {tail}
        </article>
      );
    case "tools":
      return (
        <article className="bench">
          {visit}
          <div className="benchIn">
            <header>
              <Avatar {...p} />
              <div>
                <h1>
                  <AccountName account={p} />
                  的周末工坊
                </h1>
                <p>{intro}</p>
              </div>
            </header>
            <div className="toolsGrid" id="collection">
              <Workshop />
              {posts.map((post, i) => (
                <Link
                  className="workshop"
                  href={"/p/" + post.id}
                  key={uniquePost(post)}
                >
                  <small>
                    {number(i + 2)} / {kindName(post)}
                  </small>
                  <b>{post.title}</b>
                  <Cover post={post} />
                  <span>
                    {post.kind === "interactive" ? "试一试" : "看作品"}{" "}
                    <ArrowRight size={18} />
                  </span>
                </Link>
              ))}
            </div>
            {tail}
          </div>
        </article>
      );
    default:
      return (
        <article className={"namecard " + p.worldTheme}>
          <div className="cardScape">
            <span className="pan railpan" />
          </div>
          <div className="shellCard">
            <Avatar {...p} />
            <h1>
              <AccountName account={p} />
            </h1>
            <small>@{p.username}</small>
            <p>{intro}</p>
            <div id="collection">
              {posts.map((post) => (
                <Mini post={post} key={uniquePost(post)} />
              ))}
              {empty}
            </div>
            {tail}
          </div>
        </article>
      );
  }
}

export default function ProfilePage({
  username,
  world = false,
  catalogue = false,
}: {
  username: string;
  world?: boolean;
  catalogue?: boolean;
}) {
  const { params, page } = useBrowse();
  const filter = params.get("kind") || "";
  const url =
    (world ? "/api/world/" : "/api/users/") +
    encodeURIComponent(username) +
    "?page=" +
    page +
    (world ? "" : "&kind=" + encodeURIComponent(filter));
  const result = useData<Profile>(url);
  const p = result.data;
  if (!p) return <Loading {...result} />;
  if (
    !world &&
    (catalogue || !["print", "tools", "night"].includes(p.worldTheme))
  )
    return <Coast profile={p} reload={result.reload} catalogue={catalogue} />;
  return (
    <div className="outPreview">
      {world && p.mine && (
        <div className="cardPreviewNav">
          <Back />
          <b>{p.worldEnabled ? "名片已启用" : "访客预览 · 尚未分享"}</b>
          <Link className="pill warm" href="/profile?share=1">
            {p.worldEnabled ? "管理分享" : "分享名片"}
          </Link>
        </div>
      )}
      <Custom profile={p} reload={result.reload} world={world} />
    </div>
  );
}
