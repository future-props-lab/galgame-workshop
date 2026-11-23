from __future__ import annotations
from typing import Any
from collections import defaultdict

def _ground_transform(transform: dict[str, Any] | None) -> tuple[dict[str, Any], bool]:
    grounded = dict(transform or {})
    changed = grounded.get('y') != 100.0 or grounded.get('anchor') != 'bottomCenter'
    grounded['y'] = 100.0
    grounded['anchor'] = 'bottomCenter'
    return (grounded, changed)

def _ground_stage_settings(settings: dict[str, Any], stats: dict[str, int]) -> None:
    if settings.get('anchor') != 'bottomCenter':
        settings['anchor'] = 'bottomCenter'
        stats['stageAnchors'] += 1
    for preset in settings.get('positionPresets') or []:
        if preset.get('y') != 100.0:
            preset['y'] = 100.0
            stats['positionPresets'] += 1

def ground_document(document: dict[str, Any]) -> dict[str, int]:
    stats = defaultdict(int)
    settings = document.setdefault('settings', {})
    _ground_stage_settings(settings.setdefault('characterStage', {}), stats)
    for override in (settings.get('characterStageOverrides') or {}).values():
        _ground_stage_settings(override, stats)
    for chapter in document.get('chapters') or []:
        for fragment in chapter.get('fragments') or []:
            for block in fragment.get('blocks') or []:
                block_type = block.get('type')
                if block_type == 'dialogue':
                    portrait = block.get('portrait')
                    if not isinstance(portrait, dict) or portrait.get('mode', 'stage') not in {'stage', 'soloLegacy'}:
                        continue
                    portrait['transform'], changed = _ground_transform(portrait.get('transform'))
                    stats['dialoguePortraits'] += int(changed)
                elif block_type == 'showCharacter':
                    block['transform'], changed = _ground_transform(block.get('transform'))
                    stats['showCharacterBlocks'] += int(changed)
                elif block_type == 'setStageCast':
                    for member in block.get('members') or []:
                        member['transform'], changed = _ground_transform(member.get('transform'))
                        stats['stageCastMembers'] += int(changed)
    return dict(stats)

def placement_audit(document: dict[str, Any]) -> dict[str, Any]:
    checked = 0
    violations: list[dict[str, Any]] = []

    def check(kind: str, owner_id: str, transform: dict[str, Any] | None, *, require_anchor: bool=True) -> None:
        nonlocal checked
        checked += 1
        value = transform or {}
        if value.get('y') == 100.0 and (not require_anchor or value.get('anchor') == 'bottomCenter'):
            return
        violations.append({'kind': kind, 'id': owner_id, 'y': value.get('y'), 'anchor': value.get('anchor')})
    settings = document.get('settings') or {}
    stage_settings = [('characterStage', settings.get('characterStage') or {}), *[(f'characterStageOverride:{character_id}', override) for character_id, override in (settings.get('characterStageOverrides') or {}).items()]]
    for setting_id, stage in stage_settings:
        check(setting_id, setting_id, {'y': 100.0, 'anchor': stage.get('anchor')})
        for preset in stage.get('positionPresets') or []:
            check('positionPreset', f"{setting_id}:{preset.get('id')}", preset, require_anchor=False)
    for chapter in document.get('chapters') or []:
        for fragment in chapter.get('fragments') or []:
            for block in fragment.get('blocks') or []:
                block_type = block.get('type')
                if block_type == 'dialogue':
                    portrait = block.get('portrait')
                    if isinstance(portrait, dict) and portrait.get('mode', 'stage') in {'stage', 'soloLegacy'}:
                        check('dialogue', str(block.get('id')), portrait.get('transform'))
                elif block_type == 'showCharacter':
                    check('showCharacter', str(block.get('id')), block.get('transform'))
                elif block_type == 'setStageCast':
                    for member in block.get('members') or []:
                        check('stageCastMember', f"{block.get('id')}:{member.get('characterId')}", member.get('transform'))
    return {'checked': checked, 'violationCount': len(violations), 'violations': violations}
