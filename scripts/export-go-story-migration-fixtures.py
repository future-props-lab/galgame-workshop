"""Extract stored-format inventory oracles without an ORM or app runtime."""
from __future__ import annotations
import ast, hashlib, importlib, importlib.util, json
from pathlib import Path
from pydantic import ValidationError

ROOT=Path(__file__).resolve().parents[1]

def main():
    spec=importlib.util.spec_from_file_location('galgame_schema_export',ROOT/'scripts/export-go-document-contract.py');maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    schemas=importlib.import_module('fpl_galgame.business.schemas.story')
    class Invalid(Exception):pass
    namespace={'GalgameStoryProject':schemas.GalgameStoryProject,'GalgameStoryDocumentInvalidError':Invalid,'ValidationError':ValidationError,'LEGACY_STORY_VERSIONS':{None,'1.0','1.1','1.2','1.3'}}
    values=ROOT/'maintenance/reference-python/python/fpl_galgame/business/story/document_values.py';inventory=ROOT/'maintenance/reference-python/python/fpl_galgame/business/story/migration_inventory.py'
    for source,names in [(values,{'default_story_document','normalize_story_document'}),(inventory,{'inspect_story_migration'})]:
        tree=ast.parse(source.read_bytes());tree.body=[node for node in tree.body if isinstance(node,ast.FunctionDef) and node.name in names or isinstance(node,ast.ImportFrom) and node.module=='__future__'];exec(compile(tree,str(source),'exec'),namespace)
    corpus=json.loads((ROOT/'internal/document/testdata/python-documents.json').read_text());inputs=[(row['name'],row['input']) for row in corpus['cases']]
    inputs += [('non-object-'+str(i),value) for i,value in enumerate([None,[],1,'text',True])]
    cases=[]
    for index,(name,value) in enumerate(inputs):
        state,document=namespace['inspect_story_migration'](value)
        cases.append({'name':str(index)+'-'+name,'input':value,'state':state,'document':document.model_dump(mode='json',by_alias=True) if document is not None else None})
    target=ROOT/'internal/document/testdata/python-story-migrations.json';target.write_text(json.dumps({'source_sha256':{str(p.relative_to(ROOT)):hashlib.sha256(p.read_bytes()).hexdigest() for p in (values,inventory)},'cases':cases},ensure_ascii=False,indent=2)+'\n')
    print(json.dumps({'cases':len(cases),'backend_imports':0,'business_rows':0}))

if __name__=='__main__':main()
