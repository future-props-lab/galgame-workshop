"""Export this provider's pure schema declarations; never a runtime bridge.

Run with the dedicated maintenance Python environment. No application, ORM,
service lifecycle, data directory or model engine is imported.
"""
from __future__ import annotations

import hashlib
import ast
import importlib
import json
from pathlib import Path
import sys
from types import ModuleType
from typing import get_args

from pydantic import BaseModel, Field, TypeAdapter
from pydantic_core import PydanticUndefined

ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / "maintenance/reference-python/python"
sys.path.insert(0, str(SOURCE))
# Avoid the aggregate schema facade; load only the declarations below and
# their pure schema dependencies.
package = ModuleType("fpl_galgame.business.schemas")
package.__path__ = [str(SOURCE / "fpl_galgame/business/schemas")]
sys.modules[package.__name__] = package


def main() -> None:
    selected = {
        "story": ("GalgameStoryProject", "GalgameStoryDocumentPutIn", "GalgameStoryDocumentOut"),
        "base": ("GalgameWorkshopProjectCreateIn", "GalgameWorkshopProjectPatchIn", "GalgameWorkshopProjectOut", "GalgameWorkshopProjectListOut", "GalgameProjectSnapshotImportOut"),
        "operations": ("GalgameOperationsIn",),
        "story_edits": ("GalgameStoryDialoguePatchIn", "GalgameStoryStageExpressionPatchIn", "GalgameStoryEditsPatchIn"),
        "reports": ("GalgameStoryRouteReportOut",),
        "maintenance": ("GalgameStorySnapshotOut", "GalgameStorySnapshotRestoreIn", "GalgamePortraitUpgradePreviewOut", "GalgamePortraitUpgradeApplyIn", "GalgameAssetOverviewOut"),
        "assets": ("GalgameAssetImportPreviewIn", "GalgameAssetImportPreviewOut", "GalgameProjectAssetOut", "GalgameProjectAssetListOut", "GalgameAssetBatchUploadOut", "GalgameProjectAssetPatchIn", "GalgameMissingAssetRepairIn"),
        "asr": ("GalgameTranscriptPatchIn", "GalgameVoiceMatchIn", "GalgameVoiceMatchOut", "GalgameAsrSettingsPatchIn", "GalgameAsrSettingsOut", "GalgameTranscriptionTaskListOut", "GalgameTranscriptionCreateIn"),
        "video_export": ("GalgameVideoExportPreviewIn", "GalgameVideoExportCreateIn", "GalgameVideoExportFrameIn", "GalgameVideoExportPreviewOut", "GalgameVideoExportTaskOut", "GalgameVideoExportTaskListOut"),
        "story_migrations": ("GalgameStoryMigrationRunIn", "GalgameStoryMigrationRunOut", "GalgameStoryMigrationStatusOut"),
        "annotation_import": ("GalgameAnnotationImportIn", "GalgameAnnotationImportPreviewOut", "GalgameAnnotationImportTaskOut"),
    }
    models: dict[str, type[BaseModel]] = {}

    def collect(annotation):
        if isinstance(annotation, type) and issubclass(annotation, BaseModel):
            previous = models.get(annotation.__name__)
            if previous is not None:
                if previous is not annotation:
                    raise ValueError("Ambiguous declaration name")
                return
            models[annotation.__name__] = annotation
            for field in annotation.model_fields.values():
                collect(field.annotation)
        else:
            for child in get_args(annotation):
                collect(child)

    for module, names in selected.items():
        declarations = importlib.import_module("fpl_galgame.business.schemas." + module)
        for name in names:
            collect(getattr(declarations, name))
    # The portable record's declaration lives beside ORM-using business code.
    # Extract that pure class without importing the business module.
    snapshot_source = SOURCE / "fpl_galgame/business/snapshot_values.py"
    snapshot_tree = ast.parse(snapshot_source.read_bytes())
    snapshot_tree.body = [node for node in snapshot_tree.body if isinstance(node, ast.ClassDef) and node.name == "SnapshotMediaMetadata"]
    snapshot = ModuleType("portable_snapshot_media_declaration")
    snapshot.__file__ = str(snapshot_source)
    snapshot.__dict__.update(BaseModel=BaseModel, Field=Field)
    sys.modules[snapshot.__name__] = snapshot
    exec(compile(snapshot_tree, str(snapshot_source), "exec"), snapshot.__dict__)
    collect(snapshot.SnapshotMediaMetadata)
    definitions = {}
    for name, model in sorted(models.items()):
        schema = model.model_json_schema(ref_template="#/$defs/{model}")
        definitions.update(schema.pop("$defs", {}))
        definitions[name] = schema
    defaults = 0
    for name, model in sorted(models.items()):
        schema = definitions[name]
        if model.model_config.get("extra", "ignore") == "ignore":
            schema["x-fpl-extra"] = "ignore"
        aliases = {}
        for key, field in model.model_fields.items():
            wire = field.alias or key
            if wire != key and model.model_config.get("validate_by_name", model.model_config.get("populate_by_name", False)):
                aliases[key] = wire
            if field.default is not PydanticUndefined or field.default_factory is not None:
                adapter = TypeAdapter(field.annotation)
                first = adapter.dump_python(field.get_default(call_default_factory=True), mode="json", by_alias=True)
                second = adapter.dump_python(field.get_default(call_default_factory=True), mode="json", by_alias=True)
                if json.dumps(first, sort_keys=True) != json.dumps(second, sort_keys=True):
                    raise ValueError(f"Native implementation required for dynamic default {name}.{key}")
                schema["properties"][wire]["default"] = first
                defaults += 1
            if field.exclude_if is not None:
                probes = (None, False, 0, "", [], {}, True, 1, "synthetic", [1], {"synthetic": 1})
                decisions = tuple(bool(field.exclude_if(value)) for value in probes)
                if decisions == (True, False, False, False, False, False, False, False, False, False, False):
                    schema["properties"][wire]["x-fpl-exclude-null"] = True
                elif decisions == (True, True, True, True, True, True, False, False, False, False, False):
                    schema["properties"][wire]["x-fpl-exclude-falsy"] = True
                else:
                    raise ValueError(f"Native implementation required for conditional serialization {name}.{key}")
        if aliases:
            schema["x-fpl-field-names"] = aliases
    sources = {}
    for module in tuple(sys.modules.values()):
        path = getattr(module, "__file__", None)
        if path:
            source = Path(path).resolve()
            if source.is_relative_to(SOURCE):
                sources[source.relative_to(SOURCE).as_posix()] = hashlib.sha256(source.read_bytes()).hexdigest()
    document = {
        "$schema": "https://json-schema.org/draft/2020-12/schema",
        "x-fpl-source": "python-baseline-2026-12-03; provider declarations only",
        "x-fpl-python-numeric-types": True,
        "x-fpl-source-sha256": dict(sorted(sources.items())),
        "$defs": definitions,
    }
    target = ROOT / "internal/contracts/schema.json"
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_text(json.dumps(document, ensure_ascii=False, indent=2) + "\n")
    base = importlib.import_module("fpl_galgame.business.schemas.base_core")
    validation = importlib.import_module("fpl_galgame.business.schemas.story_validation")
    rules = {"character_theme_palette": base.CHARACTER_THEME_PALETTE,
             "text_blocks": [get_args(model.model_fields["type"].annotation)[0] for model in validation.TEXT_BLOCKS],
             "point_blocks": [get_args(model.model_fields["type"].annotation)[0] for model in validation.POINT_BLOCKS]}
    (ROOT / "internal/document/rules.json").write_text(json.dumps(rules, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({"definitions": len(definitions), "static_defaults": defaults, "source_modules": len(sources), "business_rows": 0}))


if __name__ == "__main__":
    main()
