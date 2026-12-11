"""Generate export preflight oracles using only pure schemas/functions."""
from __future__ import annotations
import ast, copy, hashlib, importlib, importlib.util, json, re, sys
from dataclasses import dataclass, field
from datetime import datetime
from pathlib import Path
from types import ModuleType, SimpleNamespace
from typing import Any

ROOT=Path(__file__).resolve().parents[1]

def main():
    spec=importlib.util.spec_from_file_location('galgame_schema_export',ROOT/'scripts/export-go-document-contract.py');maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    schemas=importlib.import_module('fpl_galgame.business.schemas.video_export');story_schema=importlib.import_module('fpl_galgame.business.schemas.story')
    sources=[ROOT/'maintenance/reference-python/python/fpl_galgame/rendering/local/galgame/timing.py',ROOT/'maintenance/reference-python/python/fpl_galgame/business/video/video_export_planning.py',ROOT/'maintenance/reference-python/python/fpl_galgame/business/video/export_preview.py']
    module=ModuleType('pure_video_plan_oracle');sys.modules[module.__name__]=module
    module.__dict__.update(Any=Any,dataclass=dataclass,field=field,re=re,json=json,hashlib=hashlib,TIMED_ROUTE_BOUNDARY_TYPES={'endChapter','returnToEntry','branch'},**{name:getattr(schemas,name) for name in dir(schemas) if name.startswith('Galgame')})
    for source in sources:
        tree=ast.parse(source.read_bytes());tree.body=[node for node in tree.body if isinstance(node,(ast.FunctionDef,ast.ClassDef,ast.Assign)) or isinstance(node,ast.ImportFrom) and node.module=='__future__'];exec(compile(tree,str(source),'exec'),module.__dict__)
    corpus=json.loads((ROOT/'internal/document/testdata/python-documents.json').read_text());cases=[]
    documents=[(row['name'],row['expected']) for row in corpus['cases'] if row.get('expected')]
    base=copy.deepcopy(next(doc for name,doc in documents if name=='palette-and-trim'));base['characters']=[];base['assets']=[]
    for expr in ('flag == true','count > 2','count === 1.0','count === 1','false && unknown','true || unknown','(count >= 1 && !flag)','count > true','count + 1','count >','(count > 1','count > 1)'):
        doc=copy.deepcopy(base);doc['variables']=[{'id':'flag','name':'Flag','type':'boolean','defaultValue':True},{'id':'count','name':'Count','type':'number','defaultValue':1}]
        doc['chapters'][0]['fragments']=[{'id':'main','title':'Main','blocks':[{'id':'set-count','type':'setVariable','variableId':'count','operator':'add','value':2},{'id':'check','type':'if','condition':expr,'thenFragmentId':'branch-yes','elseFragmentId':'branch-no'}]},{'id':'branch-yes','title':'Yes','blocks':[{'id':'yes-wait','type':'wait','mode':'duration','durationMs':1200}]},{'id':'branch-no','title':'No','blocks':[{'id':'no-wait','type':'wait','mode':'duration','durationMs':300}]}]
        documents.append(('condition-'+expr,doc))
    for name,doc in documents:
        try:document=story_schema.GalgameStoryProject.model_validate(doc)
        except ValueError:continue
        payload=document.model_dump(mode='json',by_alias=True);fragments=[f['id'] for c in payload['chapters'] for f in c['fragments']]
        assets=[SimpleNamespace(id=a.file_id,revision=3,byte_size=1234,updated_at=datetime(2026,1,2,3,4,5,120000)) for a in document.assets];by_id={a.id:a for a in assets}
        for scope in ('route','fragments','clip'):
            options={'expectedStoryRevision':4,'preset':['720p30','1080p60','720p60'][len(cases)%3],'scope':scope}
            if scope=='fragments':options['fragmentIds']=fragments[:3]
            if scope=='clip':options['clipRange']={'fragmentId':fragments[0],'startMs':0,'endMs':1000}
            body=schemas.GalgameVideoExportPreviewIn.model_validate(options)
            capacity=SimpleNamespace(missing_programs=[] if len(cases)%4 else ['ffmpeg'],font_issue=None if len(cases)%7 else 'Synthetic font missing',free_bytes=100*1024**3 if len(cases)%5 else 1)
            available=set(by_id) if len(cases)%2 else set();durations={a.id:900 for a in assets}
            expected=module.preview_export(SimpleNamespace(revision=4,document=document),body,assets_by_file=by_id,available=available,durations_by_file=durations,capacity=capacity)
            cases.append({'name':name+'-'+scope,'document':payload,'revision':4,'options':body.model_dump(mode='json',by_alias=True),'files':[{'id':a.id,'revision':a.revision,'bytes':a.byte_size,'updatedAt':a.updated_at.isoformat()} for a in by_id.values()],'available':{key:True for key in sorted(available)},'durations':durations,'capacity':{'missing_programs':capacity.missing_programs,'font_issue':capacity.font_issue,'free_bytes':capacity.free_bytes},'expected':expected.model_dump(mode='json',by_alias=True)})
    expressions=[]
    values={'flag':True,'integer':1,'decimal':1.0,'small':0.1,'text':'中文','large':9007199254740993}
    for source in ['true','false','!flag','integer == 1','integer == 1.0','decimal === 1.0','integer === decimal','large > 9007199254740992','large == 9007199254740993','small < 0.2','text == "中文"',"text == '中文'",'((flag))','true && false || true','false && absent','true || absent','integer > true','flag > false','integer + 1','!','(true','true)','true false','true ','@','   @','unknown']:
        row={'source':source,'values':values}
        try:row['expected']=module._evaluate_expression(source,values)
        except ValueError as exc:row['error']=str(exc)
        expressions.append(row)
    target=ROOT/'internal/video/testdata/python-plans.json';target.parent.mkdir(parents=True,exist_ok=True)
    target.write_text(json.dumps({'source_sha256':{str(p.relative_to(ROOT)):hashlib.sha256(p.read_bytes()).hexdigest() for p in sources},'cases':cases,'expressions':expressions},ensure_ascii=False,indent=2)+'\n')
    print(json.dumps({'previews':len(cases),'expressions':len(expressions),'backend_imports':0,'business_rows':0}))

if __name__=='__main__':main()
