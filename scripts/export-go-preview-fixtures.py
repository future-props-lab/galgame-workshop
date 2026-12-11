"""Saved-value project-card oracle; imports only pure preview declarations."""
from __future__ import annotations
import ast
import copy
import hashlib
import importlib
import importlib.util
import json
from pathlib import Path
ROOT=Path(__file__).resolve().parents[1]
def main():
    spec=importlib.util.spec_from_file_location('galgame_schema_export',ROOT/'scripts/export-go-document-contract.py');maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    values=importlib.import_module('fpl_galgame.runtime.project_preview');namespace={key:getattr(values,key) for key in ('ProjectPreview','preview_version','thumbnail_url')}
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/business/project_previews.py';raw=source.read_bytes();tree=ast.parse(raw);exec(compile(ast.Module(body=[node for node in tree.body if isinstance(node,ast.FunctionDef)],type_ignores=[]),str(source),'exec'),namespace)
    corpus=json.loads((ROOT/'internal/document/testdata/python-reports.json').read_text());cases=[]
    samples=[(row['name'],row['document']) for row in corpus['cases']]
    for name,value in [('missing-chapters',{}),('missing-entry',{'chapters':[{'id':'first','fragments':[{'id':'fallback','blocks':[{'type':'narration'}]}]}]}),('raw-old-defaults',{'schemaVersion':'1.0','synopsis':'原始 🧭','chapters':[{'id':'old','order':1,'fragments':[{'id':'old-main','blocks':[{'type':'scene','sceneId':'scene'}]}]}],'scenes':[{'id':'scene','layers':[{'assetId':'one'},{'assetId':'two'},{'assetId':'three'},{'assetId':'four'},{'assetId':'five'}]}]})]:samples.append((name,value))
    for name,value in samples:
        result=namespace['story_preview'](copy.deepcopy(value),71)
        cases.append({'name':name,'document':value,'expected':result.model_dump(mode='json') if result else None})
    (ROOT/'internal/document/testdata/python-previews.json').write_text(json.dumps({'source_sha256':hashlib.sha256(raw).hexdigest(),'cases':cases},ensure_ascii=False,indent=2)+'\n');print(json.dumps({'cases':len(cases),'backend_imports':0,'business_rows':0}))
if __name__=='__main__':main()
