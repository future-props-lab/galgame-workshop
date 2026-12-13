// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { CharacterExpressionForm } from "@features/galgame-workshop/editor/CharacterExpressionForm";
import type { CharacterWorkspaceViewModel } from "@features/galgame-workshop/editor/characterWorkspaceViewModel";
import type { GalgameStoryProject } from "@features/galgame-workshop/api";
vi.mock(
  "@features/galgame-workshop/editor/CharacterExpressionPresentation",
  () => ({ CharacterExpressionPresentation: () => null }),
);
vi.mock("@features/galgame-workshop/editor/ExpressionPortrait", () => ({
  ExpressionPortrait: () => null,
}));
vi.mock("@features/galgame-workshop/editor/StoryAssetImage", () => ({
  StoryAssetImage: () => null,
}));
let root: Root;
const save = vi.fn(),
  update = vi.fn();
beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  root = createRoot(document.body.appendChild(document.createElement("div")));
});
afterEach(() => {
  act(() => root.unmount());
  document.body.replaceChildren();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  save.mockClear();
  update.mockClear();
});
const source = {
  id: "portrait",
  type: "image",
  fileId: "original-png",
  role: "character",
  status: "ready",
};
function render(crop: object | undefined, independent = false, asset = source) {
  const selected = {
    id: "smile",
    label: "微笑",
    assetId: "portrait",
    dialogueAvatar: {
      source: independent ? "independent" : "portrait",
      assetId: independent ? "old-avatar" : null,
      ...(crop ? { crop } : {}),
    },
  };
  const sibling = { id: "idle", label: "闲置", assetId: "portrait" };
  const hero = {
    id: "hero",
    name: "青松",
    dialogueAvatar: { enabled: true },
    expressions: [selected, sibling],
  };
  const other = { id: "guest", name: "银杏", expressions: [] };
  const document = {
    projectId: "project",
    characters: [hero, other],
    assets: [
      source,
      {
        id: "audio",
        type: "audio",
        fileId: "sound",
        role: "audio",
        status: "ready",
      },
    ],
    chapters: [],
    unrelated: { keep: true },
  } as unknown as GalgameStoryProject;
  const model = {
    document,
    onDocument: save,
    characters: document.characters,
    selectedCharacter: hero,
    selectedExpression: selected,
    activeAsset: asset,
    assetsById: new Map(),
    previewPosition: { name: "中心", x: 50, y: 50 },
    stageSettings: { anchor: "bottomCenter" },
    canvasWidth: 1280,
    canvasHeight: 720,
    inheritedExpressionHeight: 100,
    selectedExpressionHeight: 100,
    selectedFootprintHeight: 100,
    selectedFootprintWidth: 100,
    updateExpression: update,
  } as unknown as CharacterWorkspaceViewModel;
  act(() => root.render(<CharacterExpressionForm model={model} />));
  return { document, selected, sibling, hero, other };
}
function choose(label: string, text: string) {
  act(() =>
    document
      .querySelector<HTMLButtonElement>(
        `[role="combobox"][aria-label="${label}"]`,
      )!
      .click(),
  );
  const option = [
    ...document.querySelectorAll<HTMLElement>(
      `[role="listbox"][aria-label="${label}"] [role="option"]`,
    ),
  ].find((el) => el.textContent === text)!;
  expect(option).toBeTruthy();
  act(() => option.click());
}
it.each([false, true])(
  "binds an independent image atomically through source=%s and preserves crop and unrelated objects",
  (independent) => {
    const crop = { x: 11, y: 22, scale: 2.4 };
    const f = render(crop, independent);
    const before = JSON.stringify(f.document);
    choose(
      independent ? "独立头像素材" : "对白头像来源",
      independent ? "portrait" : "独立头像",
    );
    expect(save).toHaveBeenCalledTimes(1);
    expect(update).not.toHaveBeenCalled();
    const next = save.mock.calls[0][0] as GalgameStoryProject;
    expect(JSON.stringify(f.document)).toBe(before);
    expect(next.characters![1]).toBe(f.other);
    expect(next.characters![0].expressions![1]).toBe(f.sibling);
    expect(next.assets).toHaveLength(3);
    expect(next.assets![0]).toBe(f.document.assets![0]);
    const added = next.assets!.at(-1)!;
    expect(added).toEqual({
      id: expect.any(String),
      type: "image",
      role: "dialogueAvatar",
      fileId: "original-png",
      status: "ready",
    });
    expect(added.id).not.toBe("portrait");
    const avatar = next.characters![0].expressions![0].dialogueAvatar!;
    expect(avatar).toEqual({ source: "independent", assetId: added.id, crop });
    expect(avatar.crop).toBe(crop);
    expect(next.chapters).toBe(f.document.chapters);
  },
);
it.each([false, true])(
  "uses the same default crop through source=%s",
  (independent) => {
    render(undefined, independent);
    choose(
      independent ? "独立头像素材" : "对白头像来源",
      independent ? "portrait" : "独立头像",
    );
    expect(
      save.mock.calls[0][0].characters[0].expressions[0].dialogueAvatar.crop,
    ).toEqual({ x: 50, y: 25, scale: 1.8 });
  },
);
it("does not create an asset for a non-image active portrait", () => {
  render(undefined, false, { ...source, type: "audio" });
  choose("对白头像来源", "独立头像");
  expect(save).not.toHaveBeenCalled();
});
it("switches back to portrait through the existing expression update without creating an asset", () => {
  render(undefined, true);
  choose("对白头像来源", "跟随当前皮肤立绘");
  expect(save).not.toHaveBeenCalled();
  expect(update).toHaveBeenCalledTimes(1);
  const [id, patch] = update.mock.calls[0];
  expect(id).toBe("smile");
  expect(
    patch({
      id: "smile",
      dialogueAvatar: { source: "independent", assetId: "old" },
    }).dialogueAvatar,
  ).toEqual({
    source: "portrait",
    assetId: null,
    crop: { x: 50, y: 25, scale: 1.8 },
  });
});
