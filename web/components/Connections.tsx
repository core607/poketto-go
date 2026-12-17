"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import {
  Check,
  ChevronRight,
  Copy,
  Gamepad2,
  KeyRound,
  LockKeyhole,
  Plus,
  Sparkles,
} from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import { api, RequestError, useApp, useData } from "@/lib/client";
import { Loading, Modal, stamp } from "./public/Shared";

const scopes = {
  read: ["读取我的笔记", "可查看私密笔记的标题和正文"],
  write: ["新建和编辑笔记", "需先允许读取笔记，保存会写入私人版本"],
  media: ["读取笔记图片", "需先允许读取笔记，可查看当前版本的原图和图片元数据"],
  profile: ["起草个人主页", "提出主页和名片设计，由你审核并保存"],
  steam: ["读取游戏库", "仅限当前连接的游戏、时长和成就"],
  draft: ["起草游戏展柜", "需先允许读取游戏库"],
} as const;
type Scope = keyof typeof scopes;
type Grants = Record<Scope, boolean>;
type Agent = Grants & {
  oauth: boolean;
  revision: number;
  id: string;
  name: string;
  expires: string;
  stale: boolean;
  needsReview: boolean;
};
type Policy = {
  origin: string;
  link: string;
  demo: boolean;
  workspace: boolean;
  sbSave: boolean;
};
type Settings = Policy & { keys: Agent[] };
type Consent = Policy & {
  requested: Scope[];
  name: string;
  redirectURI: string;
};
function grantPayload(settings: Policy, grants?: Grants) {
  return {
    workspacePolicy: settings.workspace ? "key-v1" : undefined,
    link: grants?.steam ? settings.link : "",
    ...grants,
  };
}
type Action = { type: "issue" } | { type: "update" | "revoke"; key: Agent };
const scopeNames = Object.keys(scopes) as Scope[];
const prompts = [
  [
    "/profile",
    "查看主页草稿",
    "起草个人主页",
    "用海边小站的意象，帮我设计一份个人主页和分享名片，先留给我预览。",
  ],
  [
    "/steam/create",
    "查看展柜草稿",
    "读取游戏库、起草游戏展柜",
    "挑三款我最近玩过的游戏，帮我布置一个展柜，隐藏游玩时长。",
  ],
  [
    "/mine",
    "查看我的笔记",
    "读取、新建和编辑笔记",
    "把我最近三篇笔记里的小事整理成一篇周记，另存为一篇新笔记。",
  ],
];

function CopyButton({ text, label }: { text: string; label: string }) {
  const [result, setResult] = useState("");
  useEffect(() => {
    if (!result) return;
    const timer = window.setTimeout(() => setResult(""), 2400);
    return () => window.clearTimeout(timer);
  }, [result]);
  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setResult("已复制");
    } catch {
      setResult("请手动复制");
    }
  }
  return (
    <button type="button" className="quiet" aria-live="polite" onClick={copy}>
      {result === "已复制" ? <Check size={16} /> : <Copy size={16} />}
      {result || label}
    </button>
  );
}

function Endpoint({ origin }: { origin: string }) {
  const url = origin + "/mcp";
  return (
    <div className="agent-endpoint">
      <div className="agent-value">
        <code>{url}</code>
        <CopyButton text={url} label="复制地址" />
      </div>
      <small>
        {origin.startsWith("https://")
          ? "远程地址。请确认客户端可以通过 HTTPS 访问这个站点。"
          : "本机地址。只能在运行 Poketto 的电脑上连接，云端客户端无法访问。"}
      </small>
    </div>
  );
}

