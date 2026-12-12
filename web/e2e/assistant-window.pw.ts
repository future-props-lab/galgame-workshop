// From web/: node_modules/.bin/playwright test -c e2e/playwright.config.ts
import { expect, test } from "@playwright/test";
import { fileURLToPath } from "node:url";
import { createServer, type ViteDevServer } from "vite";

let server: ViteDevServer;
test.beforeAll(async () => {
  server = await createServer({
    root: fileURLToPath(new URL("../", import.meta.url)),
    server: { host: "127.0.0.1", port: 0, strictPort: false, hmr: false },
    optimizeDeps: { entries: ["e2e/assistant-window.html"] },
  });
  await server.listen();
});
test.afterAll(async () => {
  await server?.close();
});

for (const width of [1280, 390]) {
  test(
    "shared window with account-scoped file and run actions at " + width,
    async ({ page }) => {
      await page.setViewportSize({ width, height: 860 });
      await page.emulateMedia({
        colorScheme: width === 390 ? "dark" : "light",
        reducedMotion: "reduce",
      });
      const entry = new URL(
        "e2e/assistant-window.html",
        server.resolvedUrls!.local[0],
      );
      const writes: string[] = [],
        outside: string[] = [],
        errors: string[] = [];
      page.on("pageerror", (error) => errors.push(error.message));
      const conversation = {
        id: "c",
        title: "fixture",
        agent_id: "codex",
        revision: 1,
        updated_at: "2026-12-01T10:00:00Z",
      };
      const run = {
        id: "running",
        conversation_id: "c",
        status: "running",
        mode: "agent",
        partial_text: "",
      };
      const content =
        "**safe** ![External](https://example.org/never.png) [bad](javascript:alert(1)) <script>alert(1)</script>";
      const detail = {
        conversation,
        messages: [
          {
            id: "m1",
            role: "assistant",
            content,
            created_at: conversation.updated_at,
            references: [],
          },
        ],
        actions: [],
      };
      let running = false;
      let packageReads = 0;
      let runtimeReads = 0;
      let downloads = 0;
      function response(path: string) {
        if (path === "/v1/automation/runtime") {
          runtimeReads++;
          return { local_browser: true };
        }
        if (path === "/v1/code-agents")
          return {
            items: [
              {
                id: "codex",
                name: "Codex",
                available: true,
                model_catalog: "preset",
              },
            ],
          };
        if (path.endsWith("/runs/active"))
          return running ? { run, events: [] } : null;
        if (path.endsWith("/runs/running")) return { run, events: [] };
        if (path.endsWith("/conversations")) return { items: [conversation] };
        if (path.endsWith("/c")) return detail;
        if (path.endsWith("/runs")) return [];
        if (path.endsWith("/files"))
          return {
            items: [{ name: "large.txt", kind: "outputs", bytes: 1100000 }],
          };
        return { items: [] };
      }
      await page.route("**/*", async (route) => {
        const request = route.request(),
          url = new URL(request.url());
        if (url.origin !== entry.origin) {
          outside.push(request.url());
          return route.abort();
        }
        if (url.pathname.endsWith(".fpllive2d")) {
          packageReads++;
          return route.fulfill({ status: 404 });
        }
        if (url.pathname.includes("amadeus-stage-poster"))
          return route.fulfill({ status: 404 });
        if (url.pathname.startsWith("/brand/"))
          return route.fulfill({
            status: 200,
            contentType: "image/svg+xml",
            body: '<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48"><circle cx="24" cy="24" r="16" fill="#d86749"/></svg>',
          });
        if (!url.pathname.startsWith("/v1/")) return route.continue();
        if (url.pathname === "/v1/amadeus/conversations/c/files/outputs/large.txt") {
          downloads++;
          return route.fulfill({ contentType: "text/plain", body: "test file" });
        }
        if (request.method() === "POST") writes.push(url.pathname);
        return route.fulfill({ json: response(url.pathname) });
      });
      await page.goto(entry.href);
      await expect(page.locator(".amadeus-message strong")).toHaveText("safe");
      const portrait = page.locator(
        '.amadeus-header [data-avatar-camera="avatar"]',
      );
      await expect(portrait).toHaveAccessibleName("Amadeus：待命");
      await expect(portrait).toHaveAttribute("data-avatar-renderer", "poster");
      expect(packageReads).toBe(0);
      const expand = page.getByRole("button", { name: "展开数字人" });
      await expand.press("Enter");
      const stage = page.locator('[data-avatar-camera="stage"]');
      await expect(stage).toHaveAttribute(
        "data-avatar-renderer",
        "placeholder",
      );
      await expect(stage).toHaveAccessibleName("Amadeus：待命");
      await expect(stage.locator("canvas")).toHaveCount(0);
      await expect.poll(() => packageReads).toBe(1);
      await page.getByRole("button", { name: "折叠数字人" }).press("Space");
      await expect(stage).toHaveCount(0);
      await page.emulateMedia({ reducedMotion: "no-preference" });
      await expect.poll(() => packageReads).toBe(2);
      await expect(portrait).toHaveAttribute("data-avatar-renderer", "poster");
      await expect(
        page.getByRole("link", { name: "External" }),
      ).toHaveAttribute("rel", "noreferrer");
      await expect(
        page.locator(
          '.amadeus-message img,.amadeus-message script,.amadeus-message a[href^="javascript"]',
        ),
      ).toHaveCount(0);
      await expect(page.locator('[aria-label="置顶消息"]')).toHaveCount(1);
      const input = page.getByLabel("向 Amadeus 提问");
      await input.fill("private");
      expect(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth + 1,
        ),
      ).toBe(true);
      const files = page.getByRole("button", { name: "会话文件", exact: true });
      const folder = page.getByRole("button", { name: "在访达中打开目录" });
      const preview = page.getByRole("button", { name: "预览", exact: true });
      await files.click();
      await expect(preview).toBeVisible();
      expect(runtimeReads).toBe(0);
      await expect(folder).toHaveCount(0);
      const download = page.waitForEvent("download");
      await page.getByRole("button", { name: "下载", exact: true }).click();
      expect((await download).suggestedFilename()).toBe("large.txt");
      expect(downloads).toBe(1);
      await preview.click();
      await expect(page.getByText("预览文件不能超过 1 MiB")).toBeVisible();
      running = true;
      await page.evaluate(() =>
        window.dispatchEvent(new Event("switch-account")),
      );
      const stop = page.getByRole("button", { name: "停止", exact: true });
      await expect(stop).toBeVisible();
      await expect(input).toHaveValue("");
      await expect(page.locator(".amadeus-message strong")).toHaveText("safe");
      await expect(page.locator('[aria-label="置顶消息"]')).toHaveCount(0);
      await stop.click();
      await files.click();
      await expect(preview).toBeVisible();
      expect(runtimeReads).toBe(0);
      await expect(folder).toHaveCount(0);
      expect(writes).toEqual([
        "/v1/amadeus/conversations/c/runs/running/cancel",
      ]);
      expect(outside).toEqual([]);
      expect(errors).toEqual([]);
    },
  );
}
