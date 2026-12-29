"""Render a dump (see fetch.py) as an AsciiDoc source tree."""

from __future__ import annotations

import json
import re
import shutil
from pathlib import Path

from . import sections
from .fetch import rich_text, safe_name
from .html2adoc import Converter, escape

# Attributes rendered elsewhere or without value in a text document.
HIDDEN = {"id", "title", "description", "type", "outlineNumber", "created", "updated", "hyperlinks"}


# Asciidoctor runs these even inside code blocks; only index.adoc may include files.
DIRECTIVE = re.compile(r"^(?=(?:include|ifdef|ifndef|ifeval|endif)::)", re.M)


def _neutralize(text: str) -> str:
    return DIRECTIVE.sub(lambda _: "\\", text)


TOF = "tof"
MANIFEST = ".polarion2adoc-files"


class Renderer:
    def __init__(self, dump_dir: Path, out: Path):
        self.dump_dir = dump_dir
        self.out = out
        dump = json.loads((dump_dir / "dump.json").read_text(encoding="utf-8"))
        self.project = dump["project"]
        self.server = dump.get("server", "")
        self.documents = dump["documents"]
        self.workitems = dump["workitems"]
        self.attachments = dump.get("attachments", {})
        self.link_roles = dump.get("linkRoles", {})
        self.warnings: list[str] = []
        self.captions: list[tuple[str, str, str]] = []  # (sequence, anchor, label) of one document
        self.images: set[str] = set()
        self.files = self._file_names()
        self.home = self._assign_homes()

    def _file_names(self) -> dict[str, str]:
        names: dict[str, str] = {}
        used = {"index", "traceability"}
        for document in self.documents:
            base = safe_name(f"{document['space']}-{document['name']}")
            name, counter = base, 2
            while name.lower() in used:
                name, counter = f"{base}-{counter}", counter + 1
            used.add(name.lower())
            names[document["key"]] = name + ".adoc"
        return names

    def _assign_homes(self) -> dict[str, str]:
        """Each work item is rendered once: preferably in the document that owns it."""
        home: dict[str, str] = {}
        for external in (False, True):
            for document in self.documents:
                for part in document["parts"]:
                    if part["workItem"] in self.workitems and part["external"] is external:
                        home.setdefault(part["workItem"], document["key"])
        return home

    def _anchor(self, full_id: str) -> str:
        project, _, short_id = full_id.partition("/")
        return safe_name(short_id if project == self.project else f"{project}-{short_id}")

    def _title(self, full_id: str) -> str:
        return (self.workitems.get(full_id, {}).get("attributes", {}).get("title") or "").strip()

    def reference(self, full_id: str, current_file: str) -> str:
        """AsciiDoc link to a work item: internal if exported, else to Polarion."""
        project, _, short_id = full_id.partition("/")
        label = escape(short_id)
        if full_id in self.home:
            target = self.files[self.home[full_id]]
            prefix = "" if target == current_file else target
            return f"xref:{prefix}#{self._anchor(full_id)}[{label}]"
        if self.server:
            return f"link:{self.server}/#/project/{project}/workitem?id={short_id}[{label}]"
        return label

    def _converter(self, owner: str, current_file: str) -> Converter:
        def link(item: str, scope: str | None) -> str:
            full_id = item if "/" in item else f"{scope or self.project}/{item}"
            return self.reference(full_id, current_file)

        def image(attachment_id: str) -> str | None:
            relative = self.attachments.get(f"{owner}#{attachment_id}")
            if relative is None or not (self.dump_dir / relative).is_file():
                return None
            target = Path("images", *Path(relative).parts[1:])
            (self.out / target).parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(self.dump_dir / relative, self.out / target)
            self.images.add(target.as_posix())
            return target.as_posix()

        def caption(sequence: str, text: str) -> str:
            number = 1 + sum(1 for entry in self.captions if entry[0] == sequence)
            anchor = safe_name(f"cap-{Path(current_file).stem}-{sequence}-{number}")
            label = f"{escape(sequence)} {number}: {text}".rstrip(": ")
            self.captions.append((sequence, anchor, label))
            return f"[#{anchor}]\n_{label}_"

        return Converter(link, image, lambda message: self.warnings.append(f"{owner}: {message}"), caption)

    def _workitem(self, full_id: str, current_file: str, level: int | None) -> str:
        item = self.workitems[full_id]
        attributes = item["attributes"]
        converter = self._converter(full_id, current_file)
        short_id = full_id.partition("/")[2]
        title = escape(self._title(full_id).replace("\n", " "))
        out = [f"[#{self._anchor(full_id)}]"]
        if level is not None:  # document heading
            out.append(f"{'=' * min(level + 1, 6)} {title or short_id}")
        else:
            out.append(f"*{escape(short_id)}*" + (f" – {title}" if title else ""))

        meta = []
        ordered = sorted(attributes.items(), key=lambda kv: (kv[0] != "type", kv[0]))
        display = item.get("display", {})
        for key, value in ordered:
            value = display.get(key, value)
            if (key in HIDDEN and key != "type") or value in (None, "", [], False):
                continue
            if isinstance(value, (str, int, float, bool)):
                meta.append(f"{key}: {escape(str(value))}")
            elif isinstance(value, list) and all(isinstance(v, str) for v in value):
                meta.append(f"{key}: {escape(', '.join(value))}")
        if level is None and meta:
            out.append(f"\n[.polarion-attributes]\n_{' | '.join(meta)}_")

        # description first, then rich-text custom fields under their own label
        fields = sorted(attributes, key=lambda k: (k != "description", k))
        for key in fields:
            body = converter.convert(rich_text(attributes[key]))
            if body:
                out.append("" if key == "description" else f"\n.{key}\n[%hardbreaks]")
                out.append(body)

        out.extend(sections.test_steps(item, converter))
        out.extend(sections.approvals(item))
        out.extend(sections.comments(item.get("comments", []), converter))
        links = [f"* {escape(self.link_roles.get(link['role'], link['role']))}: {self.reference(link['target'], current_file)}"
                 f" {escape(self._title(link['target']))}".rstrip() for link in item["links"]]
        hyperlinks = [f"* {escape(h.get('role') or 'hyperlink')}: link:{h['uri'].replace(' ', '%20')}[]"
                      for h in attributes.get("hyperlinks") or []
                      if str(h.get("uri", "")).lower().startswith(("http:", "https:"))]
        if links or hyperlinks:
            out.append("\n.Links\n" + "\n".join(links + hyperlinks))
        return "\n".join(out)

    def _document(self, document: dict) -> str:
        current = self.files[document["key"]]
        converter = self._converter(document["key"], current)
        title = document["attributes"].get("title") or document["name"]
        self.captions = []
        header = f"= {escape(title)}\n:toc:\n:toclevels: 4\n:sectanchors:\n:stem:"
        display = document.get("display", {})
        for key in ("type", "status"):
            value = display.get(key) or document["attributes"].get(key)
            if value:
                header += f"\n:polarion-{key}: {' '.join(str(value).split())}"
        blocks = [header]
        level = 0
        for part in document["parts"]:
            full_id = part["workItem"]
            kind = part["type"]
            if kind == "heading":
                level = part["level"] or level or 1
            if full_id in self.workitems:
                if self.home[full_id] == document["key"]:
                    blocks.append(self._workitem(full_id, current, level if kind == "heading" else None))
                else:
                    ref = self.reference(full_id, current)
                    text = f"{ref} {escape(self._title(full_id))}"
                    blocks.append(f"{'=' * min(level + 1, 6)} {text}" if kind == "heading" else f"Referenced: {text}")
            elif kind == "toc":
                continue  # provided by :toc:
            elif kind == "tof":
                sequence = "Table" if "table" in (part.get("wikiText", "") + part["content"]).lower() else "Figure"
                blocks.append((TOF, sequence))
            elif kind == "wiki_block":
                blocks.append(sections.macro(part, lambda i: self.reference(i, current), document["key"],
                                             self.warnings))
            elif kind == "page_break":
                blocks.append("<<<")
            elif part["content"]:
                body = converter.convert(part["content"])
                if body:
                    blocks.append(body)
        comments = sections.comments(document.get("comments", []), converter, titled=False)
        if comments:
            blocks.append("== Comments\n\n" + "\n".join(comments).strip())
        blocks = [self._figure_list(b[1]) if isinstance(b, tuple) else b for b in blocks]
        return _neutralize("\n\n".join(b for b in blocks if b) + "\n")

    def _figure_list(self, sequence: str) -> str:
        entries = [f"* <<{anchor},{label.replace('>>', '> >')}>>"
                   for kind, anchor, label in self.captions if kind == sequence]
        return f".List of {sequence.lower()}s\n" + "\n".join(entries) if entries else ""

    def _traceability(self) -> str:
        rows = []
        for full_id in sorted(self.home):
            for link in self.workitems[full_id]["links"]:
                rows.append(
                    f"| {self.reference(full_id, 'traceability.adoc')} | {escape(self.link_roles.get(link['role'], link['role']))} "
                    f"| {self.reference(link['target'], 'traceability.adoc')}"
                )
        if not rows:
            return ""
        return _neutralize('= Traceability\n\n[cols="1,1,1", options=header]\n|===\n| Source | Role | Target\n\n' + "\n".join(rows) + "\n|===\n")

    def render(self) -> list[str]:
        self.out.mkdir(parents=True, exist_ok=True)
        written = []
        for document in self.documents:
            name = self.files[document["key"]]
            (self.out / name).write_text(self._document(document), encoding="utf-8")
            written.append(name)
        traceability = self._traceability()
        if traceability:
            (self.out / "traceability.adoc").write_text(traceability, encoding="utf-8")
            written.append("traceability.adoc")
        index = [f"= {escape(self.project)}", ":toc: left", ":toclevels: 4", ":doctype: book", ":stem:", ""]
        for name in written:
            index.append(f"include::{name}[leveloffset=+1]\n")
        (self.out / "index.adoc").write_text("\n".join(index), encoding="utf-8")
        written.append("index.adoc")
        self._prune(written + sorted(self.images))
        return written

    def _prune(self, current: list[str]) -> None:
        """Delete files an earlier run generated that no longer exist in Polarion."""
        manifest = self.out / MANIFEST
        previous = manifest.read_text(encoding="utf-8").splitlines() if manifest.is_file() else []
        root = self.out.resolve()
        for name in set(previous) - set(current):
            path = (self.out / name).resolve()
            if path.is_relative_to(root) and path.is_file():
                path.unlink()
        manifest.write_text("\n".join(current) + "\n", encoding="utf-8")