function Permissions({
  agent,
  consent,
  settings,
  onSave,
  busy,
}: {
  agent?: Agent;
  consent?: { requested: Scope[]; deny: () => void };
  settings: Policy;
  busy: boolean;
  onSave: (name: string, grants: Grants) => void;
}) {
  const [name, setName] = useState(agent?.name ?? "");
  const [grants, setGrants] = useState<Grants>(() => ({
    read: !!agent?.read,
    write: !!agent?.write,
    media: !!agent?.media,
    profile: !!agent?.profile,
    steam: !!agent?.steam,
    draft: !!agent?.draft,
  }));
  function toggle(scope: Scope) {
    const next = { ...grants, [scope]: !grants[scope] };
    if (!next.read) next.write = next.media = false;
    if (!next.steam) next.draft = false;
    setGrants(next);
  }
  const valid = (consent || name.trim()) && Object.values(grants).some(Boolean);
  const submitLabel = consent
    ? "允许所选权限"
    : agent
      ? "保存权限"
      : "创建钥匙";
  function submit(event: FormEvent) {
    event.preventDefault();
    if (valid && !busy) onSave(name.trim(), grants);
  }
  return (
    <form onSubmit={submit}>
      {consent ? null : agent ? (
        <div className="assistantMark">
          <KeyRound size={26} />
          <div>
            <b>
              <bdi>{name}</bdi>
            </b>
            <small>{stamp(agent.expires)} 到期</small>
          </div>
        </div>
      ) : (
        <label className="field">
          钥匙名称
          <input
            required
            maxLength={48}
            autoComplete="off"
            placeholder="例如，家里的电脑"
            value={name}
            onChange={(e) => setName(e.target.value)}
            disabled={busy}
          />
        </label>
      )}
      {agent?.oauth && (
        <p>
          OAuth
          连接只能收回权限。要收回全部权限，请撤销连接。要增加权限或更换游戏库，请从客户端重新连接。
        </p>
      )}
      {agent?.stale && !agent.oauth && (
        <p className="agent-warning">
          原来的游戏库授权已失效。请确认当前连接，再决定是否重新授权。
        </p>
      )}
      {scopeNames.map((scope) => {
        if (consent && !consent.requested.includes(scope)) return null;
        if (agent?.oauth && !agent[scope]) return null;
        const [label, hint] = scopes[scope];
        const disabled =
          ((scope === "write" || scope === "media") && !grants.read) ||
          (scope === "draft" && !grants.steam) ||
          (scope === "steam" && !settings.link);
        return (
          <button
            type="button"
            className="toggle"
            role="switch"
            key={scope}
            aria-checked={grants[scope]}
            aria-label={label}
            aria-describedby={"grant-hint-" + scope}
            disabled={busy || disabled}
            onClick={() => toggle(scope)}
          >
            <span className="who">
              <b>{label}</b>
              <small id={"grant-hint-" + scope}>
                {scope === "steam"
                  ? !settings.link
                    ? "需要先连接 Steam 或示例游戏库"
                    : settings.demo
                      ? "当前为示例游戏库"
                      : hint
                  : hint}
              </small>
            </span>
            <span className="switch" />
          </button>
        );
      })}
      {!settings.link &&
        !agent?.oauth &&
        (!consent || consent.requested.includes("steam")) && (
          <Link className="quiet" href="/steam">
            先连接游戏库 <ChevronRight size={16} />
          </Link>
        )}
      {settings.workspace ? (
        <p>
          {consent || agent?.oauth
            ? "这次授权有独立的离线工作区。使用同一授权的 AI 会共享文件。"
            : "每把钥匙有独立的离线工作区。使用同一把钥匙的 AI 会共享文件，重新连接后自动接着上次的工作。"}
          闲置 30 分钟后，系统会清理临时文件。
          {settings.sbSave && grants.write && (
            <>
              AI 可用 <code>sb save</code>{" "}
              保存私密笔记。清理工作区不会删除已保存的笔记。
            </>
          )}
          {agent && "保存权限后，AI 将使用新的工作区。请先保存要保留的文件。"}
        </p>
      ) : (
        <p>
          当前服务未启用离线工作区。服务启用后，请重新保存权限以使用工作区。
        </p>
      )}
      <p className="fine">
        <LockKeyhole size={16} />
        至少选择一项权限，只授权给信任的客户端。发布作品和开启名片分享都要由你确认。
      </p>
      <button className="pill accent wide" disabled={!valid || busy}>
        {busy ? "提交中…" : submitLabel}
      </button>
      {consent && (
        <button
          type="button"
          className="pill soft wide"
          disabled={busy}
          onClick={consent.deny}
        >
          拒绝连接
        </button>
      )}
    </form>
  );
}

