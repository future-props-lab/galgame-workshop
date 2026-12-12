// @vitest-environment jsdom
import {act} from "react";
import {createRoot,type Root} from "react-dom/client";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import { useAssetOverviewController } from "@features/galgame-workshop/editor/assets/useAssetOverviewController";
import { galgameQueryKeys } from "@features/galgame-workshop/queryKeys";
import {ApiError} from "@platform/api/client";
import {useGalgameWorkshopEditorController} from "../src/features/galgame-workshop/editor/useGalgameWorkshopEditorController";
const mock=vi.hoisted(()=>({save:vi.fn(),repair:vi.fn(),close:undefined as undefined|((signal:AbortSignal)=>Promise<unknown>)}));
vi.mock("@fpl/core-ui/lifecycle", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@fpl/core-ui/lifecycle")>()),
  useEditorSave: (save: typeof mock.close) => { mock.close = save; },
}));
const original={revision:1,document:{schemaVersion:"1.4",characters:[],scenes:[],audioAssets:[],cgAssets:[],videoAssets:[],chapters:[{id:"chapter-1",order:0,title:"fixture",entryFragmentId:"main",fragments:[{id:"main",title:"main",blocks:[]}]}]}};
vi.mock("@features/galgame-workshop/api",async(importOriginal)=>({
 ...await importOriginal<any>(),
 getGalgameWorkshopProject:async()=>({id:"fixture",title:"fixture"}),
 getGalgameStoryDocument:async()=>original,
 getGalgameAssetOverview:async()=>({items:[],missing_items:[{story_asset_id:"lost"}]}),
 getGalgamePackageManifest:async()=>({items:[],issues:[]}),
 getGalgameProjectAssets:async()=>({items:[]}),
 repairGalgameMissingAsset:(...args:any[])=>mock.repair(...args),
 getGalgameStoryReport:async()=>({story_revision:1,errors:[],warnings:[]}),
 putGalgameStoryDocument:(...args:any[])=>mock.save(...args),
}));
Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});
let root:Root,host:HTMLDivElement,client:QueryClient,value:any;
function Fixture(){value=useGalgameWorkshopEditorController({projectId:"fixture",onOverview:vi.fn()});return null}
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

async function enterConflict() {
  const current = { revision: 7, document: { ...original.document, title: "remote" } };
  mock.save.mockRejectedValueOnce(
    new ApiError("conflict", { code: "revision_conflict", current }, 409),
  );
  await act(async () => {
    await value.assets.commitDocument({ ...value.document, title: "draft" });
  });
  expect(value.conflict.active).toBe(true);
  await expect(mock.close!(new AbortController().signal)).rejects.toThrow("冲突");
}

it("loads the server version without scheduling another write", async () => {
  await enterConflict();
  act(() => value.conflict.loadServerVersion());
  expect(value.document.title).toBe("remote");
  expect(value.storyRevision()).toBe(7);
  expect(value.saveState).toBe("saved");
  expect(value.conflict.active).toBe(false);
  await act(async () => { await mock.close!(new AbortController().signal); });
  expect(mock.save).toHaveBeenCalledTimes(1);
});

it("keeps the draft after cancelling and overwrites at the server revision only on confirmation", async () => {
  await enterConflict();
  act(() => value.conflict.requestOverwrite());
  expect(value.conflict.confirming).toBe(true);
  act(() => value.conflict.cancelOverwrite());
  expect(value.conflict.confirming).toBe(false);
  expect(value.conflict.active).toBe(true);
  expect(mock.save).toHaveBeenCalledTimes(1);
  mock.save.mockImplementationOnce(async (_id, document, revision) => ({
    document, revision: revision + 1,
  }));
  act(() => value.conflict.requestOverwrite());
  await act(async () => {
    value.conflict.overwriteServerVersion();
    await mock.close!(new AbortController().signal);
  });
  expect(mock.save).toHaveBeenCalledTimes(2);
  expect(mock.save).toHaveBeenLastCalledWith("fixture", expect.objectContaining({title: "draft"}), 7);
  expect(value.storyRevision()).toBe(8);
  expect(value.conflict.active).toBe(false);
});

it("keeps preview readers current when the editor navigates between assets and script", () => {
  const latest = value.previewEdits.latestDocument;
  act(() => value.locateSearchTarget({ kind: "cg", cgId: "cg-1" }));
  expect(value.workspace).toBe("assets");
  expect(value.assets.focusedVisual).toEqual({ kind: "cg", id: "cg-1" });
  act(() => value.locateSearchTarget({ kind: "story", chapterId: "chapter-1", fragmentId: "main" }));
  expect(value.workspace).toBe("script");
  expect(value.selection.selectedFragment.id).toBe("main");
  act(() => value.replaceDocument({ ...value.document, title: "latest draft" }));
  expect(latest().title).toBe("latest draft");
});

it("keeps a failed asset repair selected and refreshes each asset query once after success", async () => {
  let assets: ReturnType<typeof useAssetOverviewController>;
  function AssetFixture() {
    assets = useAssetOverviewController({
      projectId: "fixture",
      document: value.document,
      onRepairMissingAsset: value.assets.repairMissingAsset,
      onNotice: vi.fn(),
      onLocate: vi.fn(),
    });
    return null;
  }
  await act(async () => {
    root.render(<QueryClientProvider client={client}><Fixture/><AssetFixture/></QueryClientProvider>);
  });
  await act(async () => { await settle(); });
  act(() => assets.setSelection({kind: "missing", id: "lost"}));
  act(() => assets.setRepairReplacement("replacement"));
  const invalidate = vi.spyOn(client, "invalidateQueries");
  mock.save.mockImplementation(async (_id, document, revision) => ({document, revision: revision + 1}));
  mock.repair.mockRejectedValueOnce(new Error("unavailable"));
  await act(async () => { await assets.repairSelected(); });
  expect(assets!.repairPending).toBe(false);
  expect(assets!.selectedMissing?.story_asset_id).toBe("lost");
  mock.repair.mockResolvedValueOnce({document: original.document, revision: 4});
  await act(async () => { await assets.repairSelected(); });
  expect(mock.repair).toHaveBeenLastCalledWith("fixture", 3, "lost", "replacement");
  expect(assets!.selection).toBeUndefined();
  expect(assets!.repairPending).toBe(false);
  for (const key of [galgameQueryKeys.assetOverview, galgameQueryKeys.projectAssets, galgameQueryKeys.packageManifest]) {
    expect(invalidate.mock.calls.filter(([options]) => options?.queryKey?.[0] === key("fixture")[0])).toHaveLength(1);
  }
});
