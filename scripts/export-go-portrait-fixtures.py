"""Extract pure portrait arithmetic/edit oracles, excluding database access."""
from __future__ import annotations
import ast
import asyncio
import copy
import hashlib
import importlib
import importlib.util
import json
from pathlib import Path
from types import SimpleNamespace

ROOT = Path(__file__).resolve().parents[1]

def main():
    spec=importlib.util.spec_from_file_location('galgame_schema_export',ROOT/'scripts/export-go-document-contract.py')
    maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    story=importlib.import_module('fpl_galgame.business.schemas.story')
    models=importlib.import_module('fpl_galgame.business.schemas.maintenance')
    namespace={key:getattr(models,key) for key in dir(models) if key.startswith('GalgamePortrait')}
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/business/story/portrait_values.py';raw=source.read_bytes();tree=ast.parse(raw)
    preview=next(node for node in tree.body if isinstance(node,ast.AsyncFunctionDef))
    start=next(i for i,node in enumerate(preview.body) if isinstance(node,ast.Assign) and isinstance(node.targets[0],ast.Name) and node.targets[0].id=='canvas_height')
    preview.body=preview.body[start:]
    preview.args=ast.arguments(posonlyargs=[],args=[ast.arg(arg='story'),ast.arg(arg='assets_by_id'),ast.arg(arg='metadata_by_file')],kwonlyargs=[],kw_defaults=[],defaults=[])
    tree.body=[preview,*[node for node in tree.body if isinstance(node,ast.FunctionDef)]]
    ast.fix_missing_locations(tree);exec(compile(tree,str(source),'exec'),namespace)
    corpus=json.loads((ROOT/'internal/document/testdata/python-documents.json').read_text())
    original=next(row['expected'] for row in corpus['cases'] if row['name']=='palette-and-trim')
    cases=[]
    for height in (None,0,1,180,333,720,1080,1440,10001,-1):
        for canvas in (720,1080):
            value=copy.deepcopy(original);value['settings']['canvas']['height']=canvas
            doc=story.GalgameStoryProject.model_validate(value)
            assets={asset.id:asset for asset in doc.assets}
            heights={asset.file_id:height for asset in doc.assets if asset.type=='image' and asset.role=='characterPortrait'}
            metadata={key:SimpleNamespace(height=number) for key,number in heights.items() if number is not None}
            result=asyncio.run(namespace['preview_portraits'](SimpleNamespace(document=doc,revision=12),assets,metadata))
            case={'name':f'{height}-on-{canvas}','document':doc.model_dump(mode='json',by_alias=True),'heights':{k:v for k,v in heights.items() if v is not None},'preview':result.model_dump(mode='json',by_alias=True)}
            try:case['upgraded']=story.GalgameStoryProject.model_validate(namespace['upgraded_portrait_values'](doc,result)).model_dump(mode='json',by_alias=True)
            except ValueError:case['error']=True
            cases.append(case)
    (ROOT/'internal/document/testdata/python-portraits.json').write_text(json.dumps({'source_sha256':hashlib.sha256(raw).hexdigest(),'cases':cases},ensure_ascii=False,indent=2)+'\n')
    print(json.dumps({'cases':len(cases),'backend_imports':0,'business_rows':0}))

if __name__=='__main__':main()
