"""One request of bounded, credential-free local pixel/audio/video work.

Go owns routes, accounts, original permissions, database changes and recovery.
This worker receives only a validated frozen render plan and private inputs.
"""
from __future__ import annotations
import hashlib, json, os, signal, stat, subprocess, sys, threading, weakref
from pathlib import Path

sys.path.insert(0,str(Path(__file__).resolve().parent))
from fpl_render_engine.rendering.local.galgame.compiler import compile_galgame_render_plan
from fpl_render_engine.rendering.local.galgame.lip_sync import prepare_audio_envelopes
from fpl_render_engine.rendering.local.galgame.export_output import verify_galgame_video
from fpl_render_engine.rendering.local.frame_renderer import render_plan_frame
from fpl_render_engine.rendering.local.render_engine import render_plan, RenderCancelled
from fpl_render_engine.rendering.local.render_capacity import galgame_capacity

MAX_REQUEST=16*1024**2
MAX_INPUT=8*1024**3
STOP=threading.Event()
CHILDREN=weakref.WeakSet()
OriginalPopen=subprocess.Popen

class LocalPopen(OriginalPopen):
    def __init__(self,args,*positional,**options):
        if not isinstance(args,(list,tuple)) or options.get('shell'):
            raise ValueError('explicit local tool arguments required')
        args=list(args)
        if Path(str(args[0])).name in {'ffmpeg','ffprobe'}:
            args=[args[0],'-protocol_whitelist','file,pipe,fd',*args[1:]]
        super().__init__(args,*positional,**options)
        CHILDREN.add(self)

subprocess.Popen=LocalPopen

def stop_children():
    STOP.set()
    for child in list(CHILDREN):
        if child.poll() is not None:continue
        try:
            if os.getpgid(child.pid)==child.pid:os.killpg(child.pid,signal.SIGTERM)
            else:child.terminate()
        except ProcessLookupError:pass

signal.signal(signal.SIGTERM,lambda *_:stop_children())
signal.signal(signal.SIGINT,lambda *_:stop_children())

