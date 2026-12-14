"""Commands for disposable offline workspaces. No host effects."""

def games(limit: int = 10) -> str:
    """List the longest played games in the selected Steam snapshot."""
    import json
    from pathlib import Path

    source = Path("connections/steam/library.json")
    if not source.is_file():
        return "Request the Steam snapshot in repo_exec first."
    data = json.loads(source.read_text(encoding="utf-8"))
    rows = [game for game in data["games"] if game["playtime_minutes"] is not None]
    rows.sort(key=lambda game: -game["playtime_minutes"])
    return json.dumps(rows[:max(0, min(limit, 50))], ensure_ascii=False)


def notes() -> str:
    """List Markdown files selected for this invocation."""
    from pathlib import Path

    return "\n".join(str(path) for path in sorted(Path("notes").glob("*.md")))
