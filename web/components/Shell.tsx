"use client";
import { type FormEvent, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useRouter, useSearchParams, usePathname } from "next/navigation";
import {
  ArrowLeft,
  ArrowRight,
  Bell,
  BookOpen,
  Compass,
  Gamepad2,
  Plus,
  Search,
  Sparkles,
  UserRound,
  Users,
} from "lucide-react";
import { api, useApp, useData, safeReturn } from "@/lib/client";
import { AccountName, Avatar, Logo } from "./Avatar";
import { endSession } from "./AppProvider";
import Public from "./public/Public";
import { Empty, Loading, Modal } from "./public/Shared";
import Steam from "./Steam";
import Connections from "./Connections";
import Options from "./Options";
import Studio from "./Studio";

const privatePages = [
  "following",
  "saved",
  "inbox",
  "notes",
  "publish",
  "create",
  "mine",
  "album",
  "steam",
  "agents",
  "profile",
];
const simplePages = ["login", "register", "world"];
const pageStyles: Record<string, string> = {
  profile: "dress",
  agents: "links",
  steam: "games",
  album: "mine",
};
function Nav({ route }: { route: string }) {
  const { user, ready, registration, login } = useApp();
  const home = route === "welcome";
  const ref = useRef<HTMLDivElement>(null);
  const router = useRouter();
  const inbox = useData<{ unread: number }>(user ? "/api/inbox" : null, user);
  const badge = !!inbox.data?.unread && (
    <i className="dot" aria-label="有新消息" />
  );
  const section = ["discover", "topic", "edition"].includes(route)
    ? "discover"
    : route;
  useEffect(() => {
    function scroll() {
      ref.current?.classList.toggle("passed", window.scrollY > 40);
    }
    scroll();
    window.addEventListener("scroll", scroll, { passive: true });
    return () => window.removeEventListener("scroll", scroll);
  }, []);
  function tab(name: string, label: string, icon?: React.ReactNode) {
    const on = name === section;
    return (
      <Link
        className={"nav" + (on ? " here" : "")}
        aria-current={on ? "page" : undefined}
        href={"/" + name}
      >
        {icon}
        <span>{label}</span>
        {name === "inbox" && badge}
      </Link>
    );
  }
  const here = usePathname(),
    query = useSearchParams();
  const next = encodeURIComponent(
    home ? "/discover" : here + (query.size ? "?" + query : ""),
  );
  return (
    <>
      <div id="top" ref={ref}>
        <header className="navbar">
          <div className="horiz">
            <div className="row brandrow">
              {![
                "discover",
                "welcome",
                "mine",
                "following",
                "inbox",
                "p",
                "notes",
                "publish",
                "create",
              ].includes(route) && (
                <button
                  className="onPhone icon"
                  aria-label="返回"
                  onClick={() =>
                    history.length > 1
                      ? router.back()
                      : router.push("/discover")
                  }
                >
                  <ArrowLeft size={21} />
                </button>
              )}
              <Logo />
              <nav className="row desktop" aria-label="主导航">
                {tab("discover", "发现")}
                {!home && tab("following", "关注")}
                {tab("authors", "创作者")}
              </nav>
            </div>
            <div className="row topActions">
              {!home && route !== "mine" && (
                <Link href="/search" aria-label="搜索" className="searchPill">
                  <Search size={19} />
                  <span>搜索作品和创作者</span>
                  <kbd>/</kbd>
                </Link>
              )}
              {ready &&
                (user ? (
                  <>
                    <div className="row desktop">
                      {route === "mine" ? (
                        <Link className="pill soft" href="/agents">
                          <Sparkles size={17} />
                          连接 AI
                        </Link>
                      ) : (
                        <>
                          <Link href="/create" className="pill warm">
                            <Plus size={18} />
                            创作
                          </Link>
                          <Link
                            className="icon"
                            href="/inbox"
                            aria-label="消息"
                          >
                            <Bell size={20} />
                            {badge}
                          </Link>
                        </>
                      )}
                    </div>
                    <Link
                      href="/mine"
                      className="toMine"
                      aria-label="打开我的内容"
                    >
                      <Avatar {...user} />
                    </Link>
                  </>
                ) : (
                  <>
                    <button
                      className={registration ? "loginNav" : "pill warm"}
                      onClick={() => login(home ? "/discover" : undefined)}
                    >
                      登录
                    </button>
                    {registration && (
                      <Link
                        href={"/register?next=" + next}
                        className="pill warm"
                      >
                        注册
                      </Link>
                    )}
                  </>
                ))}
            </div>
          </div>
        </header>
      </div>
      {![
        "welcome",
        "p",
        "game",
        "create",
        "notes",
        "publish",
        "profile",
      ].includes(route) && (
        <nav className="mobileDock" aria-label="快捷导航">
          {tab("discover", "发现", <Compass size={22} />)}
          {tab("following", "关注", <Users size={22} />)}
          <Link href="/create" className="createBig" aria-label="创作">
            <Plus size={26} />
          </Link>
          {tab("inbox", "消息", <Bell size={22} />)}
          {tab("mine", "我的", <UserRound size={22} />)}
        </nav>
      )}
    </>
  );
}
function Auth({
  register = false,
  destination,
}: {
  register?: boolean;
  destination?: string;
}) {
  const { registration, user } = useApp();
  const query = useSearchParams();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const next = safeReturn(destination ?? query.get("next"));
  const signup = registration && register;
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy) return;
    const data = new FormData(e.currentTarget);
    setBusy(true);
    setError("");
    try {
      await api(signup ? "/api/register" : "/api/login", {
        username: data.get("username"),
        password: data.get("password"),
      });
      endSession(next);
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }
  return (
    <div className="enter dayAuth">
      <nav className="coverNav between">
        <Logo staticMark={!registration && !user} />
        {(registration || user) && (
          <Link href="/discover" className="pill milk">
            去发现 <ArrowRight size={16} />
          </Link>
        )}
      </nav>
      <form onSubmit={submit} className="credentials">
        <span className="pan catpan" />
        <div>
          {user ? (
            <>
              <h1>
                你好，
                <AccountName account={user} />
              </h1>
              <Link className="pill warm wide" href={next}>
                继续
              </Link>
            </>
          ) : (
            <>
              <h1>{signup ? "加入 Poketto" : "登录 Poketto"}</h1>
              <p>
                {signup
                  ? "用一个名字开始分享你的作品。"
                  : register
                    ? "这里暂未开放注册，已有账号可以登录。"
                    : destination
                      ? "登录后继续刚才的操作。"
                      : "欢迎回来。"}
              </p>
              <label>
                用户名
                <input
                  name="username"
                  autoComplete="username"
                  required
                  minLength={3}
                  maxLength={32}
                  placeholder={
                    signup
                      ? "3–32 位字母、数字、下划线或短横线"
                      : "请输入用户名"
                  }
                  autoCapitalize="off"
                />
              </label>
              <label>
                密码
                <input
                  name="password"
                  type="password"
                  autoComplete={signup ? "new-password" : "current-password"}
                  required
                  placeholder={
                    signup ? "至少 10 个英文字母或数字" : "请输入密码"
                  }
                />
              </label>
              {error && <p role="alert">{error}</p>}
              <button type="submit" disabled={busy} className="pill warm wide">
                {busy ? "请稍候…" : signup ? "注册并继续" : "登录"}
              </button>
              {registration && (
                <Link
                  className="quiet"
                  href={
                    (signup ? "/login" : "/register") +
                    "?next=" +
                    encodeURIComponent(next)
                  }
                >
                  {signup ? "已有账号，去登录" : "还没有账号？注册"}
                </Link>
              )}
            </>
          )}
        </div>
      </form>
    </div>
  );
}
function Guide() {
  return (
    <div className="thin guide">
      <h1 className="pageHeading">从这里开始</h1>
      <p>
        在发现里读作品，点头像看作者主页。登录后，右上角的头像会带你回到自己的内容。
      </p>
      <div className="guideRoutes">
        <Link href="/discover">
          <Compass />
          去发现
        </Link>
        <Link href="/create">
          <BookOpen />
          写一篇笔记，或制作相册
        </Link>
        <Link href="/steam">
          <Gamepad2 />
          整理游戏展柜
        </Link>
        <Link href="/agents">
          <Sparkles />
          让自己的 AI 帮忙起草
        </Link>
      </div>
      <p>保存后只有自己可见。检查过要展示的内容和图片，再确认发布。</p>
    </div>
  );
}
function Surface({ path }: { path: string[] }) {
  switch (path[0]) {
    case "steam":
      return <Steam path={path} />;
    case "agents":
      return <Connections />;
    case "options":
      return <Options />;
    case "guide":
    case "about":
      return <Guide />;
    case "mine":
    case "create":
    case "album":
    case "notes":
    case "publish":
      return <Studio path={path} />;
    default:
      return <Public path={path} />;
  }
}
export default function Shell({ path }: { path: string[] }) {
  const { ready, user } = useApp();
  const router = useRouter();
  const search = useSearchParams();
  const pathname = usePathname();
  const [help, toggle] = useState(false);
  const [route, , section] = path;
  const gated = ready && !user && privatePages.includes(route);
  const auth = gated || route === "login" || route === "register";
  const cover =
    !auth && (route === "welcome" || (route === "u" && section !== "all"));
  useEffect(() => {
    Object.assign(document.body.dataset, {
      page: auth ? "login" : pageStyles[route] || route,
      cover: String(cover),
    });
    function shortcuts(e: KeyboardEvent) {
      if (
        e.ctrlKey ||
        e.altKey ||
        e.metaKey ||
        e.defaultPrevented ||
        document.querySelector("dialog[open]") ||
        (e.target as HTMLElement)?.closest(
          "input,textarea,select,[contenteditable]",
        )
      )
        return;
      if (e.key === "/") {
        e.preventDefault();
        router.push("/search");
      }
      if (e.key === "?") {
        e.preventDefault();
        toggle(true);
      }
    }
    document.addEventListener("keydown", shortcuts);
    return () => document.removeEventListener("keydown", shortcuts);
  }, [route, cover, auth, router]);
  const standalone = simplePages.includes(route) || auth;
  const invalid = path.some(
    (item) => !/^[\w.-]+$/.test(item) || item === "." || item === "..",
  );
  return (
    <>
      <a className="skip" href="#content">
        跳至内容
      </a>
      {!standalone && <Nav route={route} />}
      <main
        id="content"
        tabIndex={-1}
        className={standalone ? "standalone" : ""}
      >
        {invalid ? (
          <Empty title="没有找到这个页面" />
        ) : !ready && route !== "welcome" ? (
          <Loading error="" reload={() => location.reload()} />
        ) : auth ? (
          <Auth
            register={route === "register"}
            destination={
              gated ? pathname + (search.size ? "?" + search : "") : undefined
            }
          />
        ) : (
          <Surface path={path} />
        )}
      </main>
      {help && (
        <Modal title="快捷键" onClose={() => toggle(false)}>
          <p>按 / 搜索作品和作者，按 ? 显示快捷键，按 Esc 关闭弹窗。</p>
          <Link className="quiet" href="/guide" onClick={() => toggle(false)}>
            查看使用指南
          </Link>
        </Modal>
      )}
    </>
  );
}