RECEIPT=None
def emit(request,kind,**values):
    packet={'schema_version':1,'request_id':request,'type':kind,**values}
    if RECEIPT is not None:
        packet['receipt']=RECEIPT
        if kind in {'result','error','cancelled'}:
            data=json.dumps(packet,ensure_ascii=False,separators=(',',':')).encode()+b'\n'
            # The owned job folder is retained across a Go process restart.
            # Record the engine acknowledgement before sending it over stdout.
            fd=os.open('.engine-result-incoming',os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
            with os.fdopen(fd,'wb') as file:file.write(data);file.flush();os.fsync(file.fileno())
            os.link('.engine-result-incoming','engine-result.json');os.unlink('.engine-result-incoming')
            directory=os.open('.',os.O_RDONLY)
            try:os.fsync(directory)
            finally:os.close(directory)
    print(json.dumps(packet,ensure_ascii=False,separators=(',',':')),flush=True)

def sha(path):
    digest=hashlib.sha256()
    with path.open('rb') as source:
        while block:=source.read(128*1024):
            if STOP.is_set():raise RenderCancelled()
            digest.update(block)
    return digest.hexdigest()

def originals(body):
    values=body.get('assets',{})
    if not isinstance(values,dict) or len(values)>10000:raise ValueError('invalid originals')
    out={};total=0
    for identity,value in values.items():
        name=value['name']
        if not isinstance(identity,str) or not isinstance(name,str) or not name.startswith('source-') or '/' in name or '\\' in name or '\x00' in name:raise ValueError('invalid original identity')
        path=Path(name);info=path.lstat()
        if not stat.S_ISREG(info.st_mode) or info.st_mode&0o077 or type(value['bytes']) is not int or value['bytes']<1 or info.st_size!=value['bytes']:raise ValueError('invalid original file')
        total+=info.st_size
        if total>MAX_INPUT or sha(path)!=value['sha256']:raise ValueError('changed original')
        out[identity]=path.resolve()
    return out

def execute(body,request):
    operation=body['operation']
    if operation=='capacity':
        capacity=galgame_capacity(Path('.'))
        return {'capacity':{'missing_programs':list(capacity.missing_programs),'font_issue':capacity.font_issue,'free_bytes':capacity.free_bytes}}
    if operation not in {'frame','render'}:raise ValueError('unknown pixel operation')
    paths=originals(body);payload=body['payload'];total=body['total_ms'];durations=body['fragment_durations_ms'];document=body['document']
    if type(total) is not int or total<0 or not isinstance(document,dict) or not isinstance(payload,dict) or not isinstance(durations,list):raise ValueError('invalid render plan')
    if not isinstance(payload.get('resolvedFragmentIds'),list) or len(payload['resolvedFragmentIds'])!=len(durations):raise ValueError('unresolved route')
    cache=Path('derived');cache.mkdir(mode=0o700)
    fingerprints={identity:value['sha256'] for identity,value in body.get('assets',{}).items()}
    envelopes=prepare_audio_envelopes(document,paths,cache_dir=cache,asset_fingerprints=fingerprints,selected_fragment_ids=set(payload['resolvedFragmentIds']),cancel=STOP)
    plan=compile_galgame_render_plan(document,payload,fragment_durations_ms=durations,total_ms=total,asset_paths=paths,asset_duration_ms=body.get('durations',{}),audio_envelopes=envelopes).plan
    if STOP.is_set():raise RenderCancelled()
    if operation=='frame':
        width=body['width'];time=body['time_ms']
        if type(width) is not int or not 320<=width<=1920 or type(time) is not int or time<0 or time>total:raise ValueError('invalid preview frame')
        content=render_plan_frame(plan,time_us=time*1000,width=width);output=Path('frame.png');output.write_bytes(content);output.chmod(0o600)
        result={'name':'frame.png','bytes':len(content),'sha256':sha(output),'mime_type':'image/png'}
    else:
        output=Path('output.mp4');last=[-1]
        def progress(value):
            value=max(0,min(100,int(value)))
            if value!=last[0]:last[0]=value;emit(request,'progress',progress=value)
        render_plan(plan,output,preset=payload['preset'],start_us=0,end_us=max(1,total*1000),cancel=STOP,progress=progress)
        output.chmod(0o600);width,height,duration=verify_galgame_video(output,payload['preset'],total)
        result={'name':'output.mp4','bytes':output.stat().st_size,'sha256':sha(output),'mime_type':'video/mp4','width':width,'height':height,'duration_ms':duration}
    with output.open('rb') as file:os.fsync(file.fileno())
    return {'output':result}

def main():
    global RECEIPT
    request=''
    try:
        raw=sys.stdin.buffer.readline(MAX_REQUEST+2)
        if len(raw.rstrip(b'\n'))>MAX_REQUEST:raise ValueError('request limit')
        body=json.loads(raw);request=body['request_id']
        if body.get('schema_version')!=1 or not isinstance(request,str) or not request:raise ValueError('invalid pixel request')
        receipt=body.get('receipt')
        if receipt is not None:
            if not isinstance(receipt,dict) or set(receipt)!={'owner','id','project_id','binding'} or any(not isinstance(value,str) or not value for value in receipt.values()):raise ValueError('invalid local receipt')
            RECEIPT=receipt
        result=execute(body,request);emit(request,'result',**result)
    except RenderCancelled:emit(request,'cancelled')
    except Exception:emit(request,'error',code='render_engine_failed')
    finally:
        stop_children()
        for child in list(CHILDREN):
            try:child.wait(timeout=2)
            except subprocess.TimeoutExpired:
                try:
                    if os.getpgid(child.pid)==child.pid:os.killpg(child.pid,signal.SIGKILL)
                    else:child.kill()
                except ProcessLookupError:pass
                child.wait(timeout=2)

if __name__=='__main__':main()
