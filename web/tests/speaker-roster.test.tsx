// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, expect, it, vi } from "vitest";
import example from "../../docs/galgame-speakers.example.json";
import { CharacterListPanel } from "@features/galgame-workshop/editor/CharacterListPanel";
import type { CharacterWorkspaceViewModel } from "@features/galgame-workshop/editor/characterWorkspaceViewModel";
import { speakerRoster } from "@features/galgame-workshop/editor/speakerRoster";

vi.mock("@features/galgame-workshop/editor/CharacterAvatar", () => ({
  CharacterAvatar: () => null,
}));
const read = (blob: Blob) =>
  new Promise<unknown>((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(reader.error);
    reader.onload = () => resolve(JSON.parse(String(reader.result)));
    reader.readAsText(blob, "UTF-8");
  });
const characters = [
  {
    id: "private-id",
    name: " 林夏 ",
    description: "private text",
    voiceProfile: { sampleAssetId: "secret" },
  },
  {
    id: "other-id",
    name: "星野",
    themeColor: "#4aa3df",
    displayNames: [{ name: "hidden" }],
  },
];
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it("matches the published file and omits private character data", async () => {
  const file = speakerRoster(characters);
  expect(file.type).toBe("application/json;charset=utf-8");
  expect(await read(file)).toEqual(example);
  expect(characters[0].name).toBe(" 林夏 ");
});

it("preserves duplicate names, counts Unicode code points and rejects invalid drafts", async () => {
  const name = "🎧".repeat(120);
  const file = speakerRoster(Array.from({ length: 200 }, () => ({ name })));
  expect(file.size).toBeLessThanOrEqual(1024 * 1024);
  expect(await read(file)).toEqual({
    ...example,
    characters: Array.from({ length: 200 }, () => ({ name, color: "#E75B55" })),
  });
  expect(() => speakerRoster([])).toThrow("200");
  expect(() => speakerRoster(Array(201).fill({ name }))).toThrow("200");
  for (const invalid of ["  ", name + "x", "\uD800"])
    expect(() => speakerRoster([{ name: invalid }])).toThrow("名称");
  for (const themeColor of ["red", "#abc", "#12345678", "url(secret)"])
    expect(() => speakerRoster([{ name, themeColor }])).toThrow("主题色");
});

it("confirms the visible draft only, never saves it and releases the download even when blocked", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const createObjectURL = vi.fn((_blob: Blob) => "blob:roster");
  const revokeObjectURL = vi.fn();
  vi.stubGlobal(
    "URL",
    Object.assign(class extends URL {}, { createObjectURL, revokeObjectURL }),
  );
  const transport = vi.fn();
  vi.stubGlobal("fetch", transport);
  const names: string[] = [];
  const click = vi
    .spyOn(HTMLAnchorElement.prototype, "click")
    .mockImplementation(function (this: HTMLAnchorElement) {
      names.push(this.download);
    });
  const root = createRoot(
    document.body.appendChild(document.createElement("div")),
  );
  const onDocument = vi.fn(),
    onNotice = vi.fn();
  const show = (filtered: typeof characters, query: string) => {
    const model = {
      document: { characters, projectId: "hidden" },
      characters,
      filtered,
      query,
      onDocument,
      onNotice,
    } as unknown as CharacterWorkspaceViewModel;
    act(() => root.render(<CharacterListPanel model={model} />));
  };
  const button = (text: string) =>
    Array.from(document.querySelectorAll("button")).find(
      (b) => b.textContent === text,
    )!;
  const press = (text: string) => act(() => button(text).click());
  try {
    show([], "missing");
    expect(button("导出角色名单").disabled).toBe(true);
    show([characters[1]], "星");
    press("导出角色名单");
    const description = document.querySelector(
      '[role="alertdialog"]',
    )!.textContent!;
    expect(description).toContain("仅导出筛选结果（1 / 2）");
    expect(description).toContain("尚未保存");
    press("取消");
    expect(createObjectURL).not.toHaveBeenCalled();
    press("导出角色名单");
    press("下载 JSON");
    expect(names).toEqual(["galgame-speakers.json"]);
    expect(await read(createObjectURL.mock.calls[0][0])).toEqual({
      ...example,
      characters: [example.characters[1]],
    });
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:roster");
    show(characters, "");
    click.mockImplementationOnce(() => {
      throw Error("下载被阻止");
    });
    press("导出角色名单");
    expect(
      document.querySelector('[role="alertdialog"]')!.textContent,
    ).toContain("导出全部角色（2 / 2）");
    press("下载 JSON");
    expect(onNotice).toHaveBeenCalledWith("下载被阻止");
    expect(revokeObjectURL).toHaveBeenCalledTimes(2);
    expect(document.querySelector("a[download]")).toBeNull();
    expect(onDocument).not.toHaveBeenCalled();
    expect(transport).not.toHaveBeenCalled();
  } finally {
    act(() => root.unmount());
    document.body.replaceChildren();
  }
});
