"use client";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useEffect, useState } from "react";
import {
  LockKeyhole,
  Gamepad2,
  PenLine,
  Images,
  Sparkles,
  AudioLines,
  Dices,
  History,
  Globe2,
  ArrowLeft,
  ChevronRight,
  RotateCcw,
} from "lucide-react";
import { api, useApp, useData } from "@/lib/client";
import {
  status,
  rememberNote,
  type Note,
  type NoteKind,
  type Version,
} from "@/lib/notes";
import { Empty, labels, Loading, Modal, stamp } from "./public/Shared";
import Library from "./Library";
import Editor from "./Editor";
import { NoteContent, Photos } from "./NoteContent";

const choices = [
  ["note", "写一篇笔记", "留住今天想记下来的事", PenLine],
  ["album", "整理相册", "选几张照片，写一段故事", Images],
  ["showcase", "布置游戏展柜", "从 Steam 游戏库里挑选作品", Gamepad2],
  ["audio", "做一段声音", "让文字变成一小段旋律", AudioLines],
  ["interactive", "做个游戏抽签器", "列出几个选择，让读者来抽签", Dices],
  ["ai", "让我的 AI 起草", "连接自己的 AI，保存到私稿", Sparkles],
] as const;
function Create() {
  const params = useSearchParams();
  const type = params.get("type");
  const topic = params.get("topic") === "1";
  if (type && ["note", "album", "audio", "interactive"].includes(type))
    return <Editor key={type} kind={type as NoteKind} topic={topic} />;
  return (
    <section className="thin composeMenu">
      <BackLink />
      <h1>想做点什么？</h1>
      <p>先存为私稿。准备好了，再决定分享哪些内容。</p>
      {choices.map(([id, label, description, Icon]) => (
        <Link
          key={id}
          href={
            id === "ai"
              ? "/agents"
              : id === "showcase"
                ? "/steam/create" + (topic ? "?topic=1" : "")
                : "/create?type=" + id + (topic ? "&topic=1" : "")
          }
        >
          <span className="tinybox">
            <Icon size={21} />
          </span>
          <span className="who">
            <b>{label}</b>
            <small>{description}</small>
          </span>
          <ChevronRight size={18} />
        </Link>
      ))}
    </section>
  );
}
function BackLink({ id }: { id?: string }) {
  return (
    <Link href={id ? "/notes/" + id : "/mine"} className="quiet">
      <ArrowLeft size={17} />
      {id ? "返回笔记" : "我的内容"}
    </Link>
  );
}
function PrivateReader({ note }: { note: Note }) {
  const { prefs } = useApp();
  const dest = "/notes/" + note.id;
  return (
    <article
      className={"thin article ownerView" + (prefs.large ? " larger" : "")}
    >
      <div className="between">
        <BackLink />
        <Link href={dest + "/history"} className="quiet">
          <History size={17} />
          版本历史
        </Link>
      </div>
      <div className="ownerMeta">
        <LockKeyhole size={15} />
        {status(note)} · {stamp(note.updatedAt)} · {labels[note.kind]}
      </div>
      <h1>{note.title}</h1>
      <NoteContent note={note} />
      <div className="ownerBar">
        {note.publication.active && (
          <Link className="quiet" href={"/p/" + note.publication.id}>
            查看公开版
          </Link>
        )}
        <Link className="pill soft" href={dest + "/edit"}>
          <PenLine size={16} />
          编辑
        </Link>
        <Link className="pill warm" href={"/publish/" + note.id}>
          {note.publication.active ? "管理发布" : "预览发布"}
        </Link>
      </div>
    </article>
  );
}
function Versions({ note }: { note: Note }) {
  const router = useRouter();
  const { toast } = useApp();
  const url = "/api/notes/" + note.id;
  const list = useData<{ items: Version[] }>(url + "/history");
  const [rev, view] = useState("");
  const detail = useData<Note>(rev ? url + "?revision=" + rev : null);
  const [confirm, ask] = useState(false);
  const [error, fail] = useState("");
  const [busy, setBusy] = useState(false);
  const target = detail.data ?? note;
  async function restore() {
    setBusy(true);
    try {
      await api(url + "/restore", {
        revision: target.revision,
        expected: note.revision,
      });
      toast("已恢复为新版本，公开版保持不变。");
      router.replace("/notes/" + note.id);
    } catch (e) {
      fail((e as Error).message);
      ask(false);
      setBusy(false);
    }
  }
  return (
    <section className="container versions">
      <BackLink id={note.id} />
      <h1>版本历史</h1>
      <div className="versionGrid">
        <aside>
          {list.data ? (
            list.data.items.map((v, index) => (
              <button
                key={v.revision}
                aria-pressed={(rev || note.revision) === v.revision}
                onClick={() => {
                  view(v.revision);
                  fail("");
                }}
              >
                <small>
                  {new Date(v.updatedAt).toLocaleString("zh-CN")}{" "}
                  {v.revision === note.revision ? " · 当前版本" : ""}
                </small>
                <b>
                  {v.message ||
                    "第 " + (list.data!.items.length - index) + " 版"}
                </b>
              </button>
            ))
          ) : (
            <Loading {...list} />
          )}
        </aside>
        {rev && !detail.data ? (
          <Loading {...detail} />
        ) : (
          <article className="article">
            <h2>{target.title}</h2>
            {target.revision !== note.revision && (
              <button className="pill accent" onClick={() => ask(true)}>
                <RotateCcw size={16} />
                恢复到此版本
              </button>
            )}
            {error && <p role="alert">{error}</p>}
            <NoteContent note={target} />
          </article>
        )}
      </div>
      {confirm && (
        <Modal title="恢复这次保存？" onClose={() => ask(false)}>
          <p>当前内容将保留在历史里。已发布的作品不会改变。</p>
          <button
            className="pill accent wide"
            disabled={busy}
            onClick={restore}
          >
            确认恢复
          </button>
        </Modal>
      )}
    </section>
  );
}
function Publish({ note }: { note: Note }) {
  const router = useRouter();
  const params = useSearchParams();
  const { toast } = useApp();
  const p = note.publication;
  const [reviewed, review] = useState(false);
  const hiddenMarkup = /<[!/?a-z]|\]\s*(?:\[|\()|^\s*\[[^\]]+\]:/im.test(
    note.body,
  );
  const [images, pick] = useState(() =>
    note.attachments.filter((a) => p.active && p.attachments.includes(a)),
  );
  const [topic, join] = useState(params.get("topic") === "1" || p.topic);
  const [repost, allowRepost] = useState(p.allowRepost);
  const [remix, allowRemix] = useState(p.allowRemix);
  const [withdraw, ask] = useState(false);
  const [error, fail] = useState("");
  const [busy, setBusy] = useState(false);
  const selected = note.attachments.filter((a) => images.includes(a));
  async function submit(remove: boolean) {
    if (busy || (!remove && hiddenMarkup && !reviewed)) return;
    setBusy(true);
    fail("");
    try {
      if (remove) {
        await api("/api/posts/" + p.id + "/unpublish", { version: p.version });
        toast("已撤回，私稿仍保留。");
        router.replace("/notes/" + note.id);
      } else {
        const result = await api<{ id: string }>(
          "/api/notes/" + note.id + "/publish",
          {
            revision: note.revision,
            version: p.version,
            attachments: selected,
            confirm: true,
            allowRepost: repost,
            allowRemix: remix,
            topic,
          },
        );
        toast("已发布到社区");
        router.replace("/p/" + result.id);
      }
    } catch (e) {
      fail((e as Error).message);
      setBusy(false);
      ask(false);
    }
  }
  return (
    <section className="thin publishPage">
      <div className="between">
        <BackLink id={note.id} />
        <Link className="quiet" href={"/notes/" + note.id + "/edit"}>
          继续编辑
        </Link>
      </div>
      <h1>发布预览</h1>
      {p.active && (
        <div className="between snapshotLine">
          <Link className="quiet" href={"/p/" + p.id}>
            查看当前公开版
          </Link>
          <button className="quiet caution" onClick={() => ask(true)}>
            撤回作品
          </button>
        </div>
      )}
      {note.attachments.length > 0 && (
        <>
          <h2>哪些图片可以公开？</h2>
          <p>
            只有打勾的图片会跟随正文发布。访客能拿到原图，包括可能附带的拍摄时间和位置。
          </p>
          <Photos
            images={note.attachments}
            picked={images}
            onPick={(img) =>
              pick(
                images.includes(img)
                  ? images.filter((i) => i !== img)
                  : [...images, img],
              )
            }
          />
        </>
      )}
      <article className="article proof">
        <small>作品预览</small>
        <h2>{note.title}</h2>
        <NoteContent note={{ ...note, attachments: selected }} publicPreview />
        {topic && <span className="quiet"># 坐慢车去看海</span>}
      </article>
      {!!note.body && (
        <details
          className="sourcePreview"
          open={hiddenMarkup || note.kind === "interactive"}
        >
          <summary>同时公开完整原文，包括注释、链接和图片地址</summary>
          <pre>{note.body}</pre>
        </details>
      )}
      {hiddenMarkup && (
        <label className="smallcheck">
          <input
            type="checkbox"
            checked={reviewed}
            onChange={(e) => review(e.target.checked)}
          />
          我已检查原文，确认公开排版中未显示的内容
        </label>
      )}
      <label className="smallcheck">
        <input
          type="checkbox"
          checked={topic}
          onChange={(e) => join(e.target.checked)}
        />
        参与话题「坐慢车去看海」
      </label>
      <label className="smallcheck">
        <input
          type="checkbox"
          checked={repost}
          onChange={(e) => allowRepost(e.target.checked)}
        />
        允许转载到对方的主页
      </label>
      <label className="smallcheck">
        <input
          type="checkbox"
          checked={remix}
          onChange={(e) => allowRemix(e.target.checked)}
        />
        允许二次创作，保留原作署名
      </label>
      <p>
        任何人都可以阅读和分享链接。撤回后原链接停止展示，已有的改编稿仍会保留。
      </p>
      {note.kind === "album" && !selected.length && (
        <p className="selectHelp">发布相册需要至少选一张照片。</p>
      )}
      {error && <p role="alert">{error}</p>}
      <button
        className="pill warm wide"
        disabled={
          busy ||
          (hiddenMarkup && !reviewed) ||
          (note.kind === "album" && !selected.length)
        }
        onClick={() => submit(false)}
      >
        <Globe2 size={17} />
        {p.active ? "确认更新公开版" : "确认发布"}
      </button>
      {withdraw && (
        <Modal title="撤回这篇作品？" onClose={() => ask(false)}>
          <p>
            原链接和作品图片将停止公开。私稿、版本历史与他人的改编稿会保留。
          </p>
          <button
            className="pill accent wide"
            disabled={busy}
            onClick={() => submit(true)}
          >
            确认撤回作品
          </button>
        </Modal>
      )}
    </section>
  );
}
function Owner({ id, action }: { id: string; action: string }) {
  const result = useData<Note>("/api/notes/" + id);
  const { user } = useApp();
  const owner = user?.username;
  useEffect(() => {
    if (owner && result.data) rememberNote(owner, id);
  }, [owner, id, result.data]);
  if (!result.data) return <Loading {...result} />;
  const note = result.data;
  if (action === "edit") return <Editor kind={note.kind} note={note} />;
  if (action === "history") return <Versions note={note} />;
  if (action === "publish") return <Publish note={note} />;
  return <PrivateReader note={note} />;
}
export default function Studio({ path }: { path: string[] }) {
  const [page, id, action] = path;
  if (page === "mine" || page === "album")
    return <Library album={page === "album"} />;
  if (page === "create") return <Create />;
  if (id && /^[a-f0-9]{32}$/.test(id))
    return (
      <Owner
        key={path.join("/")}
        id={id}
        action={page === "publish" ? "publish" : action || "read"}
      />
    );
  return (
    <Empty title="找不到这篇内容">
      <BackLink />
    </Empty>
  );
}
