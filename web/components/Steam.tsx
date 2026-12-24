"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useRef, useState } from "react";
import {
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronRight,
  Gamepad2,
  LockKeyhole,
  RefreshCw,
  Search,
  Trophy,
} from "lucide-react";
import { api, useApp, useData } from "@/lib/client";
import type { Publication } from "@/lib/community";
import {
  Art,
  Empty,
  Loading,
  Modal,
  Ribbon,
  gameArt,
  minutes,
  useAction,
} from "./public/Shared";

type Game = {
  app_id: number;
  name: string;
  playtime_minutes?: number | null;
};
type RecordGame = Game & {
  recent_minutes?: number | null;
  in_library: boolean;
  recently_played: boolean;
};
type Connection = {
  id: string;
  demo: boolean;
  updated_at: string;
  library: string;
  recent: string;
  games: RecordGame[];
};
type Draft = {
  revision?: string;
  connection_id: string;
  app_ids: number[];
  show_playtime: boolean;
  title?: string;
  description?: string;
  reviews?: Record<number, string>;
  topic?: boolean;
};
export type SteamState = {
  changed?: boolean;
  configured: boolean;
  connection: Connection | null;
  draft?: Draft;
  preview?: {
    demo: boolean;
    title: string;
    description: string;
    topic: boolean;
    games: (Game & { review?: string })[];
  };
  version?: string;
  publication?: Publication;
};
type Achievements = {
  status: string;
  items: { name: string; unlocked: boolean }[];
};
const maximum = 12;
const perPage = 20;

function Connect({
  configured,
  reload,
}: {
  configured: boolean;
  reload: () => void;
}) {
  const { busy, run } = useAction();
  return (
    <section className="connect-steam">
      <div className="pan railpan" />
      <h1>连接 Steam 游戏库</h1>
      <p>
        连接后，Poketto 约每 30
        分钟同步一次可见的游戏和游玩时长，断开后停止。只有你能看到这些记录，AI
        需要单独授权。
      </p>
      {!configured && (
        <p>这个站点还没有开放 Steam 连接，可以先用示例游戏库。</p>
      )}
      <div className="steam-buttons">
        {configured && (
          <button
            className="pill warm"
            disabled={busy}
            onClick={() =>
              run(async () => {
                const { url } = await api<{ url: string }>(
                  "/api/steam/link",
                  {},
                );
                location.assign(url);
              })
            }
          >
            <Gamepad2 size={17} />
            连接 Steam
          </button>
        )}
        <button
          className={"pill " + (configured ? "soft" : "accent")}
          disabled={busy}
          onClick={() =>
            run(async () => {
              await api("/api/steam/demo", {});
              reload();
            })
          }
        >
          使用示例游戏库
        </button>
      </div>
    </section>
  );
}

