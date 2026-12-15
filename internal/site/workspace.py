"""Inspect this call's disposable offline workspace. No host effects."""

import json
from pathlib import Path


def status() -> str:
    """Show this call's inputs and how to return results."""
    state = {
        "index": Path("index.json").is_file(),
        "markdown": len(list(Path("notes").glob("*.md"))),
        "image": Path("input/image").is_file(),
        "steam": Path("connections/steam/library.json").is_file(),
        "offline": True,
        "output": "Use repo_exec artifact for one inline file or save.file for a private note. Scratch files expire on exit.",
    }
    return json.dumps(state)


def notes(limit: int = 10, offset: int = 0) -> str:
    """List selected Markdown files and discover note IDs in the optional index."""
    files = sorted(str(path) for path in Path("notes").glob("*.md"))
    result = {"loaded": files}
    index = Path("index.json")
    if index.is_file():
        page = json.loads(index.read_text(encoding="utf-8"))
        start = max(0, offset)
        # Leave space within the toolbox output bound for Unicode titles.
        rows = page["notes"][start:start + max(0, min(limit, 10))]
        result["notes"] = [
            {key: row[key] for key in ("id", "title", "revision", "images")}
            for row in rows
        ]
        result["offset"] = page["offset"]
        result["total"] = page["total"]
    else:
        result["hint"] = "For a directory request note_index=true in repo_exec."
    return json.dumps(result, ensure_ascii=False)


def games(limit: int = 10) -> str:
    """List the longest played games in the selected Steam snapshot."""
    source = Path("connections/steam/library.json")
    if not source.is_file():
        return "Request the Steam snapshot in repo_exec first."
    data = json.loads(source.read_text(encoding="utf-8"))
    rows = [game for game in data["games"] if game["playtime_minutes"] is not None]
    rows.sort(key=lambda game: -game["playtime_minutes"])
    return json.dumps(rows[:max(0, min(limit, 50))], ensure_ascii=False)
