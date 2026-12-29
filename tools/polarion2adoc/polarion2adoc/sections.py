"""AsciiDoc for test steps, approvals, comments and wiki macros."""

from __future__ import annotations

from .fetch import rich_text
from .html2adoc import escape

COLUMN_NAMES = {"step": "Step", "description": "Description", "expectedResult": "Expected result"}


def _plain(value) -> str:
    text = ", ".join(map(str, value)) if isinstance(value, list) else str(value or "")
    return escape(" ".join(text.split())).replace("|", "\\|")


def _cell(text: str) -> str:
    if "|===" in text:  # nest: the inner table needs a different separator
        text = text.replace("\\|", "{vbar}").replace("|", "!").replace("{vbar}", "|")
    else:
        text = text.replace("\\|", "|").replace("|", "\\|")
    return f"a| {text}".rstrip()


def test_steps(item: dict, converter) -> list[str]:
    steps = item.get("testSteps") or []
    if not steps:
        return []
    keys = list(dict.fromkeys(k for s in steps for k in s["keys"]))
    out = [f'\n.Test steps\n[cols="1,{len(keys)}*4", options=header]\n|===',
           "| # " + " ".join(f"| {_plain(COLUMN_NAMES.get(k, k))}" for k in keys), ""]
    for number, step in enumerate(steps, 1):
        values = dict(zip(step["keys"], step["values"]))
        out.append(f"| {number}")
        out.extend(_cell(converter.convert(rich_text(values.get(k)))) for k in keys)
        out.append("")
    out[-1] = "|==="
    return ["\n".join(out)]


def approvals(item: dict) -> list[str]:
    entries = item.get("approvals") or []
    if not entries:
        return []
    rows = "\n".join(f"| {_plain(a['user'])} | {_plain(a['status'])}" for a in entries)
    return [f'\n.Approvals\n[cols="2,1", options=header]\n|===\n| User | Status\n\n{rows}\n|===']


def comments(entries: list[dict], converter, titled: bool = True) -> list[str]:
    """One sidebar per thread, replies in order below their parent."""
    if not entries:
        return []
    known = {c["id"] for c in entries}
    children: dict[str, list[dict]] = {}
    for comment in sorted(entries, key=lambda c: c["created"]):
        children.setdefault(comment["parent"] if comment["parent"] in known else "", []).append(comment)

    seen: set[str] = set()

    def thread(comment: dict, reply: bool) -> list[str]:
        if comment["id"] in seen:
            return []
        seen.add(comment["id"])
        head = f"{'↳ ' if reply else ''}*{_plain(comment['author'])}*, {_plain(comment['created'][:10])}"
        if comment["resolved"]:
            head += " (resolved)"
        if comment.get("title"):
            head += f" – {_plain(comment['title'])}"
        parts = [head, converter.convert(rich_text(comment["text"]))]
        for child in children.get(comment["id"], []):
            parts += thread(child, True)
        return parts

    blocks = []
    for index, root in enumerate(children.get("", [])):
        title = ".Comments\n" if titled and index == 0 else ""
        body = "\n\n".join(p for p in thread(root, False) if p)
        blocks.append(f"\n{title}****\n{body}\n****")
    return blocks


def macro(part: dict, reference, owner: str, warnings: list[str]) -> str:
    table = part.get("table")
    if table is None:
        warnings.append(f"{owner}: wiki macro not executed; its source is kept (see --macros)")
        source = (part.get("wikiText") or part.get("content") or "").strip()
        fence = "----"
        while fence in source.split("\n"):
            fence += "-"
        return f".TODO: Polarion wiki macro\n[source]\n{fence}\n{source}\n{fence}"
    title = f".{_plain(table['title'])}\n" if table["title"] else ""
    if not table["rows"]:
        return f"{title}_No matching work items._"
    head = " ".join(f"| {_plain(f)}" for f in ["ID", *table["fields"]])
    rows = "\n".join(
        " ".join([f"| {reference(r['id'])}", *(f"| {_plain(rich_text(v) if isinstance(v, dict) else v)}"
                                              for v in r["values"])])
        for r in table["rows"])
    return f"{title}[options=header]\n|===\n{head}\n\n{rows}\n|==="
