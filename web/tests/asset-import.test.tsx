// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { galgameQueryKeys } from "@features/galgame-workshop/queryKeys";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { ApiError } from "@platform/api/client";
import { useAssetOverviewController } from "@features/galgame-workshop/editor/assets/useAssetOverviewController";

const api = vi.hoisted(() => ({
  preview: vi.fn(),
  upload: vi.fn(),
  overview: vi.fn(),
  notice: vi.fn(),
}));
vi.mock("@platform/api/client", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@platform/api/client")>()),
  api: { POST: api.upload },
  createUploadTransfer: () => ({}),
  unwrap: (result: unknown) => result,
}));
vi.mock("@features/galgame-workshop/api", async () => ({
  previewGalgameAssetImport: api.preview,
  batchUploadGalgameProjectAssets: (
    await import("@features/galgame-workshop/api/assets")
  ).batchUploadGalgameProjectAssets,
  getGalgameAssetOverview: api.overview,
  getGalgamePackageManifest: async () => ({ items: [] }),
}));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root, client: QueryClient;
let view: ReturnType<typeof useAssetOverviewController>;
function Fixture({ id }: { id: string }) {
  view = useAssetOverviewController({
    projectId: id,
    document: {} as never,
    onNotice: api.notice,
    onLocate: vi.fn(),
    onRepairMissingAsset: vi.fn(),
  });
  return null;
}
const render = (id: string) =>
  act(() =>
    root.render(
      <QueryClientProvider client={client}>
        <Fixture key={id} id={id} />
      </QueryClientProvider>,
    ),
  );
const settle = async () =>
  act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 15));
  });
const file = new File(["png"], "a.png");
const item = { id: "one", virtualPath: "assets/a.png" };

beforeEach(async () => {
  vi.resetAllMocks();
  api.overview.mockResolvedValue({ items: [], missing_items: [] });
  api.preview.mockResolvedValue({
    items: [{ originalName: file.name, virtualPath: item.virtualPath }],
  });
  root = createRoot(document.createElement("div"));
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render("original");
  await settle();
  act(() => {
    view.setImportOpen(true);
    view.setImportFiles([file]);
  });
  act(() => view.importPreview.mutate());
  await settle();
  expect(view.importPreview.data?.items).toHaveLength(1);
});
afterEach(() => {
  act(() => root.unmount());
  client.clear();
});

it.each([
  new TypeError("network"),
  new ApiError("未确认", { code: "upload_unconfirmed" }, 503),
  null,
])(
  "blocks upload after an uncertain result and only re-reads the original catalog (%s)",
  async (error) => {
    if (error) api.upload.mockRejectedValue(error);
    else api.upload.mockResolvedValue({ items: [] });
    act(() => {
      view.importUpload.mutate();
      view.importUpload.mutate();
    });
    await settle();
    expect(api.upload).toHaveBeenCalledTimes(1);
    expect(view.unconfirmed).toBe(true);
    expect(view.importPreview.data?.items[0].virtualPath).toBe(
      item.virtualPath,
    );
    act(() => view.importUpload.mutate());
    expect(api.upload).toHaveBeenCalledTimes(1);
    api.overview.mockRejectedValueOnce(new Error("offline"));
    act(() => view.importReview.mutate());
    await settle();
    expect(view.importOpen && view.unconfirmed).toBe(true);
    expect(view.importError).toContain("稍后再核对");
    act(() => {
      view.importReview.mutate();
      view.importReview.mutate();
    });
    await settle();
    expect(api.overview.mock.calls).toEqual([
      ["original"],
      ["original"],
      ["original"],
    ]);
    expect(view.importOpen).toBe(false);
    expect(view.importFiles).toEqual([]);
    expect(view.importPreview.data).toBeUndefined();
    expect(api.upload).toHaveBeenCalledTimes(1);
  },
);
it("lets a rejected input be corrected and invalidates its old preview", async () => {
  api.upload.mockRejectedValueOnce(new ApiError("文件格式不支持", {}, 422));
  act(() => view.importUpload.mutate());
  await settle();
  expect(view.importError).toBe("文件格式不支持");
  expect(view.unconfirmed).toBe(false);
  act(() => view.setImportCategory("scene"));
  expect(view.importPreview.data).toBeUndefined();
  act(() => view.importPreview.mutate());
  await settle();
  api.upload.mockResolvedValueOnce({ items: [item], importItems: [item] });
  act(() => view.importUpload.mutate());
  await settle();
  expect(api.upload.mock.calls[1][1]).toMatchObject({
    params: { path: { project_id: "original" } },
    body: { uploads: [file], category: "scene" },
  });
  expect(view.importOpen).toBe(false);
  expect(api.overview).toHaveBeenCalledTimes(2);
});
it.each(["project", "session"])(
  "ignores late upload callbacks after %s replacement",
  async (kind) => {
    const pending = Promise.withResolvers<unknown>();
    api.upload.mockReturnValue(pending.promise);
    act(() => view.importUpload.mutate());
    await settle();
    if (kind === "session") client.clear();
    render("other");
    render("original");
    await settle();
    act(() => view.setImportOpen(true));
    api.overview.mockClear();
    pending.resolve({ items: [item], importItems: [item] });
    await settle();
    expect(api.notice).not.toHaveBeenCalled();
    expect(view.importOpen).toBe(true);
    expect(api.overview).not.toHaveBeenCalled();
  },
);

