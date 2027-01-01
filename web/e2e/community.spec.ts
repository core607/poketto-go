import { randomBytes } from "node:crypto";
import {
  test,
  expect,
  type APIRequestContext,
  type Page,
} from "@playwright/test";

test.beforeEach(async ({ context, baseURL }) => {
  await context.route("**/*", (route) => {
    const target = new URL(route.request().url());
    return target.origin === baseURL ? route.continue() : route.abort();
  });
});

async function register(
  api: APIRequestContext,
  origin: string,
  password = randomBytes(18).toString("hex"),
) {
  const username = "writer_" + randomBytes(10).toString("hex");
  const session = await api.get("/api/session");
  expect(session.status()).toBe(200);
  const result = await api.post("/api/register", {
    headers: { Origin: origin, "X-CSRF-Token": (await session.json()).csrf },
    data: { username, password },
    maxRedirects: 0,
  });
  expect(result.status()).toBe(200);
  return {
    username,
    headers: { Origin: origin, "X-CSRF-Token": (await result.json()).csrf },
  };
}

async function layout(page: Page) {
  await page.evaluate(() => document.fonts.ready.then(() => {}));
  const overflow = await page.evaluate(() => {
    const root = document.documentElement;
    const bad: string[] = [];
    if (root.scrollWidth > root.clientWidth + 1) bad.push("document");
    const controls = document.querySelectorAll(
      "main h1, .entryGame, .itemMeta h2, .itemMeta span, .library-row, dialog[open], dialog[open] button, .saveFooter button, .ownerBar a, .versionGrid button, .draftPhotos button, .publishPage > button",
    );
    for (const el of controls) {
      const box = el.getBoundingClientRect();
      if (box.width && (box.left < -1 || box.right > innerWidth + 1))
        bad.push(el.tagName + "." + el.className);
    }
    for (const meta of document.querySelectorAll(".itemMeta")) {
      const title = meta.querySelector("h2")?.getBoundingClientRect();
      const time = meta.querySelector("span")?.getBoundingClientRect();
      if (
        title &&
        time &&
        title.right > time.left + 1 &&
        title.bottom > time.top + 1
      )
        bad.push("overlapping game title and time");
    }
    return bad;
  });
  expect(overflow).toEqual([]);
}

test("only the marked account gets a Bot badge, even with identical names", async ({
  page,
  baseURL,
}) => {
  const displayName = "岛屿 Bot · " + "海边的观测站".repeat(4);
  const author = { username: "island", displayName, isBot: true };
  const reader = { username: "island_bot", displayName, isBot: false };
  const post = {
    id: "a".repeat(32),
    kind: "note",
    title: "潮汐表",
    body: "清晨涨潮",
    media: [],
    games: [],
    publishedAt: "2026-01-01T00:00:00Z",
    author,
    reposter: reader,
  };
  const comment = { body: "明天呢？", createdAt: post.publishedAt };
  await page.route(baseURL + "/api/feed?*", (route) =>
    route.fulfill({ json: { items: [post] } }),
  );
  await page.route(baseURL + "/api/posts/" + post.id + "?*", (route) =>
    route.fulfill({
      json: {
        post,
        comments: {
          items: [
            { ...comment, id: "1", author: reader },
            { ...comment, id: "2", author },
          ],
        },
      },
    }),
  );
  const badge = page.getByRole("img", { name: "Bot 账号" });
  await page.goto("/discover");
  await expect(badge).toHaveText("Bot");
  await expect(badge).toBeInViewport({ ratio: 0.99 });
  await expect(page.locator(".riverAuthor .byline")).toHaveAccessibleName(
    /Bot 账号/,
  );
  await expect(page.locator(".riverPost .quiet")).toContainText(displayName);
  await layout(page);
  await page.getByRole("heading", { name: post.title }).click();
  await expect(page.locator("#discussion .byline")).toHaveCount(2);
  await expect(
    page.locator("#discussion .byline").filter({ has: badge }),
  ).toHaveAttribute("href", "/u/island");
  await expect(
    page.locator("article.article .byline").first(),
  ).toHaveAccessibleName(/Bot 账号/);
  await layout(page);
  await page.goBack();
  await expect(page.locator(".riverAuthor .byline")).toHaveAccessibleName(
    /Bot 账号/,
  );
  [post.author, post.reposter] = [reader, author];
  await page.reload();
  await expect(page.locator(".riverPost .quiet")).toHaveAccessibleName(
    /Bot 账号.*转发/,
  );
  await expect(badge).toHaveCount(1);
  post.author = { ...reader, displayName: "原作站", isBot: true };
  await page.reload();
  await expect(badge).toHaveCount(2);
  await expect(page.locator(".riverPost .quiet")).toHaveAccessibleName(
    /岛屿.*Bot 账号.*转发/,
  );
  await expect(page.locator(".riverAuthor .byline")).toHaveAccessibleName(
    /原作站.*Bot 账号/,
  );

  await page.route(baseURL + "/api/search?*", (route) =>
    route.fulfill({
      json: {
        authors: { items: [reader, author] },
        games: { items: [] },
        posts: { items: [] },
      },
    }),
  );
  await page.goto("/search?q=Bot");
  await expect(page.locator(".people a")).toHaveCount(2);
  await expect(
    page.locator(".people a").filter({ has: badge }),
  ).toHaveAttribute("href", "/u/island");
  await expect(badge).toBeInViewport({ ratio: 0.99 });
  await layout(page);
  await page.route(baseURL + "/api/authors", (route) =>
    route.fulfill({
      json: { items: [{ ...author, displayName: "", works: 1 }] },
    }),
  );
  await page.goto("/welcome");
  await expect(page.locator(".oneDoor")).toHaveAccessibleName(
    "查看 island（Bot 账号） 的主页",
  );
  await expect(page.locator(".doorSig b")).toContainText("island");
});

