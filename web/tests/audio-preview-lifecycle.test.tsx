// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi, type Mock } from "vitest";
import { StoryAudioPreview } from "@features/galgame-workshop/editor/StoryAudioPreview";

const network = vi.hoisted(() => ({ fetch: vi.fn() }));
vi.mock("@platform/api/client", () => ({ fetchApiBlob: (...args: unknown[]) => network.fetch(...args) }));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
const NativeURL = URL;
function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}
type Media = { element: HTMLAudioElement; play: Mock<() => Promise<void>>; pause: Mock<() => void>; load: Mock<() => void>; paused: boolean };
let root: Root;
let host: HTMLDivElement;
let media: Media[];
let created: Mock<(blob: Blob) => string>;
let revoked: Mock<(url: string) => void>;
const duration = vi.fn();
const render = (fileId = "first") => act(() => root.render(<StoryAudioPreview fileId={fileId} label={fileId} onDurationMs={duration} />));
async function settle() { await act(async () => { await Promise.resolve(); }); }
async function ready(index = media.length - 1) {
  await settle();
  act(() => media[index].element.dispatchEvent(new Event("loadedmetadata")));
}
function click() { act(() => host.querySelector("button")!.click()); }
beforeEach(() => {
  network.fetch.mockReset().mockResolvedValue(new Blob(["audio"]));
  duration.mockClear();media=[];let sequence=0;
  created=vi.fn((_blob: Blob) => `blob:preview-${++sequence}`);revoked=vi.fn();
  vi.stubGlobal("URL", class extends NativeURL {
    static createObjectURL(blob: Blob) { return created(blob); }
    static revokeObjectURL(url: string) { revoked(url); }
  });
  vi.stubGlobal("Audio", function () {
    const element=document.createElement("audio");
    const record: Media={ element, play:vi.fn<() => Promise<void>>(), pause:vi.fn<() => void>(), load:vi.fn<() => void>(), paused:true };
    record.play.mockImplementation(() => {record.paused=false;return Promise.resolve();});
    record.pause.mockImplementation(() => {record.paused=true;});
    Object.defineProperties(element,{paused:{get:()=>record.paused},duration:{value:2}});
    element.play=record.play;element.pause=record.pause;element.load=record.load;
    media.push(record);return element;
  });
  host=document.body.appendChild(document.createElement("div"));root=createRoot(host);
});
afterEach(async () => {
  act(() => root.unmount());await settle();vi.restoreAllMocks();vi.unstubAllGlobals();document.body.replaceChildren();
});
it("obsolete successful play cannot mark the newly selected audio as playing", async () => {
  render();await ready();const old=deferred<void>();media[0].play.mockReturnValueOnce(old.promise);click();
  render("second");await ready();old.resolve();await settle();
  expect(host.querySelector("button")!.getAttribute("aria-label")).toBe("试听second");
});
it("obsolete rejected play cannot replace a new audio's duration with an error", async () => {
  render();await ready();const old=deferred<void>();media[0].play.mockReturnValueOnce(old.promise);click();
  render("second");await ready();old.reject(new Error("old aborted play"));await settle();
  expect(host.textContent).toContain("00:02");expect(host.textContent).not.toContain("浏览器阻止");
});
it("a pending play cannot undo an explicit pause on the same audio", async () => {
  render();await ready();const pending=deferred<void>();media[0].play.mockImplementationOnce(()=>{media[0].paused=false;return pending.promise;});click();click();
  pending.resolve();await settle();
  expect(media[0].pause).toHaveBeenCalledTimes(1);expect(host.querySelector("button")!.getAttribute("aria-label")).toBe("试听first");
});
it("current playback errors remain visible and an explicit retry succeeds", async () => {
  render();await ready();media[0].play.mockRejectedValueOnce(new Error("blocked"));click();await settle();
  expect(host.textContent).toContain("浏览器阻止了试听");click();await settle();
  expect(host.querySelector("button")!.getAttribute("aria-label")).toBe("暂停first");expect(host.textContent).toContain("00:02");
});
it("switching and unmounting cancel only their owned content reads", async () => {
  network.fetch.mockImplementation(()=>new Promise<Blob>(()=>{}));render();
  const first=network.fetch.mock.calls[0][1].signal as AbortSignal|undefined;
  render("second");const second=network.fetch.mock.calls[1][1].signal as AbortSignal|undefined;
  expect(first?.aborted).toBe(true);expect(second?.aborted).toBe(false);
  act(()=>root.render(null));expect(second?.aborted).toBe(true);
});
it("late blobs and media events cannot allocate URLs or report obsolete metadata", async () => {
  const old=deferred<Blob>();network.fetch.mockReturnValueOnce(old.promise);render();render("second");await ready();
  old.resolve(new Blob(["old"]));await settle();act(()=>media[0].element.dispatchEvent(new Event("loadedmetadata")));
  expect(created).toHaveBeenCalledTimes(1);expect(duration.mock.calls).toEqual([[2000]]);expect(media[0].element.hasAttribute("src")).toBe(false);
});
it("replacement and unmount pause, detach and revoke each owned URL once", async () => {
  render();await ready();render("second");await ready();
  expect(media[0].pause).toHaveBeenCalledTimes(1);expect(media[0].element.hasAttribute("src")).toBe(false);
  expect(revoked.mock.calls).toEqual([["blob:preview-1"]]);
  act(()=>root.render(null));expect(media[1].pause).toHaveBeenCalledTimes(1);expect(media[1].element.hasAttribute("src")).toBe(false);
  expect(revoked.mock.calls).toEqual([["blob:preview-1"],["blob:preview-2"]]);
});
