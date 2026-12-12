// @vitest-environment jsdom
import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, it, vi } from "vitest";
import type {
  GalgameStoryChapter,
  GalgameStoryProject,
} from "@features/galgame-workshop/api";
import {
  ChapterCast,
  FragmentOverviewInspector,
} from "@features/galgame-workshop/editor/EditorShared";
import { Field } from "@features/galgame-workshop/editor/InspectorFieldControls";

vi.mock("@features/galgame-workshop/editor/StoryAssetImage", () => ({
  StoryAssetImage: ({
    fileId,
    fallback,
  }: {
    fileId?: string;
    fallback: ReactNode;
  }) => (fileId ? <img alt="" data-file={fileId} /> : fallback),
}));

function render(content: ReactNode) {
  const root = document.createElement("div");
  root.innerHTML = renderToStaticMarkup(content);
  return root;
}

const chapter: GalgameStoryChapter = {
  id: "chapter",
  order: 0,
  title: "第一章",
  entryFragmentId: "scene",
  fragments: [
    {
      id: "scene",
      title: "序幕",
      blocks: [
        {
          type: "removeCharacter",
          id: "clear",
          all: true,
          characterId: "ignored",
        },
        { type: "dialogue", id: "line", characterId: "hero", text: "你好" },
        { type: "dialogue", id: "again", characterId: "hero", text: "再见" },
        {
          type: "removeCharacter",
          id: "leave",
          all: false,
          characterId: "missing",
        },
        { type: "dialogue", id: "reply", characterId: "guest", text: "好" },
        { type: "dialogue", id: "extra", characterId: "fourth", text: "晚安" },
      ],
    },
  ],
};
const hero = {
  id: "hero",
  name: "阿青",
  description: "",
  defaultExpressionId: "normal",
  expressions: [{ id: "normal", label: "默认", assetId: "base" }],
};
const story: GalgameStoryProject = {
  schemaVersion: "1.4",
  synopsis: "",
  characters: [
    {
      ...hero,
      defaultPortraitSkinId: "winter",
      portraitSkins: [
        {
          id: "winter",
          name: "冬日",
          overrides: [{ expressionId: "normal", assetId: "coat" }],
        },
      ],
    },
    { id: "guest", name: "小林", description: "" },
  ],
  assets: ["base", "coat"].map((id) => ({
    id,
    fileId: "file-" + id,
    type: "image",
    role: "characterPortrait",
    status: "ready",
  })),
};

it("shows the default skin and only the first three distinct chapter characters", () => {
  const root = render(<ChapterCast document={story} chapter={chapter} />);
  const cast = root.querySelector('[aria-label="章节角色"]')!;
  expect([...cast.children].map((item) => item.getAttribute("title"))).toEqual([
    "阿青",
    null,
    "小林",
  ]);
  expect(cast.querySelector("img")?.dataset.file).toBe("file-coat");
  expect(cast.textContent).toBe("角小");
});
it("keeps the default expression on older stories and initials for missing artwork", () => {
  const legacy: GalgameStoryProject = {
    ...story,
    schemaVersion: "1.0",
    characters: [hero],
  };
  const portrait = render(<ChapterCast document={legacy} chapter={chapter} />);
  expect(portrait.querySelector("img")?.dataset.file).toBe("file-base");
  const missing = render(
    <ChapterCast document={{ ...legacy, assets: [] }} chapter={chapter} />,
  );
  expect(missing.textContent).toBe("阿角角");
  expect(
    render(
      <ChapterCast
        document={legacy}
        chapter={{ ...chapter, fragments: undefined }}
      />,
    ).children,
  ).toHaveLength(0);
});
it("shows an estimated entry and an empty timed fragment without guessing its block count", () => {
  const fragment = chapter.fragments![0];
  const entry = render(
    <FragmentOverviewInspector
      fragment={fragment}
      durationMs={62003}
      isEntry
      estimated
    />,
  );
  expect(entry.querySelector("em")?.textContent).toBe("入口");
  expect(entry.textContent).toContain("估算时长01:02.003");
  expect(entry.textContent).toContain("Block 数量6");
  const later = render(
    <FragmentOverviewInspector
      fragment={{ ...fragment, blocks: undefined }}
      durationMs={0}
      isEntry={false}
      estimated={false}
    />,
  );
  expect(later.querySelector("em")).toBeNull();
  expect(later.textContent).toContain("剧情时长00:00.000");
  expect(later.textContent).toContain("Block 数量0");
});
it("associates the inspector label with its input", () => {
  const root = render(
    <Field label="标题">
      <input />
    </Field>,
  );
  expect(root.querySelector("input")?.labels?.[0].textContent).toBe("标题");
});
