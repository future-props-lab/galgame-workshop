"""Extract the pure part of overview aggregation; no application/database imports."""
from __future__ import annotations
import ast, asyncio, copy, hashlib, importlib, importlib.util, json
from datetime import datetime
from pathlib import Path, PurePosixPath
from types import SimpleNamespace

ROOT=Path(__file__).resolve().parents[1]

def main():
    spec=importlib.util.spec_from_file_location('galgame_schema_export',ROOT/'scripts/export-go-document-contract.py')
    maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    namespace={'ProjectAssetFile':SimpleNamespace,'GalgameAssetMetadata':SimpleNamespace,'Path':Path,'PurePosixPath':PurePosixPath}
    for name in ('story','assets','maintenance','blocks'):
        module=importlib.import_module('fpl_galgame.business.schemas.'+name)
        namespace.update({key:getattr(module,key) for key in dir(module) if key.startswith('Galgame')})
    namespace['iso_utc']=importlib.import_module('fpl_galgame.runtime.time').iso_utc
    support=ROOT/'maintenance/reference-python/python/fpl_galgame/business/assets/asset_support.py'
    support_tree=ast.parse(support.read_bytes())
    support_tree.body=[node for node in support_tree.body if (isinstance(node,ast.FunctionDef) and node.name in {'_default_category','_default_virtual_path','galgame_asset_out'}) or (isinstance(node,ast.Assign) and any(isinstance(t,ast.Name) and t.id=='CATEGORY_DIRECTORIES' for t in node.targets))]
    exec(compile(support_tree,str(support),'exec'),namespace)
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/business/assets/asset_analysis.py';raw=source.read_bytes();tree=ast.parse(raw)
    cls=next(node for node in tree.body if isinstance(node,ast.ClassDef))
    overview=next(node for node in cls.body if isinstance(node,ast.AsyncFunctionDef) and node.name=='overview')
    start=next(i for i,node in enumerate(overview.body) if isinstance(node,ast.Assign) and any(isinstance(t,ast.Name) and t.id=='rows' for t in node.targets))
    overview.body=overview.body[start:]
    overview.args=ast.arguments(posonlyargs=[],args=[ast.arg(arg=x) for x in ('self','document','rows_with_metadata')],kwonlyargs=[],kw_defaults=[],defaults=[])
    cls.body=[overview,*[node for node in cls.body if isinstance(node,ast.FunctionDef) and node.name in {'_story_references_by_file','_package_manifest_from'}]]
    tree.body=[cls];ast.fix_missing_locations(tree);exec(compile(tree,str(source),'exec'),namespace)
    worker=namespace['GalgameAssetAnalysisMixin']();worker._file_exists=lambda row:row.exists
    corpus=json.loads((ROOT/'internal/packaging/testdata/python-packages.json').read_text())
    cases=[]
    for index,sample in enumerate([*corpus['cases'],{**corpus['cases'][0],'name':'without-story','document':None}]):
        doc=namespace['GalgameStoryProject'].model_validate(sample['document']) if sample['document'] else None
        inputs=[];rows=[]
        for i,original in enumerate(sample['files']):
            file={key:value for key,value in original.items() if key!='metadata'}
            file.update(mime_type={'image':'image/png','audio':'audio/wav'}.get(file['media_kind'],'application/octet-stream'),revision=i,created_at='2026-01-01T00:00:00.123456Z',updated_at='2026-01-02T00:00:00.123456Z')
            metadata=copy.deepcopy(original['metadata'])
            if metadata is not None:
                metadata.update(category=['voice','other','bgm'][index%3],checksum_sha256=None,width=None,height=None,transcript=None,transcript_language=None,transcript_status='pending',transcript_source=None,transcript_revision=0,transcript_segments=[])
            row=SimpleNamespace(**{**file,'created_at':datetime.fromisoformat(file['created_at']),'updated_at':datetime.fromisoformat(file['updated_at'])})
            rows.append((row,SimpleNamespace(**metadata) if metadata else None))
            inputs.append({'file':file,'metadata':metadata})
        expected=asyncio.run(worker.overview(doc,rows)).model_dump(mode='json',by_alias=True)
        cases.append({'name':sample['name'],'document':sample['document'],'files':inputs,'expected':expected})
    target=ROOT/'internal/storage/testdata/python-overviews.json';target.parent.mkdir(parents=True,exist_ok=True)
    target.write_text(json.dumps({'source_sha256':hashlib.sha256(raw).hexdigest(),'cases':cases},ensure_ascii=False,indent=2)+'\n')
    print(json.dumps({'cases':len(cases),'backend_imports':0,'business_rows':0}))

if __name__=='__main__':main()
