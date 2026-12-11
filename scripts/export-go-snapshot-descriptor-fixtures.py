"""Export portable descriptor/manifest digests from pure contract declarations."""
from __future__ import annotations
import ast, base64, hashlib, importlib, importlib.util, json, re, sys
from dataclasses import asdict, dataclass
from pathlib import Path
from types import ModuleType

ROOT=Path(__file__).resolve().parents[1]

def main():
    spec=importlib.util.spec_from_file_location('galgame_schema_export',ROOT/'scripts/export-go-document-contract.py');maintenance=importlib.util.module_from_spec(spec);spec.loader.exec_module(maintenance)
    source=ROOT/'maintenance/reference-python/python/fpl_galgame/runtime/files/signed_payloads.py';tree=ast.parse(source.read_bytes());tree.body=[node for node in tree.body if isinstance(node,ast.ClassDef) and node.name=='ModelOutputDescription']
    namespace={'dataclass':dataclass,'asdict':asdict,'Path':Path,'hashlib':hashlib,'base64':base64,'json':json,'re':re};exec(compile(tree,str(source),'exec'),namespace)
    transfer=ROOT/'maintenance/reference-python/python/fpl_galgame/media/clients/archive_transfer.py';tree=ast.parse(transfer.read_bytes());tree.body=[node for node in tree.body if isinstance(node,ast.ClassDef) and node.name=='SnapshotFileDescription'];exec(compile(tree,str(transfer),'exec'),namespace)
    declarations=importlib.import_module('fpl_galgame.contracts.galgame_workshop.galgame_snapshot')
    descriptors=[]
    for name,label in [('Generated.wav','Synthetic'),('生成 原件.json','中文 🧭'),('Straße.json','Quote " \\')]:
        value=namespace['SnapshotFileDescription'](name,'audio/wav' if name.endswith('.wav') else 'application/json',9007199254740993,'a'*64,label)
        descriptors.append({'value':asdict(value),'fingerprint':value.fingerprint})
    manifests=[]
    for count in (0,1,3):
        for used in ([],list(range(count))):
            value=declarations.GalgameArchiveManifest(project_id='12345678-1234-4234-8234-123456789abc',files=[{'ordinal':i,'descriptor_sha256':descriptors[i%3]['fingerprint']} for i in range(count)],story_ordinals=used)
            manifests.append({'value':value.model_dump(mode='json'),'fingerprint':value.fingerprint})
    target=ROOT.parent/'fpl-core/apphost/assets/testdata/python-galgame-archive.json';target.parent.mkdir(parents=True,exist_ok=True)
    target.write_text(json.dumps({'source_sha256':{str(p.relative_to(ROOT)):hashlib.sha256(p.read_bytes()).hexdigest() for p in (source,transfer,ROOT/'maintenance/reference-python/python/fpl_galgame/contracts/galgame_workshop/galgame_snapshot.py')},'descriptors':descriptors,'manifests':manifests},ensure_ascii=False,indent=2)+'\n')
    print(json.dumps({'descriptors':len(descriptors),'manifests':len(manifests),'backend_imports':0,'business_rows':0}))

if __name__=='__main__':main()
