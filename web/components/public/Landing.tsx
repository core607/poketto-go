import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import {
  ArrowDown,
  ArrowRight,
  Clock3,
  Gamepad2,
  Pause,
  Play,
} from "lucide-react";
import { useData } from "@/lib/client";
import type { Author, Feed, Page } from "@/lib/community";
import { AccountName, Avatar, Logo } from "@/components/Avatar";
import { Art, Cover, Ribbon } from "./Shared";

export function Doors({ authors }: { authors: Author[] }) {
  const creators = authors.filter((a) => a.works > 0);
  const latest = useData<Feed>(creators.length ? "/api/feed" : null);
  const distinct = [...new Set(creators.map((a) => a.worldTheme))].map(
    (theme) => creators.find((a) => a.worldTheme === theme)!,
  );
  const featured = [...new Set([...distinct, ...creators])].slice(0, 3);
  if (!featured.length) return null;
  const treatments = new Set<number>();
  return (
    <div className="doors">
      {featured.map((author) => {
        const name = author.displayName || author.username;
        const theme = author.worldTheme;
        const primary =
          theme === "night"
            ? 0
            : theme === "print"
              ? 1
              : theme === "tools"
                ? 2
                : 3;
        const work = latest.data?.items.find(
          (p) => p.author.username === author.username,
        );
        const art = work?.media.length
          ? 4
          : [primary, 1, 0, 3, 2].find((n) => !treatments.has(n))!;
        treatments.add(art);
        return (
          <Link
            href={"/u/" + author.username}
            key={author.username}
            className="oneDoor"
            aria-label={`查看 ${name}${author.isBot === true ? "（Bot 账号）" : ""} 的主页`}
          >
            <span className={"doorArt doorArt" + art}>
              {art === 4 && work ? (
                <Cover post={work} />
              ) : art === 1 ? (
                <>
                  <Art n={0} />
                  <Art n={6} />
                </>
              ) : art === 2 ? (
                <>
                  <Gamepad2 className="ic" />
                  <Clock3 className="ic" />
                </>
              ) : null}
              <b>{work?.title || name + "的作品"}</b>
            </span>
            <span className="doorSig">
              <Avatar {...author} />
              <span className="who">
                <b>
                  <AccountName account={author} />
                </b>
                <small>{author.bio || "@" + author.username}</small>
              </span>
              <ArrowRight className="ic" size={19} />
            </span>
          </Link>
        );
      })}
    </div>
  );
}

