"""Run own pure entity transforms over generated stories; no database imports."""
from __future__ import annotations

import ast
import copy
import hashlib
import importlib
import importlib.util
import json
from pathlib import Path
from types import SimpleNamespace

from pydantic import ValidationError

ROOT=Path(__file__).resolve().parents[1]

def main():
    spec=importlib.util.spec_from_file_location('galgame_schema_export',ROOT/'scripts/export-go-document-contract.py')
    maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    story=importlib.import_module('fpl_galgame.business.schemas.story')
    operations=importlib.import_module('fpl_galgame.business.schemas.operations')
    entity=importlib.import_module('fpl_galgame.runtime.entity_edits')
    OperationError=importlib.import_module('fpl_galgame.runtime.operation_errors').OperationError
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/business/story/operation_values.py';raw=source.read_bytes();tree=ast.parse(raw)
    functions=[node for node in tree.body if isinstance(node,ast.FunctionDef)]
    namespace={'GalgameStoryDocumentPutIn':story.GalgameStoryDocumentPutIn,'OperationError':OperationError,'edit':entity.edit,'find':entity.find}
    exec(compile(ast.Module(body=functions,type_ignores=[]),str(source),'exec'),namespace)
    original={'schemaVersion':'1.4','entryChapterId':'chapter-1','characters':[{'id':'actor','name':'Generated actor','expressions':[{'id':'plain','label':'Plain','assetId':'portrait'}],'defaultExpressionId':'plain'}],
              'assets':[{'id':'portrait','type':'image','role':'characterPortrait','fileId':'generated-portrait','status':'ready'},
                        {'id':'unrelated','type':'image','role':'uiComponent','fileId':'generated-unrelated','status':'ready'}],
              'chapters':[{'id':'chapter-1','title':'Chapter','order':1,'entryFragmentId':'main','fragments':[{'id':'main','title':'Main','blocks':[]}]}]}
    samples=[]
    def add(name,ops,settings=None):samples.append((name,copy.deepcopy(ops),settings or {}))
    variable={'name':'Generated variable','type':'number','defaultValue':1.0}
    add('insert-variable',[{'entity':'variable','action':'insert','id':'counter','value':variable}])
    add('insert-update-variable',[{'entity':'variable','action':'insert','id':'counter','value':variable},{'entity':'variable','action':'update','id':'counter','value':{'name':' Renamed ','defaultValue':3}}])
    add('duplicate-character',[{'entity':'character','action':'duplicate','id':'actor','value':{'id':'second','name':'Second'}}])
    add('rename-character',[{'entity':'character','action':'update','id':'actor','value':{'name':' Renamed '}}])
    add('remove-character-cleans-portrait-only',[{'entity':'character','action':'remove','id':'actor'}])
    add('remove-expressions-cleans-portrait-only',[{'entity':'character','action':'update','id':'actor','value':{'expressions':[],'defaultExpressionId':None}}])
    add('insert-block',[{'entity':'block','action':'insert','id':'text','parent_id':'main','chapter_id':'chapter-1','value':{'type':'narration','text':'Generated line'}}])
    add('block-batch-edit',[{'entity':'block','action':'insert','id':'one','parent_id':'main','value':{'type':'narration','text':'one'}},{'entity':'block','action':'insert','id':'two','parent_id':'main','value':{'type':'narration','text':'two'}},{'entity':'block','action':'move','id':'two','parent_id':'main','index':0},{'entity':'block','action':'duplicate','id':'one','parent_id':'main','value':{'id':'three'}},{'entity':'block','action':'remove','id':'one','parent_id':'main'}])
    add('insert-fragment',[{'entity':'fragment','action':'insert','id':'side','parent_id':'chapter-1','value':{'title':'Side','blocks':[]}}])
    add('insert-chapter',[{'entity':'chapter','action':'insert','id':'chapter-2','value':{'title':'Second','order':2,'entryFragmentId':'side','fragments':[{'id':'side','title':'Side','blocks':[]}]}}])
    add('settings',[{'entity':'character','action':'update','id':'actor','value':{'name':'Same'}}],{'synopsis':'Generated synopsis','entryChapterId':'chapter-1'})
    for name,ops,settings in (
        ('duplicate-chapter',[{'entity':'chapter','action':'duplicate','id':'chapter-1','value':{'id':'chapter-2'}}],{}),
        ('duplicate-fragment',[{'entity':'fragment','action':'duplicate','id':'main','parent_id':'chapter-1','value':{'id':'other'}}],{}),
        ('unknown-parent',[{'entity':'block','action':'insert','id':'text','parent_id':'absent','value':{'type':'narration'}}],{}),
        ('wrong-chapter',[{'entity':'block','action':'insert','id':'text','parent_id':'main','chapter_id':'absent','value':{'type':'narration'}}],{}),
        ('duplicate-id',[{'entity':'character','action':'insert','id':'actor','value':{'name':'Must fail'}}],{}),
        ('unknown-field',[{'entity':'character','action':'update','id':'actor','value':{'unknown':'must-fail'}}],{}),
        ('changed-id',[{'entity':'character','action':'update','id':'actor','value':{'id':'changed'}}],{}),
        ('missing-target',[{'entity':'character','action':'remove','id':'absent'}],{}),
        ('move-outside',[{'entity':'character','action':'move','id':'actor','index':1}],{}),
        ('invalid-story-reference',[{'entity':'asset','action':'remove','id':'portrait'}],{}),
        ('remove-entry',[{'entity':'chapter','action':'remove','id':'chapter-1'}],{}),
        ('unsupported-settings',[{'entity':'character','action':'update','id':'actor','value':{}}],{'characters':[]}),
    ):add(name,ops,settings)
    cases=[]
    for n,(name,ops,settings) in enumerate(samples):
        current=story.GalgameStoryProject.model_validate(copy.deepcopy(original))
        body={'expected_revision':42.0 if n==0 else 42,'request_id':'generated-'+str(n),'operations':ops,'settings':settings}
        case={'name':name,'document':current.model_dump(mode='json',by_alias=True),'batch':body}
        try:
            parsed=operations.GalgameOperationsIn.model_validate(body)
            canonical=parsed.model_dump(mode='json')
            case['fingerprint']=hashlib.sha256(json.dumps(canonical,sort_keys=True,ensure_ascii=False).encode()).hexdigest()
            result=namespace['transform'](SimpleNamespace(document=current),parsed)
            case['expected']=result.document.model_dump(mode='json',by_alias=True)
        except (ValueError,TypeError,KeyError,OperationError,ValidationError) as error:
            case['error']=True
            if isinstance(error,OperationError):case['error_code']=error.code;case['http_status']=error.status
        cases.append(case)
    path=ROOT/'internal/document/testdata/python-operations.json'
    path.write_text(json.dumps({'source_sha256':hashlib.sha256(raw).hexdigest(),'cases':cases},ensure_ascii=False,indent=2)+'\n')
    print(json.dumps({'cases':len(cases),'valid':sum(not row.get('error',False) for row in cases),'backend_imports':0,'business_rows':0}))

if __name__=='__main__':main()
