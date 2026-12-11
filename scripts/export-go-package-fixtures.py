"""Synthetic reference-index, package and readiness oracles; no ORM or files."""
from __future__ import annotations

import ast
import copy
import hashlib
import importlib
import importlib.util
import json
from pathlib import Path
from types import SimpleNamespace

ROOT = Path(__file__).resolve().parents[1]


def main():
    spec = importlib.util.spec_from_file_location("galgame_schema_export", ROOT / "scripts/export-go-document-contract.py")
    maintenance = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(maintenance)
    namespace = {"ProjectAssetFile": SimpleNamespace, "GalgameAssetMetadata": SimpleNamespace}
    for name in ("story", "base", "blocks", "assets", "reports"):
        module = importlib.import_module("fpl_galgame.business.schemas." + name)
        namespace.update({key: getattr(module, key) for key in dir(module) if key.startswith("Galgame")})
    source = ROOT / "maintenance/reference-python/python/fpl_galgame/business/assets/asset_analysis.py"
    raw = source.read_bytes()
    tree = ast.parse(raw)
    cls = next(node for node in tree.body if isinstance(node, ast.ClassDef))
    cls.body = [node for node in cls.body if isinstance(node, ast.FunctionDef) and node.name in {"_story_references_by_file", "_package_manifest_from"}]
    exec(compile(ast.Module(body=[cls], type_ignores=[]), str(source), "exec"), namespace)
    support = ROOT / "maintenance/reference-python/python/fpl_galgame/business/assets/asset_support.py"
    namespace.update({"Path": Path, "CATEGORY_DIRECTORIES": {"other": "assets", "video": "video", "font": "fonts"}})
    helpers = [node for node in ast.parse(support.read_bytes()).body if isinstance(node, ast.FunctionDef) and node.name in {"_default_category", "_default_virtual_path"}]
    exec(compile(ast.Module(body=helpers, type_ignores=[]), str(support), "exec"), namespace)
    readiness = ROOT / "maintenance/reference-python/python/fpl_galgame/business/story/readiness_values.py"
    helpers = [node for node in ast.parse(readiness.read_bytes()).body if isinstance(node, ast.FunctionDef)]
    exec(compile(ast.Module(body=helpers, type_ignores=[]), str(readiness), "exec"), namespace)
    worker = namespace["GalgameAssetAnalysisMixin"]()
    worker._file_exists = lambda row: row.exists
    corpus = json.loads((ROOT / "internal/document/testdata/python-reports.json").read_text())
    samples = [(row["name"], row["document"], row["expected"], "normal") for row in corpus["cases"]]
    rich = next(row for row in corpus["cases"] if row["document"]["assets"])
    timeline = next(row for row in corpus["cases"] if row["name"] == "timeline-valid")
    for mode in ("exclude", "missing-file", "missing-record", "duplicate-path", "unicode-path", "no-metadata", "unknown-duration", "within-duration-tolerance"):
        selected = timeline if mode in {"unknown-duration", "within-duration-tolerance"} else rich
        samples.append((mode, selected["document"], selected["expected"], mode))
    cases = []
    for name, value, report, mode in samples:
        doc = namespace["GalgameStoryProject"].model_validate(copy.deepcopy(value))
        ids = list(dict.fromkeys(asset.file_id for asset in doc.assets))
        files = [{"id": identifier, "original_filename": "Synthetic.WAV", "display_name": "Synthetic " + str(index), "media_kind": "audio", "byte_size": 31 + index, "exists": True, "metadata": {"packaging_policy": "auto", "virtual_path": f"voice/{index}.wav", "duration_ms": 5000}} for index, identifier in enumerate(ids)]
        files.append({"id": "forced", "original_filename": "Forced.PNG", "display_name": "Forced", "media_kind": "image", "byte_size": 47, "exists": True, "metadata": {"packaging_policy": "include", "virtual_path": "assets/forced.png", "duration_ms": None}})
        if mode == "exclude": files[0]["metadata"]["packaging_policy"] = "exclude"
        if mode == "missing-file": files[0]["exists"] = False
        if mode == "missing-record": files.pop(0)
        if mode == "duplicate-path": files[0]["metadata"]["virtual_path"] = "ASSETS/FORCED.PNG"; files[0]["metadata"]["packaging_policy"] = "include"
        if mode == "unicode-path": files[0]["metadata"].update(virtual_path="assets/Straße.PNG", packaging_policy="include"); files[-1]["metadata"]["virtual_path"] = "ASSETS/STRASSE.PNG"
        if mode == "no-metadata": files[0]["metadata"] = None
        if mode == "unknown-duration":
            for file in files: file["metadata"]["duration_ms"] = None
        if mode == "within-duration-tolerance":
            durations = {fragment.timeline.master_audio.asset_id: fragment.timeline.duration_ms + 1 for chapter in doc.chapters for fragment in chapter.fragments if fragment.timeline and fragment.timeline.master_audio}
            by_id = {asset.file_id: durations.get(asset.id) for asset in doc.assets}
            for file in files: file["metadata"]["duration_ms"] = by_id.get(file["id"])
        rows = []
        for file in files:
            data = {key: item for key, item in file.items() if key != "metadata"}
            metadata = SimpleNamespace(**file["metadata"]) if file["metadata"] else None
            rows.append((SimpleNamespace(**data), metadata))
        refs = worker._story_references_by_file(doc)
        manifest = worker._package_manifest_from(doc, rows, refs)
        complete = namespace["complete_readiness"](namespace["GalgameStoryRouteReportOut"].model_validate(report), doc, missing_ids={row.id for row, _ in rows if not row.exists}, durations={row.id: meta.duration_ms for row, meta in rows if meta}, manifest=manifest)
        cases.append({"name": name, "document": doc.model_dump(mode="json", by_alias=True), "files": files, "references": refs, "manifest": manifest.model_dump(mode="json", by_alias=True), "route_report": report, "readiness": complete.model_dump(mode="json")})
    target = ROOT / "internal/packaging/testdata/python-packages.json"
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_text(json.dumps({"source_sha256": hashlib.sha256(raw).hexdigest(), "cases": cases}, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({"cases": len(cases), "business_rows": 0, "backend_imports": 0}))


if __name__ == "__main__":
    main()