test("the profile and share card keep the account badge across themes", async ({
  page,
  baseURL,
}) => {
  const { username } = await register(page.request, baseURL!);
  const profile = await (
    await page.request.get("/api/users/" + username)
  ).json();
  expect(profile.isBot).toBe(false);
  await page.goto("/options");
  const account = page.locator(`.account-route[href="/u/${username}"]`);
  await expect(account).toContainText(username);
  const badge = page.getByRole("img", { name: "Bot 账号" });
  await expect(badge).toHaveCount(0);
  await page.getByRole("switch", { name: "深色模式" }).click();
  await page.route(baseURL + "/api/session", async (route) => {
    const response = await route.fetch();
    const json = await response.json();
    json.user.isBot = true;
    await route.fulfill({ response, json });
  });
  await page.reload();
  await expect(account.getByRole("img", { name: "Bot 账号" })).toBeInViewport({
    ratio: 0.99,
  });
  const bot = { ...profile, displayName: "观测站", isBot: true };
  await page.route(baseURL + "/api/users/" + username + "?*", (route) =>
    route.fulfill({ json: bot }),
  );
  await account.click();
  await expect(page.locator("h1").filter({ has: badge })).toContainText(
    "观测站",
  );
  await page.route(baseURL + "/api/world/" + username + "?*", (route) =>
    route.fulfill({ json: bot }),
  );
  for (const theme of ["sea", "print", "tools", "night", "fern", "peach"]) {
    bot.worldTheme = theme;
    await page.goto("/world/" + username);
    await expect(page.locator("h1").filter({ has: badge })).toContainText(
      "观测站",
    );
    await layout(page);
  }
  await page.route(baseURL + "/api/inbox?*", (route) =>
    route.fulfill({
      json: {
        items: [
          {
            id: "1",
            kind: "follow",
            actor: bot,
            read: true,
            createdAt: "2026-01-01T00:00:00Z",
          },
          {
            id: "2",
            kind: "follow",
            actor: { ...profile, displayName: "北岸" },
            read: true,
            createdAt: "2026-01-01T00:00:00Z",
          },
        ],
      },
    }),
  );
  await page.goto("/inbox");
  const notices = page.locator(".notification");
  await expect(notices.first()).toHaveAccessibleName(
    /观测站.*Bot 账号.*关注了你/,
  );
  await expect(notices.nth(1)).toHaveAccessibleName(/^北岸\s*关注了你/);
  await expect(notices.nth(1).locator(".botBadge")).toHaveCount(0);
});

test("a guest reads through the author without looping; a new account starts fresh", async ({
  request,
  page,
  baseURL,
}) => {
  const { username, headers } = await register(request, baseURL!);
  async function publish(title: string, kind = "note") {
    const saved = await request.post("/api/notes/save", {
      headers,
      multipart: { title, body: "晚饭时的雨声", kind },
    });
    expect(saved.status()).toBe(200);
    const { id, revision } = await saved.json();
    const published = await request.post("/api/notes/" + id + "/publish", {
      headers,
      data: { revision, version: 0, confirm: true },
    });
    expect(published.status()).toBe(200);
    return "/p/" + (await published.json()).id;
  }
  const rain = await publish("厨房的雨声", "audio");
  const cabbage = await publish("白菜");
  const rice = await publish("番茄饭");
  const links = page.locator("article.article a.mini");
  await page.goto(rice);
  await expect(links.first()).toHaveAttribute("href", cabbage);
  await page
    .locator('article.article a.byline[href="/u/' + username + '"]')
    .click();
  await page.locator('main a[href="' + cabbage + '"]').click();
  await expect(links.first()).toHaveAttribute("href", rain);
  await expect(
    page.locator('article.article a.mini[href="' + rice + '"]'),
  ).toHaveCount(0);
  await page.reload();
  await expect(links.first()).toHaveAttribute("href", rain);
  await layout(page);

  // Register directly so the old guest history is still present on reload.
  await register(page.request, baseURL!);
  await page.reload();
  await expect(links.first()).toHaveAttribute("href", rice);
  await links.first().click();
  await expect(page).toHaveURL(rice);
  await expect(links.first()).toHaveAttribute("href", rain);
  await page.goBack();
  await expect(page).toHaveURL(cabbage);
  await expect(links.first()).toHaveAttribute("href", rain);
  await expect(
    page.locator('article.article a.mini[href="' + rice + '"]'),
  ).toHaveCount(0);
});

