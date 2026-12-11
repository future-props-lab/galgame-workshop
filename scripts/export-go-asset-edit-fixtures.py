"""Synthetic project asset edit/path rules from pure provider declarations."""
from __future__ import annotations
import ast, hashlib, importlib, importlib.util, json
from pathlib import Path, PurePosixPath
from types import SimpleNamespace

ROOT=Path(__file__).resolve().parents[1]
class AssetError(ValueError):
    def __init__(self,message,code='validation_error'):super().__init__(message);self.code=code

def main():
    spec=importlib.util.spec_from_file_location('galgame_schema_export',ROOT/'scripts/export-go-document-contract.py')
    maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    models=importlib.import_module('fpl_galgame.business.schemas.assets')
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/business/assets/asset_support.py';raw=source.read_bytes();tree=ast.parse(raw)
    tree.body=[node for node in tree.body if (isinstance(node,ast.FunctionDef) and node.name in {'_default_category','_default_virtual_path','asset_edit_values'}) or (isinstance(node,ast.Assign) and any(isinstance(t,ast.Name) and t.id=='CATEGORY_DIRECTORIES' for t in node.targets))]
    namespace={'Path':Path,'PurePosixPath':PurePosixPath,'AssetError':AssetError,'ProjectAssetFile':SimpleNamespace}
    exec(compile(tree,str(source),'exec'),namespace)
    changes=[{}, {'displayName':None}, {'displayName':''},{'displayName':'  '},{'displayName':'　中文 é　'},{'displayName':'nested/name'},{'displayName':'../bad'}]
    changes += [{'category':value} for value in (*namespace['CATEGORY_DIRECTORIES'],'invalid')]
    changes += [{'virtualPath':value} for value in ('','  ','/voice/generated.wav/','voice\\generated.wav','voice//./generated.wav','voice/../bad','single','../bad','voice/..','./voice/good.wav','//voice/name.wav','　voice/generated.wav　')]
    changes += [{'packagingPolicy':value} for value in ('auto','include','exclude','invalid')]
    changes += [{'displayName':'Renamed','category':'bgm','virtualPath':'custom/final.wav','packagingPolicy':'include'}]
    rows=[('Synthetic.WAV','  Original  ','audio',None,None),('.hidden','Original','image','character','characters/original'),('Font.TTF','Original','font',None,None),('Movie.MOV','Original','video','video','video/movie.mov'),('name.wav','Original','audio','voice','voice/./old.wav')]
    cases=[]
    for i,(filename,name,kind,category,path) in enumerate(rows):
        row=SimpleNamespace(original_filename=filename,display_name=name,media_kind=kind)
        metadata=SimpleNamespace(category=category,virtual_path=path) if category is not None else None
        for j,change in enumerate(changes):
            body={'expectedRevision':0,**change};case={'name':f'{i}-{j}','row':{'Filename':filename,'Name':name,'Kind':kind,'Category':category,'Path':path},'body':body}
            try:
                model=models.GalgameProjectAssetPatchIn.model_validate(body)
                case['body']=model.model_dump(mode='json',by_alias=True)
                case['expected']=namespace['asset_edit_values'](row,metadata,model)
            except ValueError as exc:case['error']=getattr(exc,'code','validation_error')
            cases.append(case)
    target=ROOT/'internal/assetmeta/testdata/python-edits.json';target.parent.mkdir(parents=True,exist_ok=True)
    target.write_text(json.dumps({'source_sha256':hashlib.sha256(raw).hexdigest(),'cases':cases},ensure_ascii=False,indent=2)+'\n')
    print(json.dumps({'cases':len(cases),'backend_imports':0,'business_rows':0}))

if __name__=='__main__':main()
