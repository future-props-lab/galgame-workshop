// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { AudioInspectorFields } from "@features/galgame-workshop/editor/AudioInspectorFields";
import type { BlockInspectorViewModel } from "@features/galgame-workshop/editor/InspectorFieldControls";
let root: Root;
let current: unknown, result: unknown;
const patch = vi.fn((update: (value: unknown) => unknown) => {
  result = update(current);
});
const audio = (action: "play" | "stop") => ({
  id: "sound",
  type: "audio" as const,
  channel: "bgm",
  action,
  assetId: action === "play" ? "song" : null,
  volume: 37,
  loop: true,
  fadeMs: 1200,
  custom: "keep",
});
function render(
  action: "play" | "stop",
  override: Partial<BlockInspectorViewModel> = {},
) {
  current = audio(action);
  result = undefined;
  const model = {
    block: audio(action),
    document: {
      assets: [
        {
          id: "song",
          type: "audio",
          role: "backgroundMusic",
          label: "音乐",
          fileId: "file",
        },
      ],
    },
    patch,
    ...override,
  } as unknown as BlockInspectorViewModel;
  act(() => root.render(<AudioInspectorFields model={model} />));
  return model;
}
function change(input: HTMLInputElement, value: string) {
  act(() => {
    Object.getOwnPropertyDescriptor(
      HTMLInputElement.prototype,
      "value",
    )!.set!.call(input, value);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
}
beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  root = createRoot(document.body.appendChild(document.createElement("div")));
});
afterEach(() => {
  act(() => root.unmount());
  document.body.replaceChildren();
  patch.mockClear();
  vi.unstubAllGlobals();
});
it.each(["play", "stop"] as const)(
  "%s fade keeps labels, numeric clamping and original fields",
  (action) => {
    render(action);
    const label = action === "play" ? "淡入时间" : "淡出时间";
    const number = document.querySelector<HTMLInputElement>(
      `input[aria-label="${label}"]`,
    )!;
    expect(number.value).toBe("1200");
    expect(number.min).toBe("0");
    expect(number.max).toBe("10000");
    expect(number.step).toBe("100");
    for (const [input, expected] of [
      ["15000", 10000],
      ["-200", 0],
      ["", 0],
      ["2300", 2300],
    ] as const) {
      change(number, input);
      const update = patch.mock.calls.at(-1)![0];
      const current = audio(action);
      expect(result).toEqual({ ...current, fadeMs: expected });
      const other = { id: "text", type: "dialogue" };
      expect(update(other)).toBe(other);
    }
    expect(
      document
        .querySelector('input[aria-label="音轨 ID"]')
        ?.getAttribute("readonly"),
    ).not.toBeNull();
  },
);
it.each(["play", "stop"] as const)(
  "%s fade slider patches the same field and respects the latest audio block",
  (action) => {
    render(action);
    const label = action === "play" ? "淡入时间滑杆" : "淡出时间滑杆";
    const slider = document.querySelector<HTMLInputElement>(
      `input[aria-label="${label}"]`,
    )!;
    expect(slider.value).toBe("1200");
    const latest = {
      ...audio(action),
      volume: 91,
      loop: false,
      assetId: "latest",
    };
    current = latest;
    change(slider, "3400");
    expect(result).toEqual({ ...latest, fadeMs: 3400 });
  },
);
it("play-only controls stay separate and switching actions changes only the original action fields", () => {
  render("play");
  expect(document.querySelector('[aria-label="播放音量"]')).not.toBeNull();
  expect(document.querySelector('input[type="checkbox"]')).not.toBeNull();
  const stop = Array.from(document.querySelectorAll("button")).find(
    (b) => b.textContent === "停止通道",
  )!;
  act(() => stop.click());
  expect(patch.mock.calls.at(-1)![0](audio("play"))).toEqual({
    ...audio("play"),
    action: "stop",
    assetId: null,
  });
  render("stop");
  expect(document.querySelector('[aria-label="播放音量"]')).toBeNull();
  expect(document.querySelector('input[type="checkbox"]')).toBeNull();
  expect(document.querySelector('[aria-label="淡入时间"]')).toBeNull();
  expect(document.querySelector('[aria-label="淡出时间"]')).not.toBeNull();
});
it("missing or nonaudio models render no fade control", () => {
  for (const override of [
    { block: null },
    { block: { id: "x", type: "dialogue" } },
    { document: null },
    { patch: undefined },
  ]) {
    render("play", override as unknown as Partial<BlockInspectorViewModel>);
    expect(document.querySelector(".galgame-audio-inspector")).toBeNull();
  }
});
