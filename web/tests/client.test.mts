import assert from "node:assert/strict";
import test from "node:test";
import { safeReturn } from "../lib/routes.ts";
import { status, draftKey } from "../lib/notes.ts";

test("login resumes the selected game or discussion on this origin", () => {
  for (const path of [
    "/steam/create?game=41",
    "/p/a?resume=like#discussion",
    "/mine",
    "/discover?kind=note",
  ]) {
    assert.equal(safeReturn(path), path);
  }
  for (const path of [
    null,
    "//not.example",
    "/x\\external",
    "/notes/../../api/logout",
    "/x/..//external",
    "/x/%2e%2e/steam/callback",
    "javascript:alert(1)",
    "/mcp",
    "/login",
    "/register?x=1",
    "/x\n//evil.example",
  ]) {
    assert.equal(safeReturn(path), "/discover");
  }
});
test("personal drafts do not share a cache between users, files or creation forms", () => {
  assert.equal(
    new Set([
      draftKey("Alice", "note"),
      draftKey("Alice", "album"),
      draftKey("Bob", "note"),
      draftKey("Alice", "note", "f00"),
      draftKey("Alice", "note", "f01"),
    ]).size,
    5,
  );
});
test("a new private revision is distinct from the active public snapshot", () => {
  const show = (active: boolean, sourceRevision: string) =>
    status({
      publication: { active, sourceRevision },
      revision: "now",
    } as Parameters<typeof status>[0]);
  assert.equal(show(false, "now"), "仅自己可见");
  assert.equal(show(true, "now"), "已发布");
  assert.equal(show(true, "before"), "有未发布修改");
});
