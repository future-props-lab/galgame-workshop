from copy import deepcopy
import pytest
from fpl_galgame.business.schemas import GalgameStoryProject

def playable_story() -> dict:
    return {'schemaVersion': '1.0', 'synopsis': '一次会抵达两个不同答案的夜间调查。', 'characters': [{'id': 'character-one', 'name': '调查员', 'description': '保持冷静'}], 'scenes': [{'id': 'scene-lab', 'name': '夜间研究所', 'description': '灯光昏暗'}], 'variables': [], 'assets': [], 'chapters': [{'id': 'chapter-1', 'title': '第一章', 'order': 1, 'entryFragmentId': 'main', 'fragments': [{'id': 'main', 'title': '抉择', 'blocks': [{'id': 'block-scene', 'type': 'scene', 'sceneId': 'scene-lab'}, {'id': 'block-dialogue', 'type': 'dialogue', 'characterId': 'character-one', 'text': '线索只够支持一次选择。'}, {'id': 'block-branch', 'type': 'branch', 'prompt': '检查哪里？', 'choices': [{'id': 'choice-device', 'text': '检查设备', 'targetFragmentId': 'device-ending'}, {'id': 'choice-clock', 'text': '检查时钟', 'targetFragmentId': 'clock-ending'}]}]}, {'id': 'device-ending', 'title': '设备结局', 'blocks': [{'id': 'block-device-text', 'type': 'narration', 'text': '设备留下了干扰痕迹。'}, {'id': 'block-device-end', 'type': 'endChapter', 'endingId': 'ending-device', 'label': '设备的答案'}]}, {'id': 'clock-ending', 'title': '时钟结局', 'blocks': [{'id': 'block-clock-text', 'type': 'narration', 'text': '时间戳出现了偏差。'}, {'id': 'block-clock-end', 'type': 'endChapter', 'endingId': 'ending-clock', 'label': '时间的答案'}]}]}]}

def test_character_expression_flip_defaults_and_round_trips() -> None:
    document = playable_story()
    document['assets'] = [{'id': 'portrait-default', 'type': 'image', 'role': 'characterPortrait', 'fileId': 'file-portrait', 'status': 'ready'}]
    document['characters'][0]['expressions'] = [{'id': 'expression-default', 'label': '默认', 'assetId': 'portrait-default', 'flipX': True}]
    document['characters'][0]['defaultExpressionId'] = 'expression-default'
    parsed = GalgameStoryProject.model_validate(document)
    expression = parsed.characters[0].expressions[0]
    assert expression.flip_x is True
    assert expression.model_dump(mode='json', by_alias=True)['flipX'] is True
    del document['characters'][0]['expressions'][0]['flipX']
    legacy = GalgameStoryProject.model_validate(document)
    assert legacy.characters[0].expressions[0].flip_x is False
    assert legacy.characters[0].expressions[0].render_mode == 'staticImage'
    assert legacy.schema_version == '1.4'