test("empty Discover filters lead to their own creation flow or back to all works", async ({
  page,
  baseURL,
}) => {
  await page.route(baseURL + "/api/feed?*", (route) =>
    route.fulfill({
      json: { items: [], more: false, topicAuthors: 0, topicWorks: 0 },
    }),
  );
  await page.goto("/discover");
  const empty = page.locator(".pub-empty");
  for (const [tab, target] of [
    ["笔记", "/create?type=note"],
    ["展柜", "/steam/create"],
    ["相册", "/create?type=album"],
    ["互动", "/create?type=interactive"],
    ["声音", "/create?type=audio"],
  ]) {
    await page.locator(".riverNav").getByRole("link", { name: tab }).click();
    await expect(empty.getByRole("heading")).toContainText(tab);
    await expect(empty.locator(".pill")).toHaveAttribute("href", target);
    await expect(empty.getByRole("link", { name: "查看全部" })).toHaveAttribute(
      "href",
      "/discover",
    );
    await layout(page);
  }
  await empty.getByRole("link", { name: "做一段旋律" }).click();
  await expect(page).toHaveURL("/create?type=audio");
  await expect(
    page.getByRole("heading", { name: "登录 Poketto" }),
  ).toBeVisible();
  await page.goBack();
  await empty.getByRole("link", { name: "查看全部" }).click();
  await expect(page).toHaveURL("/discover");
  await expect(page.locator(".firstPost")).toBeVisible();

  await register(page.request, baseURL!);
  await page.goto("/discover?kind=album");
  await empty.getByRole("link", { name: "整理一本相册" }).click();
  await expect(page.getByRole("heading", { name: "新建相册" })).toBeVisible();
  await page.goto("/saved?kind=album");
  await expect(empty.getByRole("heading")).toHaveText("这里还没有这种作品");
  await expect(empty.locator('a[href^="/create"]')).toHaveCount(0);
});

test("a reader finds and follows a writer while later edits remain private", async ({
  request,
  page,
  baseURL,
}) => {
  const { username, headers } = await register(request, baseURL!);
  await register(page.request, baseURL!);
  const title = "去海边的无名列车 · " + username;
  const publicText = "带着旧相机坐到终点站。";
  const later = "只写给自己的另一个结尾";
  const saved = await request.post("/api/notes/save", {
    headers,
    multipart: { title, body: publicText, kind: "note" },
  });
  expect(saved.status()).toBe(200);
  const { id, revision } = await saved.json();
  const privatePath = "/api/notes/" + id;
  expect((await page.request.get(privatePath)).status()).toBe(404);
  const published = await request.post(privatePath + "/publish", {
    headers,
    data: { revision, version: 0, confirm: true },
  });
  expect(published.status()).toBe(200);
  const post = await published.json();
  const path = "/p/" + post.id;
  const update = await request.post("/api/notes/save", {
    headers,
    multipart: { id, revision, title, kind: "note", body: later },
  });
  expect(update.status()).toBe(200);
  expect((await (await request.get(privatePath)).json()).body).toBe(later);

  await page.goto("/discover");
  await page.getByRole("heading", { name: title, exact: true }).click();
  await expect(page).toHaveURL(path);
  await expect(page.locator("main")).toContainText(publicText);
  await expect(page.locator("main")).not.toContainText(later);
  await layout(page);
  await page
    .locator('article.article a.byline[href="/u/' + username + '"]')
    .click();
  await expect(page).toHaveURL("/u/" + username);
  await page.getByRole("button", { name: "关注", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "已关注", exact: true }),
  ).toBeVisible();
  await layout(page);
  await page.getByRole("link", { name: "全部作品", exact: true }).click();
  await expect(page).toHaveURL("/u/" + username + "/all#works");
  await expect(page.locator("main")).toContainText(title);
  await page.goto("/following");
  await page.getByRole("heading", { name: title, exact: true }).click();
  await expect(page).toHaveURL(path);
  await expect(
    page.getByRole("button", { name: "已关注", exact: true }),
  ).toBeVisible();
  const withdrawn = await request.post("/api/posts/" + post.id + "/unpublish", {
    headers,
    data: { version: post.version },
  });
  expect(withdrawn.status()).toBe(200);
  await page.reload();
  await expect(page.locator("main")).toContainText("内容不存在或已撤回");
  expect((await page.request.get("/api/posts/" + post.id)).status()).toBe(404);
  expect((await (await request.get(privatePath)).json()).body).toBe(later);
});

