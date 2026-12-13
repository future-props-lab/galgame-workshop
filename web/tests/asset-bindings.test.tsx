// @vitest-environment jsdom
import { useStoryFileSelection } from "@features/galgame-workshop/editor/useStoryFileSelection";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import {
  useQuery,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ApiError } from "@platform/api/client";
import { useGalgameWorkshopEditorController } from "@features/galgame-workshop/editor/useGalgameWorkshopEditorController";
import { useVisualWorkspaceController } from "@features/galgame-workshop/editor/useVisualWorkspaceController";
import { VideoWorkspace } from "@features/galgame-workshop/editor/VideoWorkspace";
import { useCharacterAssetBindings } from "@features/galgame-workshop/editor/characters/useCharacterAssetBindings";
import { assetOverviewQuery } from "@features/galgame-workshop/editor/assets/assetOverviewQuery";
const mock = vi.hoisted(() => ({
  save: vi.fn(),
  upload: vi.fn(),
  overview: vi.fn(),
  notice: vi.fn(),
}));
vi.mock("@fpl/core-ui/lifecycle", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@fpl/core-ui/lifecycle")>()),
  useEditorSave: () => {},
}));
const original = {
  revision: 1,
  document: {
    schemaVersion: "1.4",
    characters: [],
    scenes: [],
    audioAssets: [],
    cgAssets: [],
    videoAssets: [],
    chapters: [
      {
        id: "chapter-1",
        order: 0,
        title: "fixture",
        entryFragmentId: "main",
        fragments: [{ id: "main", title: "main", blocks: [] }],
      },
    ],
  },
};
vi.mock("@features/galgame-workshop/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@features/galgame-workshop/api")>()),
  uploadGalgameProjectAsset: mock.upload,
  getGalgameWorkshopProject: async () => ({ id: "fixture", title: "fixture" }),
  getGalgameStoryDocument: async () => original,
  getGalgameAssetOverview: mock.overview,
  getGalgamePackageManifest: async () => ({ items: [], issues: [] }),
  getGalgameProjectAssets: async () => ({ items: [] }),

  getGalgameStoryReport: async () => ({
    story_revision: 1,
    errors: [],
    warnings: [],
  }),
  putGalgameStoryDocument: mock.save,
}));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root, host: HTMLDivElement, client: QueryClient, value: any;
function Fixture({ video = false }: { video?: boolean }) {
  value = useGalgameWorkshopEditorController({
    projectId: "fixture",
    onOverview: vi.fn(),
  });
  useQuery({ ...assetOverviewQuery("fixture"), enabled: !video });
  return video && value.status === "ready" ? (
    <VideoWorkspace
      projectId="fixture"
      document={value.document}
      onDocument={value.replaceDocument}
      onLocate={vi.fn()}
      onNotice={mock.notice}
    />
  ) : null;
}
const settle = () => new Promise((resolve) => setTimeout(resolve, 30));
beforeEach(async () => {
  vi.resetAllMocks();
  mock.overview.mockResolvedValue({ items: [], missing_items: [] });
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <Fixture />
      </QueryClientProvider>,
    );
    await settle();
  });
  await act(async () => {
    await settle();
  });
  expect(value.status).toBe("ready");
});
afterEach(() => {
  act(() => root.unmount());
  client.clear();
  host.remove();
});
const renderVideo = (video: boolean) =>
  act(() =>
    root.render(
      <QueryClientProvider client={client}>
        <Fixture video={video} />
      </QueryClientProvider>,
    ),
  );
