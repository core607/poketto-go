"use client";

import Link from "next/link";
import { Check, ChevronRight, Gamepad2, LogOut, Sparkles } from "lucide-react";
import { useState } from "react";
import { useApp } from "@/lib/client";
import { AccountName, Avatar } from "./Avatar";

export default function Options() {
  const { user, ready, login, logout, prefs, setPrefs, toast } = useApp();
  const [busy, setBusy] = useState(false);

  async function signOut() {
    setBusy(true);
    try {
      await logout();
    } catch {
      toast("退出未确认，请刷新后重试。");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="thin prefs account-options">
      <h1 className="pageHeading">偏好设置</h1>
      {ready &&
        (user ? (
          <Link href={"/u/" + user.username} className="account-route">
            <Avatar {...user} />
            <span className="who">
              <b>
                <AccountName account={user} />
              </b>
              <small>查看社区主页</small>
            </span>
            <ChevronRight size={18} />
          </Link>
        ) : (
          <button className="pill accent" onClick={() => login("/options")}>
            登录
          </button>
        ))}
      <h2 className="sectitle">外观与阅读</h2>
      {(
        [
          ["night", "深色模式", "立即切换整个站点"],
          ["large", "大号正文", "阅读作品时使用更大字号"],
        ] as const
      ).map(([key, label, hint]) => (
        <button
          className="toggle"
          role="switch"
          key={key}
          aria-checked={prefs[key]}
          aria-label={label}
          onClick={() => setPrefs({ ...prefs, [key]: !prefs[key] })}
        >
          <span className="who">
            <b>{label}</b>
            <small>{hint}</small>
          </span>
          <span className="switch" />
        </button>
      ))}
      <div className="preference">
        <b>主题色</b>
        <div className="swatches" role="group" aria-label="主题色">
          {["潮汐蓝", "松针绿", "落日红"].map((name, color) => (
            <button
              key={name}
              className={"swatch sw" + color}
              aria-pressed={color === prefs.color}
              aria-label={name}
              title={name}
              onClick={() => setPrefs({ ...prefs, color })}
            >
              {color === prefs.color && <Check size={17} />}
            </button>
          ))}
        </div>
      </div>
      <small className="account-local">外观偏好保存在当前浏览器中。</small>
      <h2 className="sectitle">账号与连接</h2>
      <Link href="/agents" className="account-route">
        <span className="tinybox">
          <Sparkles size={21} />
        </span>
        <span className="who">
          <b>我的 AI</b>
          <small>管理专属钥匙和授权范围</small>
        </span>
        <ChevronRight size={18} />
      </Link>
      <Link href="/steam" className="account-route">
        <span className="tinybox">
          <Gamepad2 size={21} />
        </span>
        <span className="who">
          <b>Steam 游戏库</b>
          <small>管理游戏库连接与同步</small>
        </span>
        <ChevronRight size={18} />
      </Link>
      {user && (
        <button className="pill soft wide" onClick={signOut} disabled={busy}>
          <LogOut size={17} />
          {busy ? "正在退出…" : "退出登录"}
        </button>
      )}
    </section>
  );
}
