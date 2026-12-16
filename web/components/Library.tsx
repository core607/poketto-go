"use client";
import Link from "next/link";
import { useEffect, useState } from "react";
import {
  ArrowDownUp,
  Bookmark,
  ChevronRight,
  CircleHelp,
  Clock3,
  Compass,
  Ellipsis,
  FilePenLine,
  Folder,
  Gamepad2,
  Globe2,
  Grid2X2,
  History,
  Image as Photo,
  Images,
  Link2,
  List,
  LockKeyhole,
  Music,
  NotebookPen,
  Pencil,
  Plus,
  Search,
  Settings,
  Shuffle,
  Sparkles,
  UserRound,
} from "lucide-react";
import { api, useApp, useData } from "@/lib/client";
import type { Detail, Kind, ProfileEditor, Publication } from "@/lib/community";
import { status, type NoteSummary } from "@/lib/notes";
import type { SteamState } from "./Steam";
import { AccountName, Avatar } from "./Avatar";
import {
  Art,
  Empty,
  Loading,
  Mini,
  Modal,
  PhotoViewer,
  labels,
  recentIds,
  stamp,
  useAction,
  useBrowse,
  useReadingPosition,
} from "./public/Shared";

const types = [
  ["note", NotebookPen],
  ["album", Images],
  ["showcase", Gamepad2],
  ["audio", Music],
  ["interactive", Shuffle],
] as const;
const filters = ["全部", "仅自己可见", "已发布", "未发布修改"];
const privatePath = (id: string) => "/notes/" + id;
type Entry = {
  id: string;
  kind: Kind;
  title: string;
  when: string;
  image?: string;
  publication?: Publication;
  visibility: string;
  href: string;
  linked?: boolean;
};

function fromNote(note: NoteSummary): Entry {
  return {
    id: note.id,
    kind: note.kind,
    title: note.title,
    when: note.updatedAt,
    image: note.attachments[0],
    publication: note.publication,
    visibility: status(note),
    href: privatePath(note.id),
  };
}

function fromShelf(steam: SteamState | null): Entry | null {
  const pub = steam?.publication;
  if (!steam?.connection && !pub?.active) return null;
  return {
    id: "steam",
    kind: "showcase",
    title: steam?.preview?.title || "Steam 游戏展柜",
    when: steam?.connection?.updated_at || "",
    publication: pub,
    visibility: !pub?.active
      ? "仅自己可见"
      : steam?.changed
        ? "有未发布修改"
        : "已发布",
    href: steam?.connection
      ? steam.preview?.games.length
        ? "/steam/preview"
        : "/steam/create"
      : "/p/" + pub?.id,
    linked: !!steam?.connection,
  };
}

function Thumbnail({
  entry,
  className = "",
}: {
  entry: Entry;
  className?: string;
}) {
  if (entry.image)
    return (
      <span className={"pic " + className}>
        <img src={"/media/" + entry.image} alt="" loading="lazy" />
      </span>
    );
  if (entry.kind === "showcase")
    return <span className={"pic railway-cover " + className} />;
  return (
    <Art
      n={{ album: 1, note: 6, audio: 12, interactive: 16 }[entry.kind]}
      className={className}
    />
  );
}

function Start() {
  return (
    <section className="onboarding">
      <span className="pan catpan" />
      <h2>想先记录点什么？</h2>
      <p>记录默认只有自己能看。也可以连接自己的 AI，让它先帮你整理一份草稿。</p>
      <Link href="/agents" className="pill accent">
        <Sparkles size={18} />
        连接我的 AI
      </Link>
      <div className="options">
        <Link href="/create?type=note">
          <span className="tinybox">
            <NotebookPen size={19} />
          </span>
          <span className="who">
            <b>随手写几句</b>
            <small>从今天的一件小事开始</small>
          </span>
          <ChevronRight size={18} />
        </Link>
        <Link href="/steam/create">
          <span className="tinybox">
            <Gamepad2 size={19} />
          </span>
          <span className="who">
            <b>做个游戏展柜</b>
            <small>先试试示例游戏库</small>
          </span>
          <ChevronRight size={18} />
        </Link>
        <Link href="/discover">
          <span className="tinybox">
            <Compass size={19} />
          </span>
          <span className="who">
            <b>去社区看看</b>
            <small>找个喜欢的作品收藏起来</small>
          </span>
          <ChevronRight size={18} />
        </Link>
      </div>
    </section>
  );
}

