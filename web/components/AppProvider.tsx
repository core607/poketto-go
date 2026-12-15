"use client";
import { useRouter } from "next/navigation";
import { createPortal, flushSync } from "react-dom";
import {
  type ReactNode,
  useEffect,
  useState,
  useRef,
  useCallback,
} from "react";
import {
  api,
  AppContext,
  safeReturn,
  setSessionToken,
  type Session,
  type Preferences,
} from "@/lib/client";
import { rememberPhotos } from "@/lib/notes";
import { Loading } from "./public/Shared";

const defaults: Preferences = { night: false, large: false, color: 0 };
const prefKey = "poketto:appearance";
export default function AppProvider({ children }: { children: ReactNode }) {
  const [prefs, apply] = useState(defaults);
  const [expired, lock] = useState(false);
  const [session, setSession] = useState<Session | null>(null);
  const [failure, fail] = useState("");
  const [message, notify] = useState("");
  const [dialog, anchor] = useState<Element | null>(null);
  const timer = useRef<number>(0);
  const identity = useRef<string | null>(null);
  const router = useRouter();
  const forget = useCallback(() => {
    setSessionToken("");
    clearPrivateCache();
    flushSync(() => lock(true));
    location.replace("/login");
  }, []);
  const refresh = useCallback(async () => {
    const s = await api<Session>("/api/session");
    setSessionToken(s.csrf);
    // Do not carry over form state or cached private queries across accounts.
    if (
      identity.current !== null &&
      identity.current !== (s.user?.username ?? "")
    ) {
      forget();
      return;
    }
    identity.current = s.user?.username ?? "";
    setSession(s);
    fail("");
  }, [forget]);
  function load() {
    refresh().catch((e) => fail(e.message));
  }
  useEffect(() => {
    const init = async () => {
      try {
        const local = JSON.parse(localStorage.getItem(prefKey) ?? "null");
        if (local)
          apply({
            night: local.night === true,
            large: local.large === true,
            color: [1, 2].includes(local.color) ? local.color : 0,
          });
      } catch {}
      await refresh();
    };
    init().catch((e) => fail(e.message));
    function validate(event: PageTransitionEvent) {
      if (event.persisted) refresh().catch(forget);
    }
    function changed(event: StorageEvent) {
      if (event.key === "poketto:account") forget();
    }
    window.addEventListener("pageshow", validate);
    window.addEventListener("storage", changed);
    return () => {
      window.clearTimeout(timer.current);
      window.removeEventListener("storage", changed);
      window.removeEventListener("pageshow", validate);
    };
  }, [refresh, forget]);
  useEffect(() => {
    Object.assign(document.body.dataset, {
      night: String(prefs.night),
      color: String(prefs.color),
      large: String(prefs.large),
    });
  }, [prefs]);
  function toast(text: string) {
    window.clearTimeout(timer.current);
    anchor(document.querySelector("dialog[open]"));
    notify(text);
    timer.current = window.setTimeout(() => {
      notify("");
      anchor(null);
    }, 3600);
  }
  function setPrefs(next: Preferences) {
    apply(next);
    try {
      localStorage.setItem(prefKey, JSON.stringify(next));
    } catch {
      toast("仅在当前页面生效。");
    }
  }
  function login(next?: string) {
    router.push(
      "/login?next=" +
        encodeURIComponent(
          safeReturn(
            next ?? location.pathname + location.search + location.hash,
          ),
        ),
    );
  }
  async function logout() {
    await api("/api/logout", {});
    endSession("/discover");
  }
  if (expired) return null;
  return (
    <AppContext.Provider
      value={{
        ready: !!session,
        user: session?.user ?? null,
        registration: session?.registration ?? false,
        refresh,
        login,
        logout,
        prefs,
        setPrefs,
        toast,
      }}
    >
      {failure ? <Loading error={failure} reload={load} /> : children}
      {dialog && document.contains(dialog) ? (
        createPortal(
          <div role="status" className="dialogNotice">
            {message}
          </div>,
          dialog,
        )
      ) : (
        <div id="live" role="status" className={message ? "show" : ""}>
          {message}
        </div>
      )}
    </AppContext.Provider>
  );
}
function clearPrivateCache() {
  rememberPhotos(null);
  try {
    for (const k of Object.keys(sessionStorage))
      if (k.startsWith("poketto:")) sessionStorage.removeItem(k);
  } catch {}
}
export function endSession(next: string) {
  clearPrivateCache();
  try {
    localStorage.setItem("poketto:account", crypto.randomUUID());
  } catch {}
  location.replace(safeReturn(next));
}
