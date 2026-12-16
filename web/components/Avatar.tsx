import Link from "next/link";
import { Bot } from "lucide-react";
import type { Account } from "@/lib/community";

export function AccountName({ account }: { account: Account }) {
  const name = account.displayName || account.username;
  if (account.isBot !== true) return name;
  return (
    <span className="accountName">
      <bdi>{name}</bdi>
      <span className="botBadge" role="img" aria-label="Bot 账号">
        <Bot aria-hidden="true" size={13} />
        Bot
      </span>
    </span>
  );
}

export function Avatar({
  username,
  size,
  className = "",
}: {
  username: string;
  size?: number;
  className?: string;
}) {
  const n = Array.from(username).reduce(
    (a, c) => (a * 31 + c.charCodeAt(0)) % 9,
    0,
  );
  return (
    <span
      aria-hidden="true"
      className={`pic face morepics p${n} ${className}`}
      style={size ? { width: size, height: size } : undefined}
    >
      <i />
    </span>
  );
}
export function Logo({ staticMark = false }: { staticMark?: boolean } = {}) {
  const mark = (
    <>
      <svg
        className="mark"
        aria-hidden="true"
        width="36"
        height="36"
        viewBox="0 0 36 36"
      >
        <path
          fill="currentColor"
          d="M3 9Q2 0 8 4l6 4q4-1 8 0l6-4q6-4 5 5v12Q33 31 18 34 3 31 3 21Z"
        />
        <path fill="var(--eye,#fff)" d="M10 14h4v5h-4zm12 0h4v5h-4z" />
        <path
          d="M7 22q11 9 22 0"
          fill="none"
          stroke="var(--eye,#fff)"
          strokeWidth="2.3"
          strokeLinecap="round"
        />
      </svg>
      <b>Poketto</b>
    </>
  );
  return staticMark ? (
    <span className="row logo">{mark}</span>
  ) : (
    <Link href="/welcome" className="logo" aria-label="Poketto 首页">
      {mark}
    </Link>
  );
}