function AgentDialog({
  settings,
  action,
  onClose,
  reload,
}: {
  settings: Settings;
  action: Action;
  onClose: () => void;
  reload: () => void;
}) {
  const { toast } = useApp();
  const [busy, setBusy] = useState(false);
  const [secret, setSecret] = useState("");
  const [error, setError] = useState("");
  const [unconfirmed, setUnconfirmed] = useState(false);
  const agent = action.type === "issue" ? undefined : action.key;
  useEffect(() => {
    function clear() {
      setSecret("");
      onClose();
    }
    window.addEventListener("pagehide", clear);
    window.addEventListener("popstate", clear);
    return () => {
      window.removeEventListener("pagehide", clear);
      window.removeEventListener("popstate", clear);
    };
  }, [onClose]);
  async function change(name?: string, grants?: Grants) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      const result = await api<{ ok: true; secret?: string }>(
        "/api/agents/" + action.type,
        action.type === "revoke"
          ? { id: action.key.id }
          : {
              name,
              id: agent?.id,
              revision: agent?.revision,
              ...grantPayload(settings, grants),
            },
      );
      if (action.type === "issue" && result.secret) setSecret(result.secret);
      else {
        toast(
          action.type === "update"
            ? "权限已保存"
            : action.type === "revoke"
              ? "钥匙已撤销"
              : "没有收到钥匙，请撤销后重新创建。",
        );
        onClose();
      }
      reload();
    } catch (e) {
      if (
        !(e instanceof RequestError) ||
        e.status >= 500 ||
        e.status === 404 ||
        e.status === 409
      ) {
        setUnconfirmed(true);
        reload();
      }
      setError(
        e instanceof RequestError
          ? e.message
          : "操作结果未确认，请关闭弹窗并检查钥匙列表后再试。",
      );
    } finally {
      setBusy(false);
    }
  }
  if (secret)
    return (
      <Modal
        key="secret"
        title="保存这把钥匙"
        className="agent-modal"
        onClose={onClose}
      >
        <p>
          关闭后将无法再次查看这把钥匙。请在自己的 AI 客户端添加 Streamable HTTP
          服务，把钥匙填入 Bearer 令牌栏。不要贴进对话。
        </p>
        <Endpoint origin={settings.origin} />
        <div className="agent-value agent-secret">
          <code tabIndex={0} aria-label="专属钥匙">
            {secret}
          </code>
          <CopyButton text={secret} label="复制钥匙" />
        </div>
        <button className="pill wide accent" onClick={onClose}>
          我已保存，隐藏钥匙
        </button>
      </Modal>
    );
  return (
    <Modal
      title={
        action.type === "issue"
          ? "创建专属钥匙"
          : action.type === "update"
            ? "管理 AI 权限"
            : "撤销钥匙？"
      }
      className="agent-modal"
      onClose={() => {
        if (!busy) onClose();
      }}
      onKeyDown={(e) => {
        if (busy && e.key === "Escape") e.preventDefault();
      }}
    >
      {unconfirmed ? null : action.type === "revoke" ? (
        <>
          <p>
            使用「<bdi>{action.key.name}</bdi>
            」的客户端将无法再访问你的内容。其他钥匙不受影响，已经保存的笔记也会保留。
          </p>
          <button
            className="pill soft wide agent-danger"
            disabled={busy}
            onClick={() => change()}
          >
            确认撤销
          </button>
          <button className="plain wide" disabled={busy} onClick={onClose}>
            取消
          </button>
        </>
      ) : (
        <Permissions
          agent={agent}
          settings={settings}
          busy={busy}
          onSave={change}
        />
      )}
      {error && (
        <p role="alert" className="agent-warning">
          {error}
        </p>
      )}
      {unconfirmed && (
        <button className="plain wide" onClick={onClose}>
          返回钥匙列表
        </button>
      )}
    </Modal>
  );
}

