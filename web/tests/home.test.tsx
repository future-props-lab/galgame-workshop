// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import Home from "../src/features/galgame-workshop/home/GalgameHome";
import { GalgameWorkshopProjectsPage } from "../src/features/galgame-workshop/projects/GalgameWorkshopProjectsPage";
import { createGalgameWorkshopProject } from "../src/features/galgame-workshop/api/projects";
import { ApiError } from "@fpl/http-errors";
import {
  AccountAccessProvider,
  useAccountId,
} from "../src/platform/auth/AccountAccess";
const mock = vi.hoisted(() => ({
  list: vi.fn(),
  create: vi.fn(),
  reload: vi.fn(),
}));
vi.mock("@fpl/core-ui", () => ({
  WorkshopHomeFrame: (p: any) => (
    <section>
      <h1>{p.title}</h1>
      {p.links}
      <h2>{p.headline}</h2>
      {p.primaryAction}
      {p.secondaryAction}
      {p.mascot}
      {p.children}
    </section>
  ),
}));
vi.mock("@platform/api/client", async () => ({
  ApiError: (await import("@fpl/http-errors")).ApiError,
  api: {
    GET: (path: string, options: unknown) =>
      (path.endsWith("/{project_id}") ? mock.reload : mock.list)(path, options),
    POST: mock.create,
  },
  unwrap: (payload: unknown) => payload,
}));
vi.mock(
  "../src/features/galgame-workshop/api",
  () => import("../src/features/galgame-workshop/api/projects"),
);
vi.mock("@features/accounts", () => ({ ProjectCertification: () => null }));
vi.mock("@features/galgame-workshop/galgameStyles", () => ({}));
vi.mock("../src/shared/ui/project-library/cards", () => ({
  ProjectLibraryCard: ({ project }: { project: { title: string } }) => (
    <h3>{project.title}</h3>
  ),
  ProjectCoverPreview: () => <span data-owner={useAccountId()} />,
}));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root, host: HTMLDivElement, client: QueryClient;
beforeEach(() => {
  vi.resetAllMocks();
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
});
afterEach(() => {
  act(() => root.unmount());
  vi.unstubAllGlobals();
  client.clear();
  host.remove();
});
const buttons = () => [
  ...document.querySelectorAll<HTMLButtonElement>("button"),
];
const flush = async () => {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 35));
  });
};
async function mount(write = true, id = "fixture-owner") {
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <Home
          account={{
            id,
            permissions: write ? ["content.write"] : [],
          }}
          mascot={<span data-original-mascot="yes" />}
          navigateCore={vi.fn()}
        />
      </QueryClientProvider>,
    );
  });
  await flush();
}
function row(id: string, date: string) {
  return {
    id,
    title: id,
    updated_at: date,
    document_count: 4,
    slide_count: 5,
    width: 1280,
    height: 720,
    first_slide: {},
    duration_ms: 60000,
    segment_count: 3,
    preview: { kind: "empty", version: "1" },
  };
}
it("shows only the newest three real records and retains the original mascot", async () => {
  const rows = [
    row("old", "2026-01-01"),
    row("middle", "2026-03-03"),
    row("new", "2026-04-04"),
    row("third", "2026-02-02"),
  ];
  mock.list.mockResolvedValue({ items: rows });
  await mount();
  expect([...host.querySelectorAll("h3")].map((e) => e.textContent)).toEqual([
    "new",
    "middle",
    "third",
  ]);
  expect(host.querySelectorAll('[data-original-mascot="yes"]')).toHaveLength(1);
  expect(host.querySelector("[data-owner=fixture-owner]")).not.toBeNull();
});
it("has an honest empty state and hides write actions for readonly accounts", async () => {
  mock.list.mockResolvedValue({ items: [] });
  await mount(false);
  expect(host.textContent).toContain("这里将展示");
  expect(host.textContent).not.toContain("新建项目");
});
it("offers retry without treating a failed read as an empty library", async () => {
  mock.list.mockRejectedValue(new Error("fixture unavailable"));
  await mount();
  expect(host.textContent).toContain("暂时无法读取");
  expect(host.textContent).not.toContain("这里将展示");
  mock.list.mockResolvedValue({ items: [row("recovered", "2026-11-27")] });
  await act(async () => {
    buttons()
      .find((e) => e.textContent === "重新加载")!
      .click();
  });
  await flush();
  expect(host.textContent).toContain("recovered");
});
async function submitTwice() {
  await act(async () => {
    const trigger = buttons().find((e) => e.textContent?.includes("新建项目"))!;
    trigger.click();
    trigger.click();
  });
}

