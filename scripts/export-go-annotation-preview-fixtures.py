"""Pure provider preview oracles; no service, database, account or source data."""
from __future__ import annotations
import ast, hashlib, importlib, importlib.util, json
from copy import deepcopy
from pathlib import Path
from types import SimpleNamespace
from pydantic import BaseModel, ConfigDict, Field

ROOT=Path(__file__).resolve().parents[1]

def main():
    spec=importlib.util.spec_from_file_location('schema_export',ROOT/'scripts/export-go-document-contract.py');maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    models=importlib.import_module('fpl_galgame.business.schemas.annotation_import')
    blocks=importlib.import_module('fpl_galgame.business.schemas.blocks')
    story=importlib.import_module('fpl_galgame.business.schemas.story')
    source_path=ROOT/'maintenance/reference-python/python/fpl_galgame/contracts/galgame_workshop/galgame_annotation_source.py'
    tree=ast.parse(source_path.read_bytes());tree.body=[n for n in tree.body if isinstance(n,ast.ClassDef)]
    declarations={'BaseModel':BaseModel,'ConfigDict':ConfigDict,'Field':Field,'ID':r'[A-Za-z0-9_-]{1,128}'}
    exec(compile(tree,str(source_path),'exec'),declarations)
    for name in ('Speaker','LocalizedText','Segment','AnnotationSource','AudioDigest'):declarations[name].model_rebuild(_types_namespace=declarations)
    preview_path=ROOT/'maintenance/reference-python/python/fpl_galgame/business/assets/annotation_preview.py'
    tree=ast.parse(preview_path.read_bytes());tree.body=[n for n in tree.body if isinstance(n,ast.FunctionDef)]
    namespace={name:getattr(models,name) for name in ('GalgameAnnotationImportIssue','GalgameAnnotationImportPreviewOut','GalgameAnnotationImportSegmentOut')}
    namespace['GalgameStoryDialogueBlock']=blocks.GalgameStoryDialogueBlock
    exec(compile(tree,str(preview_path),'exec'),namespace)
    source={'id':'11111111-1111-4111-8111-111111111111','asset_id':'22222222-2222-4222-8222-222222222222','duration_ms':2000,'revision':3,'speakers':[{'id':'one'},{'id':'two'}],'segments':[{'id':'seg-one','start_ms':0,'end_ms':1000,'speaker_ids':['one'],'text':'第一句','language':'zh'},{'id':'seg-two','start_ms':1000,'end_ms':2000,'speaker_ids':['one','two'],'text':'第二句','language':'zh'}]}
    sha='a'*64
    document={'entryChapterId':'chapter','characters':[{'id':'hero','name':'甲'},{'id':'friend','name':'乙'}],'assets':[{'id':'master','type':'audio','role':'timelineMaster','label':'原音','fileId':source['asset_id']},{'id':'voice-one','type':'audio','role':'voiceLine','label':'句一','fileId':'seg-one'},{'id':'voice-two','type':'audio','role':'voiceLine','label':'句二','fileId':'seg-two'}],'chapters':[{'id':'chapter','title':'第一章','order':1,'entryFragmentId':'fragment','fragments':[{'id':'fragment','title':'段','timeline':{'durationMs':2000,'masterAudio':{'assetId':'master'}},'blocks':[{'id':'line-one','type':'dialogue','characterId':'hero','text':'第一句','startMs':0,'endMs':1000,'voiceAssetId':'voice-one'},{'id':'line-two','type':'dialogue','characterId':'hero','speakerIds':['hero','friend'],'text':'第二句','startMs':1000,'endMs':2000,'voiceAssetId':'voice-two'}]}]}]}
    base={'requestId':'import-one','assetPrefix':'voice','sourceProjectId':source['id'],'masterAssetId':source['asset_id'],'expectedSourceRevision':3,'expectedStoryRevision':4,'speakerMap':{'one':'hero','two':'friend'},'requirements':{'segmentCount':2,'speakerCount':2,'multiSpeakerCount':1,'curtainIntervalCount':0,'stageTransitionCount':0,'timelineDurationMs':2000,'lastDialogueEndMs':2000,'sourceChecksumSha256':sha},'document':document}
    for asset in document['assets']:asset['status']='ready'
    cases=[]
    def add(name,mutate=None):
        values={'input':deepcopy(base),'source':deepcopy(source),'storyRevision':4,'sha':sha,'masterMatches':True}
        if mutate:mutate(values)
        try:
            body=models.GalgameAnnotationImportIn.model_validate(values['input'])
        except ValueError:
            if name=='ready':raise
            cases.append({'name':name,**values,'invalid':True});return
        src=declarations['AnnotationSource'].model_validate(values['source'])
        expected=namespace['build_import_preview'](SimpleNamespace(revision=values['storyRevision']),body,src,values['sha'],values['masterMatches'])
        cases.append({'name':name,**values,'normalized':body.model_dump(mode='json',by_alias=True),'expected':expected.model_dump(mode='json',by_alias=True)})
    add('ready')
    for key in ('expectedSourceRevision','expectedStoryRevision'):
        add(key,lambda v,k=key:v['input'].__setitem__(k,0))
    for key in ('segmentCount','speakerCount','multiSpeakerCount','curtainIntervalCount','stageTransitionCount','timelineDurationMs','lastDialogueEndMs'):
        add(key,lambda v,k=key:v['input']['requirements'].__setitem__(k,v['input']['requirements'][k]+1))
    add('checksum',lambda v:v.__setitem__('sha','b'*64))
    add('master-missing',lambda v:v.__setitem__('masterMatches',False))
    for language in (None,'zh','ja','en'):
        add('language-'+str(language),lambda v,l=language:v['source']['segments'][0].__setitem__('language',l))
    for localized in ([{'language':'zh','text':' 第一 句 '}],[{'language':'zh','text':'  '},{'language':'zh','text':'第一句'}],[{'language':'zh-CN','text':'第一句'}]):
        add('localized-'+str(len(cases)),lambda v,l=localized:v['source']['segments'][0].update(language='ja',localized_texts=l))
    add('overlap',lambda v:v['source']['segments'][1].__setitem__('start_ms',999))
    add('speaker-map-missing',lambda v:v['input']['speakerMap'].pop('two'))
    add('speaker-map-extra',lambda v:v['input']['speakerMap'].__setitem__('other','hero'))
    add('missing-speaker',lambda v:v['source']['segments'][0].__setitem__('speaker_ids',[]))
    def override(v,values):
        v['source']['segments'][0]['speaker_ids']=[];v['input']['segmentSpeakerOverrides']={'seg-one':values}
    add('explicit-override',lambda v:override(v,['one']))
    add('unknown-override',lambda v:override(v,['unknown']))
    add('override-annotated',lambda v:v['input'].__setitem__('segmentSpeakerOverrides',{'seg-one':['two']}))
    add('override-unknown-segment',lambda v:v['input'].__setitem__('segmentSpeakerOverrides',{'absent':['one']}))
    for value in ([],['one','one'],['UPPER'],['with.dot'],['x'*65]):
        add('invalid-override-'+str(len(cases)),lambda v,a=value:v['input'].__setitem__('segmentSpeakerOverrides',{'seg-one':a}))
    for key,value in (('UPPER','hero'),('one','UPPER'),('a.b','hero'),('x'*65,'hero')):
        add('invalid-speaker-'+str(len(cases)),lambda v,k=key,a=value:v['input'].__setitem__('speakerMap',{k:a}))
    def first(v):return v['input']['document']['chapters'][0]['fragments'][0]
    add('no-fragment',lambda v:v['input']['document']['chapters'].__setitem__(0,{**v['input']['document']['chapters'][0],'fragments':[]}))
    add('no-timeline',lambda v:first(v).pop('timeline'))
    add('no-master-binding',lambda v:first(v)['timeline'].pop('masterAudio'))
    add('wrong-master-request',lambda v:v['input'].__setitem__('masterAssetId','33333333-3333-4333-8333-333333333333'))
    add('no-master-role',lambda v:v['input']['document']['assets'][0].__setitem__('role','voiceLine'))
    add('wrong-placeholder',lambda v:v['input']['document']['assets'][1].__setitem__('fileId','absent'))
    add('duplicate-placeholder',lambda v:v['input']['document']['assets'][2].__setitem__('fileId','seg-one'))
    add('missing-voice-binding',lambda v:first(v)['blocks'][0].pop('voiceAssetId'))
    add('time-mismatch',lambda v:first(v)['blocks'][0].__setitem__('startMs',1))
    add('missing-time',lambda v:(first(v)['blocks'][0].pop('startMs'),first(v)['blocks'][0].pop('endMs')))
    add('text-mismatch',lambda v:first(v)['blocks'][0].__setitem__('text','不同'))
    add('speaker-mismatch',lambda v:first(v)['blocks'][0].__setitem__('characterId','friend'))
    add('speaker-order',lambda v:first(v)['blocks'][1].update(characterId='friend',speakerIds=['friend','hero']))
    for gap in (499,500,501,1000):
        add('opening-gap-'+str(gap),lambda v,g=gap:v['source']['segments'][0].__setitem__('start_ms',g))
        add('internal-gap-'+str(gap),lambda v,g=gap:v['source']['segments'][0].__setitem__('end_ms',1000-g))
        add('ending-gap-'+str(gap),lambda v,g=gap:v['source'].__setitem__('duration_ms',2000+g))
    add('reversed-segments',lambda v:v['source']['segments'].reverse())
    add('zero-segments',lambda v:v['source'].__setitem__('segments',[]))
    add('unicode-whitespace',lambda v:first(v)['blocks'][0].__setitem__('text','\x1c\u3000第一句\u00a0'))
    target=ROOT/'internal/annotation/testdata/python-previews.json';target.parent.mkdir(parents=True,exist_ok=True)
    target.write_text(json.dumps({'source_sha256':{str(p.relative_to(ROOT)):hashlib.sha256(p.read_bytes()).hexdigest() for p in (preview_path,source_path,Path(models.__file__))},'cases':cases},ensure_ascii=False,indent=2)+'\n')
    print(json.dumps({'cases':len(cases),'invalid':sum(bool(v.get('invalid')) for v in cases),'backend_imports':0,'business_rows':0}))

if __name__=='__main__':main()
