"""Extract a pixel/render-only dependency closure; never an application backend."""
from __future__ import annotations
import ast, hashlib, json, shutil
from pathlib import Path

ROOT=Path(__file__).resolve().parents[1]
SOURCE=ROOT/'maintenance/reference-python/python/fpl_galgame'
TARGET=ROOT/'engines/rendering/fpl_render_engine'
SEEDS=('rendering.local.galgame.compiler','rendering.local.galgame.lip_sync','rendering.local.galgame.export_output','rendering.local.frame_renderer','rendering.local.render_engine','rendering.local.render_capacity')

def main():
    queue=list(SEEDS);done={};external=set()
    def discover(module):
        if module.startswith('fpl_galgame.'):
            relative=module.removeprefix('fpl_galgame.');path=SOURCE/Path(*relative.split('.')).with_suffix('.py')
            if path.is_file():queue.append(relative)
            elif not (SOURCE/Path(*relative.split('.'))).is_dir():raise ValueError('missing render dependency: '+module)
        elif module and module.split('.')[0] not in {'__future__'}:external.add(module.split('.')[0])
    while queue:
        module=queue.pop()
        if module in done:continue
        if not module.startswith(('rendering.local.','contracts.video_editor.','contracts.motion_compositor.')):raise ValueError('non-render dependency: '+module)
        path=SOURCE/Path(*module.split('.')).with_suffix('.py');source=path.read_text();tree=ast.parse(source)
        for node in ast.walk(tree):
            if isinstance(node,ast.ImportFrom):
                if node.level:raise ValueError('relative import requires explicit review: '+module)
                discover(node.module or '')
                for name in node.names:
                    candidate=(node.module or '')+'.'+name.name
                    if candidate.startswith('fpl_galgame.') and (SOURCE/Path(*candidate.removeprefix('fpl_galgame.').split('.')).with_suffix('.py')).is_file():discover(candidate)
            elif isinstance(node,ast.Import):
                for alias in node.names:discover(alias.name)
        done[module]=source.replace('fpl_galgame.','fpl_render_engine.')
    blocked={'sqlalchemy','fastapi','httpx','requests','fpl_core','sqlite3','aiosqlite','jwt'}
    if external&blocked:raise ValueError('backend/network dependency in engine: '+repr(external&blocked))
    manifest={}
    for module,source in sorted(done.items()):
        relative=Path(*module.split('.')).with_suffix('.py');target=TARGET/relative;target.parent.mkdir(parents=True,exist_ok=True);target.write_text(source)
        manifest[relative.as_posix()]={'source_sha256':hashlib.sha256((SOURCE/relative).read_bytes()).hexdigest(),'engine_sha256':hashlib.sha256(source.encode()).hexdigest()}
    for folder in (TARGET,*[p for p in TARGET.rglob('*') if p.is_dir()]):
        if '__pycache__' not in folder.parts:(folder/'__init__.py').write_text('')
    assets=TARGET/'rendering/local/assets';assets.mkdir(parents=True,exist_ok=True)
    for name in ('NotoSansSC-Regular.ttf','NotoSansSC-Medium.ttf','OFL.txt'):
        source=SOURCE/'rendering/local/assets'/name;shutil.copyfile(source,assets/name);manifest['rendering/local/assets/'+name]={'source_sha256':hashlib.sha256(source.read_bytes()).hexdigest(),'engine_sha256':hashlib.sha256((assets/name).read_bytes()).hexdigest()}
    (TARGET.parent/'source-manifest.json').write_text(json.dumps({'source':'python-baseline-2026-12-03','purpose':'bounded pixels/audio/video renderer; no HTTP, database, accounts or business queues','modules':manifest,'external_import_roots':sorted(external)},indent=2)+'\n')
    print(json.dumps({'render_modules':len(done),'external_import_roots':sorted(external),'business_rows':0}))

if __name__=='__main__':main()
