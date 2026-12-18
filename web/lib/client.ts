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
function publicRead(url: string) {
  const { pathname, searchParams } = new URL(url, location.origin);
  if (pathname === "/api/feed")
    return ["discover", "edition", "topic"].includes(
      searchParams.get("mode") ?? "discover",
    );
  if (pathname === "/api/authors") return !searchParams.has("following");
  return /^\/api\/(users|posts|games|world)\/[a-zA-Z0-9_-]+$/.test(pathname);
}

async function fetchPublic(url: string, options: RequestInit) {
  for (let attempt = 0; ; attempt++) {
    options.signal?.throwIfAborted();
    try {
      const response = await fetch(url, options);
      if (
        attempt ||
        ![502, 503, 504].includes(response.status) ||
        response.headers.has("Retry-After")
      )
        return response;
      void response.body?.cancel().catch(() => {});
    } catch (error) {
      if (!(error instanceof TypeError)) throw error;
      if (attempt) throw new Error("网络连接失败，请检查网络后重试。");
    }
    await new Promise((resolve) => setTimeout(resolve, 300));
  }
}

export async function api<T>(
  url: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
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
  const request = !writing && signal && publicRead(url) ? fetchPublic : fetch;
  const response = await request(url, {
    signal,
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
          : response.status === 429
            ? "请求过于频繁，请稍后重试。"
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
    const controller = new AbortController();
    if (url)
      api<T>(url, undefined, controller.signal).then(
        (data) => {
          if (!controller.signal.aborted) setState({ url, data, error: "" });
        },
        (e) => {
          if (!controller.signal.aborted)
            setState({ url, data: null, error: e.message });
        },
      );
    return () => {
      controller.abort();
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
