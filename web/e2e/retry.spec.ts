import { expect, test } from "@playwright/test";

test.beforeEach(async ({ context, baseURL }) => {
  await context.route("**/*", (route) =>
    new URL(route.request().url()).origin === baseURL
      ? route.continue()
      : route.abort(),
  );
});

test.describe("public read retry", () => {
  test("recovers from a dropped connection and a gateway outage", async ({
    page,
    baseURL,
  }) => {
    let calls = 0;
    await page.route(baseURL + "/api/authors?*", (route) => {
      calls++;
      if (calls === 1) return route.abort("connectionreset");
      if (calls === 3) return route.fulfill({ status: 502 });
      return route.fulfill({ json: { items: [] } });
    });
    await page.goto("/authors");
    const empty = page.getByText("还没有公开作品的创作者");
    await expect(empty).toBeVisible();
    expect(calls).toBe(2);
    await page.reload();
    await expect(empty).toBeVisible();
    expect(calls).toBe(4);
  });

  test("stops after two attempts and keeps manual retry available", async ({
    page,
    baseURL,
  }) => {
    let calls = 0;
    await page.route(baseURL + "/api/feed?*", (route) => {
      calls++;
      if (calls <= 2) return route.fulfill({ status: calls === 1 ? 503 : 504 });
      return route.fulfill({ json: { items: [] } });
    });
    await page.goto("/discover");
    const retry = page.getByRole("button", { name: "重试" });
    await expect(retry).toBeVisible();
    expect(calls).toBe(2);
    await retry.click();
    await expect(page.locator(".streamTabs")).toBeVisible();
    expect(calls).toBe(3);
  });

  for (const status of [404, 429, 500, 503]) {
    test(
      "skips automatic retry for HTTP " +
        status +
        (status === 503 ? " with Retry-After" : ""),
      async ({ page, baseURL }) => {
        let calls = 0;
        await page.route(baseURL + "/api/authors?*", (route) => {
          calls++;
          return route.fulfill({
            status,
            headers: status === 503 ? { "Retry-After": "60" } : {},
          });
        });
        await page.goto("/authors");
        await expect(page.getByRole("button", { name: "重试" })).toBeVisible();
        if (status === 429)
          await expect(
            page.getByText("请求过于频繁，请稍后重试。"),
          ).toBeVisible();
        expect(calls).toBe(1);
      },
    );
  }

  test("drops a pending retry when the author page changes", async ({
    page,
    baseURL,
  }) => {
    await page.clock.install({ time: new Date("2026-01-01T00:00:00Z") });
    await page.clock.pauseAt(new Date("2026-01-01T01:00:00Z"));
    const first = baseURL + "/api/authors?page=1";
    let calls = 0;
    await page.route(baseURL + "/api/authors?*", (route) => {
      if (route.request().url() === first) {
        calls++;
        return route.fulfill({ status: 503 });
      }
      return route.fulfill({ json: { items: [] } });
    });
    const failed = page.waitForResponse(first);
    await page.goto("/authors");
    await failed;
    await page.evaluate(() => history.pushState(null, "", "?page=2"));
    await expect(page.getByText("还没有公开作品的创作者")).toBeVisible();
    await page.clock.runFor(1000);
    expect(calls).toBe(1);
    await page.clock.resume();
    await page.goBack();
    await expect(page.getByRole("button", { name: "重试" })).toBeVisible();
    expect(calls).toBe(3);
  });

  for (const path of [
    "/saved",
    "/following",
    "/authors?following=1",
    "/agents?oauth=" + "a".repeat(32),
  ]) {
    test(
      "does not repeat private reads on " + path,
      async ({ page, baseURL }) => {
        let calls = 0;
        await page.route(baseURL + "/api/session", (route) =>
          route.fulfill({
            json: {
              user: { username: "reader", displayName: "Reader" },
              csrf: "test",
              registration: true,
            },
          }),
        );
        await page.route(
          baseURL + "/api/{feed,authors,agents/consent}?*",
          (route) => {
            calls++;
            return route.fulfill({ status: 503 });
          },
        );
        await page.goto(path);
        await expect(
          page.getByRole("button", { name: /重试|重新检查/ }),
        ).toBeVisible();
        expect(calls).toBe(1);
      },
    );
  }
  test("never replays session checks or login submissions", async ({
    page,
    baseURL,
  }) => {
    let sessions = 0;
    let writes = 0;
    await page.route(baseURL + "/api/session", (route) => {
      sessions++;
      if (sessions === 1)
        return route.fulfill({ status: 503, json: { error: "会话检查失败" } });
      return route.fulfill({
        json: { user: null, csrf: "test", registration: true },
      });
    });
    await page.route(baseURL + "/api/login", (route) => {
      writes++;
      return route.fulfill({ status: 503, json: { error: "登录失败" } });
    });
    await page.goto("/login");
    await expect(page.getByText("会话检查失败")).toBeVisible();
    expect(sessions).toBe(1);
    await page.getByRole("button", { name: "重试" }).click();
    await page.getByPlaceholder("请输入用户名").fill("reader");
    await page.getByPlaceholder("请输入密码").fill("test-only-value");
    await page.locator("form button[type=submit]").click();
    await expect(page.getByText("登录失败")).toBeVisible();
    expect(writes).toBe(1);
  });
});
