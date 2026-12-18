"use client";
import { useEffect, useRef, useState, type FormEvent } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { ArrowLeft, Check, ImagePlus, LockKeyhole, X } from "lucide-react";
import { api, RequestError, useApp } from "@/lib/client";
import {
  draftKey,
  pendingPhotos,
  rememberPhotos,
  type Note,
  type NoteKind,
  type TextDraft,
} from "@/lib/notes";
import { labels } from "./public/Shared";
import { NoteContent } from "./NoteContent";

type Upload = { file: File; url: string };
function firstLineTitle(body: string) {
  const start = body.trimStart();
  if (!start) return "";
  const line = start
    .split(/[\r\n]/, 1)[0]
    .trimEnd()
    .replace(/^#{1,6}\s+/, "");
  // Keep Markdown destinations and hidden comments out of title previews.
  if (/[<\[\x60]/.test(line) || !line) return "未命名笔记";
  const head = Array.from(line.slice(0, 80));
  return head.length > 36 ? head.slice(0, 36).join("") + "…" : line;
}

function recover(key: string, initial: TextDraft) {
  try {
    const value = JSON.parse(sessionStorage.getItem(key) ?? "null");
    if (
      value &&
      Object.keys(initial).every((k) => typeof value[k] === "string") &&
      JSON.stringify(value) !== JSON.stringify(initial)
    )
      return value as TextDraft;
  } catch {}
  return null;
}
export default function Editor({
  note,
  kind,
  topic = false,
}: {
  note?: Note;
  kind: NoteKind;
  topic?: boolean;
}) {
  const { user, toast } = useApp();
  const router = useRouter();
  const key = draftKey(user!.username, kind, note?.id);
  const initial = {
    title: note?.title ?? "",
    description: note?.description ?? "",
    body: note?.body ?? "",
    message: "",
    revision: note?.revision ?? "",
  };
  const [pending] = useState(() => pendingPhotos(key, initial.revision));
  const [recovered, offer] = useState(
    () => recover(key, initial) ?? (pending ? initial : null),
  );
  const [text, edit] = useState(initial);
  const [remove, hide] = useState<string[]>([]);
  const [uploads, setUploads] = useState<Upload[]>([]);
  const urls = useRef(new Set<string>());
  const [error, fail] = useState("");
  const [busy, setBusy] = useState(false);
  const [conflict, stale] = useState(false);
  const [stored, cache] = useState(true);
  const [preview, show] = useState(false);
  const [dirty, touch] = useState(false);
  const saved = useRef(false);
  const images = note?.attachments.filter((img) => !remove.includes(img)) ?? [];
  const changed = dirty || remove.length > 0 || uploads.length > 0;
  const back = note ? "/notes/" + note.id : "/create";
  const quick = !note && kind === "note";
  const title = text.title.trim() || (quick ? firstLineTitle(text.body) : "");
  function dropCache() {
    rememberPhotos(null);
    try {
      sessionStorage.removeItem(key);
    } catch {}
  }
  function accept() {
    if (!recovered) return;
    if (pending) {
      hide(pending.remove);
      setUploads(pending.files.map(upload));
    }
    update(recovered);
  }
  function update(next: TextDraft) {
    edit(next);
    touch(true);
    offer(null);
    try {
      sessionStorage.setItem(key, JSON.stringify(next));
      cache(true);
    } catch {
      cache(false);
    }
  }
  useEffect(() => {
    const all = urls.current;
    return () => all.forEach((url) => URL.revokeObjectURL(url));
  }, []);
  useEffect(() => {
    if (saved.current || recovered) return;
    if (uploads.length || remove.length)
      rememberPhotos({
        key,
        files: uploads.map((u) => u.file),
        remove,
        revision: initial.revision,
      });
    else if (pendingPhotos(key, initial.revision)) rememberPhotos(null);
  }, [key, uploads, remove, initial.revision, recovered]);
  useEffect(() => {
    if (!changed) return;
    function leave(e: BeforeUnloadEvent) {
      if (!saved.current) e.preventDefault();
    }
    function traverse(e: NavigateEvent) {
      if (
        !saved.current &&
        e.navigationType === "traverse" &&
        e.cancelable &&
        e.destination.sameDocument &&
        !window.confirm("还没保存私稿，确定返回？")
      )
        e.preventDefault();
    }
    function navigate(e: MouseEvent) {
      const link = (e.target as Element)?.closest("a[href]");
      if (
        !link ||
        link.getAttribute("href")?.startsWith("#") ||
        e.ctrlKey ||
        e.metaKey ||
        saved.current
      )
        return;
      if (
        !window.confirm(
          "还没保存到私稿。刷新或关闭页面后未保存的图片会丢失，确定离开？",
        )
      ) {
        e.preventDefault();
        e.stopPropagation();
      }
    }
    window.navigation?.addEventListener("navigate", traverse);
    window.addEventListener("beforeunload", leave);
    document.addEventListener("click", navigate, true);
    return () => {
      window.navigation?.removeEventListener("navigate", traverse);
      window.removeEventListener("beforeunload", leave);
      document.removeEventListener("click", navigate, true);
    };
  }, [changed]);
  function upload(file: File) {
    const url = URL.createObjectURL(file);
    urls.current.add(url);
    return { file, url };
  }
  function attach(files: FileList | null) {
    if (!files) return;
    if (images.length + uploads.length + files.length > 8) {
      fail("每篇最多 8 张照片。");
      return;
    }
    if (
      Array.from(files).some(
        (f) =>
          f.size > 8 * 1024 * 1024 ||
          !["image/png", "image/jpeg", "image/gif"].includes(f.type),
      )
    ) {
      fail("请选择 8 MB 以内的 PNG、JPEG 或 GIF。");
      return;
    }
    const batch = Array.from(files, upload);
    setUploads((u) => [...u, ...batch]);
    fail("");
  }
  async function save(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy || recovered || !title) return;
    const action = (e.nativeEvent as SubmitEvent).submitter?.getAttribute(
      "value",
    );
    const copy = action === "copy";
    const form = new FormData();
    for (const [k, v] of Object.entries(text))
      if (k !== "revision" || !copy) form.set(k, v);
    form.set("title", title);
    form.set("kind", kind);
    if (note && !copy) form.set("id", note.id);
    for (const img of remove) form.append("remove", img);
    for (const u of uploads) form.append("images", u.file);
    setBusy(true);
    fail("");
    try {
      const result = await api<{ id: string }>("/api/notes/save", form);
      saved.current = true;
      dropCache();
      touch(false);
      toast("已保存到私稿");
      router.replace(
        action === "preview"
          ? "/publish/" + result.id + (topic ? "?topic=1" : "")
          : "/notes/" + result.id,
      );
    } catch (e) {
      if (e instanceof RequestError && e.status === 409) stale(true);
      fail((e as Error).message);
      setBusy(false);
    }
  }
  const titleInput = (
    <label className="field">
      标题
      <input
        value={text.title}
        maxLength={200}
        required={!quick}
        placeholder={
          quick
            ? "选填，留空会用正文开头"
            : kind === "interactive"
              ? "今晚玩什么？"
              : "给它起个名字"
        }
        onChange={(e) => update({ ...text, title: e.target.value })}
      />
    </label>
  );
  const descriptionInput = (
    <label className="field">
      简介 <small>选填，展示在发现页</small>
      <input
        maxLength={300}
        value={text.description}
        onChange={(e) => update({ ...text, description: e.target.value })}
      />
    </label>
  );
  const versionInput = (
    <label className="field versionMessage">
      版本说明 <small>选填，仅自己可见</small>
      <input
        maxLength={200}
        value={text.message}
        placeholder="这次改了什么？"
        onChange={(e) => update({ ...text, message: e.target.value })}
      />
    </label>
  );
  return (
    <form className="thin editor privateEditor" onSubmit={save}>
      <div className="between">
        <Link href={back} className="quiet">
          <ArrowLeft size={17} />
          返回
        </Link>
        <span className="tag">
          <LockKeyhole size={15} />
          仅自己可见
        </span>
      </div>
      <div className="between pageHeading">
        <h1>
          {note ? "编辑" : "新建"}
          {labels[kind]}
        </h1>
        <button type="button" className="quiet" onClick={() => show(!preview)}>
          {preview ? "返回编辑" : "预览排版"}
        </button>
      </div>
      {recovered && (
        <div className="draftRecovery">
          <b>这个标签页里有未保存的文字。</b>
          <p>{recovered.title || recovered.body.slice(0, 48)}</p>
          {recovered.revision !== initial.revision && (
            <p>原稿已有新版本，恢复后请先对照，旧稿不能覆盖新版。</p>
          )}
          <button type="button" className="pill soft" onClick={accept}>
            {pending ? "恢复文字和照片选择" : "恢复文字"}
          </button>
          <button
            type="button"
            className="quiet"
            onClick={() => {
              dropCache();
              offer(null);
            }}
          >
            放弃这份缓存
          </button>
        </div>
      )}
      <fieldset disabled={busy || !!recovered}>
        <div hidden={preview}>
          {!quick && (
            <>
              {titleInput}
              {descriptionInput}
            </>
          )}
          <label className="field">
            {kind === "interactive"
              ? "抽签选项，每行一个游戏名"
              : kind === "audio"
                ? "谱曲文字，读者可以播放生成的旋律"
                : "正文"}
            <textarea
              value={text.body}
              rows={kind === "album" ? 4 : 10}
              required={["interactive", "audio"].includes(kind)}
              placeholder={
                kind === "interactive"
                  ? "日落铁路 · 17分钟 · 放松\n磁带宇宙 · 35分钟 · 冒险"
                  : kind === "audio"
                    ? "写几行文字，然后点预览排版试听"
                    : "写点什么吧，支持 Markdown"
              }
              onChange={(e) => update({ ...text, body: e.target.value })}
            />
          </label>
          {quick && titleInput}
          {kind === "interactive" && (
            <aside className="pickerGuide">
              <p>
                可以在游戏名后加上建议时长和心情，供读者筛选。比如「日落铁路 ·
                17分钟 · 放松」。心情可选放松或冒险。
              </p>
              {!text.body && (
                <button
                  type="button"
                  className="quiet"
                  onClick={() =>
                    update({
                      ...text,
                      body: "日落铁路 · 17分钟 · 放松\n苔藓邮局 · 9分钟 · 放松\n磁带宇宙 · 35分钟 · 冒险\n浪尖上的家 · 38分钟 · 冒险",
                    })
                  }
                >
                  填入四款示例游戏
                </button>
              )}
            </aside>
          )}
        </div>
        {preview && (
          <article className="proof">
            <h2>{title || "还没有标题"}</h2>
            <NoteContent
              note={{
                ...text,
                kind,
                credit: note?.credit ?? "",
                attachments: images,
              }}
            />
          </article>
        )}
        <div className="draftPhotos">
          {!preview &&
            note?.attachments.map((img, i) => (
              <button
                type="button"
                key={img}
                className={remove.includes(img) ? "excluded" : ""}
                onClick={() =>
                  hide(
                    remove.includes(img)
                      ? remove.filter((a) => a !== img)
                      : [...remove, img],
                  )
                }
                aria-label={
                  (remove.includes(img) ? "恢复" : "移除") + "照片 " + (i + 1)
                }
              >
                <img alt="" src={"/media/" + img} />
                <span>{remove.includes(img) ? <Check /> : <X />}</span>
              </button>
            ))}
          {uploads.map((u) => (
            <button
              type="button"
              key={u.url}
              disabled={preview}
              onClick={() => {
                setUploads(uploads.filter((v) => v !== u));
                urls.current.delete(u.url);
                URL.revokeObjectURL(u.url);
              }}
              aria-label={"移除 " + u.file.name}
            >
              <img src={u.url} alt={u.file.name} />
              {!preview && (
                <span>
                  <X />
                </span>
              )}
            </button>
          ))}
        </div>
        <div hidden={preview}>
          <label className="pill soft addPhoto">
            <ImagePlus size={19} />
            添加照片 · {images.length + uploads.length}/8
            <input
              className="visuallyHidden"
              type="file"
              multiple
              accept="image/png,image/jpeg,image/gif"
              onChange={(e) => {
                attach(e.target.files);
                e.target.value = "";
              }}
            />
          </label>
          <small>每张不超过 8 MB。保存后可单独选择要公开的照片。</small>
          {quick ? (
            <>
              <details className="noteOptions">
                <summary>简介和版本说明（选填）</summary>
                {descriptionInput}
                {versionInput}
              </details>
            </>
          ) : (
            versionInput
          )}
        </div>
      </fieldset>
      {conflict && note && (
        <div className="draftRecovery">
          <Link className="quiet" target="_blank" href={"/notes/" + note.id}>
            在新标签页对照最新版本
          </Link>
          {!note.credit && kind !== "album" && (
            <button
              className="pill soft"
              type="submit"
              value="copy"
              disabled={busy}
            >
              文字另存为新稿（不含原图）
            </button>
          )}
        </div>
      )}
      <div className="saveFooter">
        {error && <p role="alert">{error}</p>}
        {dirty && (
          <small>
            {stored
              ? "文字暂存于此标签页，照片还需保存。"
              : "文字缓存不可用，请先保存。"}
          </small>
        )}
        <div className="editActions">
          <button
            type="submit"
            value="draft"
            className="pill accent"
            disabled={busy || !!recovered || !title}
          >
            {busy ? "保存中…" : "保存私稿"}
          </button>
          <button
            type="submit"
            value="preview"
            className="pill soft"
            disabled={busy || !!recovered || !title}
          >
            保存并预览发布
          </button>
        </div>
      </div>
    </form>
  );
}
