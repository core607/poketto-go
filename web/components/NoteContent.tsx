import { parseChoices } from "@/lib/picker";
import { useState } from "react";
import type { Note } from "@/lib/notes";
import Markdown from "./Markdown";
import Sound from "./Sound";
import { PhotoViewer } from "./public/Shared";
import { Check, Shuffle } from "lucide-react";

export function Photos({
  images,
  picked,
  onPick,
}: {
  images: string[];
  picked?: string[];
  onPick?: (image: string) => void;
}) {
  const [open, view] = useState<number | null>(null);
  if (!images.length) return null;
  return (
    <div className="draftPhotos">
      {images.map((image, i) => (
        <button
          key={image}
          type="button"
          aria-pressed={picked?.includes(image)}
          aria-label={(onPick ? "公开" : "放大") + "第 " + (i + 1) + " 张照片"}
          onClick={() => (onPick ? onPick(image) : view(i))}
        >
          <img src={"/media/" + image} alt={"照片 " + (i + 1)} loading="lazy" />
          {onPick && (
            <span>{picked?.includes(image) && <Check size={16} />}</span>
          )}
        </button>
      ))}
      {open !== null && (
        <PhotoViewer
          title="照片"
          count={images.length}
          url={"/media/" + images[open]}
          position={open}
          select={view}
          onClose={() => view(null)}
        />
      )}
    </div>
  );
}
function Picker({ body }: { body: string }) {
  const choices = parseChoices(body).map((choice) => choice.name);
  const [item, setItem] = useState("");
  const others = choices.filter((c) => c !== item);
  return (
    <section className="privatePicker">
      <strong>{item || "今晚玩什么？"}</strong>
      <small>共 {choices.length} 个选项</small>
      <button
        type="button"
        className="pill soft"
        onClick={() =>
          setItem(
            others.length
              ? others[Math.floor(Math.random() * others.length)]
              : choices[0],
          )
        }
        disabled={!choices.length}
      >
        <Shuffle size={17} />
        {item ? "再抽一次" : "抽一签"}
      </button>
      <details>
        <summary>查看全部选项</summary>
        {choices.map((c, i) => (
          <p key={i}>{c}</p>
        ))}
      </details>
    </section>
  );
}
// Older agent examples sometimes contain a raw JSON library. Offer a
// readable view without changing a single byte of the document.
function gameList(body: string) {
  if (!/^\s*[\[{]/.test(body) || body.length > 250000) return;
  try {
    const parsed = JSON.parse(body);
    const games = parsed?.library?.games ?? parsed?.games ?? parsed;
    if (
      Array.isArray(games) &&
      games.length &&
      games.length <= 2000 &&
      games.every((g) => typeof g?.name === "string")
    )
      return games as { name: string; playtime_minutes?: number }[];
  } catch {}
}
export function NoteContent({
  note,
  publicPreview = false,
}: {
  note: Pick<
    Note,
    "title" | "body" | "credit" | "kind" | "attachments" | "description"
  >;
  publicPreview?: boolean;
}) {
  const games =
    note.kind === "note" && !publicPreview ? gameList(note.body) : undefined;
  return (
    <>
      {note.description && <p className="subtitle">{note.description}</p>}
      {!!note.credit && (
        <div className="source">
          <Markdown body={note.credit} />
        </div>
      )}
      <Photos images={note.attachments} />
      {note.kind === "audio" && (
        <Sound
          key={note.title + note.body.slice(0, 96)}
          title={note.title}
          body={note.body}
        />
      )}
      {note.kind === "interactive" ? (
        <Picker key={note.body.slice(0, 160)} body={note.body} />
      ) : games ? (
        <>
          <ul className="readableGames">
            {games.map((g, i) => (
              <li key={i}>
                {g.name}
                {typeof g.playtime_minutes === "number" && (
                  <small>{(g.playtime_minutes / 60).toFixed(1)} 小时</small>
                )}
              </li>
            ))}
          </ul>
          <details>
            <summary>查看原始内容</summary>
            <pre>{note.body}</pre>
          </details>
        </>
      ) : (
        <div className="prose">
          <Markdown body={note.body} />
        </div>
      )}
    </>
  );
}
