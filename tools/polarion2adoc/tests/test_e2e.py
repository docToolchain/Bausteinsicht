"""End-to-end test against a fake Polarion server."""

import json
import os
import shutil
import subprocess
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from unittest import mock
from urllib.parse import parse_qs, unquote, urlsplit

from polarion2adoc.__main__ import main
from polarion2adoc.html2adoc import Converter

PNG = bytes.fromhex(
    "89504e470d0a1a0a0000000d4948445200000001000000010806000000"
    "1f15c4890000000d49444154789c6360000002000154a24f5f0000000049454e44ae426082"
)

DESCRIPTION = (
    '<p>The system <b>shall</b> respond, see <span class="polarion-rte-link" data-type="workItem" '
    'data-item-id="EL-3"></span> and a_snake_case *literal* {name}.</p>'
    "<ul><li>one<ul><li>nested</li></ul></li><li>two</li></ul>"
    '<table><tr><th>A</th><th>B</th></tr><tr><td colspan="2">x|y</td></tr></table>'
    "<pre>code ----\n----</pre>"
    '<img src="workitemimg:1-pic.png" title="Picture"/>'
)


def workitem(short_id, **attributes):
    return {"type": "workitems", "id": f"P/{short_id}", "attributes": {"id": short_id, **attributes}}


ITEMS = [
    workitem("EL-1", title="Introduction", type="heading"),
    workitem("EL-2", title="Response time", type="requirement", status="approved",
             description={"type": "text/html", "value": DESCRIPTION}),
    workitem("EL-3", title="Test case", type="testcase",
             description={"type": "text/plain", "value": "1 < 2\nsecond"}),
]


def part(kind, work_item=None, level=None, content=""):
    attributes = {"type": kind, "content": content}
    if level:
        attributes["level"] = level
    result = {"type": "document_parts", "id": "x", "attributes": attributes}
    if work_item:
        result["relationships"] = {"workItem": {"data": {"type": "workitems", "id": f"P/{work_item}"}}}
    return result


PARTS = [
    part("heading", "EL-1", 1),
    part("normal", content="<p>Free text.</p>"),
    part("workitem", "EL-2"),
    part("workitem", "EL-3"),
]


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        assert self.headers["Authorization"] == "Bearer secret"
        url = urlsplit(self.path)
        path = unquote(url.path).removeprefix("/polarion/rest/v1")
        page = int(parse_qs(url.query).get("page[number]", ["1"])[0])
        doc = "/projects/P/spaces/Specs/documents/My Spec"
        if path == doc:
            self.reply({"data": {"attributes": {"title": "My Spec"}}})
        elif path == doc + "/parts":
            # two pages, to exercise pagination
            half = PARTS[:2] if page == 1 else PARTS[2:]
            self.reply({"data": half, "included": ITEMS, "links": {"next": "more"} if page == 1 else {}})
        elif path == "/projects/P/workitems/EL-2/linkedworkitems":
            self.reply({"data": [{"id": "P/EL-2/verified_by/P/EL-3"}, {"id": "P/EL-2/relates/Q/X-9"}]})
        elif path.endswith("/linkedworkitems"):
            self.reply({"data": []})
        elif path == "/projects/P/workitems/EL-2/attachments/1-pic.png/content":
            self.reply(PNG)
        else:
            self.send_error(404)

    def reply(self, body):
        data = body if isinstance(body, bytes) else json.dumps(body).encode()
        self.send_response(200)
        self.end_headers()
        self.wfile.write(data)


class ExportTest(unittest.TestCase):
    def setUp(self):
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        self.addCleanup(self.server.server_close)
        self.addCleanup(self.server.shutdown)
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)

    def test_export(self):
        url = f"http://127.0.0.1:{self.server.server_port}"
        env = {"POLARION_TOKEN": "secret", "no_proxy": "127.0.0.1"}
        with mock.patch.dict(os.environ, env):
            code = main(["export", "--url", url, "--project", "P", "--document", "Specs/My Spec",
                         "--dump", str(self.tmp / "dump"), "--out", str(self.tmp / "docs")])
        self.assertEqual(0, code)
        text = (self.tmp / "docs" / "Specs-My_Spec.adoc").read_text()
        for expected in [
            "= My Spec", "[#EL-1]\n== Introduction", "Free text.", "[#EL-2]\n*EL-2* – Response time",
            "type: requirement | status: approved", "**shall**", "xref:#EL-3[EL-3]", "** nested",
            '[cols="2*", options=header]', "2+| x\\|y", "image:images/P_EL-2/1-pic.png[Picture]",
            "* verified_by: xref:#EL-3[EL-3] Test case", "/#/project/Q/workitem?id=X-9[X-9]",
        ]:
            self.assertIn(expected, text)
        self.assertEqual(PNG, (self.tmp / "docs/images/P_EL-2/1-pic.png").read_bytes())
        self.assertIn("include::traceability.adoc", (self.tmp / "docs/index.adoc").read_text())
        if shutil.which("asciidoctor"):
            result = subprocess.run(
                ["asciidoctor", "-v", "--failure-level=INFO", "-o", str(self.tmp / "out.html"),
                 str(self.tmp / "docs/index.adoc")], capture_output=True, text=True)
            self.assertEqual(0, result.returncode, result.stderr)


class InjectionTest(unittest.TestCase):
    def test_no_preprocessor_directives_from_content(self):
        with tempfile.TemporaryDirectory() as tmp:
            dump, out = Path(tmp, "dump"), Path(tmp, "docs")
            dump.mkdir()
            html = ('<pre>include::/etc/passwd[]\nifdef::x[]</pre>'
                    '<p><a href="https://a.test/\ninclude::/etc/hosts[]">x</a></p>')
            document = {"key": "P/S/D", "space": "S", "name": "D", "attributes": {},
                        "parts": [{"type": "normal", "level": None, "content": html,
                                   "external": False, "workItem": None}]}
            (dump / "dump.json").write_text(json.dumps(
                {"project": "P", "documents": [document], "workitems": {}}))
            self.assertEqual(0, main(["convert", "--dump", str(dump), "--out", str(out)]))
            lines = (out / "S-D.adoc").read_text().splitlines()
            self.assertEqual([], [line for line in lines if line.startswith(("include::", "ifdef::"))])


class ConverterTest(unittest.TestCase):
    def convert(self, html):
        return Converter(lambda i, p: i, lambda a: None, lambda m: None).convert(html)

    def test_line_start_is_not_markup(self):
        self.assertEqual("{empty}= not a heading", self.convert("<p>= not a heading</p>"))

    def test_literal_markup_is_passed_through(self):
        self.assertEqual("pass:c[a *b* [1\\]]", self.convert("<p>a *b* [1]</p>"))

    def test_missing_image_is_visible(self):
        self.assertIn("missing image", self.convert('<img src="attachment:gone"/>'))


if __name__ == "__main__":
    unittest.main()
