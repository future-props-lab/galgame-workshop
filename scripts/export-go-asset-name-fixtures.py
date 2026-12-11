"""Provider naming policy oracles without importing storage or services."""
from __future__ import annotations
import ast
import hashlib
import importlib
import importlib.util
import json
from pathlib import Path,PurePosixPath
import re
import unicodedata
ROOT=Path(__file__).resolve().parents[1]
def main():
    spec=importlib.util.spec_from_file_location('galgame_schema_export',ROOT/'scripts/export-go-document-contract.py');maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    declarations=importlib.import_module('fpl_galgame.business.schemas.assets')
    support=ROOT/'maintenance/reference-python/python/fpl_galgame/business/assets/asset_support.py';raw=support.read_bytes();tree=ast.parse(raw)
    namespace={'Path':Path,'PurePosixPath':PurePosixPath,'re':re,'unicodedata':unicodedata,'GalgameAssetImportPreviewItem':declarations.GalgameAssetImportPreviewItem,'GalgameAssetImportPreviewOut':declarations.GalgameAssetImportPreviewOut}
    selected=[node for node in tree.body if (isinstance(node,ast.Assign) and isinstance(node.targets[0],ast.Name) and node.targets[0].id in {'CATEGORY_DIRECTORIES','RESERVED_FILENAME_RE'}) or (isinstance(node,ast.FunctionDef) and node.name in {'normalize_import_filename','_deduplicated_name'})]
    exec(compile(ast.Module(body=selected,type_ignores=[]),str(support),'exec'),namespace)
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/business/assets/asset_analysis.py';tree=ast.parse(source.read_bytes());function=next(node for node in tree.body if isinstance(node,ast.FunctionDef) and node.name=='plan_uploads');exec(compile(ast.Module(body=[function],type_ignores=[]),str(source),'exec'),namespace)
    samples=['plain.png','folder/test.PNG',r'folder\test.png','../test.png','', '.', '..','/','a//b///',' . ','..hidden','Straße.PNG','STRASSE.png','e\u0301.png','é.png','bad%#?&<>:"|*.png','control\x00\x1f\x7f.png','space\u00a0\u2003name.png','a---b.png','trailing.png. ','a'*260+'.png','🧭'*256+'.png','.profile','.profile.png','name.tar.gz','two..dots.png','one\ntwo.png','\u001casset.png','./same.png','trailing/.']
    cases=[]
    for category in ('other','character','scene','sfx','video','font'):
        directory=namespace['CATEGORY_DIRECTORIES'][category]
        for name in samples:
            names=[name,name]
            existing=[f'{directory}/plain.png',f'{directory}/Straße.PNG',f'{directory}/é.png',f'{directory}/test.PNG',f'{directory}/test-2.PNG']
            result=namespace['plan_uploads'](names,category,existing)
            cases.append({'category':category,'filenames':names,'existing':existing,'expected':result.model_dump(mode='json',by_alias=True)['items']})
    target=ROOT/'internal/assetmeta/testdata/python-names.json';target.parent.mkdir(parents=True,exist_ok=True);target.write_text(json.dumps({'source_sha256':hashlib.sha256(raw).hexdigest(),'cases':cases},ensure_ascii=False,indent=2)+'\n');print(json.dumps({'cases':len(cases),'backend_imports':0,'business_rows':0}))
if __name__=='__main__':main()