it("cannot apply a delayed preview to replacement files", async () => {
  const pending = Promise.withResolvers<unknown>();
  api.preview.mockReturnValueOnce(pending.promise);
  act(() => view.importPreview.mutate());
  await settle();
  const replacement = new File(["other"], file.name);
  act(() => view.setImportFiles([replacement]));
  pending.resolve({ items: [item] });
  await settle();
  expect(view.importPreview.data).toBeUndefined();
  act(() => view.importUpload.mutate());
  expect(api.upload).not.toHaveBeenCalled();
});

it("keeps a pending batch intact and discards it when the user closes an unconfirmed import", async () => {
  const pending = Promise.withResolvers<unknown>();
  api.upload.mockReturnValueOnce(pending.promise);
  act(() => {
    view.importUpload.mutate();
    view.setImportFiles([]);
    view.setImportOpen(false);
  });
  await settle();
  expect(view.importFiles).toEqual([file]);
  expect(view.importOpen).toBe(true);
  pending.reject(new ApiError("timeout", {}, 408));
  await settle();
  expect(view.unconfirmed).toBe(true);
  act(() => view.setImportOpen(false));
  await settle();
  act(() => view.setImportOpen(true));
  expect(view.importFiles).toEqual([]);
  expect(view.importPreview.data).toBeUndefined();
  expect(view.unconfirmed).toBe(false);
  expect(api.overview).toHaveBeenCalledTimes(2);
  expect(api.upload).toHaveBeenCalledTimes(1);
});
const key = galgameQueryKeys.assetOverview("original");
async function unconfirmed() {
  api.upload.mockRejectedValueOnce(new Error("offline"));
  act(() => view.importUpload.mutate());
  await settle();
  expect(view.unconfirmed).toBe(true);
}
it.each([true, false])(
  "pre-existing GET cannot close review or overwrite updated snapshot (oldFirst=%s)",
  async (oldFirst) => {
    await unconfirmed();
    const old = Promise.withResolvers<unknown>(),
      fresh = Promise.withResolvers<unknown>();
    const out = (value: string) => ({
      items: [],
      missing_items: [],
      marker: value,
    });
    api.overview
      .mockReturnValueOnce(old.promise)
      .mockReturnValueOnce(fresh.promise);
    act(() => {
      void client.refetchQueries({ queryKey: key });
    });
    await settle();
    act(() => view.importReview.mutate());
    await settle();
    expect(api.overview).toHaveBeenCalledTimes(3);
    if (oldFirst) {
      old.resolve(out("old"));
      await settle();
      expect(view.unconfirmed).toBe(true);
      expect(api.notice).not.toHaveBeenCalled();
    }
    fresh.resolve(out("fresh"));
    await settle();
    expect(view.importOpen).toBe(false);
    old.resolve(out("old"));
    await settle();
    expect(client.getQueryData(key)).toEqual(out("fresh"));
    expect(api.upload).toHaveBeenCalledTimes(1);
  },
);
it("old review cannot cross a session and query reset on same project", async () => {
  const owner = (id: string) =>
    act(() =>
      root.render(
        <QueryClientProvider client={client}>
          <AccountAccessProvider
            key={id}
            userId={id}
            permissions={["content.write"]}
          >
            <Fixture id="original" />
          </AccountAccessProvider>
        </QueryClientProvider>,
      ),
    );
  owner("a");
  await settle();
  act(() => {
    view.setImportOpen(true);
    view.setImportFiles([file]);
  });
  act(() => view.importPreview.mutate());
  await settle();
  await unconfirmed();
  const late = Promise.withResolvers<unknown>();
  api.overview.mockReturnValueOnce(late.promise);
  act(() => view.importReview.mutate());
  await settle();
  expect(view.importReview.isPending).toBe(true);
  act(() => client.clear());
  owner("b");
  await settle();
  act(() => client.clear());
  owner("a");
  await settle();
  act(() => view.setImportOpen(true));
  api.notice.mockClear();
  late.resolve({ items: [], missing_items: [], marker: "old" });
  await settle();
  expect(view.importOpen).toBe(true);
  expect(view.unconfirmed).toBe(false);
  expect(view.importFiles).toHaveLength(0);
  expect(api.notice).not.toHaveBeenCalled();
  expect(client.getQueryData(key)).not.toHaveProperty("marker");
});

it.each([
  { items: [item] },
  { items: [item], importItems: [{ virtualPath: "assets/other.png" }] },
  { items: [{ ...item, id: " " }], importItems: [item] },
])("requires confirmation for a mismatched receipt %j", async (receipt) => {
  api.upload.mockResolvedValueOnce(receipt);
  act(() => view.importUpload.mutate());
  await settle();
  expect(view.importOpen && view.unconfirmed).toBe(true);
  expect(api.notice).not.toHaveBeenCalled();
});

it("checks the published batch in order and allows concurrent path allocation", async () => {
  const { batchUploadGalgameProjectAssets, uploadGalgameProjectAsset } =
    await import("@features/galgame-workshop/api/assets");
  const shifted = { id: "second", virtualPath: "assets/a-2.png" };
  const batch = { items: [item, shifted], importItems: [item, shifted] };
  api.upload
    .mockResolvedValueOnce({
      items: [item, { ...shifted, id: item.id }],
      importItems: batch.importItems,
    })
    .mockResolvedValueOnce(batch)
    .mockResolvedValueOnce({})
    .mockResolvedValueOnce(item);
  const send = () =>
    batchUploadGalgameProjectAssets("original", [file, file], "other");
  await expect(send()).rejects.toThrow();
  await expect(send()).resolves.toEqual(batch);
  await expect(uploadGalgameProjectAsset("original", file)).rejects.toThrow();
  await expect(uploadGalgameProjectAsset("original", file)).resolves.toEqual(
    item,
  );
});