def test_character_expression_sequence_validates_and_round_trips() -> None:
    document = playable_story()
    document['schemaVersion'] = '1.3'
    document['assets'] = [{'id': f'portrait-{index}', 'type': 'image', 'role': 'characterPortrait', 'fileId': f'file-portrait-{index}', 'status': 'ready'} for index in range(3)]
    document['characters'][0]['expressions'] = [{'id': 'expression-idle', 'label': '待机', 'assetId': 'portrait-0', 'renderMode': 'frameSequence', 'sequence': {'fps': 12, 'loop': False, 'frames': [{'id': 'idle-frame-0', 'assetId': 'portrait-0'}, {'id': 'idle-frame-1', 'assetId': 'portrait-1'}]}}]
    document['characters'][0]['defaultExpressionId'] = 'expression-idle'
    parsed = GalgameStoryProject.model_validate(document)
    expression = parsed.characters[0].expressions[0]
    assert parsed.schema_version == '1.4'
    assert expression.render_mode == 'frameSequence'
    assert expression.sequence is not None
    assert expression.sequence.playback_mode == 'timed'
    assert expression.sequence.fps == 12
    assert expression.sequence.loop is False
    assert [frame.id for frame in expression.sequence.frames] == ['idle-frame-0', 'idle-frame-1']
    default_fps = deepcopy(document)
    del default_fps['characters'][0]['expressions'][0]['sequence']['fps']
    default_expression = GalgameStoryProject.model_validate(default_fps).characters[0].expressions[0]
    assert default_expression.sequence is not None
    assert default_expression.sequence.fps == 2
    missing_sequence = deepcopy(document)
    del missing_sequence['characters'][0]['expressions'][0]['sequence']
    with pytest.raises(ValueError, match='必须保存序列帧配置'):
        GalgameStoryProject.model_validate(missing_sequence)
    wrong_poster = deepcopy(document)
    wrong_poster['characters'][0]['expressions'][0]['assetId'] = 'portrait-1'
    with pytest.raises(ValueError, match='代表素材必须与首帧一致'):
        GalgameStoryProject.model_validate(wrong_poster)
    duplicate_frame = deepcopy(document)
    duplicate_frame['characters'][0]['expressions'][0]['sequence']['frames'][1]['id'] = 'idle-frame-0'
    with pytest.raises(ValueError, match='帧 ID 不能重复'):
        GalgameStoryProject.model_validate(duplicate_frame)
    lip_sync = deepcopy(document)
    lip_sync_sequence = lip_sync['characters'][0]['expressions'][0]['sequence']
    lip_sync_sequence['playbackMode'] = 'lipSync'
    lip_sync_sequence['frames'].append({'id': 'idle-frame-2', 'assetId': 'portrait-2'})
    parsed_lip_sync = GalgameStoryProject.model_validate(lip_sync)
    assert parsed_lip_sync.characters[0].expressions[0].sequence.playback_mode == 'lipSync'
    incomplete_lip_sync = deepcopy(document)
    incomplete_lip_sync['characters'][0]['expressions'][0]['sequence']['playbackMode'] = 'lipSync'
    with pytest.raises(ValueError, match='闭口、半口和张口三帧'):
        GalgameStoryProject.model_validate(incomplete_lip_sync)
    wrong_role = deepcopy(document)
    wrong_role['assets'][1]['role'] = 'sceneLayer'
    with pytest.raises(ValueError, match='序列帧只能引用角色立绘素材'):
        GalgameStoryProject.model_validate(wrong_role)

