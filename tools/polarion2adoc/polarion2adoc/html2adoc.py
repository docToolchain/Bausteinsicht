"""Convert Polarion rich text (HTML) to AsciiDoc."""

from __future__ import annotations

import re
from html.parser import HTMLParser

VOID = {"br", "img", "hr", "meta", "input", "col", "wbr", "link"}
BLOCK = {"p", "div", "ul", "ol", "table", "pre", "blockquote", "hr", "h1", "h2", "h3", "h4", "h5", "h6"}
MARKS = {"b": "**", "strong": "**", "i": "__", "em": "__", "code": "``", "tt": "``"}
# Text that Asciidoctor would interpret as markup instead of showing it.
RISKY = re.compile(
    r"\*.*\*|_{2}|(?<!\w)_.*_(?!\w)|`|(?<!\w)#.*#(?!\w)|\^\S*\^|~\S*~|\+.*\+|\{[\w-]+\}|<<|\[\[|::|\w+:\[",
    re.S,
)
LINE_START = re.compile(r"^(=+ |\*+ |-+ |\.+ |\.\w|//|\[|\d+\. |\||'{3}|-{2,}|\+$)")


class Node:
    def __init__(self, tag: str, attrs: dict[str, str]):
        self.tag = tag
        self.attrs = attrs
        self.children: list[Node | str] = []


