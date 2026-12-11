"""Extract portable-value oracles without loading an app, ORM or user state."""
from __future__ import annotations
import ast, copy, hashlib, importlib, importlib.util, json, sys
from dataclasses import dataclass
from pathlib import Path, PurePosixPath
from types import ModuleType, SimpleNamespace
from pydantic import BaseModel, Field, ValidationError

ROOT=Path(__file__).resolve().parents[1]

def main():
    spec=importlib.util.spec_from_file_location('galgame_schema_export', ROOT/'scripts/export-go-document-contract.py')
    maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    story=importlib.import_module('fpl_galgame.business.schemas.story')
    base=importlib.import_module('fpl_galgame.business.schemas.base')
    asr=importlib.import_module('fpl_galgame.business.schemas.asr')
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/business/snapshot_values.py';raw=source.read_bytes();tree=ast.parse(raw)
    selected={'copy_title','story_file_ids','SnapshotMediaMetadata','_validated_assets','SnapshotValues','validate_snapshot'}
    tree.body=[node for node in tree.body if isinstance(node,(ast.FunctionDef,ast.ClassDef)) and node.name in selected or isinstance(node,ast.Assign)]
    tree.body.insert(0,ast.ImportFrom(module='__future__',names=[ast.alias(name='annotations')],level=0));ast.fix_missing_locations(tree)
    module=ModuleType('portable_values_oracle');sys.modules[module.__name__]=module
    class SnapshotError(Exception): pass
    module.__dict__.update(BaseModel=BaseModel,Field=Field,ValidationError=ValidationError,Path=Path,PurePosixPath=PurePosixPath,dataclass=dataclass,deepcopy=copy.deepcopy,GalgameStoryProject=story.GalgameStoryProject,GalgameWorkshopProjectCreateIn=base.GalgameWorkshopProjectCreateIn,GalgameTranscriptSegmentOut=asr.GalgameTranscriptSegmentOut,ProjectSnapshotError=SnapshotError)
    exec(compile(tree,str(source),'exec'),module.__dict__)
    corpus=json.loads((ROOT/'internal/document/testdata/python-documents.json').read_text())
    doc=next(row['expected'] for row in corpus['cases'] if row['name']=='palette-and-trim');doc['assets']=[]
    record={'id':'generated','original_filename':'folder/Generated.wav','display_name':'  Generated  ','media_kind':'audio','mime_type':'audio/wav','byte_size':12,'category':'voice','virtual_path':'audio/Generated.wav','packaging_policy':'auto','transcript_status':'ready','transcript_source':'manual','transcript_revision':9007199254740993,'transcript':'保留手工文本','transcript_segments':[{'speaker':'Synthetic','start_ms':0,'end_ms':500,'text':'保留','extra':'ignored'}]}
    original={'schema_version':1,'project':{'title':'  合成工程  ','status':'completed'},'story':doc,'assets':[record],'asset_settings':{'default_language':'ja','concurrency':4,'model_reference':{'provider_kind':'openai','model_slug':'generated-asr'}}}
    cases=[]
    def capture(name,payload,declared=('generated',)):
        staged=SimpleNamespace(project=payload,manifest=SimpleNamespace(assets=[SimpleNamespace(source_id=key) for key in declared]))
        row={'name':name,'payload':payload,'declared':list(declared)}
        try:
            result=module.validate_snapshot(staged)
            row['expected']={'title':result.title,'status':result.status,'document':result.document,'assets':result.assets,'language':result.language,'concurrency':result.concurrency,'model_reference':result.model_reference}
        except (SnapshotError,TypeError,ValueError,AttributeError):row['invalid']=True
        cases.append(row)
    capture('retained-metadata',copy.deepcopy(original))
    for field,values in {
        'byte_size':[0,-1,True,1.0,'12',None],
        'width':[0,2**63-1,2**63,1.0,True,'1',None],
        'height':[-1,0,None], 'duration_ms':[-1,0,None],
        'checksum_sha256':[None,'a'*64,'A'*64,'bad'],
        'transcript':[None,'',123], 'transcript_language':[None,'ja','x'*17],
        'transcript_revision':[0,2**63-1,2**63,False,1.0,'1',None],
        'transcript_segments':[None,{},[],[{'speaker':'s','startMs':0,'endMs':1,'text':'t'}],[{'speaker':'s','startMs':-1,'endMs':1,'text':'t'}]],
        'virtual_path':['../bad.wav','/absolute.wav','single.wav','audio//./Generated.wav','audio/../bad.wav'],
        'category':['voice','invalid',None], 'packaging_policy':['include','invalid'],
        'transcript_status':['queued','running','invalid'], 'transcript_source':[None,'asr','invalid'],
        'display_name':['\u001c   ','Kept'], 'original_filename':['','folder/Generated.wav/'],
    }.items():
        for i,value in enumerate(values):
            payload=copy.deepcopy(original);payload['assets'][0][field]=value;capture(f'{field}-{i}',payload)
    for i,settings in enumerate([None,{},[],{'concurrency':True},{'concurrency':False},{'concurrency':1.0},{'concurrency':8},{'concurrency':9},{'default_language':'en'},{'default_language':None}]):
        payload=copy.deepcopy(original);payload['asset_settings']=settings;capture(f'settings-{i}',payload)
    for name,mutate in [('no-record',lambda p:p.update(assets=[])),('unknown-story-file',lambda p:p['story'].update(assets=[{'id':'sound','type':'audio','role':'voiceLine','fileId':'missing','status':'ready'}])),('duplicate-path',lambda p:p['assets'].append({**p['assets'][0],'id':'second'})),('long-title',lambda p:p['project'].update(title='文'*120)),('blank-title',lambda p:p['project'].update(title=' ')),('bad-status',lambda p:p['project'].update(status='other'))]:
        payload=copy.deepcopy(original);mutate(payload);capture(name,payload,('generated','second') if name=='duplicate-path' else ('generated',))
    target=ROOT/'internal/snapshot/testdata/python-values.json';target.parent.mkdir(parents=True,exist_ok=True)
    target.write_text(json.dumps({'source_sha256':hashlib.sha256(raw).hexdigest(),'cases':cases},ensure_ascii=False,indent=2)+'\n')
    print(json.dumps({'cases':len(cases),'backend_imports':0,'business_rows':0}))

if __name__=='__main__':main()
