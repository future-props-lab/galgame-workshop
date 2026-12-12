// @vitest-environment jsdom
import { act, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { it, expect, vi } from "vitest";
import GalgameApplication from "@app/entries/GalgameApplication";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";

vi.mock("@app/StudioAuthGate", () => ({
  useStudioSession: () => ({ me: { user: { id: "demo" } } }),
}));
vi.mock("@features/amadeus/PageProvider", () => ({
  AmadeusPageProvider: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("@app/entries/ApplicationUpdate", () => ({
  ApplicationUpdate: () => null,
}));
vi.mock("@app/layout/StudioGlobalHeader", () => ({
  WorkshopUtilities: () => null,
}));
vi.mock("@shared/ui/LoadingState", () => ({
  LoadingState: () => <span>loading</span>,
}));
vi.mock("@features/galgame-workshop/ReadOnlyGalgame", () => ({
  ReadOnlyGalgame: ({ projectId }: { projectId: string }) => (
    <p>readonly {projectId}</p>
  ),
}));
vi.mock("@features/galgame-workshop/editor", () => ({
  GalgameWorkshopEditorPage: ({ projectId }: { projectId: string }) => (
    <p>editor {projectId}</p>
  ),
}));

it("keeps a read-only deep link inside the branded shell and removes the editor on permission loss", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }));
  const previous = location.href,
    state = history.state;
  history.replaceState(
    null,
    "",
    "/apps/galgame-workshop/projects/chapter%201/editor",
  );
  const host = document.createElement("div");
  const root = createRoot(host);
  const show = async (writable: boolean) => {
    await act(async () =>
      root.render(
        <AccountAccessProvider
          userId="demo"
          permissions={writable ? ["content.write"] : []}
        >
          <GalgameApplication />
        </AccountAccessProvider>,
      ),
    );
  };
  try {
    await show(false);
    expect(host.querySelector(".workshop-main")?.textContent).toContain(
      "readonly chapter 1",
    );
    const mark = host.querySelector<HTMLImageElement>(".workshop-brand img")!;
    expect(mark.srcset).toContain("/brand/thumbnails/galgame-workshop-mark");
    expect(mark.sizes).toBe("34px");
    act(() => mark.dispatchEvent(new Event("error")));
    expect(host.querySelector(".workshop-brand > span svg")).not.toBeNull();
    await show(true);
    expect(host.querySelector(".workshop-shell")).toBeNull();
    expect(host.textContent).toBe("editor chapter 1");
    await show(false);
    expect(host.querySelector(".workshop-main")?.textContent).toContain(
      "readonly chapter 1",
    );
    expect(host.textContent).not.toContain("editor chapter");
  } finally {
    act(() => root.unmount());
    history.replaceState(state, "", previous);
    vi.unstubAllGlobals();
  }
});