function Manage({
  entry: e,
  close,
  reload,
}: {
  entry: Entry;
  close: () => void;
  reload: () => void;
}) {
  const { toast } = useApp();
  const { run, busy } = useAction();
  const [confirm, setConfirm] = useState(false);
  const pub = e.publication;
  const note = e.kind !== "showcase";
  return (
    <Modal title={confirm ? "撤回这件作品？" : e.title} onClose={close}>
      {confirm && pub ? (
        <>
          <p>
            《{e.title}》会从发现页和个人主页消失，转发也会隐藏。
            {(note || e.linked) && "你的私人版本会保留。"}
          </p>
          <div className="two">
            <button className="pill soft" onClick={() => setConfirm(false)}>
              取消
            </button>
            <button
              className="pill accent"
              disabled={busy}
              onClick={() =>
                run(async () => {
                  await api("/api/posts/" + pub.id + "/unpublish", {
                    version: pub.version,
                  });
                  close();
                  reload();
                  toast("已撤回发布");
                })
              }
            >
              确认撤回
            </button>
          </div>
        </>
      ) : (
        <div className="options">
          {(note || e.linked) && (
            <Link href={note ? e.href + "/edit" : "/steam/create"}>
              <Pencil size={18} />
              编辑内容
            </Link>
          )}
          {pub?.active && (
            <Link href={"/p/" + pub.id}>
              <Globe2 size={18} />
              查看公开版
            </Link>
          )}
          {(note || e.linked) && (
            <Link href={note ? "/publish/" + e.id : "/steam/preview"}>
              <FilePenLine size={18} />
              {pub?.active ? "预览更新" : "预览发布"}
            </Link>
          )}
          {note && (
            <Link href={e.href + "/history"}>
              <History size={18} />
              版本记录
            </Link>
          )}
          {pub?.active && (
            <button onClick={() => setConfirm(true)}>
              <LockKeyhole size={18} />
              撤回发布
            </button>
          )}
        </div>
      )}
    </Modal>
  );
}

function RecentPublic({ id }: { id: string }) {
  const result = useData<Detail>("/api/posts/" + id);
  if (!result.data)
    return result.error ? (
      <small>这件作品已不可见</small>
    ) : (
      <small>加载中…</small>
    );
  return <Mini post={result.data.post} />;
}

function Recent({ entries, username }: { entries: Entry[]; username: string }) {
  const [show, setShow] = useState(false);
  const [records, setRecords] = useState(() => ({
    opened: recentIds("poketto:opened:" + username, 30),
    seen: recentIds("poketto:seen:" + username),
  }));
  const history = records.opened.flatMap(
    (id) => entries.find((e) => e.id === id) ?? [],
  );
  const list = [...new Set([...history, ...entries])].slice(0, 3);
  const { toast } = useApp();
  function clear() {
    try {
      sessionStorage.removeItem("poketto:opened:" + username);
      sessionStorage.removeItem("poketto:seen:" + username);
      setRecords({ opened: [], seen: [] });
    } catch {
      toast("无法访问浏览记录，请检查浏览器设置。");
    }
  }
  return (
    <section>
      <div className="between sectitle">
        <h2>{history.length ? "最近打开" : "近期内容"}</h2>
        <button className="quiet" onClick={() => setShow(true)}>
          <Clock3 size={17} />
          打开记录
        </button>
      </div>
      <div className="recent">
        {list.map((e) => (
          <Link key={e.id} href={e.href}>
            <Thumbnail entry={e} />
            <b>{e.title}</b>
            <span className="tag">
              {labels[e.kind]}
              {validDate(e.when) &&
                " · " +
                  new Date(e.when).toLocaleDateString("zh-CN", {
                    month: "numeric",
                    day: "numeric",
                  })}
            </span>
          </Link>
        ))}
      </div>
      {show && (
        <Modal title="本次浏览记录" onClose={() => setShow(false)}>
          {history.length > 0 && (
            <>
              <h3>我的内容</h3>
              {history.map((e) => (
                <Link className="mini" href={e.href} key={e.id}>
                  <Thumbnail className="thumb" entry={e} />
                  <span className="who">
                    <b>{e.title}</b>
                    <small>{e.visibility}</small>
                  </span>
                </Link>
              ))}
            </>
          )}
          {!!records.seen.length && (
            <>
              <h3>公开作品</h3>
              {records.seen.map((id) => (
                <RecentPublic key={id} id={id} />
              ))}
            </>
          )}
          {history.length || records.seen.length ? (
            <button className="plain wide" onClick={clear}>
              清空记录
            </button>
          ) : (
            <p>还没有浏览记录。</p>
          )}
        </Modal>
      )}
    </section>
  );
}

