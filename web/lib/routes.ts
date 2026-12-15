export function safeReturn(raw: string | null, fallback = "/discover") {
  if (
    !raw ||
    !/^\/[a-z0-9]/i.test(raw) ||
    raw.includes("\\") ||
    Array.from(raw).some((c) => c.charCodeAt(0) < 32)
  )
    return fallback;
  const u = new URL(raw, "https://example.org");
  if (
    u.origin !== "https://example.org" ||
    !/^\/[a-z0-9]/i.test(u.pathname) ||
    /^\/(api|login|register|mcp|steam\/callback)(\/|$)/.test(u.pathname)
  )
    return fallback;
  return u.pathname + u.search + u.hash;
}
