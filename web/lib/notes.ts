import type { Kind, Publication } from "./community";
export type NoteKind = Exclude<Kind, "showcase">;
export type NoteSummary = {
  id: string;
  title: string;
  description: string;
  kind: NoteKind;
  updatedAt: string;
  revision: string;
  attachments: string[];
  publication: Publication;
};
export type Note = NoteSummary & { body: string; credit: string };
export type Version = { revision: string; message: string; updatedAt: string };
export type TextDraft = {
  title: string;
  body: string;
  description: string;
  message: string;
  revision: string;
};
export function status(n: NoteSummary) {
  return !n.publication.active
    ? "仅自己可见"
    : n.publication.sourceRevision === n.revision
      ? "已发布"
      : "有未发布修改";
}
export function draftKey(username: string, kind: NoteKind, id?: string) {
  return "poketto:draft:" + username + ":" + (id || kind);
}
export function rememberNote(owner: string, id: string) {
  try {
    const key = "poketto:opened:" + owner;
    const seen: string[] = JSON.parse(sessionStorage.getItem(key) ?? "[]");
    sessionStorage.setItem(
      key,
      JSON.stringify([id, ...seen.filter((v) => v !== id)].slice(0, 30)),
    );
  } catch {}
}

// Keep the last interrupted selection in memory for same-tab history traversal.
// Files never go to Web Storage and a reload or account change drops them.
type PendingPhotos = {
  key: string;
  files: File[];
  remove: string[];
  revision: string;
};
let pending: PendingPhotos | null = null;
export function rememberPhotos(next: PendingPhotos | null) {
  pending = next;
}
export function pendingPhotos(key: string, revision: string) {
  return pending?.key === key && pending.revision === revision ? pending : null;
}
