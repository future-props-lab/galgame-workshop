// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi, type Mock } from "vitest";
import { useStoryPlayerAudio } from "@features/galgame-workshop/editor/useStoryPlayerAudio";
import type { GalgameStoryProject } from "@features/galgame-workshop/api";

const network = vi.hoisted(() => ({ fetch: vi.fn() }));
vi.mock("@platform/api/client", () => ({ fetchApiBlob: (...args: unknown[]) => network.fetch(...args) }));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
const NativeURL = URL;
let root: Root;
let latest: ReturnType<typeof useStoryPlayerAudio>;
let createURL: Mock<(blob: Blob) => string>;
let revokeURL: Mock<(url: string) => void>;
function deferred() {
  let resolve!: (blob: Blob) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<Blob>((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}
function Probe() {
  latest = useStoryPlayerAudio({ assets: [{ id: "audio", type: "audio", fileId: "file" }] } as unknown as GalgameStoryProject,
    { voice: 100, bgm: 100, ambient: 100, sfx: 100 });
  return null;
}
async function settle() { await act(async () => { await Promise.resolve(); }); }
beforeEach(() => {
  network.fetch.mockReset().mockImplementation(() => new Promise<Blob>(() => {}));
  let sequence = 0;
  createURL = vi.fn((_blob: Blob) => `blob:player-${++sequence}`); revokeURL = vi.fn((_url: string) => {});
  vi.stubGlobal("URL", class extends NativeURL {
    static createObjectURL(blob: Blob) { return createURL(blob); }
    static revokeObjectURL(url: string) { revokeURL(url); }
  });
  root = createRoot(document.body.appendChild(document.createElement("div")));
  act(() => root.render(<Probe />));
});
afterEach(async () => {
  act(() => latest.cleanupPlayback());
  await settle();
  act(() => root.unmount());
  vi.restoreAllMocks(); vi.unstubAllGlobals(); document.body.replaceChildren();
});

it("a rejected media fetch is evicted for an explicit retry, without auto-fetching", async () => {
  const first = deferred(); const retry = deferred();
  network.fetch.mockReturnValueOnce(first.promise).mockReturnValueOnce(retry.promise);
  const failed = latest.objectUrl("file");
  const caught = failed.catch(error => error);
  const error = new Error("network unavailable"); first.reject(error);
  expect(await caught).toBe(error);
  expect(network.fetch).toHaveBeenCalledTimes(1);
  const next = latest.objectUrl("file");
  expect(next).not.toBe(failed); expect(network.fetch).toHaveBeenCalledTimes(2);
  retry.resolve(new Blob(["retry"]));
  expect(await next).toBe("blob:player-1");
  expect(createURL).toHaveBeenCalledTimes(1);
  expect(latest.objectUrl("file")).toBe(next);
});

it("concurrent callers share one fetch and retain the fulfilled URL until cleanup", async () => {
  const request = deferred(); network.fetch.mockReturnValue(request.promise);
  const first = latest.objectUrl("file"); const second = latest.objectUrl("file");
  expect(second).toBe(first); expect(network.fetch).toHaveBeenCalledTimes(1);
  request.resolve(new Blob(["one"]));
  expect(await first).toBe("blob:player-1"); expect(await second).toBe("blob:player-1");
  expect(createURL).toHaveBeenCalledTimes(1); expect(revokeURL).not.toHaveBeenCalled();
  expect(latest.objectUrl("file")).toBe(first);
  act(() => latest.cleanupPlayback()); await settle();
  expect(revokeURL.mock.calls).toEqual([["blob:player-1"]]);
});

it("a previous generation's rejected fetch cannot remove the new pending entry", async () => {
  const old = deferred(); const current = deferred();
  network.fetch.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise);
  const oldResult = latest.objectUrl("file").catch(error => error);
  act(() => latest.cleanupPlayback());
  const pending = latest.objectUrl("file");
  const error = new Error("old failure"); old.reject(error); expect(await oldResult).toBe(error);
  expect(latest.objectUrl("file")).toBe(pending); expect(network.fetch).toHaveBeenCalledTimes(2);
  current.resolve(new Blob(["new"])); expect(await pending).toBe("blob:player-1");
  expect(revokeURL).not.toHaveBeenCalled();
});

it("player_reset revokes an obsolete resolved URL once without clearing a new generation's cache", async () => {
  const old = deferred(); const current = deferred();
  network.fetch.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise);
  const oldResult = latest.objectUrl("file").catch(error => error);
  act(() => latest.cleanupPlayback());
  const pending = latest.objectUrl("file");
  old.resolve(new Blob(["obsolete"]));
  expect((await oldResult).message).toBe("player_reset"); await settle();
  expect(revokeURL.mock.calls).toEqual([["blob:player-1"]]);
  expect(latest.objectUrl("file")).toBe(pending); expect(network.fetch).toHaveBeenCalledTimes(2);
  current.resolve(new Blob(["current"])); expect(await pending).toBe("blob:player-2");
  expect(latest.objectUrl("file")).toBe(pending);
  act(() => latest.cleanupPlayback()); await settle();
  expect(revokeURL.mock.calls).toEqual([["blob:player-1"], ["blob:player-2"]]);
});

it("cleanup revokes an already fulfilled generation while a new same-file fetch remains reusable", async () => {
  const current = deferred(); network.fetch.mockResolvedValueOnce(new Blob(["old"])).mockReturnValueOnce(current.promise);
  expect(await latest.objectUrl("file")).toBe("blob:player-1");
  act(() => latest.cleanupPlayback());
  const pending = latest.objectUrl("file"); await settle();
  expect(revokeURL.mock.calls).toEqual([["blob:player-1"]]);
  expect(latest.objectUrl("file")).toBe(pending);
  current.resolve(new Blob(["new"])); expect(await pending).toBe("blob:player-2");
});

it("an explicit audio-block replay fetches after failure and only then creates and plays media", async () => {
  const first = deferred(); const retry = deferred();
  network.fetch.mockReturnValueOnce(first.promise).mockReturnValueOnce(retry.promise);
  const audios: HTMLAudioElement[] = [];
  vi.stubGlobal("Audio", function () { const audio = document.createElement("audio"); audios.push(audio); return audio; });
  const play = vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue(undefined);
  vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {});
  const block = { id: "block", type: "audio", action: "play", channel: "sfx", assetId: "audio", volume: 70, fadeMs: 0, loop: false } as Parameters<typeof latest.executeAudioBlock>[0];
  act(() => latest.executeAudioBlock(block)); first.reject(new Error("temporary network failure")); await settle();
  expect(audios).toHaveLength(0); expect(play).not.toHaveBeenCalled();
  act(() => latest.executeAudioBlock(block)); expect(network.fetch).toHaveBeenCalledTimes(2);
  retry.resolve(new Blob(["retry"])); await settle();
  expect(audios).toHaveLength(1); expect(play).toHaveBeenCalledTimes(1); expect(audios[0].volume).toBe(.7);
});