class _TreeBuilder(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.root = Node("root", {})
        self.stack = [self.root]

    def handle_starttag(self, tag, attrs):
        node = Node(tag, {k: v or "" for k, v in attrs})
        self.stack[-1].children.append(node)
        if tag not in VOID:
            self.stack.append(node)

    def handle_startendtag(self, tag, attrs):
        self.stack[-1].children.append(Node(tag, {k: v or "" for k, v in attrs}))

    def handle_endtag(self, tag):
        for index in range(len(self.stack) - 1, 0, -1):
            if self.stack[index].tag == tag:
                del self.stack[index:]
                return

    def handle_data(self, data):
        self.stack[-1].children.append(data)


def parse(html: str) -> Node:
    builder = _TreeBuilder()
    builder.feed(html)
    builder.close()
    return builder.root


def escape(text: str) -> str:
    """Make plain text safe for inline use in AsciiDoc."""
    if RISKY.search(text):
        lead = text[: len(text) - len(text.lstrip())]
        trail = text[len(text.rstrip()):]
        return f"{lead}pass:c[{text.strip().replace(']', chr(92) + ']')}]{trail}"
    return text


class Converter:
    """One instance per rich-text owner (needed to resolve its attachments).

    ``link(work_item_id, project)`` returns AsciiDoc for a work item reference,
    ``image(attachment_id)`` returns the image path or None.
    """

    def __init__(self, link, image, warn, caption=None):
        self.caption = caption
        self.link = link
        self.image = image
        self.warn = warn

    def convert(self, html: str) -> str:
        return self._blocks(parse(html)).strip()

    # -- blocks ------------------------------------------------------------

    def _blocks(self, node: Node) -> str:
        blocks: list[str] = []
        inline: list[Node | str] = []

        def flush():
            text = self._paragraph(inline)
            if text:
                blocks.append(text)
            inline.clear()

        for child in node.children:
            if isinstance(child, Node) and (child.tag in BLOCK or self._has_block(child)):
                flush()
                block = self._block(child)
                if block:
                    blocks.append(block)
            else:
                inline.append(child)
        flush()
        return "\n\n".join(blocks)

    def _has_block(self, node: Node) -> bool:
        return any(isinstance(c, Node) and (c.tag in BLOCK or self._has_block(c)) for c in node.children)

    def _paragraph(self, children) -> str:
        text = "".join(self._inline(c) for c in children)
        lines = [line.strip() for line in text.split("\n")]
        text = "\n".join(line for line in lines if line).strip()
        while text.endswith(" +"):
            text = text[:-2].rstrip()
        return "\n".join("{empty}" + line if LINE_START.match(line) else line for line in text.split("\n"))

    def _block(self, node: Node) -> str:
        tag = node.tag
        if "polarion-rte-caption-paragraph" in node.attrs.get("class", "") and self.caption:
            return self._caption(node)
        if tag in ("ul", "ol"):
            return self._list(node, 1)
        if tag == "table":
            return self._table(node)
        if tag == "pre":
            code = self._raw_text(node).strip("\n")
            fence = "----"
            while fence in code.split("\n"):
                fence += "-"
            return f"[source]\n{fence}\n{code}\n{fence}"
        if tag == "hr":
            return "'''"
        if tag == "blockquote":
            return f"[quote]\n____\n{self._blocks(node)}\n____"
        if re.fullmatch(r"h[1-6]", tag):
            # Headings inside a text field must not disturb the document outline.
            title = self._paragraph(node.children).replace("\n", " ")
            return f"[discrete]\n=== {title}" if title else ""
        if node.attrs.get("id", "").startswith("polarion_wiki macro"):
            self.warn(f"unsupported Polarion macro: {node.attrs['id'][:80]}")
            return "// TODO: unsupported Polarion macro"
        if tag == "p" and not self._has_block(node):
            return self._paragraph(node.children)
        return self._blocks(node)

    def _caption(self, node: Node) -> str:
        sequence, before, after, seen = "", [], [], False
        for child in node.children:
            if isinstance(child, Node) and "data-sequence" in child.attrs:
                sequence, seen = child.attrs["data-sequence"], True
            else:
                (after if seen else before).append(child)
        if not sequence:
            return self._paragraph(node.children)
        text = self._paragraph(after).replace("\n", " ")
        return self.caption(sequence, text)

    def _list(self, node: Node, depth: int) -> str:
        marker = ("." if node.tag == "ol" else "*") * depth
        lines: list[str] = []
        for item in node.children:
            if not isinstance(item, Node):
                continue
            if item.tag in ("ul", "ol"):  # Polarion often nests lists outside <li>
                lines.append(self._list(item, depth + 1))
                continue
            text_nodes, sublists = [], []
            self._split_item(item, text_nodes, sublists)
            text = self._paragraph(text_nodes).replace("\n", "\n  ")
            lines.append(f"{marker} {text or '{empty}'}")
            lines.extend(self._list(sub, depth + 1) for sub in sublists)
        return "\n".join(lines)

    def _split_item(self, node: Node, text_nodes: list, sublists: list) -> None:
        for child in node.children:
            if isinstance(child, str):
                text_nodes.append(child)
            elif child.tag in ("ul", "ol"):
                sublists.append(child)
            elif child.tag in ("p", "div"):
                if text_nodes:
                    text_nodes.append(Node("br", {}))
                self._split_item(child, text_nodes, sublists)
            elif child.tag in ("table", "pre"):
                self.warn(f"<{child.tag}> inside a list item was flattened")
                text_nodes.append(self._raw_text(child))
            else:
                text_nodes.append(child)

    def _table(self, node: Node) -> str:
        rows: list[Node] = []

        def collect(parent):
            for child in parent.children:
                if isinstance(child, Node):
                    if child.tag == "tr":
                        rows.append(child)
                    elif child.tag in ("thead", "tbody", "tfoot"):
                        collect(child)

        collect(node)
        if not rows:
            return ""
        cells = [[c for c in r.children if isinstance(c, Node) and c.tag in ("td", "th")] for r in rows]
        columns = max(sum(_span(c, "colspan") for c in row) for row in cells)
        if not columns:
            return ""
        out = [f'[cols="{columns}*"{", options=header" if all(c.tag == "th" for c in cells[0]) else ""}]', "|==="]
        for row in cells:
            for cell in row:
                colspan, rowspan = _span(cell, "colspan"), _span(cell, "rowspan")
                spec = str(colspan) if colspan > 1 else ""
                if rowspan > 1:
                    spec += f".{rowspan}"
                if spec:
                    spec += "+"
                content = self._blocks(cell)
                if "|===" in content:
                    self.warn("nested table converted to nested AsciiDoc table")
                    content = content.replace("|===", "!===").replace("\n|", "\n!")
                    content = re.sub(r"(?<!\\)\|", "!", content)
                else:
                    content = content.replace("|", "\\|")
                style = "a" if "\n" in content or content.startswith("!===") else ""
                out.append(f"{spec}{style}| {content}".rstrip())
            out.append("")
        out[-1] = "|==="
        return "\n".join(out)

    # -- inline ------------------------------------------------------------

    def _raw_text(self, node: Node | str) -> str:
        if isinstance(node, str):
            return node.replace("\xa0", " ")
        if node.tag == "br":
            return "\n"
        return "".join(self._raw_text(c) for c in node.children)

    def _inline(self, node: Node | str) -> str:
        if isinstance(node, str):
            return escape(re.sub(r"[ \t\r\n]+", " ", node).replace("\xa0", " "))
        tag, attrs = node.tag, node.attrs
        css = attrs.get("class", "")
        if tag in ("script", "style"):
            return ""
        if tag == "br":
            return " +\n"
        if tag == "img":
            return self._image(attrs)
        if "polarion-rte-link" in css:
            return self._reference(node)
        if "polarion-rte-formula" in css and attrs.get("data-source"):
            return "stem:[" + attrs["data-source"].replace("]", "\\]") + "]"

        inner = "".join(self._inline(c) for c in node.children)
        if tag == "a" and attrs.get("href"):
            href = attrs["href"].replace(" ", "%20").replace("[", "%5B").replace("]", "%5D")
            if not re.match(r"(?i)(https?|mailto|ftp):", href):
                return inner
            label = inner.strip().replace("]", "\\]")
            return f"link:{href}[{label}]"

        mark = MARKS.get(tag)
        style = attrs.get("style", "").replace(" ", "")
        if not mark and "font-weight:bold" in style:
            mark = "**"
        if not mark and "font-style:italic" in style:
            mark = "__"
        if tag == "sup":
            return _wrap(inner, "^", "^")
        if tag == "sub":
            return _wrap(inner, "~", "~")
        if tag in ("s", "strike", "del") or "line-through" in style:
            return _wrap(inner, "[.line-through]##", "##")
        if tag == "u" or "text-decoration:underline" in style:
            return _wrap(inner, "[.underline]##", "##")
        return _wrap(inner, mark, mark) if mark else inner

    def _image(self, attrs: dict[str, str]) -> str:
        source = attrs.get("src", "")
        alt = re.sub(r"[\[\],\"]", " ", attrs.get("title") or attrs.get("alt") or "image").strip()
        scheme, _, rest = source.partition(":")
        if scheme in ("workitemimg", "attachment"):
            path = self.image(rest)
            if path is None:
                self.warn(f"missing image {rest}")
                return f"__[missing image: {escape(rest)}]__"
            return f"image:{path}[{alt}]"
        if scheme in ("http", "https"):
            return f"image:{source}[{alt}]"
        self.warn(f"image with unsupported source skipped: {source[:60]}")
        return ""

    def _reference(self, node: Node) -> str:
        item = node.attrs.get("data-item-id")
        if node.attrs.get("data-type") == "workItem" and item:
            return self.link(item, node.attrs.get("data-scope") or None)
        name = node.attrs.get("data-item-name") or item or self._raw_text(node).strip()
        return escape(name or "")


def _span(cell: Node, name: str) -> int:
    value = cell.attrs.get(name, "")
    return max(1, int(value)) if value.isdigit() else 1


def _wrap(inner: str, start: str, end: str) -> str:
    """Put markers around text, keeping surrounding whitespace outside."""
    text = inner.strip()
    if not text:
        return inner
    lead = inner[: len(inner) - len(inner.lstrip())]
    trail = inner[len(inner.rstrip()):]
    return f"{lead}{start}{text}{end}{trail}"