function LibraryList({
  connection: c,
  selected,
  onSelect,
}: {
  connection: Connection;
  selected?: number[];
  onSelect?: (id: number) => void;
}) {
  const [filter, setFilter] = useState("all");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);
  const [awards, setAwards] = useState<{
    name: string;
    data: Achievements;
  } | null>(null);
  const { busy, run } = useAction();
  const list = useRef<HTMLDivElement>(null);
  const term = query.toLowerCase().trim();
  const result = c.games.filter(
    (g) =>
      (!term ||
        g.name.toLowerCase().includes(term) ||
        String(g.app_id) === term) &&
      (filter === "all" ||
        (filter === "recent" && g.recently_played) ||
        (filter === "selected" && selected?.includes(g.app_id))),
  );
  const total = Math.max(1, Math.ceil(result.length / perPage));
  const current = Math.min(page, total);
  const rows = result.slice((current - 1) * perPage, current * perPage);
  function jump(to: number) {
    setPage(to);
    list.current?.scrollIntoView({ block: "start" });
  }
  function achievements(game: Game) {
    run(async () => {
      const data = await api<Achievements>("/api/steam/achievements", {
        connection: c.id,
        appId: game.app_id,
      });
      setAwards({ name: game.name, data });
    });
  }
  return (
    <div ref={list} className="library-choice">
      <label className="searchinput">
        <Search size={18} />
        <input
          type="search"
          aria-label="搜索游戏库"
          placeholder="搜索游戏名或 App ID"
          value={query}
          onChange={(e) => {
            setPage(1);
            setQuery(e.target.value);
          }}
        />
      </label>
      <div className="filters">
        {[
          ["all", "全部游戏"],
          ["recent", "最近玩过"],
          ...(selected ? [["selected", "已选 " + selected.length]] : []),
        ].map(([key, name]) => (
          <button
            type="button"
            key={key}
            className={"chip" + (filter === key ? " selected" : "")}
            aria-pressed={filter === key}
            onClick={() => {
              setFilter(key);
              setPage(1);
            }}
          >
            {name}
          </button>
        ))}
        <small>{result.length} 款</small>
      </div>
      {rows.map((g) => {
        const rank = selected?.indexOf(g.app_id) ?? -1;
        const info = (
          <>
            <Art n={gameArt(g.app_id)} />
            <span className="library-title">
              <b>{g.name}</b>
              <small>
                <span>
                  {g.playtime_minutes == null
                    ? "时长未知"
                    : minutes(g.playtime_minutes)}
                </span>
                {g.recently_played && (
                  <span>
                    {g.recent_minutes == null
                      ? "近期玩过"
                      : "近两周 " + minutes(g.recent_minutes)}
                  </span>
                )}
              </small>
            </span>
          </>
        );
        return onSelect ? (
          <label className="library-row smallcheck" key={g.app_id}>
            <input
              type="checkbox"
              checked={rank !== -1}
              onChange={() => onSelect(g.app_id)}
              aria-label={g.name}
            />
            {info}
            {rank >= 0 && <span className="rank">{rank + 1}</span>}
          </label>
        ) : (
          <button
            type="button"
            className="library-row"
            key={g.app_id}
            disabled={busy}
            onClick={() => achievements(g)}
          >
            {info}
            <span className="awards-link">
              <Trophy size={16} />
              查看成就 <ChevronRight size={15} />
            </span>
          </button>
        );
      })}
      {!rows.length && (
        <p className="banner">
          {filter === "recent" && c.recent !== "available"
            ? "近期记录暂时不可用。"
            : !c.games.length && c.library !== "available"
              ? "无法读取游戏库。检查 Steam 的隐私设置后再刷新。"
              : query
                ? "没有匹配的游戏。"
                : filter === "selected"
                  ? "还没有选择游戏。"
                  : "这里还没有游戏。"}
        </p>
      )}
      {total > 1 && (
        <nav className="pub-pager" aria-label="游戏库分页">
          <button
            type="button"
            className="pill soft"
            disabled={current === 1}
            onClick={() => jump(current - 1)}
          >
            上一页
          </button>
          <span>
            {current} / {total}
          </span>
          <button
            type="button"
            className="pill soft"
            disabled={current === total}
            onClick={() => jump(current + 1)}
          >
            下一页
          </button>
        </nav>
      )}
      {awards && (
        <Modal title={awards.name} onClose={() => setAwards(null)}>
          <p>{c.demo ? "示例成就" : "游戏成就"}</p>
          {awards.data.status !== "available" ? (
            <p>无法获取成就数据。</p>
          ) : awards.data.items.length ? (
            awards.data.items.map((a, i) => (
              <div className="achievement" key={i}>
                {a.unlocked ? <Check size={18} /> : <LockKeyhole size={17} />}{" "}
                {a.name} <small>{a.unlocked ? "已解锁" : "未解锁"}</small>
              </div>
            ))
          ) : (
            <p>这款游戏没有成就。</p>
          )}
        </Modal>
      )}
    </div>
  );
}

function Dashboard({
  connection: c,
  reload,
  publication,
}: {
  connection: Connection;
  reload: () => void;
  publication?: Publication;
}) {
  const [revoke, setRevoke] = useState(false);
  const { busy, run } = useAction();
  const { toast } = useApp();
  return (
    <section>
      <div className="backline">
        <Link className="quiet" href="/agents">
          <ArrowLeft size={17} />
          连接管理
        </Link>
        <button className="quiet" onClick={() => setRevoke(true)}>
          断开连接
        </button>
      </div>
      <div className="between steam-heading">
        <h1>我的游戏库</h1>
        <Link href="/steam/create" className="pill warm">
          {publication?.active ? "编辑展柜" : "制作我的展柜"}
        </Link>
      </div>
      <div className="sync-steam">
        <span>
          {c.demo ? "Steam 示例" : "Steam"} ·{" "}
          {c.updated_at.startsWith("0001")
            ? "尚未同步"
            : new Date(c.updated_at).toLocaleString("zh-CN") + " 更新"}
        </span>
        <button
          className="quiet"
          disabled={busy}
          onClick={() =>
            run(async () => {
              await api("/api/steam/refresh", {});
              reload();
              toast("已刷新游戏库");
            })
          }
        >
          <RefreshCw size={15} />
          刷新
        </button>
        {publication?.active && (
          <Link className="tlink" href={"/p/" + publication.id}>
            查看公开展柜 <ArrowRight size={15} />
          </Link>
        )}
      </div>
      {c.library !== "available" && (
        <p className="banner">完整游戏库暂不可用，当前只列出已同步的记录。</p>
      )}
      <LibraryList connection={c} />
      {revoke && (
        <Modal
          title={"断开" + (c.demo ? "示例库" : " Steam") + "连接？"}
          onClose={() => setRevoke(false)}
        >
          <p>
            断开后会删除私有游戏库快照和展柜草稿，AI
            对本次连接的授权也会失效。已发布的展柜仍然公开，需要单独撤回。
          </p>
          <button
            className="pill soft red wide"
            disabled={busy}
            onClick={() =>
              run(async () => {
                await api("/api/steam/revoke", { connection: c.id });
                setRevoke(false);
                reload();
                toast("已断开连接");
              })
            }
          >
            确认断开
          </button>
        </Modal>
      )}
    </section>
  );
}

