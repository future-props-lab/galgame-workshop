from __future__ import annotations
from typing import Any
from copy import deepcopy
RUNAWAY_EXPRESSION_OVERRIDES = {'runaway-annotated-line-0138': 'ruk-clb-e002-f000'}

def emotion_by_interval(story_document: dict[str, Any]) -> dict[tuple[int, int], str]:
    characters = {character['id']: character for character in story_document['characters']}
    expression_labels = {(character['id'], expression['id']): expression.get('label') or expression['id'] for character in story_document['characters'] for expression in character.get('expressions', [])}
    result: dict[tuple[int, int], str] = {}
    for chapter in story_document.get('chapters', []):
        for fragment in chapter.get('fragments', []):
            for block in fragment.get('blocks', []):
                if block.get('type') != 'dialogue' or not block.get('expressionId'):
                    continue
                character_id = block.get('characterId')
                if character_id not in characters:
                    continue
                label = expression_labels.get((character_id, block['expressionId']))
                if label:
                    result[block['startMs'], block['endMs']] = label
    return result

def build_synced_document(current: dict[str, Any], story_document: dict[str, Any], *, segment_ordinals: set[int] | None=None) -> tuple[dict[str, Any], dict[str, int]]:
    speakers = deepcopy(current['speakers'])
    emotions = emotion_by_interval(story_document)
    segments = deepcopy(current['segments'])
    emotion_count = 0
    changed_count = 0
    for ordinal, segment in enumerate(segments, start=1):
        if segment_ordinals is not None and ordinal not in segment_ordinals:
            if segment.get('emotion'):
                emotion_count += 1
            continue
        emotion = emotions.get((segment['start_ms'], segment['end_ms']))
        if segment.get('emotion') != emotion:
            changed_count += 1
        segment['emotion'] = emotion
        if emotion:
            emotion_count += 1
    return ({'schema_version': '1.0', 'speakers': speakers, 'segments': segments}, {'emotionChangedCount': changed_count, 'emotionTaggedCount': emotion_count, 'speakerPreservedCount': len(segments)})

def story_character_map(story_document: dict[str, Any], audio_document: dict[str, Any]) -> dict[str, str]:
    characters_by_name: dict[str, list[str]] = {}
    for character in story_document.get('characters', []):
        characters_by_name.setdefault(character['name'], []).append(character['id'])
    aliases = {'菲莉丝·喵喵': ('菲莉丝·喵喵', '菲莉丝'), '幼年篝': ('幼年篝', '冈部篝')}
    mapping: dict[str, str] = {}
    for speaker in audio_document.get('speakers', []):
        names = aliases.get(speaker['name'], (speaker['name'],))
        candidates = [character_id for name in names for character_id in characters_by_name.get(name, [])]
        if len(candidates) != 1:
            raise RuntimeError(f"广播说话人 {speaker['name']} 应唯一对应 Galgame 角色，实际为 {len(candidates)} 个")
        mapping[speaker['id']] = candidates[0]
    return mapping

