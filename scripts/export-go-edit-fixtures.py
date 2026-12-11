"""Synthetic provider dialogue/stage edit oracles from pure functions only."""
from __future__ import annotations

import ast
import copy
import hashlib
import importlib
import importlib.util
import json
from pathlib import Path
from typing import Any

from pydantic import ValidationError

ROOT=Path(__file__).resolve().parents[1]

def main():
    spec=importlib.util.spec_from_file_location('galgame_schema_export',ROOT/'scripts/export-go-document-contract.py')
    maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    story=importlib.import_module('fpl_galgame.business.schemas.story')
    blocks=importlib.import_module('fpl_galgame.business.schemas.blocks')
    edits=importlib.import_module('fpl_galgame.business.schemas.story_edits')
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/business/story/edit_values.py';raw=source.read_bytes();tree=ast.parse(raw)
    namespace={'Any':Any,'ValidationError':ValidationError,'GalgameStoryDocumentInvalidError':ValueError,'GalgameStoryProject':story.GalgameStoryProject}
    for module in (blocks,edits):
        namespace.update({key:getattr(module,key) for key in dir(module) if key.startswith('GalgameStory')})
    exec(compile(ast.Module(body=[node for node in tree.body if isinstance(node,ast.FunctionDef)],type_ignores=[]),str(source),'exec'),namespace)
    initial={'schemaVersion':'1.4','entryChapterId':'chapter-1',
             'assets':[{'id':'portrait','type':'image','role':'characterPortrait','fileId':'generated-portrait','status':'ready'}],
             'characters':[{'id':'actor','name':'Generated actor','expressions':[{'id':'plain','label':'Plain','assetId':'portrait'}],'defaultExpressionId':'plain'},
                           {'id':'other','name':'Other actor','expressions':[]}],
             'chapters':[{'id':'chapter-1','title':'Chapter','order':1,'entryFragmentId':'main','fragments':[{'id':'main','title':'Main','blocks':[
                 {'id':'spoken','type':'dialogue','characterId':'actor','text':'Original','expressionId':'plain'},
                 {'id':'show','type':'showCharacter','characterId':'actor','expressionId':'plain'},
                 {'id':'cast','type':'setStageCast','members':[{'characterId':'actor','expressionId':'plain'},{'characterId':'other'}]},
                 {'id':'narration','type':'narration','text':'Original narration'}]}]}]}
    samples=[]
    def add(name,model,body):samples.append((name,model,copy.deepcopy(body)))
    dialogue={'expected_revision':4,'fragmentId':'main','blockId':'spoken','text':'生成修改 🧭','expressionId':None}
    for change in ({},{'text':''},{'expressionId':'plain'},{'expressionId':'absent'},{'portrait':{'mode':'hidden'}},{'portrait':{'mode':'solo'}},{'blockId':'show'},{'fragmentId':'absent'},{'blockId':'absent'}):
        add('dialogue','GalgameStoryDialoguePatchIn',{**dialogue,**change})
    stage={'expected_revision':4,'fragmentId':'main','blockId':'show','characterId':'actor','expressionId':None}
    for change in ({},{'expressionId':'plain'},{'expressionId':'absent'},{'characterId':'other'},{'blockId':'cast'},{'blockId':'cast','characterId':'other'},{'blockId':'narration'},{'characterId':'absent'}):
        add('stage','GalgameStoryStageExpressionPatchIn',{**stage,**change})
    mixed=[{'type':'dialogue','fragmentId':'main','blockId':'spoken','text':'Batch updated','portrait':{'mode':'hidden'}},
           {'type':'stageExpression','fragmentId':'main','blockId':'show','characterId':'actor','expressionId':'plain'},
           {'type':'stageExpression','fragmentId':'main','blockId':'cast','characterId':'other'}]
    add('mixed','GalgameStoryEditsPatchIn',{'expected_revision':4,'edits':mixed})
    add('duplicate-target','GalgameStoryEditsPatchIn',{'expected_revision':4,'edits':[mixed[0],mixed[0]]})
    add('atomic-error','GalgameStoryEditsPatchIn',{'expected_revision':4,'edits':[mixed[0],{**mixed[1],'expressionId':'absent'}]})
    cases=[]
    for name,model,body in samples:
        current=story.GalgameStoryProject.model_validate(copy.deepcopy(initial)).model_dump(mode='json',by_alias=True)
        case={'name':name,'model':model,'document':current,'body':body}
        try:
            parsed=getattr(edits,model).model_validate(body)
            canonical=parsed.model_dump(mode='json',by_alias=True)
            case['fingerprint']=hashlib.sha256(json.dumps(canonical,sort_keys=True,ensure_ascii=False).encode()).hexdigest()
            work=copy.deepcopy(current)
            if model=='GalgameStoryDialoguePatchIn':namespace['apply_dialogue'](work,parsed)
            elif model=='GalgameStoryStageExpressionPatchIn':namespace['apply_stage_expression'](work,parsed)
            else:namespace['apply_edits'](work,parsed)
            case['expected']=story.GalgameStoryProject.model_validate(work).model_dump(mode='json',by_alias=True)
        except (ValueError,TypeError,KeyError,ValidationError):case['error']=True
        cases.append(case)
    target=ROOT/'internal/document/testdata/python-edits.json'
    target.write_text(json.dumps({'source_sha256':hashlib.sha256(raw).hexdigest(),'cases':cases},ensure_ascii=False,indent=2)+'\n')
    print(json.dumps({'cases':len(cases),'valid':sum(not row.get('error',False) for row in cases),'backend_imports':0,'business_rows':0}))

if __name__=='__main__':main()