const validDate = (when: string) => !!when && !when.startsWith("0001");
function Album({ notes }: { notes: NoteSummary[] }) {
  const photos = notes.flatMap((note) =>
    note.attachments.map((digest) => ({ note, digest })),
  );
  const [index, setIndex] = useState<number | null>(null);
  const photo = index !== null ? photos[index] : null;
  return (
    <>
      <div className="between sectitle">
        <h2>全部照片 · {photos.length}</h2>
        <Link href="/mine?type=album" className="tlink">
          相册作品 <ChevronRight size={15} />
        </Link>
      </div>
      {photos.length > 0 ? (
        <div className="photo-grid">
          {photos.map(({ note, digest }, i) => (
            <button
              key={note.id + digest}
              aria-label={note.title + " · 图 " + (i + 1)}
              onClick={() => setIndex(i)}
            >
              <img src={"/media/" + digest} loading="lazy" alt="" />
            </button>
          ))}
        </div>
      ) : (
        <Empty title="这里还没有照片">
          <Link className="pill warm" href="/create?type=album">
            新建相册
          </Link>
        </Empty>
      )}
      {photo && index !== null && (
        <PhotoViewer
          position={index}
          count={photos.length}
          title={photo.note.title}
          url={"/media/" + photo.digest}
          select={setIndex}
          onClose={() => setIndex(null)}
        >
          <Link className="photo-origin" href={privatePath(photo.note.id)}>
            查看原记录 <ChevronRight size={14} />
          </Link>
        </PhotoViewer>
      )}
    </>
  );
}

function Rows({
  items,
  clear,
  empty,
  reload,
}: {
  items: Entry[];
  clear: () => void;
  empty: boolean;
  reload: () => void;
}) {
  const { params, href } = useBrowse();
  const filter = Number(params.get("state")) || 0;
  const grid = params.get("layout") === "grid";
  const oldest = params.get("order") === "oldest";
  const [manage, setManage] = useState<Entry | null>(null);
  const list = items.filter(
    (e) =>
      filter === 0 ||
      (filter === 1 && !e.publication?.active) ||
      (filter === 2 && e.publication?.active) ||
      (filter === 3 && e.visibility === "有未发布修改"),
  );
  if (oldest) list.reverse();
  return (
    <>
      <div className="filterRow">
        <div className="filters">
          {filters.map((label, i) =>
            i === 3 &&
            filter !== i &&
            !items.some((e) => e.visibility === "有未发布修改") ? null : (
              <Link
                className={"chip" + (filter === i ? " selected" : "")}
                scroll={false}
                href={href({ state: i })}
                key={i}
                aria-current={filter === i ? "page" : undefined}
              >
                {label}
              </Link>
            ),
          )}
        </div>
        <div>
          <Link
            className="icon"
            aria-label={oldest ? "最近优先" : "最早优先"}
            scroll={false}
            href={href({ order: oldest ? "" : "oldest" })}
          >
            <ArrowDownUp size={18} />
          </Link>
          <Link
            className="icon"
            aria-label={grid ? "列表视图" : "网格视图"}
            scroll={false}
            href={href({ layout: grid ? "" : "grid" })}
          >
            {grid ? <List size={19} /> : <Grid2X2 size={18} />}
          </Link>
        </div>
      </div>
      <small className="rowCount">
        {list.length} 件 · {oldest ? "最早优先" : "最近优先"}
      </small>
      <div className={"filelist" + (grid ? " gridded" : "")}>
        {list.map((e) => (
          <div className="rowItem" key={e.id}>
            <Link className="item-link" href={e.href}>
              <Thumbnail entry={e} />
              <span className="who">
                <b>{e.title}</b>
                <small>
                  {labels[e.kind]}
                  {validDate(e.when) && " · " + stamp(e.when)}
                </small>
              </span>
              <span className="tag">
                {e.visibility === "有未发布修改" ? (
                  <FilePenLine size={15} />
                ) : e.publication?.active ? (
                  <Globe2 size={15} />
                ) : (
                  <LockKeyhole size={15} />
                )}
                {e.visibility}
              </span>
            </Link>
            <button
              className="icon"
              aria-label={"管理 " + e.title}
              onClick={() => setManage(e)}
            >
              <Ellipsis size={19} />
            </button>
          </div>
        ))}
      </div>
      {!list.length && (
        <Empty title={!empty ? "没有找到匹配的内容" : "这里还没有作品"}>
          {!empty ? (
            <button className="pill soft" onClick={clear}>
              清空搜索
            </button>
          ) : filter ? (
            <Link className="pill soft" href={href({ state: 0 })}>
              清除筛选
            </Link>
          ) : (
            <Link
              className="pill warm"
              href={
                params.get("type") === "showcase" ? "/steam/create" : "/create"
              }
            >
              开始创作
            </Link>
          )}
        </Empty>
      )}
      {manage && (
        <Manage entry={manage} reload={reload} close={() => setManage(null)} />
      )}
    </>
  );
}

