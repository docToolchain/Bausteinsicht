"""Fetch Polarion content into a local, converter-independent dump.

Layout of a dump directory::

    dump.json                 documents, work items, links
    attachments/<key>/<file>  binary attachments referenced by rich text
"""

from __future__ import annotations

import json
import re
from pathlib import Path

from .client import PolarionClient, PolarionError, quote
from .extras import FEATURES, Extras

IMAGE_REF = re.compile(r"""src\s*=\s*["'](?:workitemimg|attachment):([^"']+)["']""")


def safe_name(name: str) -> str:
    """Turn a server-provided name into a harmless single path component."""
    cleaned = re.sub(r"[^\w.\-]+", "_", name).lstrip(".")
    return cleaned[:150] or "unnamed"


def rich_text(value) -> str:
    """Return the HTML of a Polarion text field ({type, value}) or ''."""
    if not isinstance(value, dict):
        return ""
    text = value.get("value") or ""
    if value.get("type") == "text/plain":
        text = "<p>" + text.replace("&", "&amp;").replace("<", "&lt;").replace("\n", "<br/>") + "</p>"
    return text


class Fetcher:
    def __init__(self, client: PolarionClient, out: Path, project: str, log=print,
                 revision: str | None = None, features=FEATURES, macros=()):
        self.client = client
        self.out = out
        self.project = project
        self.log = log
        self.workitems: dict[str, dict] = {}
        self.documents: list[dict] = []
        self.attachments: dict[str, str] = {}  # "<owner>#<attachment id>" -> relative file
        self.at = {"revision": revision} if revision else {}
        self.features = frozenset(features)
        self.extras = Extras(self, macros)

    def list_documents(self, space: str | None) -> list[tuple[str, str]]:
        project = quote(self.project)
        path = f"/projects/{project}/spaces/{quote(space)}/documents" if space else f"/projects/{project}/documents"
        data, _ = self.client.get_all(path, **{"fields[documents]": "@basic"})
        found = []
        for item in data:
            parts = item["id"].split("/", 2)  # project/space/name
            if len(parts) == 3:
                found.append((parts[1], parts[2]))
        return found

    def fetch_document(self, space: str, name: str) -> None:
        self.log(f"document {space}/{name}")
        base = f"/projects/{quote(self.project)}/spaces/{quote(space)}/documents/{quote(name)}"
        attributes = self.client.get(base, **{"fields[documents]": "@all"}, **self.at)["data"].get("attributes", {})
        data, included = self.client.get_all(
            f"{base}/parts",
            **{"include": "workItem", "fields[document_parts]": "@all", "fields[workitems]": "@all"},
            **self.at,
        )
        for item in included:
            if item.get("type") == "workitems":
                self._add_workitem(item)

        parts = []
        for part in data:
            attrs = part.get("attributes", {})
            related = ((part.get("relationships") or {}).get("workItem") or {}).get("data") or {}
            parts.append(
                {
                    "type": attrs.get("type", ""),
                    "level": attrs.get("level"),
                    "content": attrs.get("content", ""),
                    "external": bool(attrs.get("external")),
                    "workItem": related.get("id"),
                    "wikiText": attrs.get("wikiText", ""),
                }
            )
        key = f"{self.project}/{space}/{name}"
        for part in parts:
            self._fetch_images(part["content"], f"{base}/attachments", key)
            if part["type"] == "wiki_block":
                self.extras.macro(part, key)
        document = {"key": key, "space": space, "name": name, "attributes": attributes, "parts": parts}
        self.extras.document(document, base)
        self.documents.append(document)

    def fetch_query(self, query: str) -> None:
        """Fetch work items by Lucene query, independent of any document."""
        data, _ = self.client.get_all(
            f"/projects/{quote(self.project)}/workitems", query=query, **{"fields[workitems]": "@all"},
            **self.at,
        )
        parts = []
        for item in data:
            self._add_workitem(item)
            parts.append({"type": "workitem", "level": None, "content": "", "external": False, "workItem": item["id"]})
        self.documents.append(
            {
                "key": f"{self.project}/_query/{len(self.documents) + 1}",
                "space": "_query",
                "name": f"query-{len(self.documents) + 1}",
                "attributes": {"title": f"Work items: {query}"},
                "parts": parts,
            }
        )

    def _add_workitem(self, item: dict) -> None:
        self.workitems.setdefault(item["id"], {"attributes": item.get("attributes", {}), "links": []})

    def fetch_details(self) -> None:
        """Fetch links and images of every collected work item."""
        total = len(self.workitems)
        for number, (full_id, item) in enumerate(sorted(self.workitems.items()), 1):
            project, _, short_id = full_id.partition("/")
            base = f"/projects/{quote(project)}/workitems/{quote(short_id)}"
            if number % 25 == 0 or number == total:
                self.log(f"work item details {number}/{total}")
            try:
                links, _ = self.client.get_all(
                    f"{base}/linkedworkitems", **{"fields[linkedworkitems]": "@all"}, **self.at
                )
            except PolarionError as err:
                self.log(f"warning: links of {full_id}: {err}")
                links = []
            for link in links:
                # id: project/workItem/role/targetProject/targetWorkItem
                segments = link.get("id", "").split("/")
                if len(segments) == 5:
                    item["links"].append({"role": segments[2], "target": f"{segments[3]}/{segments[4]}"})
            self.extras.workitem(full_id, item, base)
            for value in item["attributes"].values():
                self._fetch_images(rich_text(value), f"{base}/attachments", full_id)

    def _fetch_images(self, html: str, base: str, owner: str) -> None:
        for attachment_id in IMAGE_REF.findall(html or ""):
            ref = f"{owner}#{attachment_id}"
            if ref in self.attachments:
                continue
            relative = Path("attachments", safe_name(owner), safe_name(attachment_id))
            try:
                content = self.client.download(f"{base}/{quote(attachment_id)}/content", **self.at)
            except PolarionError as err:
                self.log(f"warning: attachment {attachment_id} of {owner}: {err}")
                continue
            target = self.out / relative
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(content)
            self.attachments[ref] = relative.as_posix()

    def save(self) -> Path:
        self.out.mkdir(parents=True, exist_ok=True)
        dump = {
            "project": self.project,
            "server": self.client.api.removesuffix("/rest/v1"),
            "documents": self.documents,
            "workitems": self.workitems,
            "attachments": self.attachments,
            "linkRoles": self.extras.link_roles(),
        }
        path = self.out / "dump.json"
        path.write_text(json.dumps(dump, indent=2, ensure_ascii=False, sort_keys=True), encoding="utf-8")
        return path