test("long Steam names and playtime fit from the private library through public withdrawal", async ({
  page,
  request,
  baseURL,
}) => {
  await register(page.request, baseURL!);
  await page.goto("/steam");
  await page.getByRole("button", { name: "使用示例游戏库" }).click();
  const game =
    "海岬观测站 Observation Deck at the Edge of the Sea · 北回归线以南的最后一班列车";
  const longRow = page.locator(".library-row").filter({ hasText: game });
  await expect(longRow).toContainText("1234.5 小时");
  await expect(
    page.getByText(/NorthWindExpressUntilTheVeryLastLight/),
  ).toBeVisible();
  await layout(page);
  await page.getByRole("link", { name: "制作我的展柜" }).click();
  const title = "春天的铁路时刻表 · " + "AcrossTheSea".repeat(8) + " 小站特辑";
  await page.getByLabel("展柜标题").fill(title);
  await expect(page.getByRole("checkbox", { name: game })).toBeChecked();
  const search = page.getByRole("searchbox").first();
  await page.getByRole("checkbox", { name: game }).uncheck();
  await search.fill("北回归线");
  await expect(page.getByRole("checkbox", { name: game })).not.toBeChecked();
  await page.getByRole("checkbox", { name: game }).check();
  await search.fill("苔藓");
  await search.clear();
  await expect(page.getByRole("checkbox", { name: game })).toBeChecked();
  await page.getByLabel("在展柜上公开游玩时长").check();
  await layout(page);
  await page.getByRole("button", { name: "预览发布" }).click();
  await expect(page.getByRole("heading", { name: title })).toBeVisible();
  await expect(page.getByRole("heading", { name: game })).toBeVisible();
  await expect(
    page.locator(".entryGame").filter({ hasText: game }),
  ).toContainText("1234.5 小时");
  await layout(page);
  await page.getByRole("button", { name: "确认发布" }).click();
  await expect(page).toHaveURL(/\/p\/[a-f0-9]+$/);
  const path = "/api/posts/" + new URL(page.url()).pathname.split("/").pop();
  const guest = await request.get(path);
  expect(guest.status()).toBe(200);
  expect((await guest.json()).post.title).toBe(title);
  await expect(page.getByRole("heading", { name: game })).toBeVisible();
  await layout(page);
  await page.getByRole("button", { name: "管理作品" }).click();
  await page.getByRole("button", { name: "确认撤回作品" }).click();
  await expect(page).toHaveURL("/mine");
  expect((await request.get(path)).status()).toBe(404);
});

