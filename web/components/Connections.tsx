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
  alias: string;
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
type Action =
  { type: "issue" } | { type: "update" | "revoke" | "alias"; key: Agent };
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

function title(agent: Agent) {
  return agent.oauth
    ? (agent.alias || agent.name) + " · " + agent.id.slice(0, 10)
    : agent.name;
}

function Identity({ agent }: { agent: Agent }) {
  return (
    <>
      <h3>
        <KeyRound size={17} />
        <bdi>{title(agent)}</bdi>
      </h3>
      {agent.oauth && (
        <small>
          OAuth 连接 · 客户端名称未经验证 · <bdi>{agent.name}</bdi>
        </small>
      )}
      <small>{stamp(agent.expires)} 到期</small>
    </>
  );
}

function AliasField({
  value,
  edit,
  busy,
}: {
  value: string;
  edit: (value: string) => void;
  busy: boolean;
}) {
  return (
    <label className="field">
      连接备注（选填，仅自己可见）
      <input
        maxLength={48}
        autoComplete="off"
        placeholder="例如，Windows 电脑、家里服务器"
        value={value}
        onChange={(e) => edit(e.target.value)}
        disabled={busy}
      />
    </label>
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
        <Identity agent={agent} />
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
              AI 可用 <code>sb notes save</code>{" "}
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
  const [alias, setAlias] = useState(agent?.alias ?? "");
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
        action.type === "alias"
          ? {
              id: action.key.id,
              previous: action.key.alias,
              alias: alias.trim(),
            }
          : action.type === "revoke"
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
          action.type === "alias"
            ? "备注已保存"
            : action.type === "update"
              ? "权限已保存"
              : action.type === "revoke"
                ? "连接已撤销"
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
          : "操作结果未确认，请关闭弹窗并检查连接列表后再试。",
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
          : action.type === "alias"
            ? "编辑连接备注"
            : action.type === "update"
              ? "管理 AI 权限"
              : "撤销连接？"
      }
      className="agent-modal"
      onClose={() => {
        if (!busy) onClose();
      }}
      onKeyDown={(e) => {
        if (busy && e.key === "Escape") e.preventDefault();
      }}
    >
      {unconfirmed ? null : action.type === "alias" ? (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            void change();
          }}
        >
          <Identity agent={action.key} />
          <AliasField value={alias} edit={setAlias} busy={busy} />
          <p>留空可清除备注。保存备注不会改变权限或重置工作区。</p>
          <button className="pill accent wide" disabled={busy}>
            保存备注
          </button>
        </form>
      ) : action.type === "revoke" ? (
        <>
          <Identity agent={action.key} />
          <p>
            撤销后，AI
            无法再通过这条连接访问你的内容。其他连接不受影响，已经保存的笔记也会保留。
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
          返回连接列表
        </button>
      )}
    </Modal>
  );
}

function AccountConnections() {
  const { data, error, reload } = useData<Settings>("/api/agents");
  const browserAuth = data?.origin.startsWith("https://");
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
          <h2 className="sectitle">连接自己的 AI</h2>
          <Endpoint origin={data.origin} />
          {browserAuth && (
            <ol className="agent-steps">
              <li>在 AI 应用里添加远程 MCP 服务，粘贴上面的地址。</li>
              <li>选择浏览器授权（OAuth），客户端 ID 和密钥留空。</li>
              <li>
                登录
                Poketto，核对账号和返回地址。可给设备写个备注，只勾选这次需要的权限，再点「允许所选权限」。
              </li>
            </ol>
          )}
          <details className="aboutLinks" open={!browserAuth}>
            <summary>
              {browserAuth
                ? "应用不支持浏览器授权？手动配置钥匙"
                : "使用钥匙连接本机 AI"}
            </summary>
            <p>
              为每个应用单独创建钥匙，有效期 90 天。添加 Streamable HTTP
              服务，粘贴上面的地址，把钥匙填入令牌栏。如果需要填写请求头，使用
              Authorization，值为 Bearer
              加一个空格和钥匙。不要把钥匙发到聊天里。
            </p>
            <button
              className="pill soft"
              onClick={() =>
                setDialog({ action: { type: "issue" }, settings: data })
              }
            >
              <KeyRound size={17} />
              创建钥匙
            </button>
          </details>
          {!data.workspace && (
            <p>当前服务未启用离线工作区。AI 只能查看权限和浏览公开作品。</p>
          )}
          {!!data.keys.length && <h2 className="sectitle">已授权的 AI</h2>}
          {data.keys.some((key) => key.oauth) && (
            <details className="agent-help">
              <summary>同名应用，怎么认出是哪台设备？</summary>
              <p>
                在各台设备上问 AI「请用空参数调用 Poketto 的 repo_exec，告诉我
                connection
                编号。」对照下方编号，再给连接加备注。共用同一条连接的设备会显示相同编号。
              </p>
            </details>
          )}
          {data.keys.map((key) => (
            <article key={key.id} className="agent-key">
              <div>
                <Identity agent={key} />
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
                {key.oauth && (
                  <button
                    className="quiet"
                    aria-label={"备注 " + title(key)}
                    onClick={() =>
                      setDialog({
                        settings: data,
                        action: { type: "alias", key },
                      })
                    }
                  >
                    备注
                  </button>
                )}
                <button
                  className="quiet"
                  aria-label={"管理权限 " + title(key)}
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
                  aria-label={"撤销 " + title(key)}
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
  const [alias, setAlias] = useState("");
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
          ? {
              id,
              approve: true,
              alias: alias.trim(),
              ...grantPayload(data, grants),
            }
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
          <AliasField value={alias} edit={setAlias} busy={busy} />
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
        <summary>连好以后，可以请 AI 做什么？</summary>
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
