import Link from "next/link";
import { useState } from "react";
import {
  Check,
  Eye,
  Gamepad2,
  Share2,
  Smartphone,
  Monitor,
} from "lucide-react";
import { AccountName, Avatar } from "@/components/Avatar";
import { api, useApp, useData } from "@/lib/client";
import type {
  Profile,
  ProfileEditor,
  ProfileUpdate,
  Settings,
  Theme,
} from "@/lib/community";
import { Art, Back, Loading, Modal, useAction, useBrowse } from "./Shared";
import { Custom } from "./Profiles";

const themes: [Theme, string][] = [
  ["sea", "晴蓝海岸"],
  ["night", "午夜列车"],
  ["print", "私人影集"],
  ["tools", "周末工坊"],
];
const orders: [Settings["worldOrder"], string][] = [
  ["recent", "最新发布"],
  ["writing", "笔记优先"],
  ["games", "展柜优先"],
];

function settings({
  displayName,
  bio,
  worldIntro,
  worldTheme,
  worldOrder,
}: Settings): Settings {
  return { displayName, bio, worldIntro, worldTheme, worldOrder };
}
function Editor({ data, reload }: { data: ProfileEditor; reload: () => void }) {
  const { profile: p, draft, choices } = data;
  const { params } = useBrowse();
  const [fields, setFields] = useState(() => settings(p));
  const [phone, setPhone] = useState(false);
  const [manual, setManual] = useState(data.picks !== null);
  const [picks, setPicks] = useState(
    data.picks ?? choices.map((post) => post.id),
  );
  const [dialog, setDialog] = useState<"preview" | "share" | "save" | null>(
    params.has("share") ? "share" : null,
  );
  const { toast, refresh } = useApp();
  const { run, busy } = useAction();
  const changed =
    JSON.stringify(fields) !== JSON.stringify(settings(p)) ||
    JSON.stringify(manual ? picks : null) !== JSON.stringify(data.picks);
  const shareURL = "/world/" + p.username;
  const absolute =
    typeof window === "undefined" ? shareURL : location.origin + shareURL;
  const pickMap = new Map(choices.map((post) => [post.id, post]));
  const sorted = manual
    ? picks.flatMap((id) => pickMap.get(id) ?? [])
    : choices.toSorted((a, b) => {
        if (
          fields.worldOrder !== "recent" &&
          (a.kind === "showcase") !== (b.kind === "showcase")
        )
          return (
            (a.kind === "showcase" ? 1 : -1) *
            (fields.worldOrder === "writing" ? 1 : -1)
          );
        return (
          Date.parse(b.publishedAt) - Date.parse(a.publishedAt) ||
          a.id.localeCompare(b.id)
        );
      });
  const preview: Profile = {
    ...p,
    ...fields,
    posts: { items: sorted, more: false },
  };
  function change(patch: Partial<Settings>) {
    setFields({ ...fields, ...patch });
  }
  function save() {
    run(async () => {
      const body: ProfileUpdate = {
        ...fields,
        picks: manual ? picks : null,
        revision: p.revision,
        confirm: true,
      };
      await api("/api/profile", body);
      toast(p.worldEnabled ? "主页和名片已更新" : "主页已保存");
      setDialog(null);
      reload();
      await refresh();
    });
  }
  function share() {
    run(async () => {
      await api("/api/profile/share", {
        revision: p.revision,
        enabled: !p.worldEnabled,
        confirm: true,
      });
      toast(p.worldEnabled ? "已停止分享名片" : "名片链接已启用");
      if (p.worldEnabled) {
        setDialog(null);
        history.replaceState(null, "", "/profile");
      } else history.replaceState(null, "", "/profile?share=1");
      reload();
    });
  }
  function close() {
    setDialog(null);
    history.replaceState(null, "", "/profile");
  }
  return (
    <section className="thin editor dresser">
      <div className="backline">
        <Back fallback={"/u/" + p.username} />
        <button className="quiet" onClick={() => setDialog("share")}>
          <Share2 size={17} />
          管理分享
        </button>
      </div>
      <h1>编辑主页</h1>
      <p>
        外观会同时用于社区主页和站外名片。
        <Link href={"/u/" + p.username} className="tlink">
          查看当前主页
        </Link>
      </p>
      {draft && (
        <div className="banner between">
          你的 AI 准备了一份主页草稿。
          <button
            className="pill soft"
            onClick={() => setFields(settings(draft))}
          >
            填入草稿
          </button>
        </div>
      )}
      <form
        onSubmit={(e) => {
          e.preventDefault();
          setDialog("save");
        }}
      >
        <div className="lookRows">
          {themes.map(([theme, name], i) => (
            <button
              type="button"
              key={theme}
              className="lookChoice"
              aria-pressed={
                fields.worldTheme === theme ||
                (i === 0 && ["fern", "peach"].includes(fields.worldTheme))
              }
              onClick={() => change({ worldTheme: theme })}
            >
              <span className={"look look" + i}>
                {theme === "print" ? (
                  <Art n={6} />
                ) : theme === "tools" ? (
                  <Gamepad2 size={34} />
                ) : null}
              </span>
              <b>{name}</b>
              {fields.worldTheme === theme && (
                <Check className="ic" size={17} />
              )}
            </button>
          ))}
        </div>
        <label className="field">
          显示名称
          <input
            value={fields.displayName}
            maxLength={60}
            required
            onChange={(e) => change({ displayName: e.target.value })}
          />
        </label>
        <label className="field">
          个人简介
          <textarea
            rows={2}
            value={fields.bio}
            maxLength={400}
            placeholder="介绍一下你自己"
            onChange={(e) => change({ bio: e.target.value })}
          />
        </label>
        <h2 className="sectitle">站外名片</h2>
        <label className="field">
          名片介绍
          <textarea
            rows={3}
            value={fields.worldIntro}
            maxLength={1200}
            placeholder="留空时使用个人简介"
            onChange={(e) => change({ worldIntro: e.target.value })}
          />
        </label>
        <button
          className="toggle"
          type="button"
          role="switch"
          aria-checked={manual}
          onClick={() => setManual(!manual)}
        >
          <span className="who">
            <b>自己挑选作品</b>
            <small>
              {manual
                ? "点选顺序就是展示顺序，全部取消可留空"
                : "自动收录现在和以后发布的原创作品"}
            </small>
          </span>
          <span className="switch" />
        </button>
        {manual ? (
          choices.length ? (
            choices.map((post) => {
              const rank = picks.indexOf(post.id);
              return (
                <button
                  className="choice"
                  key={post.id}
                  type="button"
                  aria-pressed={rank >= 0}
                  onClick={() =>
                    setPicks(
                      rank >= 0
                        ? picks.filter((id) => id !== post.id)
                        : [...picks, post.id],
                    )
                  }
                >
                  <span className="rank">{rank >= 0 ? rank + 1 : "+"}</span>
                  {post.title}
                </button>
              );
            })
          ) : (
            <p>还没有公开的原创作品。</p>
          )
        ) : (
          <div className="filters">
            {orders.map(([order, name]) => (
              <button
                key={order}
                type="button"
                className={
                  "chip" + (fields.worldOrder === order ? " selected" : "")
                }
                aria-pressed={fields.worldOrder === order}
                onClick={() => change({ worldOrder: order })}
              >
                {name}
              </button>
            ))}
          </div>
        )}
        <p className="banner">
          {p.worldEnabled
            ? "保存时会同时更新正在分享的站外名片。"
            : "链接尚未开启，保存后可在管理分享里启用。"}
        </p>
        <div className="editActions">
          <button
            type="button"
            className="pill soft"
            onClick={() => setDialog("preview")}
          >
            <Eye size={16} />
            预览名片
          </button>
          <button
            className="pill accent"
            disabled={!fields.displayName.trim() || busy}
          >
            保存主页
          </button>
        </div>
      </form>
      {dialog === "preview" && (
        <Modal title="预览名片" className="largePreview" onClose={close}>
          <div className="preview-width" role="group" aria-label="预览宽度">
            <button
              className="pill"
              aria-pressed={!phone}
              onClick={() => setPhone(false)}
            >
              <Monitor size={17} />
              电脑预览
            </button>
            <button
              className="pill"
              aria-pressed={phone}
              onClick={() => setPhone(true)}
            >
              <Smartphone size={17} />
              手机预览
            </button>
          </div>
          <div className={"pocketMock" + (phone ? " phone-preview" : "")}>
            <Custom world profile={preview} reload={reload} />
          </div>
          <button className="pill soft wide" onClick={close}>
            继续编辑
          </button>
        </Modal>
      )}
      {dialog === "save" && (
        <Modal title="确认保存主页" onClose={close}>
          <p>
            访客将看到你的显示名称、个人简介和所选外观。
            {p.worldEnabled
              ? "名片链接也会立即更新，展示这次保存的名片介绍和作品。"
              : "站外名片链接会保持关闭。"}
          </p>
          <button className="pill accent wide" onClick={save} disabled={busy}>
            确认保存
          </button>
        </Modal>
      )}
      {dialog === "share" && (
        <Modal title="分享名片" onClose={close}>
          <div className="shareFace">
            <Avatar {...p} />
            <div>
              <h3>
                <AccountName account={p} />
              </h3>
              <small>
                {data.picks?.length ?? choices.length} 件公开作品 ·{" "}
                {data.picks ? "手动选择" : "自动更新"}
              </small>
            </div>
          </div>
          <p>
            {p.worldEnabled
              ? "拿到链接的人可以查看名片。停止分享只会停用名片链接，站内主页和公开作品会保留。"
              : "确认后，拿到链接的人可以看到已保存的名片介绍和入选作品。"}
          </p>
          {changed && (
            <p className="banner">
              当前有未保存的修改。请先保存或放弃修改再管理分享。
            </p>
          )}
          {p.worldEnabled && (
            <>
              <div className="fakeURL">{absolute}</div>
              <button
                className="pill accent wide"
                onClick={async () => {
                  try {
                    await navigator.clipboard.writeText(absolute);
                    toast("已复制名片链接");
                  } catch {
                    toast("请选中链接复制");
                  }
                }}
              >
                复制名片链接
              </button>
            </>
          )}
          <Link className="pill soft wide" href={shareURL}>
            查看已保存的名片
          </Link>
          <button
            className={p.worldEnabled ? "plain wide red" : "pill accent wide"}
            onClick={share}
            disabled={busy || changed}
          >
            {p.worldEnabled ? "停止分享" : "确认分享名片"}
          </button>
        </Modal>
      )}
    </section>
  );
}

export default function Dress() {
  const result = useData<ProfileEditor>("/api/profile");
  if (!result.data) return <Loading {...result} />;
  return (
    <Editor
      key={result.data.profile.revision}
      data={result.data}
      reload={result.reload}
    />
  );
}
