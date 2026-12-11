"""Generate a portable ZIP from pure shared-format code, without an app/ORM."""
from __future__ import annotations
import argparse, ast, hashlib, importlib.util, json, sys, tempfile, zipfile, shutil
from dataclasses import dataclass
from datetime import datetime
from pathlib import Path
from types import ModuleType, SimpleNamespace

ROOT=Path(__file__).resolve().parents[1]

def main():
    parser=argparse.ArgumentParser();parser.add_argument('--output',type=Path,required=True);args=parser.parse_args()
    declarations=ROOT/'maintenance/reference-python/python/fpl_galgame/contracts/asset_library/project_snapshots.py'
    spec=importlib.util.spec_from_file_location('portable_snapshot_declarations',declarations)
    models=importlib.util.module_from_spec(spec);sys.modules[spec.name]=models;spec.loader.exec_module(models)
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/runtime/files/project_archives.py';raw=source.read_bytes();tree=ast.parse(raw)
    selected={'ProjectSnapshotError','SnapshotAssetSource','_safe_download_name','_write_json','_write_export'}
    tree.body=[node for node in tree.body if (isinstance(node,(ast.FunctionDef,ast.ClassDef)) and node.name in selected) or (isinstance(node,ast.ImportFrom) and node.module=='__future__')]
    module=ModuleType('portable_snapshot_oracle');sys.modules[module.__name__]=module
    module.__dict__.update(Path=Path,dataclass=dataclass,Settings=SimpleNamespace,zipfile=zipfile,json=json,hashlib=hashlib,shutil=shutil,ProjectSnapshotManifest=models.ProjectSnapshotManifest,ProjectSnapshotAssetManifest=models.ProjectSnapshotAssetManifest,JSON_MAX_BYTES=10*1024**2,FORMAT_NAME='future-props-project-snapshot',FORMAT_VERSION=1,utc_now=lambda:datetime(2026,1,1),iso_utc=lambda value:value.isoformat()+'Z')
    exec(compile(tree,str(source),'exec'),module.__dict__)
    target=args.output.resolve();target.mkdir(parents=True,exist_ok=True)
    with tempfile.TemporaryDirectory(prefix='portable-synthetic-') as temporary:
        root=Path(temporary);original=root/'0';original.write_bytes('Generated Python original 中文'.encode())
        output=root/'source.zip'
        module._write_export(output,settings=SimpleNamespace(fpl_project_snapshot_max_bytes=8*1024**3,fpl_project_snapshot_max_files=10000),application_id='galgame-workshop',source_project={'id':'generated-project'},project={'large':9007199254740993,'text':'合成'},assets=[module.SnapshotAssetSource('generated',original)])
        # Stable container dates keep maintenance reruns reviewable. Payloads and
        # manifest are those produced by the original format implementation.
        with zipfile.ZipFile(output) as incoming,zipfile.ZipFile(target/'python-snapshot.zip','w') as stable:
            for item in incoming.infolist():
                header=zipfile.ZipInfo(item.filename,(2026,1,1,0,0,0));header.compress_type=item.compress_type;stable.writestr(header,incoming.read(item))
    (target/'python-snapshot-source.json').write_text(json.dumps({'source_sha256':hashlib.sha256(raw).hexdigest(),'declarations_sha256':hashlib.sha256(declarations.read_bytes()).hexdigest(),'business_rows':0,'backend_imports':0},indent=2)+'\n')
    print(json.dumps({'packages':1,'business_rows':0,'backend_imports':0}))

if __name__=='__main__':main()
