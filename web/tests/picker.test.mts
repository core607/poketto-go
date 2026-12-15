import assert from "node:assert/strict";
import test from "node:test";
import { filterChoices, parseChoices, withLibraryTags } from "../lib/picker.ts";

test("plain lines remain usable and untagged choices are available by default", () => {
  const items = parseChoices(" 沿海列车\r\n\r\n晴天工坊\n");
  assert.deepEqual(items, [{ name: "沿海列车" }, { name: "晴天工坊" }]);
  assert.deepEqual(filterChoices(items), items);
  assert.deepEqual(filterChoices(items, { query: " 晴天 " }), [items[1]]);
  assert.deepEqual(filterChoices(items, { minutes: 90 }), []);
  assert.deepEqual(filterChoices(items, { mood: "放松" }), []);
});

test("optional tags can appear independently and leave punctuation within titles intact", () => {
  assert.deepEqual(
    parseChoices(
      "博物馆 · 新馆 · 17 分钟 · 放松\n列车·冒险\n开花 · 40分钟\n星空 · 番外\n站台 · 0分钟",
    ),
    [
      { name: "博物馆 · 新馆", minutes: 17, mood: "放松" },
      { name: "列车", mood: "冒险" },
      { name: "开花", minutes: 40 },
      { name: "星空 · 番外" },
      { name: "站台 · 0分钟" },
    ],
  );
});

test("duration is an inclusive budget combined with mood and keyword", () => {
  const items = parseChoices(
    "A · 20分钟 · 放松\nB · 40分钟 · 冒险\nC · 90分钟 · 冒险\nD · 放松",
  );
  assert.deepEqual(filterChoices(items, { minutes: 20 }), [items[0]]);
  assert.deepEqual(filterChoices(items, { minutes: 40, mood: "冒险" }), [
    items[1],
  ]);
  assert.deepEqual(
    filterChoices(items, { minutes: 90, mood: "冒险", query: "c" }),
    [items[2]],
  );
  assert.deepEqual(filterChoices(items, { mood: "放松" }), [
    items[0],
    items[3],
  ]);
});

test("only exact unique names reuse author tags without adding games or replacing library IDs", () => {
  const games = [
    { appId: 20, name: "Rail" },
    { appId: 21, name: "rail" },
    { appId: 22, name: "Rail II" },
    { appId: 23, name: "Coast" },
  ];
  const author = parseChoices(
    "Rail · 18分钟 · 放松\nForest · 10分钟\nCoast · 放松\nCoast · 冒险",
  );
  author[0].appId = 99;
  const personal = withLibraryTags(games, author);
  assert.deepEqual(personal, [
    { appId: 20, name: "Rail", minutes: 18, mood: "放松" },
    ...games.slice(1),
  ]);
  assert.equal(author[0].appId, 99);
  assert.deepEqual(games[0], { appId: 20, name: "Rail" });
});
