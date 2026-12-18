import assert from "node:assert/strict";
import test from "node:test";
import type { Post } from "../lib/community.ts";
import { nextReads } from "../lib/reading.ts";

function work(id: string, username = "writer", game?: number): Post {
  return {
    id,
    author: { username },
    games: game ? [{ appId: game, name: "Rail" }] : [],
  } as Post;
}

test("unread originals lead, overlaps are unique, and the list stops at three", () => {
  const current = work("a");
  const older = work("b");
  const recent = work("c");
  const other = work("d", "visitor");
  const { others } = nextReads(
    current,
    ["e"],
    [current, older],
    [work("e"), other, recent, older, work("f", "third")],
  );
  assert.deepEqual(others, [older, recent, other]);
});

test("exhausting a two-work catalogue never brings the first work back", () => {
  const first = work("a");
  const last = work("b");
  assert.deepEqual(nextReads(last, ["a"], [last, first], [first, last]), {
    shared: [],
    others: [],
  });
});

test("only unread showcases by others with matching game IDs enter the shared shelf", () => {
  const current = work("a", "writer", 1);
  const own = work("b", "writer", 1);
  const other = work("c", "reader", 2);
  const shared = Array.from("defgh", (id) => work(id, id, 1));
  assert.deepEqual(
    nextReads(current, ["i"], [own], [other, work("i", "read", 1), ...shared]),
    { shared: shared.slice(0, 4), others: [own, other, shared[4]] },
  );
});
