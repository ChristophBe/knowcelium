"""The conformance kit passes a correct service and fails the broken ones."""

import json
from typing import Any

import httpx
import pytest
from knowcel_connector_sdk import create_app
from knowcel_connector_sdk.testkit import check_service

from .test_service import OK, SECRET, Notes, SyncOnly

INFO = {
    "kind": "fake",
    "title": "Fake",
    "contract_versions": ["v1"],
    "capabilities": ["sync", "search"],
    "complete": False,
    "settings_schema": {"type": "object"},
}


class Fake:
    """A hand-written service that can be broken in one way at a time."""

    def __init__(self, **flaws: Any) -> None:
        self.flaws = flaws

    def __call__(self, request: httpx.Request) -> httpx.Response:
        f = self.flaws
        path = request.url.path
        if request.headers.get("authorization") != f"Bearer {SECRET}" and not f.get("open"):
            return httpx.Response(401, json={"code": "unauthorized", "message": "no"})
        body = json.loads(request.content) if request.content else {}
        if path == "/v1/info":
            return httpx.Response(200, json=f.get("info", INFO))
        if path == "/v1/validate":
            bad = "bad" in body["settings"] and not f.get("accept_all")
            return httpx.Response(
                200,
                json={"valid": not bad, "problems": [{"message": "bad"}] if bad else []},
            )
        if path == "/v1/changes":
            return self.changes(body)
        if path == "/v1/content":
            if body["external_id"] == "a" and f.get("no_content"):
                return httpx.Response(500)
            return httpx.Response(200 if body["external_id"] in "ab" else f.get("missing", 404))
        if path == "/v1/search":
            limit = body["limit"]
            n = 5 if f.get("ignore_limit") else limit
            snippets = [{"text": "t", "source_url": "https://x"}] * n
            return httpx.Response(200, json={"snippets": snippets})
        return httpx.Response(404)

    def changes(self, body: dict[str, Any]) -> httpx.Response:
        f = self.flaws
        if "records" in f:
            pages = f["records"]
        else:
            pages = [[{"external_id": "a"}], [{"external_id": "b", "data": "eA=="}]]
        index = int(body.get("cursor", 0))
        if f.get("endless"):
            page = {"records": [{"external_id": str(index)}], "next_cursor": str(index + 1)}
            return httpx.Response(200, json=page)
        page = {"records": pages[index]}
        if index + 1 < len(pages):
            page["next_cursor"] = str(index + 1)
        return httpx.Response(200, json=page)


async def check(fake: Fake, **kwargs: Any):
    app_client = httpx.AsyncClient(transport=httpx.MockTransport(fake), base_url="http://svc")
    # check_service builds its own client from a URL; route that through the fake.
    original = httpx.AsyncClient
    try:
        httpx.AsyncClient = lambda **kw: original(
            transport=httpx.MockTransport(fake), base_url=kw["base_url"], timeout=1
        )
        return await check_service(
            "http://svc", secret=SECRET, settings={}, invalid=[{"bad": 1}], **kwargs
        )
    finally:
        httpx.AsyncClient = original
        await app_client.aclose()


async def test_a_correct_service_passes():
    info = await check(Fake())
    assert info.kind == "fake"


async def test_the_sdk_passes_its_own_kit():
    await check_service(
        create_app(Notes, secret=SECRET), secret=SECRET, settings=OK, invalid=[{"zzz": 1}]
    )
    await check_service(
        create_app(SyncOnly, secret=SECRET), secret=SECRET, settings=OK, invalid=[{}]
    )


@pytest.mark.parametrize(
    ("flaws", "message"),
    [
        (
            {"records": [[{"external_id": "a"}], [{"external_id": "a"}]]},
            "more than once",
        ),
        ({"ignore_limit": True}, "limit is ignored"),
        ({"open": True}, "401"),
        ({"accept_all": True}, "accepts the invalid settings"),
        ({"records": [[{"external_id": ""}]]}, "empty external_id"),
        ({"records": [[{"external_id": "a", "data": "!!"}]]}, "not base64"),
        ({"records": [[{"external_id": "a"}], [], [{"external_id": "b"}]]}, "empty page"),
        ({"endless": True}, "did not end"),
        ({"no_content": True}, "listed without data"),
        ({"missing": 200}, "unknown item"),
        ({"info": {**INFO, "contract_versions": ["v2"]}}, "does not list v1"),
        ({"info": {**INFO, "capabilities": []}}, "capabilities is empty"),
        ({"info": {"kind": "x"}}, "not a valid Info"),
        ({"info": {**INFO, "capabilities": ["sync"]}}, "must answer 501"),
    ],
)
async def test_a_broken_service_fails(flaws: dict[str, Any], message: str):
    with pytest.raises(AssertionError, match=message):
        await check(Fake(**flaws))