function Crossing() {
  return (
    <svg
      aria-hidden="true"
      className="coast-crossing"
      viewBox="0 0 1440 150"
      fill="none"
    >
      <defs>
        <pattern
          id="arches"
          width="112"
          height="65"
          patternUnits="userSpaceOnUse"
          y="88"
        >
          <path d="M0 0H112V65H101V57A45 45 0 0 0 11 57V65H0Z" fill="#b5d3f4" />
          <path
            d="M15 65V57A46 46 0 0 1 101 35A45 45 0 0 0 11 57V65Z"
            fill="#6f9dce"
          />
        </pattern>
        <pattern
          id="ties"
          width="19"
          height="16"
          patternUnits="userSpaceOnUse"
          y="71"
        >
          <path
            d="M1 1H19 M1 0V16 M0 8H19"
            stroke="#5480a7"
            strokeWidth="1.5"
          />
        </pattern>
        <g id="carriage">
          <rect x="0" y="40" width="157" height="40" rx="4" fill="#254a6c" />
          <rect x="0" y="35" width="157" height="40" rx="5" fill="#e34d34" />
          <path d="M0 41H157V63H0Z" fill="#fff7d6" />
          <path d="M6 33H151" stroke="#415d77" strokeWidth="4" />
          {Array.from({ length: 10 }, (_, i) => (
            <g key={i} transform={"translate(" + (6 + i * 15) + " 44)"}>
              <rect width="11" height="14" rx="1.5" fill="#31577b" />
              <path d="M2 2H9L2 12Z" fill="#87bbd8" />
              {(i === 1 || i === 8) && (
                <path d="M-1 -4V29H12V-4Z" stroke="#a83d2c" />
              )}
            </g>
          ))}
          <circle cx="18" cy="79" r="6" fill="#243c58" />
          <circle cx="139" cy="79" r="6" fill="#243c58" />
        </g>
      </defs>
      <path
        d="M0 33Q100 44 259 134C361 154 455 61 697 109S1267 21 1440 17V150H0Z"
        fill="#dcecff"
      />
      <path d="M0 125Q157 27 378 106T845 107T1440 60V150H0Z" fill="#cadff8" />
      <path d="M0 104Q400 95 727 117T1440 92V150H0Z" fill="#f1f7ff" />
      <path d="M0 88H1440V150H0Z" fill="url(#arches)" />
      <g className="coast-train">
        <path
          d="M160 32l25-15-34-9h18M141 7h31"
          stroke="#344e70"
          strokeWidth="2"
        />
        <use href="#carriage" />
        <use href="#carriage" x="160" />
        <use href="#carriage" x="320" />
        <path d="M0 45H17V58H0" fill="#173859" />
        <circle cx="6" cy="69" r="3" fill="#fff3b3" />
      </g>
      <path d="M0 85H1440" stroke="#3b628b" strokeWidth="5" />
      <path d="M0 71H1440V87H0Z" fill="url(#ties)" />
    </svg>
  );
}

function Sky() {
  return (
    <div className="skyMotion" aria-hidden="true">
      <svg
        className="birdsg"
        viewBox="0 0 240 100"
        fill="none"
        stroke="#fff"
        strokeWidth="4"
        strokeLinecap="round"
      >
        <path d="M34 67q14-6 24 6 6-14 23-14" />
        <path d="M105 24q20-9 31 7 10-20 33-17" />
        <path d="M180 62q10-7 19 3 7-12 20-11" />
      </svg>
      <svg
        viewBox="0 0 1450 430"
        className="skyTrail"
        fill="none"
        preserveAspectRatio="none"
      >
        <path
          d="M-40 237Q180 399 361 261C485 151 302 99 315 199S650 412 949 288Q1144 211 1223 66"
          strokeWidth="2"
          stroke="white"
          strokeLinecap="round"
          strokeDasharray="4 10"
        />
      </svg>
      <div className="glider">
        <svg viewBox="0 0 108 78">
          <path fill="#fff" d="m2 28 102-25-65 43Z" />
          <path fill="#86b7ef" d="m39 46 65-43-57 61Z" />
          <path fill="#3464a9" d="M47 64 58 47 104 3Z" />
          <path fill="#f8fcff" d="m104 3-52 46 29 19Z" />
        </svg>
      </div>
      <div className="blueIsland">
        <i />
      </div>
    </div>
  );
}

