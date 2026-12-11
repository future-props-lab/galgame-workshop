"""Pure public upload-contract oracle; never imports the application or ORM."""
from __future__ import annotations
import argparse
import ast
import base64
from dataclasses import asdict,dataclass
import hashlib
import json
from pathlib import Path
import re
import sys
from types import ModuleType
from pydantic import BaseModel,ConfigDict,Field,model_validator
ROOT=Path(__file__).resolve().parents[1]
def main():
    parser=argparse.ArgumentParser();parser.add_argument('--output',type=Path,default=ROOT/'internal/assetmeta/testdata/python-upload-manifests.json');args=parser.parse_args()
    module=ModuleType('go_upload_manifest_oracle');sys.modules[module.__name__]=module
    namespace=module.__dict__;namespace.update({'dataclass':dataclass,'asdict':asdict,'Path':Path,'json':json,'hashlib':hashlib,'base64':base64,'re':re,'BaseModel':BaseModel,'ConfigDict':ConfigDict,'Field':Field,'model_validator':model_validator})
    descriptions=ROOT/'maintenance/reference-python/python/fpl_galgame/runtime/files/signed_payloads.py';raw=descriptions.read_bytes();tree=ast.parse(raw);selected=[node for node in tree.body if isinstance(node,ast.ClassDef) and node.name=='ModelOutputDescription'];exec(compile(ast.Module(body=selected,type_ignores=[]),str(descriptions),'exec'),namespace)
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/contracts/galgame_workshop/galgame_upload.py';schema=source.read_bytes();tree=ast.parse(schema);selected=[node for node in tree.body if isinstance(node,ast.ClassDef) and node.name in {'UploadMember','UploadManifest'}];namespace['MAX_FILES']=500;exec(compile(ast.Module(body=selected,type_ignores=[]),str(source),'exec'),namespace)
    base={'filename':'Generated.json','mime_type':'application/json','byte_size':3,'content_sha256':'a'*64}
    samples=[('valid',base),('unicode',{**base,'filename':'生成 🧭.json'}),('line-separator',{**base,'filename':'one\u2028two.json'}),('html-characters',{**base,'filename':'a<b&c>.json'}),('control',{**base,'filename':'line\nfeed.json'}),('path',{**base,'filename':'folder/original.json'}),('backslash',{**base,'filename':r'folder\original.json'}),('parent',{**base,'filename':'..'}),('dot',{**base,'filename':'.'}),('long-unicode',{**base,'filename':'🧭'*250+'.json'}),('too-long',{**base,'filename':'a'*256}),('uppercase-mime',{**base,'mime_type':'Audio/WAV'}),('mime-parameters',{**base,'mime_type':'text/plain; charset=utf-8'}),('empty',{**base,'byte_size':0}),('negative',{**base,'byte_size':-1}),('bigint',{**base,'byte_size':9007199254740993}),('bad-sha',{**base,'content_sha256':'A'*64})]
    cases=[]
    for name,item in samples:
        case={'name':name,'members':[item]}
        try:
            value=namespace['UploadManifest'](files=(item,));case.update(members=value.model_dump(mode='json')['files'],raw=value.raw.decode(),fingerprint=value.digest)
        except ValueError:case['error']=True
        cases.append(case)
    for count in (0,2,500,501):
        case={'name':f'count-{count}','members':[base]*count}
        try:
            value=namespace['UploadManifest'](files=tuple([base]*count));case.update(raw=value.raw.decode(),fingerprint=value.digest)
        except ValueError:case['error']=True
        cases.append(case)
    args.output.parent.mkdir(parents=True,exist_ok=True);args.output.write_text(json.dumps({'sources':{'descriptor':hashlib.sha256(raw).hexdigest(),'upload':hashlib.sha256(schema).hexdigest()},'cases':cases},ensure_ascii=False,indent=2)+'\n');print(json.dumps({'cases':len(cases),'backend_imports':0,'business_rows':0}))
if __name__=='__main__':main()
