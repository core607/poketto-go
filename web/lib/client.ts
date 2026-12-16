"use client";
import { createContext, useContext, useEffect, useState } from "react";
import type { Account } from "./community";
export type Preferences = { night: boolean; large: boolean; color: number };
export type Session = {
  user: Account | null;
  csrf: string;
  registration: boolean;
};
export const AppContext = createContext<{
  user: Session["user"];
  registration: boolean;
  ready: boolean;
  toast: (message: string) => void;
  refresh: () => Promise<void>;
  login: (returnTo?: string) => void;
  logout: () => Promise<void>;
  prefs: Preferences;
  setPrefs: (p: Preferences) => void;
} | null>(null);
export function useApp() {
  const a = useContext(AppContext);
  if (!a) throw new Error("Missing app provider");
  return a;
}
let csrf = "";
export function setSessionToken(token: string) {
  csrf = token;
}
export class RequestError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}
export async function api<T>(url: string, body?: unknown): Promise<T> {
  if (!url.startsWith("/api/") || url.includes("\\"))
    throw new Error("无效的请求地址");
  const writing = body !== undefined;
  const headers = new Headers({ Accept: "application/json" });
  const isForm = writing && body instanceof FormData;
  if (writing) {
    if (!csrf) throw new Error("请在页面加载完成后重试。");
    headers.set("X-CSRF-Token", csrf);
    if (!isForm) headers.set("Content-Type", "application/json");
  }
  const response = await fetch(url, {
    method: writing ? "POST" : "GET",
    body: isForm ? body : writing ? JSON.stringify(body) : undefined,
    credentials: "same-origin",
    headers,
    redirect: "error",
    cache: "no-store",
    mode: "same-origin",
  });
  if (!response.ok) {
    const result = await response.json().catch(() => null);
    throw new RequestError(
      response.status,
      result?.error ??
        (response.status === 413
          ? "图片或正文过大。"
          : "暂时没有收到服务的回应，请重试。"),
    );
  }
  return (await response.json()) as T;
}
type Resource<T> = { url: string; data: T | null; error: string };
export function useData<T>(url: string | null, version?: unknown) {
  const [state, setState] = useState<Resource<T> | null>(null);
  const [refresh, bump] = useState(0);
  useEffect(() => {
    let valid = true;
    if (url)
      api<T>(url).then(
        (data) => {
          if (valid) setState({ url, data, error: "" });
        },
        (e) => {
          if (valid) setState({ url, data: null, error: e.message });
        },
      );
    return () => {
      valid = false;
    };
  }, [url, refresh, version]);
  const active = state?.url === url ? state : null;
  return {
    data: active?.data ?? null,
    error: active?.error ?? "",
    loading: !!url && !active,
    reload: () => bump((v) => v + 1),
  };
}
export { safeReturn } from "./routes";