def test_galgame_cgs_validate_variants_blocks_and_timeline_conflicts() -> None:
    legacy = GalgameStoryProject.model_validate(playable_story())
    assert legacy.cgs == []
    document = playable_story()
    document['assets'] = [{'id': 'cg-rain-asset', 'type': 'image', 'role': 'storyCg', 'fileId': 'file-cg', 'status': 'ready'}]
    document['cgs'] = [{'id': 'cg-rain', 'name': '雨中告白', 'description': '雨幕中的关键分镜', 'variants': [{'id': 'normal', 'label': '标准', 'assetId': 'cg-rain-asset'}], 'defaultVariantId': 'normal'}]
    fragment = document['chapters'][0]['fragments'][0]
    fragment['blocks'].insert(1, {'id': 'show-cg', 'type': 'showCg', 'cgId': 'cg-rain', 'variantId': None, 'fit': 'cover', 'transition': {'durationMs': 400, 'fade': True}})
    fragment['blocks'].insert(3, {'id': 'hide-cg', 'type': 'hideCg', 'transition': {'durationMs': 250, 'fade': True}})
    parsed = GalgameStoryProject.model_validate(document)
    assert parsed.cgs[0].default_variant_id == 'normal'
    show_cg = parsed.chapters[0].fragments[0].blocks[1]
    assert show_cg.type == 'showCg'
    assert show_cg.display_mode == 'fullscreen'
    assert show_cg.fit == 'cover'
    assert show_cg.overlay.x == 50
    assert show_cg.overlay.width == 60
    assert show_cg.overlay.placement == 'frontOfCharacters'
    assert show_cg.transition.duration_ms == 400
    overlay_document = deepcopy(document)
    overlay_block = overlay_document['chapters'][0]['fragments'][0]['blocks'][1]
    overlay_block['displayMode'] = 'overlay'
    overlay_block['overlay'] = {'x': 25, 'y': 40, 'width': 85, 'opacity': 0.65, 'placement': 'behindCharacters'}
    overlay = GalgameStoryProject.model_validate(overlay_document)
    overlay_cg = overlay.chapters[0].fragments[0].blocks[1]
    assert overlay_cg.type == 'showCg'
    assert overlay_cg.display_mode == 'overlay'
    assert overlay_cg.overlay.model_dump(by_alias=True) == {'x': 25.0, 'y': 40.0, 'width': 85.0, 'opacity': 0.65, 'placement': 'behindCharacters'}
    invalid_overlay = deepcopy(overlay_document)
    invalid_overlay['chapters'][0]['fragments'][0]['blocks'][1]['overlay']['width'] = 201
    with pytest.raises(ValueError, match='less than or equal to 200'):
        GalgameStoryProject.model_validate(invalid_overlay)
    duplicate_cg = deepcopy(document)
    duplicate_cg['cgs'].append(deepcopy(duplicate_cg['cgs'][0]))
    with pytest.raises(ValueError, match='CG ID 不能重复'):
        GalgameStoryProject.model_validate(duplicate_cg)
    duplicate_variant = deepcopy(document)
    duplicate_variant['cgs'][0]['variants'].append(deepcopy(duplicate_variant['cgs'][0]['variants'][0]))
    with pytest.raises(ValueError, match='同一 CG 的差分 ID 不能重复'):
        GalgameStoryProject.model_validate(duplicate_variant)
    missing_default = deepcopy(document)
    missing_default['cgs'][0]['defaultVariantId'] = None
    with pytest.raises(ValueError, match='存在 CG 差分时必须指定默认差分'):
        GalgameStoryProject.model_validate(missing_default)
    wrong_role = deepcopy(document)
    wrong_role['assets'][0]['role'] = 'sceneBackground'
    with pytest.raises(ValueError, match='CG 差分只能引用剧情 CG 素材'):
        GalgameStoryProject.model_validate(wrong_role)
    missing_variant = deepcopy(document)
    missing_variant['chapters'][0]['fragments'][0]['blocks'][1]['variantId'] = 'missing'
    with pytest.raises(ValueError, match='有效的 CG 差分'):
        GalgameStoryProject.model_validate(missing_variant)
    cross_cg_variant = deepcopy(document)
    cross_cg_variant['cgs'].append({'id': 'cg-other', 'name': '另一张 CG', 'variants': [{'id': 'other', 'label': '另一差分', 'assetId': 'cg-rain-asset'}], 'defaultVariantId': 'other'})
    cross_cg_variant['chapters'][0]['fragments'][0]['blocks'][1]['variantId'] = 'other'
    with pytest.raises(ValueError, match='有效的 CG 差分'):
        GalgameStoryProject.model_validate(cross_cg_variant)
    conflict = deepcopy(document)
    conflict_fragment = conflict['chapters'][0]['fragments'][0]
    conflict_fragment['timeline'] = {'durationMs': 3000}
    conflict_fragment['blocks'][1]['atMs'] = 1000
    conflict_fragment['blocks'][3]['atMs'] = 1000
    dialogue = conflict_fragment['blocks'][2]
    dialogue['startMs'] = 1000
    dialogue['endMs'] = 2000
    with pytest.raises(ValueError, match='同一时刻只能有一个 CG 事件'):
        GalgameStoryProject.model_validate(conflict)