export default function Library({ album }: { album: boolean }) {
  useReadingPosition();
  const { user } = useApp();
  const { params } = useBrowse();
  const type = album ? "photos" : params.get("type") || "";
  const [query, setQuery] = useState("");
  const [term, setTerm] = useState("");
  useEffect(() => {
    const timeout = setTimeout(() => setTerm(query.trim()), 250);
    return () => clearTimeout(timeout);
  }, [query]);
  const all = useData<{ items: NoteSummary[] }>("/api/notes");
  const result = useData<{ items: NoteSummary[] }>(
    term ? "/api/notes?q=" + encodeURIComponent(term) : null,
  );
  const steam = useData<SteamState>("/api/steam");
  const profile = useData<ProfileEditor>(!type ? "/api/profile" : null);
  const shelf = fromShelf(steam.data);
  const preview = steam.data?.preview;
  const shelfMatches =
    !term ||
    [
      preview?.title,
      preview?.description,
      ...(preview?.games ?? []).flatMap((g) => [g.name, g.review]),
    ]
      .join(" ")
      .toLowerCase()
      .includes(term.toLowerCase());
  if (!all.data || !user) return <Loading {...all} />;
  const notes = all.data.items;
  const photos = notes.reduce((sum, n) => sum + n.attachments.length, 0);
  const cats = [
    {
      title: "全部内容",
      href: "/mine",
      icon: Folder,
      count: notes.length + Number(!!shelf),
      active: !type,
    },
    ...types.map(([kind, icon]) => ({
      title: kind === "showcase" ? "游戏展柜" : labels[kind],
      href: "/mine?type=" + kind,
      icon,
      count:
        kind === "showcase"
          ? Number(!!shelf)
          : notes.filter((n) => n.kind === kind).length,
      active: type === kind,
    })),
    {
      title: "全部照片",
      href: "/album",
      icon: Photo,
      count: photos,
      active: album,
    },
    {
      title: "收藏",
      href: "/saved",
      icon: Bookmark,
      count: null,
      active: false,
    },
  ];
  const title = type
    ? cats.find((category) => category.active)?.title
    : "我的内容";
  const list = (term ? result.data?.items : notes) ?? [];
  const entries = list.filter((n) => !type || type === n.kind).map(fromNote);
  if (shelf && shelfMatches && (!type || type === "showcase"))
    entries.push(shelf);
  entries.sort((a, b) => b.when.localeCompare(a.when));
  const home = "/u/" + user.username;
  const empty =
    !notes.length && !shelf && !type && !steam.loading && !steam.error;
  const create =
    type === "showcase"
      ? "/steam/create"
      : album
        ? "/create?type=album"
        : type
          ? "/create?type=" + encodeURIComponent(type)
          : "/create";
  function reload() {
    all.reload();
    result.reload();
    steam.reload();
  }
  function clear() {
    setQuery("");
    setTerm("");
  }
  return (
    <div className="container library">
      <aside className="libside">
        <Link className="byline" href={home}>
          <Avatar {...user} />
          <span className="who">
            <b>
              <AccountName account={user} />
            </b>
            <small>@{user.username}</small>
          </span>
        </Link>
        <div>
          {cats.map(({ title, icon: Icon, href, count, active }) => (
            <Link
              key={href}
              href={href}
              onClick={clear}
              aria-current={active ? "page" : undefined}
              className={"libnav" + (active ? " on" : "")}
            >
              <Icon size={18} />
              {title}
              <small>{count}</small>
            </Link>
          ))}
        </div>
        <div>
          <Link href={home} className="libnav">
            <UserRound size={18} />
            我的主页
          </Link>
          <Link href="/agents" className="libnav">
            <Link2 size={18} />
            连接管理
          </Link>
          <Link href="/steam" className="libnav">
            <Gamepad2 size={18} />
            Steam 游戏库
          </Link>
          <Link href="/options" className="libnav">
            <Settings size={18} />
            设置
          </Link>
          <Link href="/guide" className="libnav">
            <CircleHelp size={18} />
            使用指南
          </Link>
        </div>
      </aside>
      <div className="libraryMain">
        <div className="between pageHeading">
          <h1>{title || "我的内容"}</h1>
          <div className="row">
            <Link
              className="onPhone icon"
              aria-label="偏好与账号"
              href="/options"
            >
              <Settings size={19} />
            </Link>
            <Link className="pill warm" href={create}>
              <Plus size={18} />
              新建
            </Link>
          </div>
        </div>
        <div className="libprofile onPhone">
          <Link href={home}>
            <Avatar {...user} />
            <b>
              <AccountName account={user} />
            </b>
            <ChevronRight size={14} />
          </Link>
          <Link href="/agents" className="pill soft">
            <Link2 size={16} />
            连接管理
          </Link>
        </div>
        <nav className="phoneLib" aria-label="我的内容分类">
          {cats.map((c) => (
            <Link
              key={c.href}
              href={c.href}
              onClick={clear}
              aria-current={c.active ? "page" : undefined}
              className={"chip" + (c.active ? " selected" : "")}
            >
              {c.title}
            </Link>
          ))}
        </nav>
        {!type && profile.data?.draft && (
          <Link className="draftPrompt" href="/profile">
            <Sparkles size={19} />
            有一份 AI 主页草稿待查看 <ChevronRight size={16} />
          </Link>
        )}
        {(!type || type === "showcase") && steam.error && (
          <div className="banner">
            暂时无法读取游戏展柜。
            <button className="quiet" onClick={steam.reload}>
              重试
            </button>
          </div>
        )}
        {empty ? (
          <>
            <Start />
            <Recent entries={entries} username={user.username} />
          </>
        ) : (
          <>
            <label className="searchinput">
              <Search size={19} />
              <input
                type="search"
                aria-label="搜索当前分类"
                maxLength={200}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={
                  album ? "按记录标题或正文查找照片" : "搜索标题、正文和游戏"
                }
              />
            </label>
            {type === "showcase" && (
              <Link href="/steam" className="tlink">
                管理 Steam 游戏库 <ChevronRight size={15} />
              </Link>
            )}
            {term && !result.data ? (
              <Loading {...result} />
            ) : album ? (
              <Album notes={list} />
            ) : (
              <>
                {!type && !query.trim() && !params.has("state") && (
                  <Recent entries={entries} username={user.username} />
                )}
                <Rows
                  items={entries}
                  empty={!term}
                  clear={clear}
                  reload={reload}
                />
              </>
            )}
          </>
        )}
      </div>
    </div>
  );
}
