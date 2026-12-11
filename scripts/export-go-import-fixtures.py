"""Legacy import pure-function oracles; no data or backend imports."""
from __future__ import annotations
import ast
import hashlib
import importlib
import importlib.util
import json
from pathlib import Path
from pydantic import ValidationError
ROOT=Path(__file__).resolve().parents[1]
def main():
    spec=importlib.util.spec_from_file_location('galgame_schema_export',ROOT/'scripts/export-go-document-contract.py');maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    story=importlib.import_module('fpl_galgame.business.schemas.story')
    namespace={'json':json,'GalgameStoryDocumentInvalidError':ValueError,'GalgameStoryProject':story.GalgameStoryProject,'ValidationError':ValidationError,'LEGACY_STORY_VERSIONS':{None,'1.0','1.1','1.2','1.3'},'MAX_STORY_IMPORT_BYTES':10*1024*1024}
    values=ROOT/'maintenance/reference-python/python/fpl_galgame/business/story/document_values.py';tree=ast.parse(values.read_bytes());functions=[node for node in tree.body if isinstance(node,ast.FunctionDef) and node.name in {'default_story_document','normalize_story_document'}];exec(compile(ast.Module(body=functions,type_ignores=[]),str(values),'exec'),namespace)
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/business/story/migration_inventory.py';raw=source.read_bytes();tree=ast.parse(raw);functions=[node for node in tree.body if isinstance(node,ast.FunctionDef) and node.name in {'decode_legacy_story','normalize_legacy_import'}];exec(compile(ast.Module(body=functions,type_ignores=[]),str(source),'exec'),namespace)
    corpus=json.loads((ROOT/'internal/document/testdata/python-documents.json').read_text());samples=[(row['name'],json.dumps(row['input'],ensure_ascii=False).encode()) for row in corpus['cases']]
    samples.extend([('bom',b'\xef\xbb\xbf{}'),('trailing-garbage',b'{}invalid'),('two-values',b'{}{}'),('array',b'[]'),('null',b'null'),('malformed-utf8',b'\xff'),('empty',b'')])
    cases=[]
    for name,blob in samples:
        case={'name':name,'bytes':list(blob)}
        try:case['expected']=namespace['normalize_legacy_import'](namespace['decode_legacy_story'](blob)).model_dump(mode='json',by_alias=True)
        except (ValueError,TypeError):case['error']=True
        cases.append(case)
    (ROOT/'internal/document/testdata/python-imports.json').write_text(json.dumps({'source_sha256':hashlib.sha256(raw).hexdigest(),'cases':cases},ensure_ascii=False,indent=2)+'\n');print(json.dumps({'cases':len(cases),'valid':sum(not row.get('error',False) for row in cases),'backend_imports':0,'business_rows':0}))
if __name__=='__main__':main()
