"""Replay Polarion revisions (e.g. baselines) as git commits and tags."""

from __future__ import annotations

import re
import subprocess
import tempfile
from pathlib import Path


def _git(repo: Path, *args: str) -> str:
    result = subprocess.run(["git", "-C", str(repo), *args], capture_output=True, text=True)
    if result.returncode:
        raise ValueError(f"git {args[0]} failed: {result.stderr.strip() or result.stdout.strip()}")
    return result.stdout


def parse_revisions(values: list[str]) -> list[tuple[str, str]]:
    revisions = []
    for value in values:
        revision, _, tag = value.partition("=")
        if not re.fullmatch(r"\d+", revision):
            raise ValueError(f"not a revision number: {revision!r}")
        revisions.append((revision, tag))
    return sorted(revisions, key=lambda r: int(r[0]))


def export_history(values, repo: Path, out: Path, build, log) -> None:
    """``build(revision, dump_dir, out_dir)`` exports one state and returns its details."""
    revisions = parse_revisions(values)
    if out.is_absolute() or ".." in out.parts or out in (Path("."), Path("")):
        raise ValueError("--out must be a sub directory of --repo")
    repo.mkdir(parents=True, exist_ok=True)
    if not (repo / ".git").exists():
        _git(repo, "init", "-q")
    if _git(repo, "status", "--porcelain", "--", str(out)).strip():
        raise ValueError(f"{repo / out} has uncommitted changes")
    for _, tag in revisions:  # fail before the first commit, not halfway
        if tag:
            _git(repo, "check-ref-format", f"refs/tags/{tag}")
            if _git(repo, "tag", "--list", tag).strip():
                raise ValueError(f"tag {tag} already exists")

    for revision, tag in revisions:
        log(f"revision {revision}")
        with tempfile.TemporaryDirectory() as dump:
            info = build(revision, Path(dump), repo / out)
        _git(repo, "add", "-A", "--", str(out))
        if _git(repo, "status", "--porcelain", "--", str(out)).strip():
            message = (info.get("message") or "").strip() or f"Polarion revision {revision}"
            args = ["commit", "-q", "-m", f"{message}\n\nPolarion-Revision: {revision}"]
            if info.get("author"):
                name = re.sub(r"[<>\n]", " ", info["author"]).strip() or "unknown"
                args.append(f"--author={name} <{re.sub(r'[^\w.-]+', '.', name)}@polarion.invalid>")
            if info.get("created"):
                args.append(f"--date={info['created']}")
            _git(repo, *args, "--", str(out))
        else:
            log(f"revision {revision}: no visible change")
        if tag:
            _git(repo, "tag", tag)
