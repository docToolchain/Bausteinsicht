"""Optional content beyond documents, work items and links."""

from __future__ import annotations

import json
import re
from pathlib import Path

from .client import PolarionError, quote

FEATURES = ("comments", "approvals", "teststeps", "enums")
# Attributes that are never enumerations.
NOT_ENUM = {"id", "title", "description", "outlineNumber", "created", "updated", "resolvedOn", "dueDate",
            "plannedStart", "plannedEnd", "initialEstimate", "remainingEstimate", "timeSpent", "hyperlinks"}
ENUM_ID = re.compile(r"(?!\d{4}-\d\d-\d\d)[\w.\-]{1,64}")


def load_macros(path: Path | None) -> list[dict]:
    """Rules: [{"match": regex, "query": lucene, "fields": [...], "title": str}]."""
    if path is None:
        return []
    rules = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(rules, list) or not all(isinstance(r, dict) and r.get("match") and r.get("query") for r in rules):
        raise ValueError(f"{path}: expected a list of objects with 'match' and 'query'")
    for rule in rules:
        try:
            re.compile(rule["match"])
        except re.error as err:
            raise ValueError(f"{path}: bad regex {rule['match']!r}: {err}") from err
    return rules


class Extras:
    def __init__(self, fetcher, macros=()):
        self.fetcher = fetcher
        self.macros = list(macros)
        self._names: dict[tuple[str, str, str], str] = {}  # (type, field, id) -> display name
        self._not_enum: set[tuple[str, str]] = set()
        self._failed: set[str] = set()

    def _collection(self, feature: str, path: str, **params) -> tuple[list[dict], list[dict]]:
        """Fetch an optional collection; a failure must not abort the export."""
        if feature not in self.fetcher.features:
            return [], []
        try:
            return self.fetcher.client.get_all(path, **params, **self.fetcher.at)
        except PolarionError as err:
            if feature not in self._failed:  # warn once, not once per work item
                self._failed.add(feature)
                self.fetcher.log(f"warning: {feature} not (completely) exported: {err}")
            return [], []

    # -- enumerations ------------------------------------------------------

    def display_names(self, resource: str, kind: str, attributes: dict) -> dict:
        """Map enumeration ids in ``attributes`` to the names shown in Polarion."""
        display: dict = {}
        if "enums" not in self.fetcher.features:
            return display
        for field, value in attributes.items():
            values = value if isinstance(value, list) else [value]
            if field in NOT_ENUM or (kind, field) in self._not_enum or not values:
                continue
            if not all(isinstance(v, str) and ENUM_ID.fullmatch(v) for v in values):
                continue
            if any((kind, field, v) not in self._names for v in values):
                try:
                    options, _ = self.fetcher.client.get_all(
                        f"{resource}/fields/{quote(field)}/actions/getCurrentOptions", **self.fetcher.at)
                except PolarionError as err:
                    if err.status in (400, 404):  # not an enumeration field
                        self._not_enum.add((kind, field))
                    else:
                        self.fetcher.log(f"warning: display name of {field}: {err}")
                    continue
                for option in options:
                    if option.get("id") is not None and option.get("name"):
                        self._names[(kind, field, option["id"])] = option["name"]
                for v in values:
                    self._names.setdefault((kind, field, v), v)
            names = [self._names[(kind, field, v)] for v in values]
            display[field] = names if isinstance(value, list) else names[0]
        return display

    def link_roles(self) -> dict[str, str]:
        if "enums" not in self.fetcher.features:
            return {}
        path = f"/projects/{quote(self.fetcher.project)}/enumerations/~/workitem-link-role/~"
        try:
            options = self.fetcher.client.get(path)["data"]["attributes"]["options"]
        except (PolarionError, KeyError) as err:
            self.fetcher.log(f"warning: link role names not available: {err}")
            return {}
        return {o["id"]: o["name"] for o in options if o.get("id") and o.get("name")}

    # -- comments, approvals, test steps ------------------------------------

    def _comments(self, base: str, owner: str) -> list[dict]:
        data, included = self._collection(
            "comments", f"{base}/comments",
            **{"include": "author", "fields[users]": "name", "fields[workitem_comments]": "@all",
               "fields[document_comments]": "@all"})
        users = _users(included)
        comments = []
        for item in data:
            attributes = item.get("attributes", {})
            text = attributes.get("text") or {}
            comments.append({
                "id": item.get("id", ""),
                "parent": _related(item, "parentComment"),
                "author": _user(_related(item, "author"), users),
                "created": attributes.get("created", ""),
                "resolved": bool(attributes.get("resolved")),
                "title": attributes.get("title", ""),
                "text": text,
            })
        return comments

    def workitem(self, full_id: str, item: dict, base: str) -> None:
        attributes = item["attributes"]
        item["display"] = self.display_names(base, str(attributes.get("type", "")), attributes)

        item["comments"] = self._comments(base, full_id)
        for comment in item["comments"]:
            html = comment["text"].get("value", "") if isinstance(comment["text"], dict) else ""
            self.fetcher._fetch_images(html, f"{base}/attachments", full_id)

        data, included = self._collection(
            "approvals", f"{base}/approvals",
            **{"include": "user", "fields[users]": "name", "fields[workitem_approvals]": "@all"})
        users = _users(included)
        item["approvals"] = [
            {"user": _user(_related(a, "user") or a.get("id", "").rpartition("/")[2], users),
             "status": a.get("attributes", {}).get("status", "")}
            for a in data
        ]

        data, _ = self._collection("teststeps", f"{base}/teststeps", **{"fields[teststeps]": "@all"})
        steps = sorted((s.get("attributes", {}) for s in data), key=lambda a: _number(a.get("index")))
        item["testSteps"] = [{"keys": s.get("keys") or [], "values": s.get("values") or []} for s in steps]
        for step in item["testSteps"]:
            for value in step["values"]:
                if isinstance(value, dict):
                    self.fetcher._fetch_images(value.get("value", ""), f"{base}/attachments", full_id)

    def document(self, document: dict, base: str) -> None:
        attributes = {k: document["attributes"].get(k) for k in ("type", "status")}
        document["display"] = self.display_names(base, "document:" + str(attributes["type"]),
                                                 {k: v for k, v in attributes.items() if v})
        document["comments"] = self._comments(base, document["key"])
        for comment in document["comments"]:
            html = comment["text"].get("value", "") if isinstance(comment["text"], dict) else ""
            self.fetcher._fetch_images(html, f"{base}/attachments", document["key"])

    # -- wiki macros ---------------------------------------------------------

    def macro(self, part: dict, owner: str) -> None:
        """Replace a wiki block by the live result of the first matching rule."""
        source = f"{part.get('wikiText', '')}\n{part.get('content', '')}"
        rule = next((r for r in self.macros if re.search(r["match"], source)), None)
        if rule is None:
            return
        fetcher = self.fetcher
        data, _ = fetcher.client.get_all(
            f"/projects/{quote(fetcher.project)}/workitems", query=rule["query"],
            **{"fields[workitems]": "@all"}, **fetcher.at)
        fields = rule.get("fields") or ["title", "status"]
        rows = []
        for item in data:
            attributes = item.get("attributes", {})
            project, _, short_id = item["id"].partition("/")
            names = self.display_names(f"/projects/{quote(project)}/workitems/{quote(short_id)}",
                                       str(attributes.get("type", "")),
                                       {f: attributes[f] for f in fields if f in attributes})
            rows.append({"id": item["id"], "values": [names.get(f, attributes.get(f, "")) for f in fields]})
        part["table"] = {"title": rule.get("title", ""), "fields": fields, "rows": rows}

    # -- revisions -------------------------------------------------------------

    def revision_info(self, revision: str) -> dict:
        try:
            answer = self.fetcher.client.get(
                f"/revisions/default/{quote(revision)}",
                **{"include": "author", "fields[revisions]": "@all", "fields[users]": "name"})
        except PolarionError as err:
            self.fetcher.log(f"warning: no details for revision {revision}: {err}")
            return {}
        data = answer.get("data") or {}
        attributes = data.get("attributes", {})
        author = _related(data, "author")
        return {
            "message": attributes.get("message", ""),
            "created": attributes.get("created", ""),
            "author": _user(author, _users(answer.get("included") or [])) if author else "",
        }


def _number(value) -> int:
    try:
        return int(value)
    except (TypeError, ValueError):
        return 0


def _related(item: dict, name: str) -> str:
    data = ((item.get("relationships") or {}).get(name) or {}).get("data") or {}
    return data.get("id", "")


def _users(included: list[dict]) -> dict[str, str]:
    return {u["id"]: u.get("attributes", {}).get("name") for u in included if u.get("type") == "users"}


def _user(user_id: str, users: dict[str, str]) -> str:
    return users.get(user_id) or user_id or "unknown"