function AccountConnections() {
  const { data, error, reload } = useData<Settings>("/api/agents");
  const [dialog, setDialog] = useState<{
    settings: Settings;
    action: Action;
  } | null>(null);
  return (
    <>
      {!data ? (
        <Loading error={error} reload={reload} />
      ) : (
        <>
          <h2 className="sectitle">我的 AI</h2>
          <div className="connectionRow">
            <Sparkles size={25} className="ic" />
            <div>
              <h3>个人助手</h3>
              <small>每把钥匙单独授权，有效期 90 天</small>
            </div>
            <button
              className="pill accent"
              onClick={() =>
                setDialog({ action: { type: "issue" }, settings: data })
              }
            >
              <Plus size={17} />
              创建钥匙
            </button>
          </div>
          {!data.workspace && <p>当前服务未启用离线工作区。你仍可管理钥匙。</p>}
          {data.keys.map((key) => (
            <article key={key.id} className="agent-key">
              <div>
                <h3>
                  <KeyRound size={17} />
                  <bdi>{key.name}</bdi>
                </h3>
                <small>
                  {key.oauth && "OAuth 连接 · 客户端名称未经验证 · "}
                  {stamp(key.expires)} 到期
                </small>
                <div className="scopeInfo">
                  {scopeNames
                    .filter((s) => key[s])
                    .map((s) => (
                      <span key={s} className="tag">
                        <Check size={14} />
                        {scopes[s][0]}
                      </span>
                    ))}
                </div>
                {key.stale && (
                  <small className="agent-warning">原游戏库授权已失效</small>
                )}
                {key.needsReview && (
                  <small className="agent-warning">
                    请重新保存权限以启用工作区
                  </small>
                )}
              </div>
              <div className="row">
                <button
                  className="quiet"
                  aria-label={"管理权限 " + key.name}
                  onClick={() =>
                    setDialog({
                      settings: data,
                      action: { type: "update", key },
                    })
                  }
                >
                  管理权限
                </button>
                <button
                  className="quiet agent-danger"
                  aria-label={"撤销 " + key.name}
                  onClick={() =>
                    setDialog({
                      settings: data,
                      action: { type: "revoke", key },
                    })
                  }
                >
                  撤销
                </button>
              </div>
            </article>
          ))}
          <h3 className="agent-address">MCP 服务地址</h3>
          <Endpoint origin={data.origin} />
          <h2 className="sectitle">外部账号</h2>
          <div className="connectionRow">
            <Gamepad2 size={25} className="ic" />
            <div>
              <h3>Steam</h3>
              <small>
                {data.link
                  ? data.demo
                    ? "已连接示例游戏库"
                    : "已连接个人游戏库"
                  : "查询时长、成就与最近游玩"}
              </small>
            </div>
            <Link href="/steam" className="pill soft">
              {data.link ? "管理游戏库" : "连接 Steam"}
            </Link>
          </div>
          <p className="fine">
            <LockKeyhole size={16} />
            连接 Steam 后，还要单独允许 AI 读取游戏库。更换连接后需要重新授权。
          </p>
        </>
      )}
      {dialog && (
        <AgentDialog
          {...dialog}
          reload={reload}
          onClose={() => setDialog(null)}
        />
      )}
    </>
  );
}

