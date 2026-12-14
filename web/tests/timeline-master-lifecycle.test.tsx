// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi, type Mock } from "vitest";
import { useStoryPlayerAudio } from "@features/galgame-workshop/editor/useStoryPlayerAudio";
import type { GalgameStoryFragment, GalgameStoryProject } from "@features/galgame-workshop/api";
const controls=vi.hoisted(()=>({fetch:vi.fn(),monitor:vi.fn()}));
vi.mock("@platform/api/client",()=>({fetchApiBlob:(...args:unknown[])=>controls.fetch(...args)}));
vi.mock("@features/galgame-workshop/editor/lipSync",async original=>({...await original<object>(),createAudioLevelMonitor:(...args:unknown[])=>controls.monitor(...args)}));
Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});
function deferred<T>(){let resolve!:(v:T)=>void;let reject!:(e:Error)=>void;const promise=new Promise<T>((yes,no)=>{resolve=yes;reject=no});return{promise,resolve,reject}}
type Media={node:HTMLAudioElement;play:Mock<()=>Promise<void>>;pause:Mock<()=>void>;ready:number;listeners:Record<string,Set<EventListenerOrEventListenerObject>>};
let root:Root;let current:ReturnType<typeof useStoryPlayerAudio>;let media:Media[];let monitors:{pending:ReturnType<typeof deferred<void>>;dispose:Mock<()=>void>}[];
const NativeURL=URL;const mix={voice:80,bgm:100,ambient:100,sfx:100};
const assets=[{id:"first",label:"first",fileId:"file-first",type:"audio",role:"timelineMaster",status:"ready"},{id:"second",label:"second",fileId:"file-second",type:"audio",role:"timelineMaster",status:"ready"}] as const;
const doc={assets:[...assets]} as GalgameStoryProject;
const fragment=(assetId="first")=>({id:"fragment",title:"timeline",blocks:[],timeline:{durationMs:6000,masterAudio:{assetId,volume:70}}}) as GalgameStoryFragment;
function Probe(){current=useStoryPlayerAudio(doc,mix);return null}
async function settle(){await act(async()=>{await Promise.resolve()})}
function sync(position=0,play=true,asset="first"){return current.syncTimelineMaster(fragment(asset),position,play)}
async function metadata(i:number){media[i].ready=1;act(()=>media[i].node.dispatchEvent(new Event("loadedmetadata")));await settle()}
async function resume(i:number){monitors[i].pending.resolve();await settle()}
beforeEach(()=>{
 media=[];monitors=[];controls.fetch.mockReset().mockResolvedValue(new Blob(["audio"]));controls.monitor.mockReset().mockImplementation(()=>{const m={pending:deferred<void>(),dispose:vi.fn<()=>void>()};monitors.push(m);return{resume:()=>m.pending.promise,dispose:m.dispose}});
 let id=0;vi.stubGlobal("URL",class extends NativeURL{static createObjectURL(){return`blob:master-${++id}`}static revokeObjectURL(){}});
 vi.stubGlobal("Audio",function(src:string){const node=document.createElement("audio");node.src=src;const m:Media={node,play:vi.fn<()=>Promise<void>>().mockResolvedValue(),pause:vi.fn<()=>void>(),ready:0,listeners:{}};Object.defineProperty(node,"readyState",{get:()=>m.ready});node.play=m.play;node.pause=m.pause;node.load=vi.fn();const add=node.addEventListener.bind(node),remove=node.removeEventListener.bind(node);node.addEventListener=((name:string,fn:EventListenerOrEventListenerObject,options?:AddEventListenerOptions)=>{(m.listeners[name]??=new Set()).add(fn);add(name,fn,options)}) as typeof node.addEventListener;node.removeEventListener=((name:string,fn:EventListenerOrEventListenerObject,options?:EventListenerOptions)=>{m.listeners[name]?.delete(fn);remove(name,fn,options)}) as typeof node.removeEventListener;media.push(m);return node});root=createRoot(document.body.appendChild(document.createElement("div")));act(()=>root.render(<Probe/>));
});
afterEach(async()=>{act(()=>current.cleanupPlayback());await settle();act(()=>root.unmount());vi.restoreAllMocks();vi.unstubAllGlobals();document.body.replaceChildren()});
it("two same-file reads create one current master at the latest seek",async()=>{
 const first=sync(1000,false),latest=sync(2500,false);await settle();expect(controls.fetch).toHaveBeenCalledTimes(1);expect(media).toHaveLength(1);await metadata(0);expect(await first).toBe(false);expect(await latest).toBe(true);expect(media[0].node.currentTime).toBe(2.5);
});
it("a late old asset read cannot replace a newer master",async()=>{
 const old=deferred<Blob>(),next=deferred<Blob>();controls.fetch.mockReturnValueOnce(old.promise).mockReturnValueOnce(next.promise);const first=sync(1000,false),second=sync(2000,false,"second");next.resolve(new Blob(["second"]));await settle();await metadata(0);expect(await second).toBe(true);old.resolve(new Blob(["first"]));expect(await first).toBe(false);await settle();expect(media).toHaveLength(1);expect(current.timelineMasterRef.current?.storyAssetId).toBe("second");
});
it("pause during monitor resume prevents a delayed play",async()=>{
 const pending=sync(1000);await settle();await metadata(0);act(()=>current.pauseTimelineMaster());await resume(0);expect(await pending).toBe(false);expect(media[0].play).not.toHaveBeenCalled();
});
it("a newer paused seek owns the position while an old resume finishes",async()=>{
 const old=sync(1000);await settle();await metadata(0);expect(await sync(3000,false)).toBe(true);await resume(0);expect(await old).toBe(false);expect(media[0].node.currentTime).toBe(3);expect(media[0].play).not.toHaveBeenCalled();
});
it("pause settles a metadata wait and removes its listeners",async()=>{
 const pending=sync();await settle();let result:boolean|undefined;void pending.then(v=>{result=v});act(()=>current.pauseTimelineMaster());await settle();expect(result).toBe(false);expect(media[0].listeners.loadedmetadata.size).toBe(0);expect(media[0].listeners.error.size).toBe(0);
});
it("cleanup settles a metadata wait without another media event",async()=>{
 const pending=sync();await settle();let result:boolean|undefined;void pending.then(v=>{result=v});act(()=>current.cleanupPlayback());await settle();expect(result).toBe(false);expect(media[0].listeners.loadedmetadata.size).toBe(0);expect(monitors[0].dispose).toHaveBeenCalledOnce();
});
it("a rejected play after pause cannot restore a blocked-audio entry",async()=>{
 const pending=sync();await settle();await metadata(0);const play=deferred<void>();media[0].play.mockReturnValueOnce(play.promise);await resume(0);act(()=>current.pauseTimelineMaster());play.reject(new Error("old abort"));expect(await pending).toBe(false);await settle();expect(current.pendingRef.current.size).toBe(0);expect(current.autoplayBlocked).toBe(false);
});
it("a resolved play after a newer paused seek cannot return success",async()=>{
 const pending=sync(500);await settle();await metadata(0);const play=deferred<void>();media[0].play.mockReturnValueOnce(play.promise);await resume(0);expect(await sync(2200,false)).toBe(true);play.resolve();expect(await pending).toBe(false);expect(media[0].node.currentTime).toBe(2.2);
});
it("current paused seeks and explicit playback reuse one media graph",async()=>{
 const first=sync(400,false);await settle();await metadata(0);expect(await first).toBe(true);expect(await sync(1700,false)).toBe(true);const playing=sync(1700,true);await resume(0);expect(await playing).toBe(true);expect(media).toHaveLength(1);expect(monitors).toHaveLength(1);expect(media[0].play).toHaveBeenCalledOnce();expect(media[0].node.volume).toBeCloseTo(.56);
});
it("an old master pause event cannot change the new master state",async()=>{
 const first=sync(0,false);await settle();await metadata(0);await first;const second=sync(0,true,"second");await settle();await metadata(1);await resume(1);await second;act(()=>media[1].node.dispatchEvent(new Event("play")));act(()=>media[0].node.dispatchEvent(new Event("pause")));expect(current.voicePlaying).toBe(true);
});
it("current metadata errors still return false and remove wait listeners",async()=>{
 const pending=sync();await settle();act(()=>media[0].node.dispatchEvent(new Event("error")));expect(await pending).toBe(false);expect(media[0].listeners.loadedmetadata.size).toBe(0);
});