function Compose({
  connection: c,
  draft,
  active,
}: {
  connection: Connection;
  draft: Draft;
  active: boolean;
}) {
  const params = useSearchParams();
  const router = useRouter();
  const { busy, run } = useAction();
  const { toast } = useApp();
  const names = new Map(c.games.map((g) => [g.app_id, g.name]));
  const game = Number(params.get("game"));
  const [fields, setFields] = useState<Draft>(() => {
    const ids = draft.app_ids.filter((id) => names.has(id));
    if (names.has(game) && !ids.includes(game) && ids.length < maximum)
      ids.push(game);
    return {
      ...draft,
      app_ids: ids,
      topic: !!draft.topic || params.get("topic") === "1",
    };
  });
  const selected = fields.app_ids;
  function patch(update: Partial<Draft>) {
    setFields((current) => ({ ...current, ...update }));
  }
  function toggle(id: number) {
    if (selected.includes(id))
      patch({ app_ids: selected.filter((n) => n !== id) });
    else if (selected.length < maximum) patch({ app_ids: [...selected, id] });
    else toast("最多选择 " + maximum + " 款游戏，请先取消一款。");
  }
  function save(preview: boolean) {
    run(async () => {
      const reviews = Object.fromEntries(
        selected.flatMap((id) => {
          const text = fields.reviews?.[id]?.trim();
          return text ? [[id, text]] : [];
        }),
      );
      const saved = await api<{ revision: string }>("/api/steam/draft", {
        ...fields,
        reviews,
      });
      patch({ revision: saved.revision });
      if (preview) router.push("/steam/preview");
      else toast("已保存为私密草稿");
    });
  }
  return (
    <section className="shelf-editor">
      <div className="backline">
        <Link className="quiet" href="/steam">
          <ArrowLeft size={17} />
          我的游戏库
        </Link>
        <span className="tag">
          <LockKeyhole size={15} />
          私人草稿
        </span>
      </div>
      <h1>布置游戏展柜</h1>
      <p>
        {c.demo ? "当前使用示例游戏库。" : ""}按勾选顺序排列，最多选择 {maximum}{" "}
        款游戏。
      </p>
      {!!game && !names.has(game) && (
        <p className="banner">
          当前游戏库里没有找到这款游戏，可以先选择其他游戏。
        </p>
      )}
      {!!game &&
        names.has(game) &&
        !draft.app_ids.includes(game) &&
        draft.app_ids.length === maximum &&
        !selected.includes(game) && (
          <p className="banner">
            展柜已满，请取消一款后再添加《{names.get(game)}》。
          </p>
        )}
      {draft.app_ids.some((id) => !names.has(id)) && (
        <p className="banner">
          部分已选游戏不在当前游戏库中，本次保存时将移除。
        </p>
      )}
      <fieldset disabled={busy}>
        <label className="field">
          展柜标题
          <input
            value={fields.title || ""}
            maxLength={200}
            placeholder="Steam 游戏展柜"
            onChange={(e) => patch({ title: e.target.value })}
          />
        </label>
        <LibraryList connection={c} selected={selected} onSelect={toggle} />
        {!!selected.length && (
          <details className="miniReviews">
            <summary>
              给每款游戏写短评 <small>选填 · {selected.length} 款</small>
            </summary>
            <div>
              {selected.map((id, i) => (
                <label className="field" key={id}>
                  {i + 1}. {names.get(id)}
                  <textarea
                    value={fields.reviews?.[id] || ""}
                    rows={2}
                    maxLength={180}
                    placeholder="写下最想记住的一刻"
                    onChange={(e) =>
                      patch({
                        reviews: { ...fields.reviews, [id]: e.target.value },
                      })
                    }
                  />
                </label>
              ))}
            </div>
          </details>
        )}
        <label className="field">
          推荐语
          <textarea
            rows={3}
            maxLength={1000}
            placeholder="想和大家说些什么？"
            value={fields.description || ""}
            onChange={(e) => patch({ description: e.target.value })}
          />
        </label>
        <label className="smallcheck">
          <input
            type="checkbox"
            checked={fields.show_playtime}
            onChange={(e) => patch({ show_playtime: e.target.checked })}
          />
          在展柜上公开游玩时长
        </label>
        <label className="smallcheck">
          <input
            type="checkbox"
            checked={!!fields.topic}
            onChange={(e) => patch({ topic: e.target.checked })}
          />
          参与本期「坐慢车去看海」
        </label>
        <div className="editActions">
          <small aria-live="polite">
            已选 {selected.length} / {maximum}
          </small>
          <button className="pill soft" onClick={() => save(false)}>
            保存草稿
          </button>
          <button
            className="pill accent"
            disabled={!selected.length}
            onClick={() => save(true)}
          >
            {active ? "预览更新" : "预览发布"}
          </button>
        </div>
      </fieldset>
    </section>
  );
}