async function submit() {
  const pending = Promise.withResolvers<typeof result>();
  mock.upload.mockReturnValue(pending.promise);
  mock.save.mockImplementation(async (_id, document, revision) => ({
    document,
    revision: revision + 1,
  }));
  renderVideo(true);
  await act(async () => {
    await settle();
  });
  const input = host.querySelector("input[type=file]")!;
  Object.defineProperty(input, "files", {
    value: [new File(["fixture"], "demo.mp4", { type: "video/mp4" })],
  });
  act(() => {
    input.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await act(async () => {
    await settle();
  });
  expect(mock.upload).toHaveBeenCalledTimes(1);
  return pending;
}
const result = { display_name: "test", id: "late" };
const waitSave = () =>
  act(async () => {
    await new Promise((r) => setTimeout(r, 790));
  });
it("a late video upload cannot overwrite a chapter edit made on another tab", async () => {
  const pending = await submit();
  renderVideo(false);
  const next = structuredClone(value.document);
  next.chapters[0].title = "later edit";
  act(() => value.replaceDocument(next));
  expect(value.document.chapters[0].title).toBe("later edit");
  mock.overview.mockClear();
  pending.resolve(result);
  await waitSave();
  expect(mock.save).toHaveBeenCalledTimes(1);
  const saved = mock.save.mock.calls[0][1];
  expect(saved.chapters[0].title).toBe("later edit");
  expect(mock.overview).toHaveBeenCalledTimes(1);
  expect(
    saved.assets?.some((item: { fileId: string }) => item.fileId === "late"),
  ).not.toBe(true);
});
it("unmount and session reset retire the pending upload before autosave", async () => {
  const pending = await submit();
  act(() => {
    root.render(null);
    client.clear();
  });
  renderVideo(false);
  await act(async () => {
    await settle();
  });
  mock.overview.mockClear();
  pending.resolve(result);
  await waitSave();
  expect(mock.overview).not.toHaveBeenCalled();
  expect(mock.save).not.toHaveBeenCalled();
  expect(mock.notice).not.toHaveBeenCalled();
});
it("unknown upload results advise checking the catalog instead of blaming the format", async () => {
  const pending = await submit();
  pending.reject(
    new ApiError("unconfirmed", { code: "upload_unconfirmed" }, 503),
  );
  await act(async () => {
    await settle();
  });
  expect(mock.notice.mock.calls[0][0]).toContain("资源总览");
  expect(mock.upload).toHaveBeenCalledTimes(1);
});
it.each(["same", "switch", "return"])(
  "only binds the initiating character (%s)",
  async (kind) => {
    const pending = Promise.withResolvers<typeof result>();
    mock.upload.mockReturnValue(pending.promise);
    const characters = [
      { id: "a", name: "A" },
      { id: "b", name: "B" },
    ];
    const changed = vi.fn();
    let current: ReturnType<typeof useCharacterAssetBindings>;
    function Character({ index }: { index: number }) {
      current = useCharacterAssetBindings({
        projectId: "fixture",
        document: { characters, assets: [] },
        characters,
        selectedCharacter: characters[index],
        expressions: [],
        setVoicePickerOpen: vi.fn(),
        onDocument: changed,
        onNotice: mock.notice,
      } as any);
      return null;
    }
    const render = (index: number) =>
      act(() =>
        root.render(
          <QueryClientProvider client={client}>
            <Character index={index} />
          </QueryClientProvider>,
        ),
      );
    render(0);
    act(() => current.voiceUpload.mutate(new File(["sample"], "voice.wav")));
    await act(async () => {
      await settle();
    });
    if (kind !== "same") render(1);
    if (kind === "return") render(0);
    await act(async () => {
      await settle();
    });
    pending.resolve(result);
    await act(async () => {
      await settle();
    });
    if (kind !== "same") {
      expect(changed).not.toHaveBeenCalled();
      return;
    }
    const target = changed.mock.calls[0][0].characters.find(
      (x: any) => x.voiceProfile?.sampleAssetId,
    );
    expect(target.id).toBe("a");
  },
);
it("adds a video to the current story without losing unrelated edits", async () => {
  const pending = await submit();
  const next = structuredClone(value.document);
  next.chapters[0].title = "latest";
  act(() => value.replaceDocument(next));
  pending.resolve(result);
  await waitSave();
  expect(mock.save).toHaveBeenCalledTimes(1);
  const saved = mock.save.mock.calls[0][1];
  expect(saved.chapters[0].title).toBe("latest");
  expect(saved.assets[0].fileId).toBe("late");
});
function mountPicker() {
  const apply = vi.fn();
  let select!: ReturnType<typeof useStoryFileSelection>;
  function Picker() {
    select = useStoryFileSelection("fixture", apply);
    return null;
  }
  act(() =>
    root.render(
      <QueryClientProvider client={client}>
        <Picker />
      </QueryClientProvider>,
    ),
  );
  const controller = new AbortController();
  const read = vi.fn(async () => new File(["image"], "image.png"));
  const pick = (...sources: string[]) =>
    select(
      sources.map((id) => ({
        id,
        name: id,
        source: "project",
        projectId: id === "local" ? "fixture" : "other",
      })) as Parameters<typeof select>[0],
      controller.signal,
      read,
    );
  return { apply, pick, controller, read };
}
it("keeps a current project choice local and preserves selection order", async () => {
  const { apply, pick, read } = mountPicker();
  mock.upload.mockResolvedValue(result);
  await pick("local", "external");
  expect(read).toHaveBeenCalledTimes(1);
  expect(mock.upload).toHaveBeenCalledTimes(1);
  expect(apply).toHaveBeenCalledWith([
    { fileId: "local", name: "local" },
    { fileId: "late", name: "test" },
  ]);
});
it("does not start another copy or bind an incomplete selection after picker cancellation", async () => {
  const { apply, pick, controller, read } = mountPicker();
  mock.upload.mockImplementationOnce(async () => {
    controller.abort();
    return result;
  });
  await expect(pick("one", "two")).rejects.toMatchObject({
    name: "AbortError",
  });
  expect(read).toHaveBeenCalledTimes(1);
  expect(mock.upload).toHaveBeenCalledTimes(1);
  expect(apply).not.toHaveBeenCalled();
});
it("reports previously copied material when delivery of the next receipt fails", async () => {
  const { apply, pick } = mountPicker();
  mock.upload
    .mockResolvedValueOnce(result)
    .mockRejectedValueOnce(new TypeError("network"));
  await expect(pick("one", "two")).rejects.toThrow(/已复制 1 .*上传结果未确认/);
  expect(mock.upload).toHaveBeenCalledTimes(2);
  expect(apply).not.toHaveBeenCalled();
});

it.each([
  ["scenes", "scene-layer", false],
  ["scenes", "scene-layer", true],
  ["cgs", "cg-variant", false],
  ["cgs", "cg-variant", true],
] as const)(
  "respects the current %s binding for %s (replaced=%s)",
  async (section, kind, replaced) => {
    const pending = Promise.withResolvers<typeof result>();
    mock.upload.mockReturnValueOnce(pending.promise);
    const changed = vi.fn();
    let current: ReturnType<typeof useVisualWorkspaceController>;
    function Target({ id }: { id: string }) {
      const part = { id: "part", name: "part", label: "part", assetId: id };
      current = useVisualWorkspaceController({
        projectId: "fixture",
        section,
        document: {
          ...original.document,
          scenes: [{ id: "scene", name: "Scene", layers: [part] }],
          cgs: [{ id: "cg", name: "CG", variants: [part] }],
        } as never,
        onDocument: changed,
        onLocate: vi.fn(),
        onNotice: mock.notice,
        onSection: vi.fn(),
      });
      return null;
    }
    const render = (id: string) =>
      act(() =>
        root.render(
          <QueryClientProvider client={client}>
            <Target id={id} />
          </QueryClientProvider>,
        ),
      );
    render("first");
    act(() => current.openPicker(kind, "replace"));
    act(() =>
      current.upload.mutate({
        file: new File(["image"], "image.png"),
        target: current.pickerTarget!,
      }),
    );
    render(replaced ? "second" : "first");
    await act(async () => {
      pending.resolve(result);
      await pending.promise;
      await settle();
    });
    expect(mock.upload).toHaveBeenCalledTimes(1);
    expect(changed).toHaveBeenCalledTimes(replaced ? 0 : 1);
    if (!replaced)
      expect(changed.mock.calls[0][0].assets[0].fileId).toBe(result.id);
  },
);