it("prevents duplicate creation and retains failure feedback", async () => {
  mock.list.mockResolvedValue({ items: [] });
  let fail!: (e: Error) => void;
  mock.create.mockImplementation(
    () =>
      new Promise((_ok, reject) => {
        fail = reject;
      }),
  );
  await mount();
  await submitTwice();
  await flush();
  expect(mock.create).toHaveBeenCalledTimes(1);
  expect(buttons().some((e) => e.disabled)).toBe(true);
  await act(async () => {
    fail(new ApiError("fixture create failure", {}, 422));
  });
  await flush();
  expect(document.body.textContent).toContain("fixture create failure");
});

it("creates once while the list is loading and opens the returned project", async () => {
  const assign = watchNavigation();
  let oldList!: () => void;
  mock.list
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          oldList = () => resolve({ items: [row("stale", "2025-01-01")] });
        }),
    )
    .mockResolvedValue({ items: [row("fresh", "2026-02-02")] });
  mock.create.mockResolvedValue({ id: "p/1" });
  await mount();
  const signal = mock.list.mock.calls[0][1]?.signal;
  expect(signal?.aborted).toBe(false);
  await submitTwice();
  await flush();
  expect(signal.aborted).toBe(true);
  expect(mock.create).toHaveBeenCalledTimes(1);
  expect(mock.create).toHaveBeenCalledWith("/v1/galgame-workshop/projects", {
    body: { title: "未命名工程" },
    headers: { "X-FPL-Operation-ID": expect.any(String) },
  });
  expect(assign).toHaveBeenCalledExactlyOnceWith(
    "/apps/galgame-workshop/projects/p%2F1/editor",
  );
  await act(async () => oldList());
  await flush();
  expect(host.textContent).toContain("fresh");
  expect(host.textContent).not.toContain("stale");
});

function watchNavigation() {
  const assign = vi.fn();
  vi.stubGlobal(
    "window",
    new Proxy(window, {
      get: (target, key) =>
        key === "location" ? { assign } : Reflect.get(target, key),
    }),
  );
  return assign;
}

it.each(["account", "permission"])(
  "ignores late success after %s changes and returns",
  async (reason) => {
    const assign = watchNavigation();
    mock.list
      .mockResolvedValueOnce({ items: [row("private-a", "2026-02-02")] })
      .mockImplementation(() => new Promise(() => {}));
    const invalidate = vi.spyOn(client, "invalidateQueries");
    let finish!: () => void;
    mock.create.mockImplementation(
      () =>
        new Promise((resolve) => {
          finish = () => resolve({ id: "expired" });
        }),
    );
    await mount();
    await submitTwice();
    expect(host.textContent).toContain("private-a");
    if (reason === "account") {
      await mount(true, "other");
      expect(host.textContent).not.toContain("private-a");
    } else {
      await mount(false);
    }
    await mount();
    await act(async () => finish());
    expect(invalidate).not.toHaveBeenCalled();
    expect(assign).not.toHaveBeenCalled();
  },
);

const button = (text: string) =>
  buttons().find((item) => item.textContent === text)!;
const operation = (index: number) =>
  mock.create.mock.calls[index][1].headers["X-FPL-Operation-ID"];

async function mountLibrary(
  onOpenProject: (id: string) => void,
  owner = "fixture-owner",
) {
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <AccountAccessProvider userId={owner} permissions={["content.write"]}>
          <GalgameWorkshopProjectsPage onOpenProject={onOpenProject} />
        </AccountAccessProvider>
      </QueryClientProvider>,
    );
  });
  await flush();
}

it("omits an absent operation header and preserves an explicit operation ID", async () => {
  mock.create.mockResolvedValue({ id: "created" });
  await createGalgameWorkshopProject("Title");
  await createGalgameWorkshopProject("Title", "synthetic-operation");
  expect(mock.create.mock.calls[0][1]).toEqual({ body: { title: "Title" } });
  expect(operation(1)).toBe("synthetic-operation");
});