function Preview({ data, reload }: { data: SteamState; reload: () => void }) {
  const { version, preview, publication } = data;
  const { busy, run } = useAction();
  const router = useRouter();
  if (!version || !preview?.games.length)
    return (
      <Empty title="还没有可展示的游戏">
        <Link className="pill accent" href="/steam/create">
          选择游戏
        </Link>
      </Empty>
    );
  const active = publication?.active;
  return (
    <section className="steam-preview article">
      <div className="backline">
        <Link href="/steam/create" className="quiet">
          <ArrowLeft size={17} />
          继续修改
        </Link>
        <button className="quiet" onClick={reload}>
          重新读取草稿
        </button>
      </div>
      <small>发布前预览</small>
      <h1>{preview.title}</h1>
      <p className="subtitle">{preview.description}</p>
      <section className="archiveGames">
        <Ribbon
          post={{
            demo: preview.demo,
            games: preview.games.map((g) => ({
              playtimeMinutes: g.playtime_minutes,
            })),
          }}
        />
        <div className="entries">
          {preview.games.map((g) => (
            <div className="entryGame" key={g.app_id}>
              <Art n={gameArt(g.app_id)} />
              <div>
                <div className="itemMeta">
                  <h2>{g.name}</h2>
                  {g.playtime_minutes != null && (
                    <span>{minutes(g.playtime_minutes)}</span>
                  )}
                </div>
                {g.review && <p>{g.review}</p>}
              </div>
            </div>
          ))}
        </div>
      </section>
      <div className="tags">
        {preview.topic && <span className="topiclink"># 坐慢车去看海</span>}
      </div>
      <p className="banner">
        {active
          ? "确认后会更新已有公开展柜，链接保持不变。"
          : "确认后所有人都能看到这份展柜。"}
        {preview.games.some((g) => g.playtime_minutes != null)
          ? "将公开上方列出的游玩时长。"
          : "游玩时长不会公开。"}
      </p>
      <div className="editActions">
        <Link className="pill soft" href="/steam/create">
          继续修改
        </Link>
        <button
          className="pill accent"
          disabled={busy}
          onClick={() =>
            run(async () => {
              const { id } = await api<{ id: string }>("/api/steam/publish", {
                version,
                publicationVersion: publication?.version ?? 0,
                confirm: true,
              });
              router.replace("/p/" + id);
            })
          }
        >
          {active ? "确认更新公开版" : "确认发布"}
        </button>
      </div>
    </section>
  );
}

function SteamView({ mode }: { mode: string }) {
  const result = useData<SteamState>("/api/steam");
  const { data, reload } = result;
  if (!data) return <Loading {...result} />;
  if (!data.connection)
    return <Connect configured={data.configured} reload={reload} />;
  if (mode === "preview") return <Preview data={data} reload={reload} />;
  if (mode === "create" && data.draft)
    return (
      <Compose
        connection={data.connection}
        draft={data.draft}
        active={!!data.publication?.active}
      />
    );
  return (
    <Dashboard
      connection={data.connection}
      reload={reload}
      publication={data.publication}
    />
  );
}

export default function Steam({ path }: { path: string[] }) {
  const mode = path[1] || "";
  return (
    <div className="thin steam-space">
      <SteamView mode={mode} key={mode} />
    </div>
  );
}
