// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import { AccountAccessProvider } from "../src/platform/auth/AccountAccess";

vi.mock("@fpl/core-ui/lifecycle", () => ({
  withEditorRequest: (_app: string, request: Request, send: typeof fetch) =>
    send(request),
  addApplicationBuild: (request: Request) => request,
  observeApplicationBuild: vi.fn(),
}));
afterEach(() => {
  document.cookie = "dsh_galgame_workshop_csrf=; Max-Age=0";
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});
it("sends a revision-checked revocation through host OpenAPI and ignores a late rejection after account change", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
  vi.stubEnv("VITE_API_BASE", "https://galgame.invalid");
  document.cookie = "dsh_galgame_workshop_csrf=fixture";
  let reject!: (reason: Error) => void;
  const transport = vi.fn<typeof fetch>().mockImplementationOnce(
    () =>
      new Promise<Response>((_, fail) => {
        reject = fail;
      }),
  );
  vi.stubGlobal("fetch", transport);
  const { ProjectCertification } =
    await import("../src/features/accounts/ProjectCertification");
  const cache = new QueryClient();
  const invalidate = vi.spyOn(cache, "invalidateQueries");
  const host = document.createElement("div");
  const root = createRoot(host);
  const render = (owner: string) =>
    act(() =>
      root.render(
        <QueryClientProvider client={cache}>
          <AccountAccessProvider
            userId={owner}
            permissions={["content.write", "projects.certify"]}
          >
            <ProjectCertification
              kind="galgame"
              project={{
                id: "story",
                title: "剧本",
                revision: 9,
                is_official: true,
              }}
              queryKey={["stories"]}
            />
          </AccountAccessProvider>
        </QueryClientProvider>,
      ),
    );
  try {
    render("a");
    act(() => host.querySelector("button")!.click());
    const confirm = () =>
      document.querySelector<HTMLButtonElement>(
        '[role="dialog"] footer .primary',
      )!;
    expect(confirm().textContent).toBe("撤销标记");
    await act(async () => confirm().click());
    expect(transport).toHaveBeenCalledTimes(1);
    const request = transport.mock.calls[0][0] as Request;
    expect(request.url).toBe(
      "https://galgame.invalid/v1/account/project-certification/galgame/story",
    );
    expect(request.method).toBe("PATCH");
    expect(request.credentials).toBe("include");
    expect(request.headers.get("X-CSRF-Token")).toBe("fixture");
    expect(request.headers.get("X-FPL-Operation-ID")).toMatch(/^[a-zA-Z0-9_-]{1,128}$/);
    expect(await request.json()).toEqual({
      is_official: false,
      expected_revision: 9,
    });
    render("b");
    act(() => host.querySelector("button")!.click());
    await act(async () => reject(new Error("旧账号请求失败")));
    expect(document.querySelector('[role="alert"]')).toBeNull();
    expect(confirm().disabled).toBe(false);
    expect(invalidate).not.toHaveBeenCalled();
    expect(transport).toHaveBeenCalledTimes(1);
  } finally {
    act(() => root.unmount());
  }
});
