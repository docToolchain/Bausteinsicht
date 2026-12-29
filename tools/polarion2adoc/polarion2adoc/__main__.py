"""Command line interface: fetch, convert, export, history."""

from __future__ import annotations

import argparse
import os
import sys
from pathlib import Path

from .client import PolarionClient, PolarionError
from .extras import FEATURES, load_macros
from .fetch import Fetcher
from .history import export_history
from .render import Renderer


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(prog="polarion2adoc", description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)

    source = argparse.ArgumentParser(add_help=False)
    source.add_argument("--url", default=os.environ.get("POLARION_URL"), help="server URL (env POLARION_URL)")
    source.add_argument("--project", required=True, help="Polarion project ID")
    source.add_argument("--document", action="append", default=[], metavar="SPACE/NAME", help="LiveDoc, repeatable")
    source.add_argument("--space", help="export all documents of this space")
    source.add_argument("--all-documents", action="store_true", help="export all documents of the project")
    source.add_argument("--query", action="append", default=[], help="Lucene work item query, repeatable")

    source.add_argument("--skip", default="", help=f"comma separated: {','.join(FEATURES)}")
    source.add_argument("--macros", type=Path, help="JSON rules that turn wiki macros into query tables")

    fetch = commands.add_parser("fetch", parents=[source], help="download from Polarion into a dump directory")
    fetch.add_argument("--dump", type=Path, default=Path("polarion-dump"))
    convert = commands.add_parser("convert", help="convert a dump into AsciiDoc (offline)")
    convert.add_argument("--dump", type=Path, default=Path("polarion-dump"))
    convert.add_argument("--out", type=Path, default=Path("docs"))
    export = commands.add_parser("export", parents=[source], help="fetch and convert")
    export.add_argument("--dump", type=Path, default=Path("polarion-dump"))
    export.add_argument("--out", type=Path, default=Path("docs"))
    for command in (fetch, export):
        command.add_argument("--revision", help="export the state at this revision (e.g. of a baseline)")
    history = commands.add_parser("history", parents=[source], help="one git commit per revision/baseline")
    history.add_argument("--revisions", nargs="+", required=True, metavar="REV[=TAG]")
    history.add_argument("--repo", type=Path, required=True, help="git repository (created if missing)")
    history.add_argument("--out", type=Path, default=Path("docs"), help="directory inside the repository")
    return parser


def _log(message: str) -> None:
    print(message, file=sys.stderr)


def _fetch(args, dump: Path, revision: str | None, allow_missing: bool = False) -> Fetcher:
    token = os.environ.get("POLARION_TOKEN")
    if not args.url or not token:
        raise PolarionError("set --url (or POLARION_URL) and the environment variable POLARION_TOKEN")
    if not (args.document or args.space or args.all_documents or args.query):
        raise PolarionError("select content: --document, --space, --all-documents or --query")
    skip = {s.strip() for s in args.skip.split(",") if s.strip()}
    if skip - set(FEATURES):
        raise PolarionError(f"unknown --skip value: {', '.join(sorted(skip - set(FEATURES)))}")
    fetcher = Fetcher(PolarionClient(args.url, token), dump, args.project, _log, revision=revision,
                      features=set(FEATURES) - skip, macros=load_macros(args.macros))
    documents = []
    for value in args.document:
        space, separator, name = value.partition("/")
        if not separator:
            space, name = "_default", value
        documents.append((space, name))
    if args.space or args.all_documents:
        documents += fetcher.list_documents(None if args.all_documents else args.space)
    for space, name in dict.fromkeys(documents):
        try:
            fetcher.fetch_document(space, name)
        except PolarionError as err:
            if not (allow_missing and err.status == 404):
                raise
            _log(f"warning: {space}/{name} does not exist at revision {revision}")
    for query in args.query:
        fetcher.fetch_query(query)
    fetcher.fetch_details()
    path = fetcher.save()
    _log(f"saved {path}: {len(fetcher.documents)} documents, {len(fetcher.workitems)} work items")
    return fetcher


def _convert(dump: Path, out: Path) -> None:
    renderer = Renderer(dump, out)
    written = renderer.render()
    for warning in renderer.warnings:
        _log(f"warning: {warning}")
    _log(f"wrote {len(written)} files to {out} ({len(renderer.warnings)} warnings)")


def main(argv: list[str] | None = None) -> int:
    args = _parser().parse_args(argv)
    try:
        if args.command == "history":
            def build(revision: str, dump: Path, out: Path):
                fetcher = _fetch(args, dump, revision, allow_missing=True)
                _convert(dump, out)
                return fetcher.extras.revision_info(revision)

            export_history(args.revisions, args.repo, args.out, build, _log)
        if args.command in ("fetch", "export"):
            _fetch(args, args.dump, args.revision)
        if args.command in ("convert", "export"):
            _convert(args.dump, args.out)
    except (PolarionError, OSError, ValueError) as err:
        print(f"error: {err}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
