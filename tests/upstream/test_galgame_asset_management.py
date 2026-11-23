from __future__ import annotations
from copy import deepcopy
from fpl_galgame.business.assets.asset_support import normalize_import_filename
from fpl_galgame.business.schemas import GalgameStoryProject

def story_with_dialogue() -> dict:
    return {'schemaVersion': '1.2', 'entryChapterId': 'chapter-1', 'characters': [{'id': 'hero', 'name': '玲', 'expressions': []}], 'sceneGroups': [], 'scenes': [], 'variables': [], 'assets': [], 'chapters': [{'id': 'chapter-1', 'title': '第一章', 'order': 1, 'entryFragmentId': 'main', 'fragments': [{'id': 'main', 'title': 'main', 'blocks': [{'id': 'hello-line', 'type': 'dialogue', 'characterId': 'hero', 'text': '你好，欢迎回来。'}]}]}]}

def test_story_11_multibackground_scene_splits_deterministically() -> None:
    source = story_with_dialogue()
    source['schemaVersion'] = '1.1'
    source['assets'] = [{'id': 'room-day-asset', 'type': 'image', 'role': 'sceneBackground', 'fileId': 'day-file', 'status': 'ready'}, {'id': 'room-night-asset', 'type': 'image', 'role': 'sceneBackground', 'fileId': 'night-file', 'status': 'ready'}]
    source['scenes'] = [{'id': 'room', 'name': '房间', 'backgrounds': [{'id': 'day', 'label': '白天', 'assetId': 'room-day-asset'}, {'id': 'night', 'label': '夜晚', 'assetId': 'room-night-asset'}], 'defaultBackgroundId': 'day'}]
    source['chapters'][0]['fragments'][0]['blocks'].insert(0, {'id': 'room-night-block', 'type': 'scene', 'sceneId': 'room', 'backgroundId': 'night'})
    first = GalgameStoryProject.model_validate(deepcopy(source))
    second = GalgameStoryProject.model_validate(deepcopy(source))
    assert first.schema_version == '1.4'
    assert first.scenes[0].id == 'room'
    assert first.scenes[0].layers[0].id == 'day'
    assert first.scenes[1].id == second.scenes[1].id
    assert first.scenes[1].layers[0].id == 'night'
    assert first.chapters[0].fragments[0].blocks[0].scene_id == first.scenes[1].id

def test_import_filename_normalization_removes_paths_and_reserved_symbols() -> None:
    final_name, reasons = normalize_import_filename('C:\\素材\\玲%?#.png. ')
    assert final_name == '玲-.png'
    assert '已移除原始路径' in reasons
    assert '已替换控制字符或保留符号' in reasons