def sync_story_speakers(story_document: dict[str, Any], audio_document: dict[str, Any], *, expression_overrides: dict[str, str] | None=None) -> tuple[dict[str, Any], dict[str, Any]]:
    document = deepcopy(story_document)
    managed_expression_overrides = RUNAWAY_EXPRESSION_OVERRIDES if expression_overrides is None else expression_overrides
    dialogues: dict[tuple[int, int], dict[str, Any]] = {}
    blocks_by_id: dict[str, dict[str, Any]] = {}
    for chapter in document.get('chapters', []):
        for fragment in chapter.get('fragments', []):
            for block in fragment.get('blocks', []):
                if block.get('id'):
                    blocks_by_id[block['id']] = block
                if block.get('type') != 'dialogue':
                    continue
                interval = (block['startMs'], block['endMs'])
                if interval in dialogues:
                    raise RuntimeError(f'Galgame 对白时间区间重复：{interval}')
                dialogues[interval] = block
    character_map = story_character_map(document, audio_document)
    characters = {character['id']: character for character in document['characters']}
    assets_by_id = {asset['id']: asset for asset in document.get('assets', [])}
    changes: list[dict[str, Any]] = []
    expression_changes: list[dict[str, Any]] = []
    asset_label_changes: list[dict[str, Any]] = []
    stage_changes: list[dict[str, Any]] = []
    for index, segment in enumerate(audio_document.get('segments', [])):
        interval = (segment['start_ms'], segment['end_ms'])
        dialogue = dialogues.get(interval)
        if dialogue is None:
            raise RuntimeError(f'广播片段无法按时间对齐 Galgame：{interval}')
        character_id = character_map[segment['speaker_id']]
        speaker_ids = [character_map[speaker_id] for speaker_id in segment['speaker_ids']]
        previous_character_id = dialogue.get('characterId')
        previous_expression_id = dialogue.get('expressionId')
        expression_id = managed_expression_overrides.get(dialogue['id'], previous_expression_id)
        if expression_id and expression_id not in {expression['id'] for expression in characters[character_id].get('expressions', [])}:
            raise RuntimeError(f"片段 {index + 1} 切换为 {characters[character_id]['name']} 后，表情 {expression_id} 不属于该角色")
        before = (previous_character_id, tuple(dialogue.get('speakerIds') or []))
        after = (character_id, tuple(speaker_ids))
        if before != after:
            changes.append({'segment': index + 1, 'blockId': dialogue['id'], 'startMs': segment['start_ms'], 'beforeCharacterId': before[0], 'afterCharacterId': after[0]})
            dialogue['characterId'] = character_id
            dialogue['speakerIds'] = speaker_ids
        if previous_expression_id != expression_id:
            expression_changes.append({'segment': index + 1, 'blockId': dialogue['id'], 'beforeExpressionId': previous_expression_id, 'afterExpressionId': expression_id})
            dialogue['expressionId'] = expression_id
        voice_asset = assets_by_id.get(str(dialogue.get('voiceAssetId') or ''))
        try:
            dialogue_ordinal = int(dialogue['id'].rsplit('-', 1)[1])
        except (TypeError, ValueError):
            dialogue_ordinal = index + 1
        expected_asset_label = f"{characters[character_id]['name']} · 标注 {dialogue_ordinal:04d}"
        if voice_asset is not None and (before != after or dialogue['id'] in managed_expression_overrides) and (voice_asset.get('label') != expected_asset_label):
            asset_label_changes.append({'segment': index + 1, 'assetId': voice_asset['id'], 'before': voice_asset.get('label'), 'after': expected_asset_label})
            voice_asset['label'] = expected_asset_label
        current_cast = blocks_by_id.get(f'perf-cast-{index}')
        members = current_cast.get('members', []) if current_cast else []
        managed_change = before != after or previous_expression_id != expression_id or dialogue['id'] in managed_expression_overrides
        if not managed_change or not members:
            continue
        current_member = members[0]
        if current_member.get('characterId') != character_id or current_member.get('expressionId') != expression_id:
            stage_changes.append({'segment': index + 1, 'blockId': current_cast['id'], 'memberIndex': 0, 'beforeCharacterId': current_member.get('characterId'), 'afterCharacterId': character_id, 'beforeExpressionId': current_member.get('expressionId'), 'afterExpressionId': expression_id})
            current_member['characterId'] = character_id
            current_member['expressionId'] = expression_id
        next_cast = blocks_by_id.get(f'perf-cast-{index + 1}')
        for member_index, member in enumerate(next_cast.get('members', []) if next_cast else []):
            if member.get('characterId') not in {previous_character_id, character_id}:
                continue
            if member.get('characterId') != character_id or member.get('expressionId') != expression_id:
                stage_changes.append({'segment': index + 2, 'blockId': next_cast['id'], 'memberIndex': member_index, 'beforeCharacterId': member.get('characterId'), 'afterCharacterId': character_id, 'beforeExpressionId': member.get('expressionId'), 'afterExpressionId': expression_id})
                member['characterId'] = character_id
                member['expressionId'] = expression_id
    return (document, {'speakerChangedCount': len(changes), 'speakerChanges': changes, 'expressionChangedCount': len(expression_changes), 'expressionChanges': expression_changes, 'assetLabelChangedCount': len(asset_label_changes), 'assetLabelChanges': asset_label_changes, 'stageCastChangedCount': len(stage_changes), 'stageCastChanges': stage_changes})
