"""Minimal read-only client for the Polarion REST API (v1), stdlib only."""

from __future__ import annotations

import json
import time
import urllib.error
import urllib.parse
import urllib.request

PAGE_SIZE = 100
RETRY_STATUS = {429, 502, 503, 504}


class PolarionError(Exception):
    """A request to Polarion failed."""

    def __init__(self, message: str, status: int | None = None):
        super().__init__(message)
        self.status = status


def quote(segment: str) -> str:
    """Quote one URL path segment (document names may contain spaces or '/')."""
    return urllib.parse.quote(segment, safe="")


class _NoCrossHostAuth(urllib.request.HTTPRedirectHandler):
    """Never forward the access token to another host on redirect."""

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        new = super().redirect_request(req, fp, code, msg, headers, newurl)
        if new is not None:
            old, target = urllib.parse.urlsplit(req.full_url), urllib.parse.urlsplit(newurl)
            if (old.scheme, old.netloc) != (target.scheme, target.netloc):
                new.remove_header("Authorization")
        return new


class PolarionClient:
    def __init__(self, base_url: str, token: str, retries: int = 4, timeout: float = 60):
        base_url = base_url.rstrip("/")
        if not base_url.endswith("/rest/v1"):
            if not base_url.endswith("/polarion"):
                base_url += "/polarion"
            base_url += "/rest/v1"
        self.api = base_url
        self._token = token
        self._retries = retries
        self._timeout = timeout
        self._opener = urllib.request.build_opener(_NoCrossHostAuth)

    def _open(self, url: str, accept: str) -> bytes:
        request = urllib.request.Request(
            url, headers={"Authorization": f"Bearer {self._token}", "Accept": accept}
        )
        for attempt in range(self._retries + 1):
            try:
                with self._opener.open(request, timeout=self._timeout) as response:
                    return response.read()
            except urllib.error.HTTPError as err:
                if err.code not in RETRY_STATUS or attempt == self._retries:
                    raise PolarionError(f"HTTP {err.code} for {url}", err.code) from err
            except (urllib.error.URLError, TimeoutError) as err:
                if attempt == self._retries:
                    raise PolarionError(f"cannot reach {url}: {err}") from err
            time.sleep(2**attempt)
        raise AssertionError("unreachable")

    def _url(self, path: str, params: dict[str, str]) -> str:
        query = urllib.parse.urlencode(params)
        return f"{self.api}{path}?{query}" if query else f"{self.api}{path}"

    def get(self, path: str, **params: str) -> dict:
        body = self._open(self._url(path, params), "application/json")
        try:
            return json.loads(body)
        except ValueError as err:
            raise PolarionError(f"non-JSON answer for {path} (wrong URL or login page?)") from err

    def get_all(self, path: str, **params: str) -> tuple[list[dict], list[dict]]:
        """Fetch all pages of a collection; returns (data, included)."""
        data: list[dict] = []
        included: list[dict] = []
        page = 1
        while True:
            answer = self.get(path, **params, **{"page[size]": str(PAGE_SIZE), "page[number]": str(page)})
            data.extend(answer.get("data") or [])
            included.extend(answer.get("included") or [])
            # The server may cap page[size] below our request, so trust links.next only.
            if not (answer.get("links") or {}).get("next"):
                return data, included
            page += 1

    def download(self, path: str, **params: str) -> bytes:
        return self._open(self._url(path, params), "application/octet-stream, */*")
