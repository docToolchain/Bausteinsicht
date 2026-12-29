"""Command line interface: fetch, convert, export."""

from __future__ import annotations

import argparse
import os
import sys
from pathlib import Path

from .client import PolarionClient, PolarionError
from .fetch import Fetcher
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

    fetch = commands.add_parser("fetch", parents=[source], help="download from Polarion into a dump directory")
    fetch.add_argument("--dump", type=Path, default=Path("polarion-dump"))
    convert = commands.add_parser("convert", help="convert a dump into AsciiDoc (offline)")
    convert.add_argument("--dump", type=Path, default=Path("polarion-dump"))
    convert.add_argument("--out", type=Path, default=Path("docs"))
    export = commands.add_parser("export", parents=[source], help="fetch and convert")
    export.add_argument("--dump", type=Path, default=Path("polarion-dump"))
    export.add_argument("--out", type=Path, default=Path("docs"))
    return parser


def _fetch(args) -> None:
    token = os.environ.get("POLARION_TOKEN")
    if not args.url or not token:
        raise PolarionError("set --url (or POLARION_URL) and the environment variable POLARION_TOKEN")
    if not (args.document or args.space or args.all_documents or args.query):
        raise PolarionError("select content: --document, --space, --all-documents or --query")
    log = lambda message: print(message, file=sys.stderr)
    fetcher = Fetcher(PolarionClient(args.url, token), args.dump, args.project, log)
    documents = []
    for value in args.document:
        space, separator, name = value.partition("/")
        if not separator:
            space, name = "_default", value
        documents.append((space, name))
    if args.space or args.all_documents:
        documents += fetcher.list_documents(None if args.all_documents else args.space)
    for space, name in dict.fromkeys(documents):
        fetcher.fetch_document(space, name)
    for query in args.query:
        fetcher.fetch_query(query)
    fetcher.fetch_details()
    path = fetcher.save()
    log(f"saved {path}: {len(fetcher.documents)} documents, {len(fetcher.workitems)} work items")


def main(argv: list[str] | None = None) -> int:
    args = _parser().parse_args(argv)
    try:
        if args.command in ("fetch", "export"):
            _fetch(args)
        if args.command in ("convert", "export"):
            renderer = Renderer(args.dump, args.out)
            written = renderer.render()
            for warning in renderer.warnings:
                print(f"warning: {warning}", file=sys.stderr)
            print(f"wrote {len(written)} files to {args.out} ({len(renderer.warnings)} warnings)", file=sys.stderr)
    except (PolarionError, OSError, ValueError) as err:
        print(f"error: {err}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
