"""Synthetic complete-story oracles; provider schema validation, no ORM or service."""
from __future__ import annotations

import ast
import copy
import hashlib
import importlib
import importlib.util
import json
from pathlib import Path

from pydantic import ValidationError

ROOT=Path(__file__).resolve().parents[1]

def main():
    loader=importlib.util.spec_from_file_location('galgame_schema_export',ROOT/'scripts/export-go-document-contract.py')
    maintenance=importlib.util.module_from_spec(loader);loader.loader.exec_module(maintenance)
    story=importlib.import_module('fpl_galgame.business.schemas.story')
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/business/story/document_values.py'
    raw=source.read_bytes();tree=ast.parse(raw)
    functions=[node for node in tree.body if isinstance(node,ast.FunctionDef) and node.name in ('default_story_document','normalize_story_document')]
    namespace={'GalgameStoryProject':story.GalgameStoryProject,'ValidationError':ValidationError,
               'GalgameStoryDocumentInvalidError':ValueError}
    exec(compile(ast.Module(body=functions,type_ignores=[]),str(source),'exec'),namespace)
    samples=[]
    def add(name,value):samples.append((name,copy.deepcopy(value)))
    def base():return {'schemaVersion':'1.4','entryChapterId':'chapter-1','chapters':[{'id':'chapter-1','title':'第一章','order':1,'entryFragmentId':'main','fragments':[{'id':'main','title':'主段落','blocks':[]}]}]}
    def blocks(document):return document['chapters'][0]['fragments'][0]['blocks']
    def image(id,role):return {'id':id,'type':'image','role':role,'fileId':'generated-'+id,'status':'ready'}
    def audio(id,role):return {'id':id,'type':'audio','role':role,'label':'Generated audio','fileId':'generated-'+id,'status':'ready'}
    def character(id):return {'id':id,'name':'  生成角色 '+id+'  ','expressions':[]}
    def rich():
        value=base();value['assets']=[image('portrait','characterPortrait'),image('scene-image','sceneLayer'),image('cg-image','storyCg'),audio('voice','voiceLine'),audio('bgm','backgroundMusic'),audio('ambient','ambientSound'),audio('sfx','soundEffect'),audio('master','timelineMaster')]
        value['characters']=[{**character('actor'),'expressions':[{'id':'plain','label':' 平静 ','assetId':'portrait'}],'defaultExpressionId':'plain'}]
        value['scenes']=[{'id':'room','name':' 房间 ','layers':[{'id':'background','name':' 后景 ','assetId':'scene-image'}]}]
        value['cgs']=[{'id':'gallery','name':' 生成 CG ','variants':[{'id':'first','label':' 第一张 ','assetId':'cg-image'}],'defaultVariantId':'first'}]
        value['variables']=[{'id':'label','name':' 显示文字 ','type':'string','defaultValue':'generated'},
                            {'id':'score','name':' 分数 ','type':'number','defaultValue':1.0},
                            {'id':'confirmed','name':' 确认 ','type':'boolean','defaultValue':False}]
        return value
    add('empty-default',{});add('canonical-default',base())
    for version in ('1.0','1.1','1.2','1.3',None):
        value=base();value['schemaVersion']=version;add('legacy-version',value)
    for field,value in (('entryChapterId','absent'),('schemaVersion','1.5'),('synopsis','x'*10001),('chapters',[])):
        doc=base();doc[field]=value;add('invalid-root',doc)
    doc=base();doc['characters']=[character(f'actor-{n}') for n in range(10)];add('palette-and-trim',doc)
    for kind,default in (('number',1),('number',1.0),('number',True),('string','generated'),('string',1),('boolean',False),('boolean',0)):
        doc=base();doc['variables']=[{'id':'value','name':' 值 ','type':kind,'defaultValue':default}];add('typed-default',doc)
    doc=base();doc['variables']=[{'id':'value','displayName':' 旧变量 ','type':'number','default':3,'scope':'shared'}];add('legacy-variable',doc)
    doc=rich();blocks(doc).append({'id':'spoken','type':'dialogue','characterId':'actor','expressionId':'plain','voiceAssetId':'voice','content':{'nodes':[{'type':'text','text':'你好 '},{'type':'variable','variableId':'label'},{'type':'lineBreak'},{'type':'ruby','text':'字','reading':'zi'},{'type':'expression','expressionId':'plain'}]}});add('rich-dialogue',doc)
    for kind,fields in (
        ('scene',{'sceneId':'room'}),('scene',{'sceneId':'room','clearCharacters':None}),('scene',{'sceneId':'room','clearCharacters':False}),
        ('showCharacter',{'characterId':'actor','expressionId':'plain'}),('removeCharacter',{'characterId':'actor'}),('removeCharacter',{'all':True}),('removeCharacter',{}),
        ('setStageCast',{'members':[{'characterId':'actor'}]}),('showCg',{'cgId':'gallery'}),('hideCg',{}),
        ('audio',{'action':'play','channel':'bgm','assetId':'bgm'}),('audio',{'action':'play','channel':'ambient','assetId':'ambient'}),('audio',{'action':'play','channel':'sfx','assetId':'sfx'}),
        ('audio',{'action':'stop','channel':'bgm'}),('audio',{'action':'stop','channel':'bgm','assetId':'bgm'}),
        ('wait',{'mode':'player'}),('wait',{'mode':'duration','durationMs':None}),
        ('paragraphParams',{'textSpeedMs':16}),('paragraphParams',{'textSpeedMs':0}),('paragraphParams',{'textSpeedMs':-10}),('paragraphParams',{}),
        ('endChapter',{'endingId':'generated-ending','label':' 结束 '}),('animateSprite',{'characterId':'actor'}),('gallery',{'assetId':'cg-image'}),
        ('setVariable',{'variableId':'confirmed','operator':'toggle'}),('setVariable',{'variableId':'confirmed','operator':'add','value':1}),
        ('setVariable',{'variableId':'score','operator':'add','value':1}),('setVariable',{'variableId':'label','operator':'set','value':'new'}),
        ('if',{'condition':'score > 0','thenFragmentId':'main'}),('callFragment',{'targetFragmentId':'main'}),
        ('branch',{'choices':[{'id':'left','targetFragmentId':'main'},{'id':'right','targetFragmentId':'main'}]}),
        ('branch',{'choices':[{'id':'same','targetFragmentId':'main'},{'id':'same','targetFragmentId':'main'}]}),
    ):
        doc=rich();blocks(doc).append({'id':'block-1','type':kind,**fields});add('block-'+kind,doc)
    for speaker_ids in (None,['actor'],['actor','actor'],['absent']):
        doc=rich();block={'id':'spoken','type':'dialogue','characterId':'actor','voiceVolume':None}
        if speaker_ids is not None:block['speakerIds']=speaker_ids
        blocks(doc).append(block);add('dialogue-speakers',doc)
    for shape in ('valid','overlap','missing-range','past-end','point-in-ordinary','same-explicit','same-implicit'):
        doc=rich();fragment=doc['chapters'][0]['fragments'][0]
        if shape!='point-in-ordinary':fragment['timeline']={'durationMs':1000,'masterAudio':{'assetId':'master'}}
        first={'id':'line-1','type':'narration','text':'Generated line','startMs':100,'endMs':200}
        second={'id':'line-2','type':'dialogue','characterId':'actor','startMs':200,'endMs':300}
        if shape=='overlap':second['startMs']=150
        if shape=='missing-range':del second['startMs']
        if shape=='past-end':second['endMs']=1001
        if shape=='point-in-ordinary':fragment['blocks']=[{'id':'scene-1','type':'scene','sceneId':'room','atMs':0}]
        elif shape in ('same-explicit','same-implicit'):
            fragment['blocks']=[{'id':'scene-1','type':'scene','sceneId':'room'},{'id':'scene-2','type':'scene','sceneId':'room'},first]
            if shape=='same-explicit':fragment['blocks'][0]['atMs']=0;fragment['blocks'][1]['atMs']=0
        else:fragment['blocks']=[first,second]
        add('timeline-'+shape,doc)
    for mutation in ('duplicate-character','duplicate-variable','duplicate-block','unknown-expression','wrong-role','missing-scene','missing-fragment','disabled-entry'):
        doc=rich();blocks(doc).append({'id':'spoken','type':'dialogue','characterId':'actor','expressionId':'plain'})
        if mutation=='duplicate-character':doc['characters']*=2
        elif mutation=='duplicate-variable':doc['variables'].append(copy.deepcopy(doc['variables'][0]))
        elif mutation=='duplicate-block':blocks(doc).append(copy.deepcopy(blocks(doc)[0]))
        elif mutation=='unknown-expression':blocks(doc)[0]['expressionId']='absent'
        elif mutation=='wrong-role':doc['assets'][0]['role']='sceneLayer'
        elif mutation=='missing-scene':blocks(doc).append({'id':'scene-1','type':'scene','sceneId':'absent'})
        elif mutation=='missing-fragment':blocks(doc).append({'id':'jump','type':'callFragment','targetFragmentId':'absent'})
        else:doc['chapters'][0]['disabled']=True
        add('invalid-reference-'+mutation,doc)
    for mutation in ('valid','bad-source','bad-block','bad-field','duplicate-entry','duplicate-locale'):
        doc=rich();blocks(doc).append({'id':'narration','type':'narration','text':'Generated text'})
        entry={'blockId':'narration','field':'text','sourceFingerprint':'synthetic','text':'Generated translation'}
        target={'locale':'en','entries':[entry]}
        doc['localizations']={'sourceLocale':'zh-CN','defaultLocale':'en','targets':[target]}
        if mutation=='bad-source':doc['localizations']['sourceLocale']='en'
        elif mutation=='bad-block':entry['blockId']='absent'
        elif mutation=='bad-field':entry['field']='title'
        elif mutation=='duplicate-entry':target['entries'].append(copy.deepcopy(entry))
        elif mutation=='duplicate-locale':doc['localizations']['targets'].append(copy.deepcopy(target))
        add('localization-'+mutation,doc)
    for mutation in ('valid','bad-default','duplicate-name','bad-builtins'):
        doc=namespace['default_story_document']().model_dump(mode='json',by_alias=True)
        stage=doc['settings']['characterStage']
        if mutation=='bad-default':stage['defaultPositionId']='absent'
        elif mutation=='duplicate-name':stage['positionPresets'][1]['name']=stage['positionPresets'][0]['name']
        elif mutation=='bad-builtins':del stage['positionPresets'][1]['builtinKey']
        add('stage-'+mutation,doc)
    cases=[]
    for name,item in samples:
        try:
            result=namespace['normalize_story_document'](copy.deepcopy(item)).model_dump(mode='json',by_alias=True)
            cases.append({'name':name,'input':item,'expected':result})
        except (ValueError,TypeError,KeyError,AttributeError):cases.append({'name':name,'input':item,'error':True})
    path=ROOT/'internal/document/testdata/python-documents.json';path.parent.mkdir(parents=True,exist_ok=True)
    path.write_text(json.dumps({'source_sha256':hashlib.sha256(raw).hexdigest(),'cases':cases},ensure_ascii=False,indent=2)+'\n')
    print(json.dumps({'cases':len(cases),'valid':sum(not item.get('error',False) for item in cases),'business_rows':0,'backend_imports':0}))

if __name__=='__main__':main()