function ConsentRequest({ id, username }: { id: string; username: string }) {
  const valid = /^[0-9a-f]{32}$/.test(id);
  const { data, error } = useData<Consent>(
    valid ? "/api/agents/consent?id=" + id : null,
  );
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  useEffect(() => {
    // A restored form can hold a consumed request or a previous account's choices.
    function recheck(event: PageTransitionEvent) {
      if (event.persisted) location.reload();
    }
    window.addEventListener("pageshow", recheck);
    return () => window.removeEventListener("pageshow", recheck);
  }, []);
  async function decide(grants?: Grants) {
    if (!data || busy) return;
    setBusy(true);
    try {
      const { redirect } = await api<{ redirect: string }>(
        "/api/agents/consent",
        grants
          ? { id, approve: true, ...grantPayload(data, grants) }
          : { id, approve: false },
      );
      const target = new URL(redirect);
      const expected = new URL(data.redirectURI);
      if (
        !["http:", "https:"].includes(target.protocol) ||
        target.origin !== expected.origin ||
        target.pathname !== expected.pathname
      )
        throw new Error();
      location.assign(redirect);
    } catch (e) {
      setFailure(
        e instanceof RequestError
          ? e.message
          : "未能确认结果，请检查连接管理。",
      );
    }
  }
  return (
    <section className="thin agent-page agent-consent">
      <h1 className="pageHeading">授权 AI 连接</h1>
      {!valid || failure || error ? (
        <>
          <p role="alert" className="agent-warning">
            {failure || error || "无效的授权请求。"}
          </p>
          <p>如果请求已过期，请回到客户端重新发起连接。</p>
          <div className="row">
            {valid && (
              <button className="pill soft" onClick={() => location.reload()}>
                重新检查
              </button>
            )}
            <Link className="quiet" href="/agents">
              连接管理
            </Link>
          </div>
        </>
      ) : !data ? (
        <p role="status">加载中…</p>
      ) : (
        <>
          <div className="assistantMark">
            <KeyRound size={26} />
            <div>
              <b>
                <bdi>{data.name}</bdi>
              </b>
              <small>客户端自行填写的名称，未经验证</small>
            </div>
          </div>
          <p>
            当前账号 <b>@{username}</b> · 授权有效期 90
            天，可随时在连接管理中撤销。
          </p>
          <p>请核对返回地址。允许或拒绝后，浏览器都会前往这里。</p>
          <div className="agent-value">
            <code dir="ltr">{data.redirectURI}</code>
          </div>
          <h2 className="sectitle">选择要授予的权限</h2>
          <Permissions
            settings={data}
            consent={{ requested: data.requested, deny: () => decide() }}
            busy={busy}
            onSave={(_, grants) => decide(grants)}
          />
        </>
      )}
    </section>
  );
}

export default function Connections() {
  const { user } = useApp();
  const ids = useSearchParams().getAll("oauth");
  if (!user) return null;
  if (ids.length)
    return (
      <ConsentRequest
        key={user.username + ":" + ids.join(",")}
        id={ids.length === 1 ? ids[0] : ""}
        username={user.username}
      />
    );
  return (
    <section className="thin manageLinks agent-page">
      <div className="between pageHeading">
        <h1>连接管理</h1>
        <Link href="/mine" className="quiet">
          我的内容 <ChevronRight size={16} />
        </Link>
      </div>
      <p>连接自己的 AI 和外部账号。你可以选择愿意提供的内容，随时收回权限。</p>
      <AccountConnections key={user.username} />
      <details className="aboutLinks">
        <summary>如何在自己的 AI 里使用？</summary>
        <p>
          创建钥匙，勾选任务需要的权限。在支持 MCP 的客户端添加 Streamable HTTP
          服务，填入这里的地址和专属钥匙。如果客户端要求填写请求头，使用
          Authorization，值为 Bearer 加一个空格和钥匙。
        </p>
        <p>把下面的请求复制给你的 AI。它完成后，回到 Poketto 检查结果。</p>
        {prompts.map(([href, label, permission, text]) => (
          <div key={href} className="agent-example">
            <small>需要{permission}权限</small>
            <blockquote>{text}</blockquote>
            <div className="between">
              <CopyButton text={text} label="复制请求" />
              <Link href={href} className="quiet">
                {label} <ChevronRight size={15} />
              </Link>
            </div>
          </div>
        ))}
      </details>
    </section>
  );
}