test("saving a profile leaves its separate share card closed until the owner confirms", async ({
  page,
  request,
  baseURL,
}) => {
  const { username } = await register(page.request, baseURL!);
  const card = "/api/world/" + username;
  const profile = "/api/users/" + username;
  const intro = "仅在名片出现的海边时刻表";
  await page.goto("/profile");
  await page.getByLabel("显示名称").fill("沿海的小站");
  await page.getByLabel("名片介绍").fill(intro);
  await page.getByRole("button", { name: "保存主页" }).click();
  await page.getByRole("button", { name: "确认保存" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect((await request.get(card)).status()).toBe(404);
  const community = await request.get(profile);
  expect(community.status()).toBe(200);
  expect(await community.text()).not.toContain(intro);
  await page.reload();
  await page.getByRole("button", { name: "管理分享" }).click();
  await page.getByRole("button", { name: "确认分享名片" }).click();
  const stop = page.getByRole("button", { name: "停止分享", exact: true });
  await expect(stop).toBeVisible();
  await layout(page);
  expect((await (await request.get(card)).json()).worldIntro).toBe(intro);
  await stop.click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect((await request.get(card)).status()).toBe(404);
  expect((await (await request.get(profile)).json()).displayName).toBe(
    "沿海的小站",
  );
});

test("a short note needs only a body and stays private", async ({
  page,
  request,
  baseURL,
}) => {
  await register(page.request, baseURL!);
  await page.goto("/create?type=note");
  const form = page.locator("form.privateEditor");
  const save = form.getByRole("button", { name: "保存私稿" });
  const body = form.getByRole("textbox", { name: "正文", exact: true });
  await expect(form.getByRole("textbox").first()).toHaveAccessibleName("正文");
  await expect(save).toBeDisabled();
  await body.fill("  \n ");
  await expect(save).toBeDisabled();
  await body.fill("<!-- private -->\n后面还有话");
  await page.getByRole("button", { name: "预览排版" }).click();
  await expect(form.locator(".proof h2")).toHaveText("未命名笔记");
  await form.getByRole("button", { name: "返回编辑" }).click();
  const entry = "## 这包豆子下次不买了\n手冲试了两次，尾韵发苦。";
  await body.fill(entry);
  page.once("dialog", (dialog) => dialog.accept());
  await page.reload();
  await form.getByRole("button", { name: "恢复文字", exact: true }).click();
  await expect(body).toHaveValue(entry);
  await layout(page);
  await save.click();
  await expect(page).toHaveURL(/\/notes\/[a-f0-9]{32}$/);
  const path = "/api" + new URL(page.url()).pathname;
  const result = await (await page.request.get(path)).json();
  expect(result.title).toBe("这包豆子下次不买了");
  expect(result.body).toBe(entry);
  expect(result.publication.active).toBe(false);
  expect((await request.get(path)).ok()).toBe(false);
  await page.reload();
  await expect(
    page.getByRole("heading", { name: result.title, exact: true }).first(),
  ).toBeVisible();
});

test("interrupted draft is recoverable and a stale edit cannot overwrite newer work", async ({
  page,
  baseURL,
}) => {
  const { headers } = await register(page.request, baseURL!);
  await page.goto("/create");
  const create = page.getByRole("link", { name: /写一篇笔记/ });
  await create.click();
  const title = page.getByLabel("标题", { exact: true });
  const body = page.getByRole("textbox", { name: "正文", exact: true });
  await title.fill("海风里没写完的信");
  await body.fill("窗边落了一只灰色的小鸟。");
  const back = page
    .locator("form")
    .getByRole("link", { name: "返回", exact: true });
  let warning = "";
  page.once("dialog", async (d) => {
    warning = d.message();
    await d.dismiss();
  });
  await back.click();
  expect(warning).toContain("还没保存");
  await expect(body).toHaveValue("窗边落了一只灰色的小鸟。");
  page.once("dialog", (d) => d.accept());
  await back.click();
  await create.click();
  await page.getByRole("button", { name: "恢复文字" }).click();
  await expect(title).toHaveValue("海风里没写完的信");
  await expect(body).toHaveValue("窗边落了一只灰色的小鸟。");
  await page.getByRole("button", { name: "保存私稿" }).click();
  await expect(page).toHaveURL(/\/notes\/[a-f0-9]{32}$/);
  const notePath = new URL(page.url()).pathname;
  await page.getByRole("link", { name: "编辑", exact: true }).click();
  await expect(page.getByRole("button", { name: "恢复文字" })).toHaveCount(0);
  await body.fill("我还想说，记得带伞。");
  const current = await (await page.request.get("/api" + notePath)).json();
  const competing = await page.request.post("/api/notes/save", {
    headers,
    multipart: {
      id: current.id,
      revision: current.revision,
      title: current.title,
      kind: "note",
      body: "另一处已保存的结尾。",
    },
  });
  expect(competing.status()).toBe(200);
  await page.getByRole("button", { name: "保存私稿" }).click();
  await expect(page.locator("form").getByRole("alert")).toContainText(
    "没有覆盖",
  );
  await expect(body).toHaveValue("我还想说，记得带伞。");
  page.once("dialog", (d) => d.accept());
  await page.reload();
  await expect(page.locator("form")).toContainText("原稿已有新版本");
  await page.getByRole("button", { name: "恢复文字" }).click();
  await expect(body).toHaveValue("我还想说，记得带伞。");
  await page.getByRole("button", { name: "保存私稿" }).click();
  await expect(page.locator("form").getByRole("alert")).toContainText(
    "没有覆盖",
  );
  await layout(page);
  await page.getByRole("button", { name: /文字另存为新稿/ }).click();
  await expect(page.locator("article .prose")).toHaveText(
    "我还想说，记得带伞。",
  );
  expect(new URL(page.url()).pathname).not.toBe(notePath);
  expect((await (await page.request.get("/api" + notePath)).json()).body).toBe(
    "另一处已保存的结尾。",
  );
});

test("the owner reads before editing, restores a version and selects a single public photo", async ({
  page,
  request,
  baseURL,
}) => {
  await register(page.request, baseURL!);
  await page.goto("/create");
  await page.getByRole("link", { name: /写一篇笔记/ }).click();
  await page.getByLabel("标题", { exact: true }).fill("沿海公路上的两种蓝");
  const body = page.getByRole("textbox", { name: "正文", exact: true });
  await body.fill("天刚亮，海面像一块**蓝玻璃**。");
  await page.getByText("简介和版本说明（选填）").click();
  await page.getByLabel(/版本说明/).fill("清晨初稿");
  const photos = (
    await page.evaluate(() =>
      ["#8bbbee", "#0055aa"].map((color) => {
        const canvas = document.createElement("canvas");
        canvas.width = canvas.height = 4;
        const ctx = canvas.getContext("2d")!;
        ctx.fillStyle = color;
        ctx.fillRect(0, 0, 4, 4);
        return canvas.toDataURL("image/png").split(",")[1];
      }),
    )
  ).map((data, i) => ({
    name: "sea" + i + ".png",
    mimeType: "image/png",
    buffer: Buffer.from(data, "base64"),
  }));
  await page.getByLabel(/添加照片/).setInputFiles(photos);
  await expect(page.locator(".draftPhotos img")).toHaveCount(2);
  await layout(page);
  await page.getByRole("button", { name: "保存私稿" }).click();
  await expect(page).toHaveURL(/\/notes\/[a-f0-9]{32}$/);
  const notePath = new URL(page.url()).pathname;
  await page.goto("/mine");
  await page.locator('a.item-link[href="' + notePath + '"]').click();
  await expect(page).toHaveURL(notePath);
  const reader = page.locator("article.ownerView");
  await expect(reader.locator("strong")).toHaveText("蓝玻璃");
  await expect(page.locator("main textarea")).toHaveCount(0);
  await expect(reader.locator("img")).toHaveCount(2);
  await layout(page);
  await reader.getByRole("link", { name: "编辑", exact: true }).click();
  await body.fill("傍晚已经看不到海了。");
  await page.getByLabel(/版本说明/).fill("傍晚修订");
  await page.getByRole("button", { name: "移除照片 2" }).click();
  await page.getByRole("button", { name: "保存私稿" }).click();
  await expect(reader).toContainText("傍晚已经看不到海了。");
  await expect(reader.locator("img")).toHaveCount(1);
  await reader.getByRole("link", { name: "版本历史" }).click();
  await expect(page.getByRole("button", { name: /傍晚修订/ })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  const restore = page.getByRole("button", { name: "恢复到此版本" });
  await expect(restore).toHaveCount(0);
  await page.getByRole("button", { name: /清晨初稿/ }).click();
  await expect(page.locator("article strong")).toHaveText("蓝玻璃");
  await layout(page);
  await restore.click();
  const before = await (await page.request.get("/api" + notePath)).json();
  expect(before.body).toBe("傍晚已经看不到海了。");
  await page.getByRole("button", { name: "确认恢复" }).click();
  await expect(reader.locator("img")).toHaveCount(2);
  const history = await (
    await page.request.get("/api" + notePath + "/history")
  ).json();
  expect(history.items).toHaveLength(3);
  expect(history.items[1].revision).toBe(before.revision);
  await reader.getByRole("link", { name: "预览发布" }).click();
  const second = page.getByRole("button", { name: "公开第 2 张照片" });
  await expect(second).toHaveAttribute("aria-pressed", "false");
  await expect(page.locator("article.proof img")).toHaveCount(0);
  await second.click();
  await expect(page.locator("article.proof img")).toHaveCount(1);
  await layout(page);
  await page.getByRole("button", { name: "确认发布" }).click();
  await expect(page).toHaveURL(/\/p\/[a-f0-9]+$/);
  const id = new URL(page.url()).pathname.split("/").pop();
  const { post } = await (await request.get("/api/posts/" + id)).json();
  expect(post.media).toHaveLength(1);
  const published = await request.get(post.media[0]);
  expect(published.status()).toBe(200);
  expect(await published.body()).toEqual(photos[1].buffer);
  await expect(page.locator("article.article .prose strong")).toHaveText(
    "蓝玻璃",
  );
  await layout(page);
  await page.getByRole("button", { name: "管理作品" }).click();
  await page.getByRole("button", { name: "确认撤回作品" }).click();
  await expect(page).toHaveURL("/mine");
  expect((await request.get(post.media[0])).status()).toBe(404);
  await page.goto(notePath);
  await expect(reader.locator("img")).toHaveCount(2);
});

const consentId = "a".repeat(32);
const consentPage = "/agents?oauth=" + consentId;
const consentAPI = "/api/agents/consent";
const consentQuery = consentAPI + "?id=" + consentId;
const client = {
  name: "<b>海边助手</b>",
  redirectURI: "https://client.example/callback?app=" + "a".repeat(64),
  requested: ["read", "media", "write"],
  workspace: true,
  sbSave: true,
  link: "other",
};

test("signing in resumes OAuth without approving any permissions", async ({
  page,
  baseURL,
  request,
}) => {
  const password = randomBytes(18).toString("hex");
  const { username } = await register(request, baseURL!, password);
  const destination = client.redirectURI + "&code=example";
  const submitted: unknown[] = [];
  await page.route(destination, (route) => route.fulfill({ body: "ok" }));
  await page.route(baseURL + consentQuery, (route) =>
    route.fulfill({ json: client }),
  );
  await page.route(baseURL + consentAPI, (route) => {
    submitted.push(route.request().postDataJSON());
    return route.fulfill({ json: { redirect: destination } });
  });
  await page.goto(consentPage);
  await page.getByLabel("用户名").fill(username);
  await page.getByLabel("密码").fill(password);
  await page.getByRole("button", { name: "登录" }).click();
  await expect(page.getByText("@" + username)).toBeVisible();
  await expect(page).toHaveURL(consentPage);
  await expect(page.getByText(client.name)).toBeVisible();
  await expect(page.getByText(/未经验证/)).toBeVisible();
  await expect(page.getByText(client.redirectURI)).toBeVisible();
  await expect(page.getByRole("switch", { checked: false })).toHaveCount(3);
  await expect(page.getByRole("switch")).toHaveCount(3);
  const allow = page.getByRole("button", { name: "允许所选权限" });
  await expect(allow).toBeDisabled();
  await layout(page);
  await page.getByRole("switch", { name: "读取我的笔记" }).click();
  await page.reload();
  await expect(allow).toBeDisabled();
  await page.getByLabel(/连接备注/).fill("桌面");
  await page.getByRole("switch", { name: "读取我的笔记" }).click();
  expect(submitted).toEqual([]);
  const post = page.waitForRequest(baseURL + consentAPI);
  await allow.click();
  await expect(page).toHaveURL(destination);
  expect(!!(await post).headers()["x-csrf-token"]).toBe(true);
  expect(submitted).toEqual([
    {
      id: consentId,
      approve: true,
      alias: "桌面",
      workspacePolicy: "key-v1",
      read: true,
      media: false,
      write: false,
      profile: false,
      steam: false,
      draft: false,
      link: "",
    },
  ]);
});

test("a failed decision stays on Poketto and denial sends no grants", async ({
  page,
  baseURL,
}) => {
  await register(page.request, baseURL!);
  const destination = client.redirectURI + "&error=access_denied";
  await page.route(destination, (route) => route.fulfill({ body: "ok" }));
  await page.route(baseURL + consentQuery, (route) =>
    route.fulfill({ json: client }),
  );
  await page.route(baseURL + consentAPI, (route) =>
    route.fulfill({ json: { redirect: destination } }),
  );
  await page.route(
    baseURL + consentAPI,
    (route) =>
      route.fulfill({
        status: 409,
        json: { error: "请刷新页面", redirect: destination },
      }),
    { times: 1 },
  );
  await page.goto(consentPage);
  await page.getByRole("switch", { name: "读取我的笔记" }).click();
  await page.getByRole("button", { name: "允许所选权限" }).click();
  const alert = page.getByRole("main").getByRole("alert");
  await expect(alert).toContainText("请刷新页面");
  await expect(page).toHaveURL(consentPage);
  await page.getByRole("button", { name: "重新检查" }).click();
  await page.getByRole("switch", { name: "读取我的笔记" }).click();
  const post = page.waitForRequest(baseURL + consentAPI);
  await page.getByRole("button", { name: "拒绝连接" }).click();
  await expect(page).toHaveURL(destination);
  expect((await post).postDataJSON()).toEqual({
    id: consentId,
    approve: false,
  });
  await page.route(baseURL + consentQuery, (route) =>
    route.fulfill({ status: 404, json: { error: "请求已过期" } }),
  );
  await page.goBack();
  await expect(alert).toContainText("请求已过期");
  await expect(page.getByRole("switch")).toHaveCount(0);
});

test("identify two OAuth connections and label just one", async ({
  page,
  baseURL,
}) => {
  await register(page.request, baseURL!);
  const keys = ["a", "b"].map((char) => ({
    id: char.repeat(32),
    alias: "",
    name: "Google Antigravity",
    oauth: true,
    read: true,
    expires: "2027-02-01",
  }));
  await page.route(baseURL + "/api/agents", (route) =>
    route.fulfill({
      json: { ...client, origin: "https://example.test", keys },
    }),
  );
  await page.route(baseURL + "/api/agents/alias", (route) => {
    const body = route.request().postDataJSON();
    expect(body).toEqual({ id: keys[1].id, previous: "", alias: "服务器" });
    keys[1].alias = body.alias;
    return route.fulfill({ json: { ok: true } });
  });
  await page.goto("/agents");
  await expect(page.getByText(/选择浏览器授权/)).toBeVisible();
  await expect(page.getByRole("button", { name: "创建钥匙" })).toHaveCount(0);
  await page.getByText(/应用不支持浏览器授权/).click();
  await expect(page.getByRole("button", { name: "创建钥匙" })).toBeVisible();
  await page.getByRole("button", { name: /备注 .*bbbbbbbbbb/ }).click();
  await page.getByRole("textbox", { name: /连接备注/ }).fill("服务器");
  await page.getByRole("button", { name: "保存备注" }).click();
  await expect(page.getByText(/服务器 · bbbbbbbbbb/)).toBeVisible();
  await page.reload();
  await expect(page.getByText(/Google Antigravity · aaaaaaaaaa/)).toBeVisible();
  await layout(page);
  await page.getByRole("button", { name: /撤销 服务器/ }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("服务器 · bbbbbbbbbb");
  await expect(dialog).toContainText("客户端名称未经验证 · Google Antigravity");
});

test("OAuth connections can be narrowed or revoked without rebinding Steam", async ({
  page,
  baseURL,
}) => {
  await register(page.request, baseURL!);
  await page.route(baseURL + "/api/agents", (route) =>
    route.fulfill({
      json: {
        ...client,
        origin: baseURL,
        keys: [
          {
            id: "sample",
            revision: 1,
            name: "助手",
            oauth: true,
            expires: "2027-01-01",
            read: true,
            media: true,
            stale: true,
          },
        ],
      },
    }),
  );
  await page.goto("/agents");
  await expect(page.getByText(/OAuth 连接/)).toBeVisible();
  await expect(page.getByRole("button", { name: "撤销 助手" })).toBeEnabled();
  await page.getByRole("button", { name: "管理权限 助手" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("switch")).toHaveCount(2);
  await expect(dialog.getByRole("switch", { name: "读取游戏库" })).toHaveCount(
    0,
  );
  await dialog.getByRole("switch", { name: "读取笔记图片" }).click();
  await layout(page);
  for (const action of ["update", "revoke"])
    await page.route(baseURL + "/api/agents/" + action, (route) =>
      route.fulfill({ json: { ok: true } }),
    );
  const update = page.waitForRequest("**/api/agents/update");
  await dialog.getByRole("button", { name: "保存权限" }).click();
  expect((await update).postDataJSON()).toMatchObject({
    id: "sample",
    revision: 1,
    read: true,
    media: false,
    steam: false,
    link: "",
  });
  await page.getByRole("button", { name: "撤销 助手" }).click();
  const revoke = page.waitForRequest("**/api/agents/revoke");
  await dialog.getByRole("button", { name: "确认撤销" }).click();
  expect((await revoke).postDataJSON()).toEqual({ id: "sample" });
});

test("workspace consent and private saves follow the selected permissions", async ({
  page,
  baseURL,
}) => {
  await register(page.request, baseURL!);
  await page.route("**/api/agents", async (route) => {
    const response = await route.fetch();
    await route.fulfill({
      response,
      json: { ...(await response.json()), workspace: true, sbSave: true },
    });
  });
  await page.goto("/agents");
  await page.getByRole("button", { name: "创建钥匙" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("switch")).toHaveCount(6);
  await expect(dialog).toContainText("使用同一把钥匙");
  await expect(dialog).toContainText("闲置 30 分钟");
  await dialog.getByLabel("钥匙名称").fill("家里");
  const create = dialog.getByRole("button", { name: "创建钥匙" });
  await expect(create).toBeDisabled();
  await dialog.getByRole("switch", { name: "读取我的笔记" }).click();
  await expect(create).toBeEnabled();
  await expect(dialog).not.toContainText("sb notes save");
  await dialog.getByRole("switch", { name: "新建和编辑笔记" }).click();
  await expect(dialog).toContainText("sb notes save");
  await layout(page);
  // The live server has workspaces off. A page showing them must be rejected.
  await page.unroute("**/api/agents");
  const submission = page.waitForRequest("**/api/agents/issue");
  await create.click();
  expect((await submission).postDataJSON().workspacePolicy).toBe("key-v1");
  await expect(dialog.getByRole("alert")).toContainText("请刷新页面");
  expect(
    (await (await page.request.get("/api/agents")).json()).keys,
  ).toHaveLength(0);
});

test("appearance persists and AI keys stay scoped, editable and revocable", async ({
  page,
  baseURL,
}) => {
  await register(page.request, baseURL!);
  await page.goto("/options");
  await page.getByRole("switch", { name: "深色模式" }).click();
  await page.getByRole("button", { name: "松针绿" }).click();
  await page.reload();
  await expect(page.getByRole("switch", { name: "深色模式" })).toBeChecked();
  await expect(page.getByRole("button", { name: "松针绿" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await layout(page);
  await page.locator('main a[href="/agents"]').click();
  await expect(page.getByText(/当前服务未启用离线工作区/)).toBeVisible();
  await page.getByRole("button", { name: "创建钥匙" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("switch", { checked: true })).toHaveCount(0);
  await dialog.getByLabel("钥匙名称").fill("书桌");
  const read = dialog.getByRole("switch", { name: "读取我的笔记" });
  const media = dialog.getByRole("switch", { name: "读取笔记图片" });
  await expect(media).toBeDisabled();
  await read.click();
  await media.click();
  await read.click();
  await expect(media).not.toBeChecked();
  await read.click();
  await layout(page);
  await dialog.getByRole("button", { name: "创建钥匙" }).click();
  await expect(
    page.getByRole("dialog", { name: "保存这把钥匙" }),
  ).toBeVisible();
  // Never pass the secret to an assertion, trace or test report.
  expect(
    await dialog
      .locator(".agent-secret code")
      .evaluate((el) => /^pkt_[0-9a-f]{64}$/.test(el.textContent ?? "")),
  ).toBe(true);
  await dialog.getByRole("button", { name: "我已保存，隐藏钥匙" }).click();
  await page.reload();
  await page.getByRole("button", { name: "管理权限 书桌" }).click();
  await expect(read).toBeChecked();
  await expect(dialog.getByRole("switch", { checked: true })).toHaveCount(1);
  await media.click();
  await dialog.getByRole("button", { name: "保存权限" }).click();
  await expect(page.locator(".scopeInfo")).toContainText("读取笔记图片");
  await page.getByRole("button", { name: "撤销 书桌" }).click();
  await dialog.getByRole("button", { name: "确认撤销" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.locator(".agent-key")).toHaveCount(0);
  const data = await page.request.get("/api/agents");
  expect(data.status()).toBe(200);
  expect((await data.json()).keys.length).toBe(0);
});

test("the owner sees hidden Markdown before choosing to publish", async ({
  page,
  baseURL,
  request,
}) => {
  await register(page.request, baseURL!);
  await page.goto("/create?type=note");
  await page.getByLabel("标题", { exact: true }).fill("旅途");
  await page
    .getByLabel("正文", { exact: true })
    .fill(
      "港口\n\n<!-- 仅作为示例的注释 -->\n\n![图片](https://example.org/private)",
    );
  await page.getByRole("button", { name: "保存并预览发布" }).click();
  const publish = page.getByRole("button", { name: "确认发布" });
  await expect(publish).toBeDisabled();
  await expect(page.getByText(/仅作为示例的注释/)).toBeVisible();
  await page.getByRole("checkbox", { name: /我已检查原文/ }).check();
  await publish.click();
  await expect(page).toHaveURL(/\/p\/[a-f0-9]+$/);
  const url = "/api/posts/" + new URL(page.url()).pathname.split("/").pop();
  const result = await (await request.get(url)).json();
  expect(result.post.body).toContain("仅作为示例的注释");
  await page.goto("/discover");
  const article = page.locator("article").filter({
    has: page.locator(
      '[href="' + new URL(baseURL!).pathname + "p/" + result.post.id + '"]',
    ),
  });
  await expect(article).toContainText("港口");
  await expect(article).not.toContainText("仅作为示例的注释");
});
