from __future__ import annotations
import random
FULL_DURATION_MS = 1780344
SAMPLE_DURATION_MS = 180000
Q_OPENING_EXPORT = ('boundary-full-cast-and-q-opening', 0, 30000)
EXPORTS = (('user-clip-suzuha-lab-entrance', 648000, 670000), ('cg-kagari-hououin-imitation', 588000, 620000), ('cg-mother-identity-stop', 786000, 802000), ('cg-cleaning-sergeant', 1232000, 1243000), ('cg-group-rebukes-kagari', 1453000, 1464000), ('cg-kagari-remembers-mother', 1561000, 1572000), ('cg-harem-chaos-finale', 1760000, 1780344))
BOUNDARY_EXPORTS = (('boundary-phone-ui', 65000, 82000), ('boundary-okabe-rap', 233000, 250000), ('boundary-rooftop-transition', 360000, 401000), ('boundary-return-lab', 438000, 465000), ('boundary-imitation-lab', 588000, 620000), ('boundary-suzuha-lab-entrance', 648000, 670000), ('boundary-late-rooftop-switch', 1598000, 1640000), ('boundary-time-machine-leap', 1650000, 1685000), ('boundary-final-rooftop-cg', 1758000, 1780344))
PREVIEW_REGRESSION_EXPORTS = (('diagnostic-two-actors-47s-52s', 47000, 52000), ('diagnostic-phone-dialogue-65s-82s', 65000, 82000), ('diagnostic-long-subtitle-168s-173s', 168000, 173000), ('diagnostic-cg-entry-338s-347s', 338000, 347000), ('diagnostic-no-duplicate-1518s-1527s', 1518000, 1527000), ('diagnostic-finale-cg-1761s-1780s', 1761000, 1780344))
LATEST_REVISION_EXPORTS = (('diagnostic-kurisu-shy-118s-126s', 118000, 126000), ('diagnostic-pair-shy-219s-233s', 219000, 233000), ('diagnostic-explanation-card-680s-694s', 680000, 694000), ('diagnostic-finale-moeka-v9', 1761000, 1780344))
LATEST_FIX_EXPORTS = (('diagnostic-overlap-fix-1518s-1527s', 1518000, 1527000), ('diagnostic-ending-thanks-1768s-1780s', 1768000, 1780344))
EXPRESSION_SYNC_EXPORTS = (('diagnostic-expression-sync-151s-161s', 151000, 161000), ('diagnostic-mother-identity-v4-786s-802s', 786000, 802000), ('diagnostic-luka-speaker-1649s-1656s', 1649000, 1656000))
SPEAKER_FIX_EXPORTS = (('diagnostic-luka-speaker-fix-526s-539s', 526000, 539000),)
SCENE_TIME_EXPORTS = (('scene-main-day-switch-145s-160s', 145000, 160000), ('scene-day-to-evening-964s-980s', 964000, 980000), ('scene-evening-main-1182s-1198s', 1182000, 1198000), ('scene-evening-to-night-1294s-1310s', 1294000, 1310000))
PORTRAIT_REVIEW_EXPORTS = (('portrait-faris-private-38s-43s', 38000, 43000), ('portrait-kurisu-mayuri-shy-219s-233s', 219000, 233000), ('portrait-luka-private-283s-291s', 283000, 291000), ('portrait-moeka-299s-309s', 299000, 309000), ('portrait-suzuha-kagari-1353s-1362s', 1353000, 1362000), ('portrait-maho-suzuha-1596s-1612s', 1596000, 1612000))
FINAL_CG_REVIEW_EXPORTS = (('final-cg-01-cleaning-night', 1312000, 1322000), ('final-cg-02-rooftop-finale', 1760000, 1780344), ('final-cg-03-kagari-imitation', 590000, 620000), ('final-cg-04-suzuha-entrance', 656000, 671000), ('final-cg-05-kagari-remembers', 1559000, 1573000), ('final-cg-06-storytime', 1094000, 1107000), ('final-cg-07-cleaning-evening', 1231000, 1244000), ('final-cg-08-kagari-rejects', 1440000, 1452000), ('final-cg-09-suzuha-maho', 1606000, 1614000), ('final-cg-10-time-machine', 1664000, 1680000), ('final-cg-11a-lab-reaction', 834000, 842000))

def random_sample(rng: random.Random | None=None) -> tuple[str, int, int]:
    source = rng or random.SystemRandom()
    latest_start = FULL_DURATION_MS - SAMPLE_DURATION_MS
    start_ms = source.randrange(0, latest_start + 1) // 1000 * 1000
    end_ms = start_ms + SAMPLE_DURATION_MS
    return (f'random-3m-{start_ms:07d}-{end_ms:07d}', start_ms, end_ms)

def requested_exports(only: str | None, rng: random.Random | None=None) -> list[tuple[str, int, int] | None]:
    if only == 'user-clip':
        return [EXPORTS[0]]
    if only == 'cg-clips':
        return [*EXPORTS[1:]]
    if only == 'boundary-clips':
        return [*BOUNDARY_EXPORTS]
    if only == 'q-opening':
        return [Q_OPENING_EXPORT]
    if only == 'preview-regression':
        return [*PREVIEW_REGRESSION_EXPORTS]
    if only == 'latest-review':
        return [*LATEST_REVISION_EXPORTS]
    if only == 'latest-fixes':
        return [*LATEST_FIX_EXPORTS]
    if only == 'expression-sync':
        return [*EXPRESSION_SYNC_EXPORTS]
    if only == 'speaker-fix':
        return [*SPEAKER_FIX_EXPORTS]
    if only == 'scene-time':
        return [*SCENE_TIME_EXPORTS]
    if only == 'portrait-review':
        return [*PORTRAIT_REVIEW_EXPORTS]
    if only == 'final-cgs':
        return [*FINAL_CG_REVIEW_EXPORTS]
    if only == 'full':
        return [None]
    return [random_sample(rng)]
