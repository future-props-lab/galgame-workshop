"""Synthetic oracle export from the provider's pure legacy dictionary migration."""
from __future__ import annotations

import ast
import copy
import hashlib
import json
from pathlib import Path
from typing import Any

ROOT=Path(__file__).resolve().parents[1]
SCHEMAS=ROOT/'maintenance/reference-python/python/fpl_galgame/business/schemas'

def declaration(path,name):
    tree=ast.parse(path.read_text())
    for node in tree.body:
        if isinstance(node,ast.Assign) and any(isinstance(target,ast.Name) and target.id==name for target in node.targets):
            return ast.literal_eval(node.value)
    raise ValueError('Missing provider constant')

def main():
    source=SCHEMAS/'story_legacy.py';raw=source.read_bytes();tree=ast.parse(raw)
    function=next(node for node in tree.body if isinstance(node,ast.FunctionDef) and node.name=='migrate_legacy_story_dict')
    namespace={'hashlib':hashlib,'Any':Any,
               'CHARACTER_THEME_PALETTE':declaration(SCHEMAS/'base_core.py','CHARACTER_THEME_PALETTE'),
               'LEGACY_STORY_VERSIONS':declaration(source,'LEGACY_STORY_VERSIONS')}
    exec(compile(ast.Module(body=[function],type_ignores=[]),str(source),'exec'),namespace)
    values=[]
    def add(name,document):values.append((name,document))
    base={'chapters':[{'id':'later','order':2,'fragments':[{'id':'main','blocks':[]}]},
                      {'id':'first','order':1,'fragments':[{'id':'main','blocks':[]}]}]}
    add('empty',{})
    for version in (None,'1.0','1.1','1.2','1.3','1.4','1.5'):
        for settings in ({},{'characterStage':{'defaultScale':1.2,'anchorX':22}},
                         {'characterStage':{'anchorY':0,'positions':{'left':17,'center':49}}}):
            item=copy.deepcopy(base)
            item.update(schemaVersion=version,settings=settings)
            add('version-and-stage',item)
    for stage in ({'defaultScale':None},{'defaultScale':2,'legacyDefaultScale':1.5},
                  {'positionPresets':[],'positions':{'left':10},'anchorY':88},
                  {'positions':{}},{'positions':None},{'anchorX':0},
                  {'anchor':'bottomCenter','defaultHeightPercent':120,'defaultPositionId':'custom'}):
        add('stage-fields',{**copy.deepcopy(base),'settings':{'characterStage':stage}})
    for avatar in ({},{'crop':{'x':0,'y':0,'width':100,'height':100}},None,False):
        item=copy.deepcopy(base)
        item['characters']=[{'id':f'character-{n}','dialogueAvatar':avatar,
                             'expressions':[{'id':'plain'},{'id':'custom','renderMode':'frameSequence','dialogueAvatar':{'source':'none'}}]}
                            for n in range(10)]
        add('character-migration',item)
    for version in ('1.0','1.1','1.2','1.4'):
        for default in (None,'day','night','absent'):
            item=copy.deepcopy(base);item['schemaVersion']=version
            item['scenes']=[{'id':'room','name':'生成测试场景','defaultBackgroundId':default,
                             'backgrounds':[{'id':'day','label':'白天','assetId':'image-day'},
                                            {'id':'night','label':'夜景','assetId':'image-night'}]}]
            item['assets']=[{'id':'image-day','role':'sceneBackground'},{'id':'image-night','role':'sceneLayer'}]
            item['chapters'][0]['fragments'][0]['blocks']=[{'id':'scene-change','type':'scene','sceneId':'room','backgroundId':'night'},
                                                         {'id':'missing-background','type':'scene','sceneId':'room','backgroundId':'absent'},
                                                         {'id':'other','type':'narration','backgroundId':'leave-unknown-field'}]
            add('scene-splitting',item)
    item=copy.deepcopy(base);scene='s'*60;background='b'*60
    digest=hashlib.sha1(f'{scene}:{background}'.encode()).hexdigest()[:10]
    collision=(scene+'-'+background)[:53].rstrip('-')+'-'+digest
    item['scenes']=[{'id':scene,'name':'🧭'*120,'backgrounds':[{'id':'first'},{'id':background,'label':'生成变体'}]},
                    {'id':collision,'layers':[]}]
    add('deterministic-collision-and-Unicode-title',item)
    item=copy.deepcopy(base);item.update(entryChapterId='later',characters=[{'id':'kept','themeColor':None,'expressions':[]}])
    item['chapters'][0]['disabled']=None
    add('explicit-values-preserved',item)
    for field,value in (('chapters',None),('chapters',[None]),('characters',None),('characters',['invalid']),
                        ('assets',None),('settings','invalid'),('schemaVersion',{}),('scenes',False)):
        item=copy.deepcopy(base);item[field]=value;add('invalid-structure',item)
    cases=[]
    for name,item in values:
        try:
            result=namespace['migrate_legacy_story_dict'](copy.deepcopy(item))
            cases.append({'name':name,'input':item,'expected':result})
        except (TypeError,ValueError,AttributeError):
            cases.append({'name':name,'input':item,'error':True})
    target=ROOT/'internal/document/testdata/python-legacy.json';target.parent.mkdir(parents=True,exist_ok=True)
    target.write_text(json.dumps({'source_sha256':hashlib.sha256(raw).hexdigest(),'cases':cases},ensure_ascii=False,indent=2)+'\n')
    print(json.dumps({'cases':len(cases),'backend_imports':0,'business_rows':0}))

if __name__=='__main__':main()