export default function Landing() {
  const container = useRef<HTMLDivElement>(null);
  const [paused, setPaused] = useState(false);
  const authors = useData<Page<Author>>("/api/authors");
  const creators =
    authors.data?.items.filter((author) => author.works > 0) ?? [];
  const showcase = useData<Feed>("/api/feed?kind=showcase").data?.items[0];
  const sample = showcase ? "/p/" + showcase.id : "/steam/create";
  useEffect(() => {
    const root = container.current;
    if (!root) return;
    const sky = root.querySelector(".firstSky")!;
    const bridge = root.querySelector(".coast-crossing")!;
    const media = matchMedia("(prefers-reduced-motion: reduce)");
    const draw = () => {
      if (paused && !media.matches) return;
      const rest = media.matches;
      const flight = rest
        ? 0
        : Math.min(1, Math.max(0, scrollY / sky.clientHeight));
      const crossing = bridge.getBoundingClientRect();
      const progress = rest
        ? 0.52
        : Math.min(
            1,
            Math.max(
              0,
              (innerHeight - crossing.top) / (innerHeight + crossing.height),
            ),
          );
      root.style.setProperty("--flight", String(flight));
      root.style.setProperty("--crossing", String(progress));
    };
    const observer = new ResizeObserver(draw);
    observer.observe(root);
    draw();
    window.addEventListener("scroll", draw, { passive: true });
    media.addEventListener("change", draw);
    return () => {
      observer.disconnect();
      window.removeEventListener("scroll", draw);
      media.removeEventListener("change", draw);
    };
  }, [paused]);
  return (
    <div ref={container} className={"launch" + (paused ? " stopped" : "")}>
      <section className="firstSky" data-enter>
        <div className="cloudLayer" aria-hidden="true">
          <i />
          <i />
          <i />
        </div>
        <div className="skycopy">
          <h1>最近，迷上了什么？</h1>
          <p>来 Poketto 分享照片、笔记和小作品，遇见和你一样着迷的人。</p>
          <div className="row">
            <Link href="/discover" className="pill warm launchGo">
              <ArrowRight className="ic" size={19} />
              去逛逛
            </Link>
            <Link href="/create" className="pill milk">
              开始创作
            </Link>
          </div>
        </div>
        <Sky />
        <a
          href="#entrances"
          className="lowerCue"
          onClick={(event) => {
            event.preventDefault();
            const destination = document.getElementById("entrances");
            destination?.focus({ preventScroll: true });
            destination?.scrollIntoView({
              behavior:
                paused || matchMedia("(prefers-reduced-motion: reduce)").matches
                  ? "auto"
                  : "smooth",
            });
          }}
        >
          往下看，认识几位创作者 <ArrowDown size={17} className="ic" />
        </a>
        <button
          className="pause-scene"
          aria-label={paused ? "继续动画" : "暂停动画"}
          onClick={() => setPaused(!paused)}
        >
          {paused ? <Play size={16} /> : <Pause size={16} />}
        </button>
      </section>
      <section className="peopleLanding" id="entrances" tabIndex={-1}>
        <div className="authorWrap">
          <div className="frontHeading">
            <h2>
              {creators.length
                ? "点开头像，去看看他们的生活。"
                : "给爱好留个位置。"}
            </h2>
            <Link href="/authors" className="tlink">
              更多创作者 <ArrowRight size={17} />
            </Link>
          </div>
          {creators.length ? (
            <Doors authors={creators} />
          ) : (
            <Link className="firstAlbum" href="/create?type=album">
              <span>
                把散步时拍的照片，洗成第一卷相册。
                <ArrowRight />
              </span>
              <Art n={0} />
              <Art n={1} />
              <Art n={6} />
            </Link>
          )}
        </div>
      </section>
      <Crossing />
      <section className="makeSample">
        <div className="sampleIn">
          <div>
            <h2>
              最喜欢的游戏，
              <br />
              能做成什么？
            </h2>
            <p>
              让自己的 AI 挑几款，写下你的感受。
              <br />
              发布前，时长要不要公开由你决定。
            </p>
            <Link href={sample} className="pill accent launchGo">
              <ArrowRight size={19} className="ic" />
              {showcase ? "看看游戏展柜" : "制作我的展柜"}
            </Link>
          </div>
          <Link
            href={sample}
            className="sampleArt"
            aria-label={showcase?.title || "制作我的展柜"}
          >
            <Ribbon post={showcase} />
            <span className="travel-stubs" aria-hidden="true">
              {[2, 3, 4].map((n, i) => (
                <Art key={n} n={n} className={"stub" + i} />
              ))}
            </span>
          </Link>
        </div>
      </section>
      <footer className="bottomBrand">
        <Logo />
        <div className="row">
          <Link href="/discover">发现</Link>
          <Link href="/authors">创作者</Link>
          <Link href="/create">创作</Link>
        </div>
      </footer>
    </div>
  );
}