it("retries a lost home response only on request and waits for the current project", async () => {
  const assign = watchNavigation();
  mock.list.mockResolvedValue({ items: [] });
  mock.create
    .mockRejectedValueOnce(new TypeError("synthetic offline"))
    .mockResolvedValue({ id: "project/1", revision: 1 });
  let resolve!: (value: unknown) => void;
  mock.reload.mockImplementation(
    () =>
      new Promise((done) => {
        resolve = done;
      }),
  );
  await mount();
  await submitTwice();
  await flush();
  expect(mock.create).toHaveBeenCalledTimes(1);
  expect(operation(0)).toBeTruthy();
  expect(host.textContent).not.toContain("synthetic offline");
  expect(button("新建项目").disabled).toBe(true);
  await act(async () => button("重试上次创建").click());
  await flush();
  expect(mock.create).toHaveBeenCalledTimes(2);
  expect(operation(1)).toBe(operation(0));
  expect(mock.reload).toHaveBeenCalledExactlyOnceWith(
    "/v1/galgame-workshop/projects/{project_id}",
    { params: { path: { project_id: "project/1" } } },
  );
  expect(assign).not.toHaveBeenCalled();
  await act(async () => resolve({ id: "project/1", revision: 3 }));
  await flush();
  expect(assign).toHaveBeenCalledExactlyOnceWith(
    "/apps/galgame-workshop/projects/project%2F1/editor",
  );
});

it("guards both library create buttons until retry is discarded, then uses a fresh operation", async () => {
  const open = vi.fn();
  mock.list.mockResolvedValue({ items: [] });
  mock.create
    .mockRejectedValueOnce(new ApiError("synthetic unavailable", {}, 503))
    .mockResolvedValue(row("new-project", "2026-12-01"));
  await mountLibrary(open);
  await act(async () => {
    button("新建第一个工程").click();
    button("新建工程").click();
  });
  await flush();
  expect(mock.create).toHaveBeenCalledTimes(1);
  expect(button("新建第一个工程").disabled).toBe(true);
  expect(button("新建工程").disabled).toBe(true);
  expect(host.textContent).not.toContain("synthetic unavailable");
  await act(async () => button("放弃重试").click());
  await flush();
  expect(mock.create).toHaveBeenCalledTimes(1);
  await act(async () => button("新建工程").click());
  await flush();
  expect(operation(0)).toBeTruthy();
  expect(operation(1)).toBeTruthy();
  expect(operation(1)).not.toBe(operation(0));
  expect(mock.reload).not.toHaveBeenCalled();
  expect(open).toHaveBeenCalledExactlyOnceWith("new-project");
});

it("reloads a confirmed library receipt without re-creating or opening a stale project", async () => {
  const open = vi.fn();
  mock.list.mockResolvedValue({ items: [] });
  mock.create
    .mockRejectedValueOnce(new Error("lost reply"))
    .mockResolvedValue({ id: "existing", title: "stale", revision: 1 });
  mock.reload
    .mockRejectedValueOnce(new TypeError("read failure"))
    .mockResolvedValue({
      ...row("existing", "2026-12-01"),
      title: "renamed",
      revision: 3,
    });
  await mountLibrary(open);
  await act(async () => button("新建工程").click());
  await flush();
  await act(async () => button("重试上次创建").click());
  await flush();
  expect(operation(1)).toBe(operation(0));
  expect(open).not.toHaveBeenCalled();
  expect(host.textContent).not.toContain("stale");
  await act(async () => button("重新读取项目").click());
  await flush();
  expect(mock.create).toHaveBeenCalledTimes(2);
  expect(mock.reload).toHaveBeenCalledTimes(2);
  expect(open).toHaveBeenCalledExactlyOnceWith("existing");
  expect(host.textContent).toContain("renamed");
});

it("does not offer another account the previous owner's retry", async () => {
  const open = vi.fn();
  mock.list.mockResolvedValue({ items: [] });
  mock.create
    .mockRejectedValueOnce(new Error("missing receipt"))
    .mockResolvedValue(row("other-project", "2026-12-01"));
  await mountLibrary(open);
  await act(async () => button("新建工程").click());
  await flush();
  expect(button("重试上次创建")).toBeDefined();
  await mountLibrary(open, "other-owner");
  expect(button("重试上次创建")).toBeUndefined();
  expect(button("新建工程").disabled).toBe(false);
  await act(async () => button("新建工程").click());
  await flush();
  expect(operation(1)).not.toBe(operation(0));
  expect(open).toHaveBeenCalledExactlyOnceWith("other-project");
});
