#!/usr/bin/env python3
"""Build the machine search index (index.json + per-domain INDEX.json) for .tnt/manual.

Markdown pages stay human-readable; JSON stores only metadata so the Manual tool
can search cheaply without reading every page. Run after adding or editing pages:

    python3 scripts/build-manual-index.py
"""
from __future__ import annotations

import json
import re
import sys
from pathlib import Path

try:
    import yaml
except ImportError as exc:  # pragma: no cover
    raise SystemExit("PyYAML is required: python3 -m pip install pyyaml") from exc


def parse_page(path: Path, root: Path) -> dict:
    text = path.read_text(encoding="utf-8", errors="replace")
    meta: dict = {}
    body = text
    if text.startswith("---\n") or text.startswith("---\r\n"):
        normalized = text.replace("\r\n", "\n")
        end = normalized.find("\n---", 4)
        if end >= 0:
            raw = normalized[4:end]
            body = normalized[end + 4:].lstrip("\n")
            try:
                parsed = yaml.safe_load(raw) or {}
                if isinstance(parsed, dict):
                    meta = parsed
            except yaml.YAMLError:
                meta = {}
    rel = path.relative_to(root).as_posix()
    domain = str(meta.get("domain") or "").strip()
    if not domain and "/" in rel:
        domain = rel.split("/", 1)[0]
    title = str(meta.get("title") or "").strip()
    if not title:
        for line in body.splitlines():
            stripped = line.strip()
            if stripped.startswith("# "):
                title = stripped[2:].strip()
                break
    if not title:
        title = path.stem
    tags = [str(x).strip() for x in (meta.get("tags") or []) if str(x).strip()]
    symptoms = [str(x).strip() for x in (meta.get("symptoms") or []) if str(x).strip()]
    risk = str(meta.get("risk") or "").strip()
    summary = extract_summary(body)
    keywords = extract_keywords(body, tags, symptoms)
    return {
        "path": rel,
        "domain": domain,
        "title": title,
        "tags": tags,
        "symptoms": symptoms,
        "risk": risk,
        "summary": summary,
        "keywords": keywords,
    }


def extract_summary(body: str) -> str:
    section = ""
    lines = body.splitlines()
    for i, line in enumerate(lines):
        if line.strip().lower() == "## when to use":
            for next_line in lines[i + 1:]:
                stripped = next_line.strip()
                if stripped.startswith("#"):
                    break
                if stripped and not stripped.startswith(">"):
                    section = stripped
                    break
            break
    if not section:
        for line in lines:
            stripped = line.strip()
            if stripped and not stripped.startswith("#") and not stripped.startswith("---"):
                section = stripped
                break
    section = re.sub(r"\s+", " ", section)
    return section[:240]


def extract_keywords(body: str, tags: list[str], symptoms: list[str]) -> list[str]:
    keywords: list[str] = []
    seen: set[str] = set()

    def add(value: str) -> None:
        value = re.sub(r"\s+", " ", value.strip())
        if value and value.lower() not in seen:
            seen.add(value.lower())
            keywords.append(value)

    for item in tags + symptoms:
        add(item)
    generic = {
        "when to use", "30-second triage", "stop the bleeding", "root cause and investigation",
        "solutions", "safe default", "alternatives and trade-offs", "verify the fix",
        "rollback and aftercare", "common mistakes", "official documentation", "related pages",
    }
    for line in body.splitlines():
        stripped = line.strip()
        if stripped.startswith("#"):
            heading = stripped.lstrip("#").strip()
            if heading.lower() not in generic:
                add(heading)
    return keywords[:30]


def build(root: Path) -> tuple[dict, dict[str, dict]]:
    domains: list[dict] = []
    domain_indexes: dict[str, dict] = {}
    all_pages: list[dict] = []
    for domain_dir in sorted(p for p in root.iterdir() if p.is_dir()):
        index_md = domain_dir / "INDEX.md"
        if not index_md.exists():
            continue
        pages = []
        for path in sorted(domain_dir.glob("*.md")):
            if path.name in {"INDEX.md", "_TEMPLATE.md"}:
                continue
            pages.append(parse_page(path, root))
        summary = ""
        for line in index_md.read_text(encoding="utf-8", errors="replace").splitlines():
            stripped = line.strip()
            if stripped and not stripped.startswith("#") and not stripped.startswith("|") and not stripped.startswith("-"):
                summary = re.sub(r"\s+", " ", stripped)[:200]
                break
        domains.append({"name": domain_dir.name, "index": f"{domain_dir.name}/INDEX.md", "summary": summary})
        domain_indexes[domain_dir.name] = {
            "version": 1,
            "domain": domain_dir.name,
            "pages": pages,
        }
        all_pages.extend(pages)
    all_pages.sort(key=lambda item: item["path"])
    return {"version": 1, "domains": domains, "pages": all_pages}, domain_indexes


def main() -> int:
    repo = Path(__file__).resolve().parent.parent
    root = Path(sys.argv[1]) if len(sys.argv) > 1 else repo / ".tnt" / "manual"
    if not root.is_dir():
        print(f"manual directory not found: {root}", file=sys.stderr)
        return 1
    root_index, domain_indexes = build(root)
    (root / "index.json").write_text(json.dumps(root_index, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    for name, payload in domain_indexes.items():
        (root / name / "INDEX.json").write_text(json.dumps(payload, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"indexed {len(root_index['pages'])} pages across {len(root_index['domains'])} domains in {root}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
