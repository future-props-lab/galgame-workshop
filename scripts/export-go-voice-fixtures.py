"""Generate synthetic scoring/matching oracles from the provider's pure functions."""
from __future__ import annotations
import ast, copy, hashlib, importlib, importlib.util, json, random, re, unicodedata
from difflib import SequenceMatcher
from pathlib import Path
from types import SimpleNamespace

ROOT=Path(__file__).resolve().parents[1]

def main():
    spec=importlib.util.spec_from_file_location('galgame_schema_export',ROOT/'scripts/export-go-document-contract.py')
    maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    story=importlib.import_module('fpl_galgame.business.schemas.story')
    models=importlib.import_module('fpl_galgame.business.schemas.asr')
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/business/assets/voice_matching.py';raw=source.read_bytes();tree=ast.parse(raw)
    tree.body=[node for node in tree.body if isinstance(node,ast.FunctionDef)]
    namespace={'re':re,'unicodedata':unicodedata,'SequenceMatcher':SequenceMatcher,'ProjectAssetFile':object,'GalgameVoiceMatchItem':models.GalgameVoiceMatchItem}
    exec(compile(tree,str(source),'exec'),namespace)
    corpus=json.loads((ROOT/'internal/document/testdata/python-documents.json').read_text())
    base=next(row['expected'] for row in corpus['cases'] if row['name']=='palette-and-trim')
    texts=['Hello world','你好，世界！','ＳＴＲＡＳＳＥ ß','a_b-c 123','café cafe\u0301','私の声です。','...','a'*210+'b']
    cases=[]
    for index in range(64):
        value=copy.deepcopy(base)
        blocks=[{'id':f'line-{i}','type':'dialogue','characterId':base['characters'][0]['id'],'text':texts[(index+i)%len(texts)]} for i in range(3)]
        value['chapters'][0]['fragments'][0]['blocks']=blocks
        doc=story.GalgameStoryProject.model_validate(value)
        voices=[SimpleNamespace(id=f'generated-{i}',display_name=['Zulu','Straße','STRASSE','Alpha'][i]) for i in range(4)]
        voices.sort(key=lambda x:x.display_name)
        rows=[(voice,SimpleNamespace(transcript=texts[(index+i+(index%3))%len(texts)])) for i,voice in enumerate(voices)]
        options={'expectedStoryRevision':4,'minimumSimilarity':[0,0.5,0.72,1][index%4]}
        if index%5==0:options['blockIds']=[]
        elif index%5==1:options['blockIds']=['line-1']
        if index%7==0:
            value=doc.model_dump(mode='json',by_alias=True)
            value['assets'].append({'id':'existing-voice','label':'Generated voice','type':'audio','role':'backgroundMusic' if index%2 else 'voiceLine','fileId':voices[0].id,'status':'ready'})
            doc=story.GalgameStoryProject.model_validate(value)
        body=models.GalgameVoiceMatchIn.model_validate(options)
        payload,matches,unmatched=namespace['match_dialogue'](doc,rows,body)
        expected=story.GalgameStoryProject.model_validate(payload).model_dump(mode='json',by_alias=True)
        cases.append({'name':str(index),'document':doc.model_dump(mode='json',by_alias=True),'voices':[{'ID':voice.id,'Name':voice.display_name,'Transcript':metadata.transcript} for voice,metadata in rows],'options':body.model_dump(mode='json',by_alias=True),'expected':expected,'matches':[item.model_dump(mode='json',by_alias=True) for item in matches],'unmatched':unmatched})
    rng=random.Random(20261203)
    pairs=[('', ''),('tide','diet'),('diet','tide'),('a'*210+'b','b'+'a'*210),('a'*210,'b'+'a'*210),('Straße','STRASSE'),('cafe\u0301','café')]
    for _ in range(300):
        length=rng.randrange(0,351);alphabet='abc' if rng.randrange(2) else 'abcd你好世界0123'
        a=''.join(rng.choice(alphabet) for _ in range(length))
        b=a if rng.randrange(3)==0 else ''.join(rng.choice(alphabet) for _ in range(rng.randrange(351)))
        pairs.append((a,b))
    ratios=[{'a':a,'b':b,'expected':SequenceMatcher(None,a,b).ratio()} for a,b in pairs]
    target=ROOT/'internal/document/testdata/python-voice.json'
    target.write_text(json.dumps({'source_sha256':hashlib.sha256(raw).hexdigest(),'cases':cases,'ratios':ratios},ensure_ascii=False,indent=2)+'\n')
    print(json.dumps({'cases':len(cases),'ratios':len(ratios),'backend_imports':0,'business_rows':0}))

if __name__=='__main__':main()
