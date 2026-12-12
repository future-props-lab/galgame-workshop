// @vitest-environment jsdom
import {act} from "react";
import {createRoot,type Root} from "react-dom/client";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {useGalgameWorkshopEditorBase} from "../src/features/galgame-workshop/editor/useGalgameWorkshopEditorBase";
const mock=vi.hoisted(()=>({save:vi.fn(),close:undefined as undefined|((signal:AbortSignal)=>Promise<unknown>)}));
vi.mock("@fpl/core-ui/lifecycle", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@fpl/core-ui/lifecycle")>()),
  useEditorSave: (save: typeof mock.close) => { mock.close = save; },
}));
const original={revision:1,document:{schemaVersion:"1.4",characters:[],scenes:[],audioAssets:[],cgAssets:[],videoAssets:[],chapters:[{id:"chapter-1",order:0,title:"fixture",entryFragmentId:"main",fragments:[{id:"main",title:"main",blocks:[]}]}]}};
vi.mock("@features/galgame-workshop/api",async(importOriginal)=>({
 ...await importOriginal<any>(),
 getGalgameWorkshopProject:async()=>({id:"fixture",title:"fixture"}),
 getGalgameStoryDocument:async()=>original,
 getGalgameStoryReport:async()=>({story_revision:1,errors:[],warnings:[]}),
 putGalgameStoryDocument:(...args:any[])=>mock.save(...args),
}));
Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});
let root:Root,host:HTMLDivElement,client:QueryClient,value:any;
function Fixture(){value=useGalgameWorkshopEditorBase({projectId:"fixture"});return null}
const settle=()=>new Promise(resolve=>setTimeout(resolve,30));
beforeEach(async()=>{
 vi.clearAllMocks();host=document.createElement("div");document.body.append(host);root=createRoot(host);
 client=new QueryClient({defaultOptions:{queries:{retry:false},mutations:{retry:false}}});
 await act(async()=>{root.render(<QueryClientProvider client={client}><Fixture/></QueryClientProvider>);await settle()});
 await act(async()=>{await settle()});expect(value.status).toBe("ready");
});
afterEach(()=>{act(()=>root.unmount());client.clear();host.remove()});
it("flushes a scheduled autosave on close and does not save an already saved document again",async()=>{
 mock.save.mockImplementation(async(_id,document,revision)=>({document,revision:revision+1}));
 act(()=>value.replaceDocument({...value.document,title:"latest"}));
 expect(mock.save).not.toHaveBeenCalled();
 await act(async()=>{await mock.close!(new AbortController().signal)});
 expect(mock.save).toHaveBeenCalledTimes(1);expect(mock.save.mock.calls[0][1].title).toBe("latest");expect(value.saveState).toBe("saved");
 await act(async()=>{await mock.close!(new AbortController().signal)});expect(mock.save).toHaveBeenCalledTimes(1);
});
it("keeps failed autosave content and refuses a successful close receipt",async()=>{
 mock.save.mockRejectedValue(new Error("save unavailable"));
 act(()=>value.replaceDocument({...value.document,title:"draft"}));
 await act(async()=>{await expect(mock.close!(new AbortController().signal)).rejects.toThrow("尚未保存")});
 expect(value.document.title).toBe("draft");expect(value.saveState).toBe("error");
});
