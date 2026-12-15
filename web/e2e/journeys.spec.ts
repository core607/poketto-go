import { randomBytes } from "node:crypto";
import { test, expect, type Page } from "@playwright/test";

async function localOnly(page: Page, origin: string) {
  await page
    .context()
    .route("**/*", (route) =>
      new URL(route.request().url()).origin === origin
        ? route.continue()
        : route.abort(),
    );
}

async function signUp(page: Page) {
  const username = "visitor_" + randomBytes(10).toString("hex");
  await expect(button(page, "注册并继续")).toBeVisible();
  await page.getByLabel("用户名").fill(username);
  await page.getByLabel("密码").fill(randomBytes(18).toString("hex"));
  await button(page, "注册并继续").click();
  return username;
}

function button(page: Page, name: string) {
  return page.getByRole("button", { name, exact: true });
}

test("a guest tries the author's game picker and signs up to participate", async ({
  page: owner,
  browser,
  baseURL,
  request,
}) => {
  await localOnly(owner, baseURL!);
  await owner.goto("/register?next=/create?type=interactive");
  await signUp(owner);
  await owner.getByLabel("标题", { exact: true }).fill("旅行前的游戏签");
  await owner.getByLabel(/抽签选项/).fill("沿海列车\n晴天工坊");
  await button(owner, "保存并预览发布").click();
  const repost = owner.getByRole("checkbox", { name: /允许转载/ });
  await repost.check();
  const preview = owner.url();
  await button(owner, "确认发布").click();
  await expect(owner).toHaveURL(/\/p\/[a-f0-9]+$/);
  const path = new URL(owner.url()).pathname;

  const reader = await browser.newPage({ baseURL });
  try {
    await localOnly(reader, baseURL!);
    await reader.goto(path);
    await reader.getByLabel("筛选抽签范围").fill("晴天");
    await button(reader, "抽一款").click();
    await expect(reader.getByText("晴天工坊", { exact: true })).toBeVisible();
    await button(reader, "喜欢").click();
    await reader.getByRole("link", { name: /还没有账号/ }).click();
    const username = await signUp(reader);
    await button(reader, "确认喜欢").click();
    await expect(button(reader, "取消喜欢")).toBeVisible();
    await reader
      .getByRole("textbox", { name: "评论" })
      .fill("我抽到了晴天工坊。");
    await button(reader, "发送").click();
    await expect(reader.getByText("我抽到了晴天工坊。")).toBeVisible();
    await button(reader, "署名转发").click();
    await button(reader, "确认转发").click();
    await expect(button(reader, "取消转发")).toBeVisible();
    const catalogue = async () =>
      (await (await request.get("/api/users/" + username)).json()).posts.items;
    expect(await catalogue()).toMatchObject([
      { id: path.split("/").pop(), reposter: { username } },
    ]);

    await owner.goto("/inbox");
    const badge = owner.locator('[aria-label="有新消息"]:visible');
    await expect(badge).toBeVisible();
    await expect(owner.getByLabel("未读", { exact: true })).toHaveCount(3);
    await button(owner, "全部已读").click();
    await expect(button(owner, "没有未读消息")).toBeDisabled();
    await expect(badge).toHaveCount(0);
    expect((await (await owner.request.get("/api/inbox")).json()).unread).toBe(
      0,
    );

    await owner.goto(preview);
    await repost.uncheck();
    await button(owner, "确认更新公开版").click();
    await expect(owner).toHaveURL(path);
    await reader.reload();
    await expect(button(reader, "取消喜欢")).toBeVisible();
    await expect(reader.getByText("我抽到了晴天工坊。")).toBeVisible();
    await expect(reader.getByRole("button", { name: /转发/ })).toHaveCount(0);
    expect(await catalogue()).toEqual([]);
    await button(owner, "管理作品").click();
    await button(owner, "确认撤回作品").click();
    await expect(owner).toHaveURL("/mine");
  } finally {
    await reader.close();
  }
});

test("logging out in another tab clears even a dirty private editor", async ({
  page,
  context,
  baseURL,
}) => {
  await localOnly(page, baseURL!);
  await page.goto("/register?next=/create?type=note");
  await signUp(page);
  const text = "离开这个账号时不要留下的文字";
  const body = page.getByRole("textbox", { name: "正文", exact: true });
  await body.fill(text);
  const cached = () =>
    page.evaluate(
      (text) =>
        Object.values(sessionStorage).some((value) => value.includes(text)),
      text,
    );
  await expect.poll(cached).toBe(true);
  // A cancelled leave prompt must not keep a signed-out user's private data on screen.
  page.on("dialog", (dialog) => dialog.dismiss());
  const other = await context.newPage();
  await other.goto("/options");
  await button(other, "退出登录").click();
  await expect(other).toHaveURL("/discover");
  await expect(body).toHaveCount(0);
  await expect(
    page.getByRole("heading", { name: "登录 Poketto" }),
  ).toBeVisible();
  await expect.poll(cached).toBe(false);
  expect(
    (await (await page.request.get("/api/session")).json()).user,
  ).toBeNull();
});
