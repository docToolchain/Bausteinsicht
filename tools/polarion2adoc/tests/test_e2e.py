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
    part("normal", content='<p class="polarion-rte-caption-paragraph">Table <span data-sequence="Table" '
                           'class="polarion-rte-caption">#</span> Limits</p>'),
    part("tof", content='<div id="polarion_wiki macro name=tof;params=label=Table"></div>'),
    part("wiki_block", content="#set($q = 'open tests')"),
    part("wiki_block", content="$unknownMacro.run()"),
]


def html(value):
    return {"type": "text/html", "value": value}


def user(user_id, name):
    return {"type": "users", "id": user_id, "attributes": {"name": name}}


def rel(user_id):
    return {"data": {"type": "users", "id": user_id}}


def comment(cid, text, parent=None, resolved=False):
    relationships = {"author": rel("jdoe")}
    if parent:
        relationships["parentComment"] = {"data": {"id": parent}}
    return {"id": cid, "relationships": relationships,
            "attributes": {"text": html(text), "created": f"2026-01-0{cid[-1]}T10:00:00Z", "resolved": resolved}}


OPTIONS = {"type": {"requirement": "Requirement", "testcase": "Test Case", "heading": "Heading"},
           "status": {"approved": "Approved"}}


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        assert self.headers["Authorization"] == "Bearer secret"
        url = urlsplit(self.path)
        path = unquote(url.path).removeprefix("/polarion/rest/v1")
        page = int(parse_qs(url.query).get("page[number]", ["1"])[0])
        doc = "/projects/P/spaces/Specs/documents/My Spec"
        revision = parse_qs(url.query).get("revision", [None])[0]
        if revision == "1" and path.startswith(doc):
            self.send_error(404)  # document did not exist yet
        elif "/actions/getCurrentOptions" in path:
            segments = path.split("/")
            field = segments[segments.index("fields") + 1]
            options = OPTIONS.get(field)
            if options is None:
                self.send_error(400)
            else:
                self.reply({"data": [{"id": k, "name": v} for k, v in options.items()]})
        elif path == "/projects/P/enumerations/~/workitem-link-role/~":
            self.reply({"data": {"attributes": {"options": [{"id": "verified_by", "name": "is verified by"}]}}})
        elif path == doc + "/comments":
            self.reply({"data": [comment("c1", "<p>Please review</p>", resolved=True),
                                 comment("c2", "<p>Done</p>", parent="c1")],
                        "included": [user("jdoe", "Jane Doe")]})
        elif path == "/projects/P/workitems/EL-2/comments":
            self.reply({"data": [comment("c3", "<p>Too slow</p>")], "included": [user("jdoe", "Jane Doe")]})
        elif path == "/projects/P/workitems/EL-2/approvals":
            self.reply({"data": [{"id": "P/EL-2/jdoe", "relationships": {"user": rel("jdoe")},
                                  "attributes": {"status": "approved"}}],
                        "included": [user("jdoe", "Jane Doe")]})
        elif path == "/projects/P/workitems/EL-3/teststeps":
            self.reply({"data": [{"attributes": {"index": "1", "keys": ["step", "expectedResult"],
                                                 "values": [html("<p>Press a|b</p>"), html("<ul><li>ok</li></ul>")]}}]})
        elif path.endswith(("/comments", "/approvals", "/teststeps")):
            self.reply({"data": []})
        elif path == "/projects/P/workitems":
            self.reply({"data": [ITEMS[2]]})
        elif path.startswith("/revisions/default/"):
            number = path.rsplit("/", 1)[1]
            self.reply({"data": {"attributes": {"message": f"change {number}", "created": "2025-05-0%sT08:00:00Z" % number},
                                 "relationships": {"author": rel("jdoe")}},
                        "included": [user("jdoe", "Jane Doe")]})
        elif path == doc:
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

    def run_cli(self, command, *args):
        url = f"http://127.0.0.1:{self.server.server_port}"
        macros = self.tmp / "macros.json"
        macros.write_text(json.dumps([{"match": "open tests", "query": "type:testcase", "title": "Open tests"}]))
        env = {"POLARION_TOKEN": "secret", "no_proxy": "127.0.0.1", "GIT_COMMITTER_NAME": "t",
               "GIT_COMMITTER_EMAIL": "t@t.invalid", "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t.invalid"}
        with mock.patch.dict(os.environ, env):
            return main([command, "--url", url, "--project", "P", "--document", "Specs/My Spec",
                         "--macros", str(macros), *args])

    def test_history_becomes_git_commits_and_tags(self):
        repo = self.tmp / "repo"
        self.assertEqual(0, self.run_cli("history", "--repo", str(repo), "--revisions", "3=v1.0", "1", "2"))

        def git(*args):
            return subprocess.run(["git", "-C", str(repo), *args], capture_output=True, text=True, check=True).stdout

        log = git("log", "--reverse", "--format=%s|%an|%ad", "--date=short").splitlines()
        # revision 1 has no document yet (index only); revision 3 changes nothing visible
        self.assertEqual(["change 1|Jane Doe|2025-05-01", "change 2|Jane Doe|2025-05-02"], log)
        self.assertEqual("v1.0", git("tag", "--points-at", "HEAD").strip())
        self.assertNotIn("docs/Specs-My_Spec.adoc", git("show", "--name-only", "HEAD~1"))
        self.assertIn("docs/Specs-My_Spec.adoc", git("show", "--name-only", "HEAD"))

    def test_deleted_content_is_pruned(self):
        out = self.tmp / "docs"
        args = ("--dump", str(self.tmp / "dump"), "--out", str(out))
        self.assertEqual(0, self.run_cli("export", *args))
        (out / "own.adoc").write_text("hand written")
        self.assertEqual(0, self.run_cli("export", *args, "--revision", "9", "--skip", "comments"))
        dump = json.loads((self.tmp / "dump" / "dump.json").read_text())
        dump["documents"] = []
        (self.tmp / "dump" / "dump.json").write_text(json.dumps(dump))
        self.assertEqual(0, main(["convert", *args]))
        self.assertFalse((out / "Specs-My_Spec.adoc").exists())
        self.assertTrue((out / "own.adoc").exists())

    def test_export(self):
        code = self.run_cli("export", "--dump", str(self.tmp / "dump"), "--out", str(self.tmp / "docs"))
        self.assertEqual(0, code)
        text = (self.tmp / "docs" / "Specs-My_Spec.adoc").read_text()
        for expected in [
            "= My Spec", "[#EL-1]\n== Introduction", "Free text.", "[#EL-2]\n*EL-2* – Response time",
            "type: Requirement | status: Approved", "**shall**", "xref:#EL-3[EL-3]", "** nested",
            '[cols="2*", options=header]', "2+| x\\|y", "image:images/P_EL-2/1-pic.png[Picture]",
            "* is verified by: xref:#EL-3[EL-3] Test case", "|===\n| User | Status\n\n| Jane Doe | approved",
            "| # | Step | Expected result", "a| Press a\\|b", "a| * ok", "*Jane Doe*, 2026-01-03", "Too slow",
            "== Comments", "*Jane Doe*, 2026-01-01 (resolved)", "↳ *Jane Doe*, 2026-01-02",
            "_Table 1: Limits_", ".List of tables\n* <<cap-Specs-My_Spec-Table-1,Table 1: Limits>>",
            ".Open tests\n[options=header]", "| xref:#EL-3[EL-3] | Test case |",
            ".TODO: Polarion wiki macro\n[source]\n----\n$unknownMacro.run()", "/#/project/Q/workitem?id=X-9[X-9]",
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
