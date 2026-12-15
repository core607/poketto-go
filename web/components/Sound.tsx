"use client";
import { useState, useEffect, useRef } from "react";
import { Play, Pause } from "lucide-react";
import { Art } from "./public/Shared";

// The text is the score. Render a short pentatonic sequence locally, without
// accepting a remote URL, executable content or an autoplay request.
function makeSong(ctx: AudioContext, text: string) {
  const rate = 24000;
  const song = ctx.createBuffer(1, 24 * rate, rate);
  const output = song.getChannelData(0);
  const notes = [0, 2, 4, 7, 9, 12, 14, 16, 19];
  const codes = Array.from(text || "♪", (c) => c.codePointAt(0)!);
  for (let i = 0; i < 48; i++) {
    const code = codes[i % codes.length];
    const hz = 220 * 2 ** (notes[(code + (i % 3)) % notes.length] / 12);
    const offset = (i * rate) / 2;
    for (let k = 0; k < rate * 1.4 && offset + k < output.length; k++) {
      const t = k / rate,
        phase = 2 * Math.PI * hz * t;
      const env =
        Math.min(1, t * 100, (24 - (offset + k) / rate) * 6) *
        Math.exp(-4.5 * t);
      output[offset + k] +=
        env *
        (Math.sin(phase) +
          0.24 * Math.sin(2 * phase) +
          0.05 * Math.sin(4 * phase)) *
        0.18;
    }
  }
  return song;
}
export default function Sound({
  title,
  body,
}: {
  title: string;
  body: string;
}) {
  const [position, setPosition] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [error, setError] = useState("");
  const context = useRef<AudioContext | null>(null);
  const source = useRef<AudioBufferSourceNode | null>(null);
  const timer = useRef<number>(0);
  function stop() {
    if (source.current) {
      source.current.onended = null;
      source.current.stop();
      source.current = null;
    }
    window.clearInterval(timer.current);
  }
  useEffect(
    () => () => {
      stop();
      void context.current?.close();
      context.current = null;
    },
    [title, body],
  );
  async function play(from: number) {
    stop();
    try {
      const ctx = (context.current ??= new AudioContext());
      await ctx.resume();
      if (context.current !== ctx) return;
      stop();
      const node = ctx.createBufferSource();
      node.buffer = makeSong(ctx, title + " " + body.slice(0, 96));
      node.connect(ctx.destination);
      const start = ctx.currentTime - from;
      node.onended = () => {
        stop();
        setPosition(0);
        setPlaying(false);
      };
      source.current = node;
      node.start(0, from);
      timer.current = window.setInterval(
        () => setPosition(Math.min(24, ctx.currentTime - start)),
        125,
      );
      setPlaying(true);
      setError("");
    } catch {
      setError("浏览器暂时不能播放这段声音。");
      setPlaying(false);
    }
  }
  return (
    <section className="soundDeck" aria-label="声音作品">
      <Art n={12} />
      <div className="song">
        <strong>{title}</strong>
        <input
          type="range"
          aria-label="播放进度"
          min={0}
          max={24}
          step={0.25}
          value={position}
          onChange={(e) => {
            const p = Number(e.target.value);
            setPosition(p);
            if (playing) void play(p);
          }}
        />
        <small>
          {error ||
            `0:${String(Math.floor(position)).padStart(2, "0")} / 0:24 · 文字生成旋律`}
        </small>
      </div>
      <button
        type="button"
        className="icon"
        aria-label={playing ? "暂停" : "播放"}
        onClick={() => {
          if (playing) {
            stop();
            setPlaying(false);
          } else void play(position === 24 ? 0 : position);
        }}
      >
        {playing ? <Pause /> : <Play />}
      </button>
    </section>
  );
}
