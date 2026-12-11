"""Export synthetic route diagnostics from provider-owned pure functions only."""
from __future__ import annotations

import ast
from collections import deque
import copy
import hashlib
import importlib
import importlib.util
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def main():
    spec = importlib.util.spec_from_file_location("galgame_schema_export", ROOT / "scripts/export-go-document-contract.py")
    maintenance = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(maintenance)
    modules = [importlib.import_module("fpl_galgame.business.schemas." + name) for name in ("story", "base", "blocks", "reports")]
    namespace = {"deque": deque, "STORY_TERMINATOR_TYPES": frozenset({"endChapter", "returnToEntry"})}
    for module in modules:
        namespace.update({name: getattr(module, name) for name in dir(module) if name.startswith("GalgameStory")})
    source = ROOT / "maintenance/reference-python/python/fpl_galgame/business/story/route_report.py"
    raw = source.read_bytes()
    tree = ast.parse(raw)
    exec(compile(ast.Module(body=[node for node in tree.body if isinstance(node, ast.FunctionDef)], type_ignores=[]), str(source), "exec"), namespace)
    corpus = json.loads((ROOT / "internal/document/testdata/python-documents.json").read_text())
    samples = [(item["name"], item["expected"]) for item in corpus["cases"] if not item.get("error", False)]
    base = copy.deepcopy(samples[0][1])
    base["characters"], base["assets"] = [], []
    for name, blocks, extra in (
        ("trapped-self-call", [{"id": "call", "type": "callFragment", "targetFragmentId": "main"}], []),
        ("escapable-self-call", [{"id": "call", "type": "callFragment", "targetFragmentId": "main"}, {"id": "last", "type": "narration", "text": "Stop"}], []),
        ("dead-blocks", [{"id": "stop", "type": "endChapter"}, {"id": "dead", "type": "narration", "text": "Dead"}], []),
        ("unreachable-fragment", [], [{"id": "unreachable", "title": "Detached", "blocks": []}]),
        ("return-without-final-stop", [{"id": "return", "type": "returnToEntry"}], []),
        ("mutual-recursion", [{"id": "call", "type": "callFragment", "targetFragmentId": "other"}], [{"id": "other", "title": "Other", "blocks": [{"id": "back", "type": "callFragment", "targetFragmentId": "main"}]}]),
    ):
        doc = copy.deepcopy(base)
        doc["chapters"] = [{"id": "chapter-1", "title": "Generated chapter", "order": 1, "entryFragmentId": "main", "fragments": [{"id": "main", "title": "Main", "blocks": blocks}, *extra]}]
        doc["entryChapterId"] = "chapter-1"
        samples.append((name, doc))
    cases = []
    model = namespace["GalgameStoryProject"]
    for name, value in samples:
        doc = model.model_validate(value)
        report = namespace["build_route_report"]("generated-project", 43, doc)
        cases.append({"name": name, "document": doc.model_dump(mode="json", by_alias=True), "expected": report.model_dump(mode="json")})
    target = ROOT / "internal/document/testdata/python-reports.json"
    target.write_text(json.dumps({"source_sha256": hashlib.sha256(raw).hexdigest(), "cases": cases}, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({"cases": len(cases), "ready": sum(case["expected"]["ready"] for case in cases), "business_rows": 0, "backend_imports": 0}))


if __name__ == "__main__":
    main()
