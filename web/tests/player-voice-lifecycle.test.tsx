// @vitest-environment jsdom
import { act, useRef } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi, type Mock } from "vitest";
import { useStoryPlayerAudio } from "@features/galgame-workshop/editor/useStoryPlayerAudio";
import { useStoryPlayerVoicePlayback } from "@features/galgame-workshop/editor/useStoryPlayerVoicePlayback";
import type { GalgameStoryAudioAsset, GalgameStoryBlock, GalgameStoryProject } from "@features/galgame-workshop/api";

const controls=vi.hoisted(()=>({fetch:vi.fn(),monitor:vi.fn()}));
vi.mock("@platform/api/client",()=>({fetchApiBlob:(...args:unknown[])=>controls.fetch(...args)}));
vi.mock("@features/galgame-workshop/editor/lipSync",async importOriginal=>({...await importOriginal<object>(),createAudioLevelMonitor:(...args:unknown[])=>controls.monitor(...args)}));
Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});
function deferred<T>(){let resolve!:(v:T)=>void;let reject!:(e:Error)=>void;const promise=new Promise<T>((yes,no)=>{resolve=yes;reject=no});return{promise,resolve,reject}}
type Media={node:HTMLAudioElement;play:Mock<()=>Promise<void>>;pause:Mock<()=>void>};
let root:Root;let current:ReturnType<typeof useStoryPlayerAudio>;let media:Media[];
let monitors:{pending:ReturnType<typeof deferred<void>>;dispose:Mock<()=>void>}[];
const NativeURL=URL;const advance=vi.fn();const exported=vi.fn();
const assets:GalgameStoryAudioAsset[]=[{id:"first",label:"first",fileId:"file-first",type:"audio",role:"voiceLine",status:"ready"},{id:"second",label:"second",fileId:"file-second",type:"audio",role:"voiceLine",status:"ready"}];
const documentValue={assets} as GalgameStoryProject;
const dialogues=assets.map(a=>({id:"line-"+a.id,type:"dialogue",characterId:"character",text:a.id,voiceAssetId:a.id}) satisfies Extract<GalgameStoryBlock,{type:"dialogue"}>);
const mix={voice:100,bgm:100,ambient:100,sfx:100};
function Probe({selected=0,mode="play"}:{selected?:number;mode?:"play"|"edit"}){
 current=useStoryPlayerAudio(documentValue,mix);const advanceModeRef=useRef<"auto">("auto");const advanceRef=useRef(advance);
 useStoryPlayerVoicePlayback({mode,dialogue:dialogues[selected],voiceAsset:assets[selected],hasTimelineMaster:false,advanceModeRef,advanceRef,exportAudioEvent:exported,audio:current});return null;
}
const render=(selected=0,mode:"play"|"edit"="play")=>act(()=>root.render(<Probe selected={selected} mode={mode}/>));
async function settle(){await act(async()=>{await Promise.resolve()})}
async function resume(index:number){monitors[index].pending.resolve();await settle()}
beforeEach(()=>{
 media=[];monitors=[];advance.mockClear();exported.mockClear();controls.fetch.mockReset().mockResolvedValue(new Blob(["voice"]));
 controls.monitor.mockReset().mockImplementation(()=>{const m={pending:deferred<void>(),dispose:vi.fn<()=>void>()};monitors.push(m);return{resume:()=>m.pending.promise,dispose:m.dispose}});
 let id=0;vi.stubGlobal("URL",class extends NativeURL{static createObjectURL(){return`blob:voice-${++id}`}static revokeObjectURL(){}});
 vi.stubGlobal("Audio",function(src:string){const node=document.createElement("audio");node.src=src;const m:Media={node,play:vi.fn<()=>Promise<void>>().mockResolvedValue(),pause:vi.fn<()=>void>()};node.play=m.play;node.pause=m.pause;node.load=vi.fn();media.push(m);return node});
 root=createRoot(document.body.appendChild(document.createElement("div")));
});
afterEach(async()=>{act(()=>root.unmount());act(()=>current?.cleanupPlayback());await settle();vi.useRealTimers();vi.restoreAllMocks();vi.unstubAllGlobals();document.body.replaceChildren()});
it("an obsolete monitor resume cannot start the previous dialogue",async()=>{
 render();await settle();render(1);await settle();await resume(0);expect(media[0].play).not.toHaveBeenCalled();await resume(1);expect(media[1].play).toHaveBeenCalledOnce();
});
it("entering edit mode invalidates a pending voice read",async()=>{
 const read=deferred<Blob>();controls.fetch.mockReturnValueOnce(read.promise);render();render(0,"edit");read.resolve(new Blob(["late"]));await settle();expect(media).toHaveLength(0);
});
it("an obsolete rejected play cannot rejoin pending audio or flag the current voice",async()=>{
 render();await settle();const old=deferred<void>();media[0].play.mockReturnValueOnce(old.promise);await resume(0);render(1);await settle();await resume(1);old.reject(new Error("old AbortError"));await settle();expect(current.pendingRef.current.size).toBe(0);expect(current.autoplayBlocked).toBe(false);expect(current.voicePlaying).toBe(true);
});
it("an obsolete successful play cannot mark an ended current voice as playing",async()=>{
 render();await settle();const old=deferred<void>();media[0].play.mockReturnValueOnce(old.promise);await resume(0);render(1);await settle();await resume(1);act(()=>media[1].node.dispatchEvent(new Event("ended")));old.resolve();await settle();expect(current.voicePlaying).toBe(false);
});
it("late ended events cannot schedule an advance for the new dialogue",async()=>{
 vi.useFakeTimers();render();await settle();await resume(0);render(1);await settle();act(()=>media[0].node.dispatchEvent(new Event("ended")));act(()=>vi.advanceTimersByTime(500));expect(advance).not.toHaveBeenCalled();
});
it("the current voice retains its 400ms auto advance and clears it on replacement",async()=>{
 vi.useFakeTimers();render();await settle();await resume(0);act(()=>media[0].node.dispatchEvent(new Event("ended")));act(()=>vi.advanceTimersByTime(399));expect(advance).not.toHaveBeenCalled();act(()=>vi.advanceTimersByTime(1));expect(advance).toHaveBeenCalledOnce();
 act(()=>media[0].node.dispatchEvent(new Event("ended")));render(1);await settle();act(()=>vi.advanceTimersByTime(500));expect(advance).toHaveBeenCalledOnce();
});
it("edit mode stops and detaches its voice exactly once",async()=>{
 render();await settle();await resume(0);render(0,"edit");expect(media[0].pause).toHaveBeenCalledOnce();expect(media[0].node.hasAttribute("src")).toBe(false);expect(monitors[0].dispose).toHaveBeenCalledOnce();expect(current.voiceRef.current).toBe(null);expect(current.voicePlaying).toBe(false);
});
it("current playback rejection still allows explicit retry",async()=>{
 render();await settle();media[0].play.mockRejectedValueOnce(new Error("blocked"));await resume(0);expect(current.pendingRef.current.has(media[0].node)).toBe(true);expect(current.autoplayBlocked).toBe(true);expect(await current.tryPlay(media[0].node)).toBe(true);expect(current.pendingRef.current.size).toBe(0);
});
it("player cleanup rejects stale pending-play state even outside the voice effect",async()=>{
 render(0,"edit");const node=document.createElement("audio"),pending=deferred<void>();node.play=vi.fn().mockReturnValue(pending.promise);const playing=current.tryPlay(node);act(()=>current.cleanupPlayback());pending.reject(new Error("after cleanup"));expect(await playing).toBe(false);await settle();expect(current.pendingRef.current.size).toBe(0);expect(current.autoplayBlocked).toBe(false);
});
it("the owned export voice emits one play and one stop on leaving playback",async()=>{
 render();await settle();await resume(0);act(()=>media[0].node.dispatchEvent(new Event("play")));render(0,"edit");expect(exported.mock.calls.map(([event])=>event.action)).toEqual(["play","stop"]);
});
