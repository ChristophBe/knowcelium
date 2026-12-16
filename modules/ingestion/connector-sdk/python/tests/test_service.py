import base64
from collections.abc import AsyncIterator
from datetime import datetime
from typing import Any

import httpx
import pytest
from knowcel_connector_sdk import Connector, ConnectorError, Record, Snippet, create_app
from knowcel_connector_sdk.app import PAGE_SIZE
from pydantic import BaseModel, ConfigDict, SecretStr

SECRET = "s3cret"
HEADERS = {"Authorization": f"Bearer {SECRET}"}


class Settings(BaseModel):
    model_config = ConfigDict(extra="forbid")

    url: str
    token: SecretStr = SecretStr("")


class Notes(Connector[Settings]):
    kind = "notes"
    title = "Notes"
    description = "Test notes"
    version = "1.2"
    config_model = Settings
    complete = True
    count = 3
    seen_since: list[datetime | None] = []  # noqa: RUF012

    async def list_changes(self, since: datetime | None) -> AsyncIterator[Record]:
        self.seen_since.append(since)
        if self.config.url == "broken":
            raise ConnectorError("the token is wrong")
        if self.config.url == "crash":
            raise RuntimeError("boom")
        for i in range(self.count):
            yield Record(
                external_id=f"n{i}",
                filename=f"n{i}.md",
                data=f"note {i}".encode(),
                metadata={"a": "b"},
            )
        yield Record(external_id="big", filename="big.bin", data=bytes(2 << 20))
        yield Record(external_id="lazy", filename="lazy.md", load=_load)
        yield Record(external_id="gone", deleted=True)

    async def check(self) -> None:
        if self.config.url == "down":
            raise ConnectorError("cannot reach the source")

    async def search(self, query: str, limit: int) -> list[Snippet]:
        return [Snippet(text=f"{query} {i}", source_url="https://x/" + str(i)) for i in range(10)]


async def _load() -> bytes:
    return b"lazily"


class SyncOnly(Connector[Settings]):
    kind = "sync_only"
    title = "Sync only"
    config_model = Settings

    async def list_changes(self, since: datetime | None) -> AsyncIterator[Record]:
        for i in range(PAGE_SIZE * 2 + 5):
            yield Record(external_id=str(i), data=b"x")


def client(connector: type[Connector[Any]] = Notes, secret: str | None = SECRET):
    app = create_app(connector, secret=secret)
    return httpx.AsyncClient(transport=httpx.ASGITransport(app=app), base_url="http://svc")


OK = {"url": "https://example.com"}


async def post(
    c: httpx.AsyncClient, path: str, body: dict[str, Any], headers: dict[str, str] = HEADERS
):
    return await c.post(path, json=body, headers=headers)


async def test_info_describes_the_connector():
    async with client() as c:
        info = (await c.get("/v1/info", headers=HEADERS)).json()
    assert info["kind"] == "notes"
    assert info["capabilities"] == ["sync", "search"]
    assert info["complete"] is True
    assert info["contract_versions"] == ["v1"]
    assert info["settings_schema"]["properties"]["token"]["writeOnly"] is True


async def test_sync_only_connector_does_not_offer_search():
    async with client(SyncOnly) as c:
        info = (await c.get("/v1/info", headers=HEADERS)).json()
        assert info["capabilities"] == ["sync"]
        assert info["complete"] is False
        assert (
            await post(c, "/v1/search", {"settings": OK, "query": "q", "limit": 1})
        ).status_code == 501


@pytest.mark.parametrize(
    "headers", [{}, {"Authorization": "Bearer nope"}, {"Authorization": SECRET}]
)
async def test_wrong_secret_is_refused(headers: dict[str, str]):
    async with client() as c:
        assert (await c.get("/v1/info", headers=headers)).status_code == 401
        assert (await post(c, "/v1/validate", {"settings": OK}, headers)).status_code == 401


async def test_no_secret_known_refuses_everything_but_health():
    async with client(secret=None) as c:
        assert (await c.get("/v1/info", headers=HEADERS)).status_code == 401
        assert (await c.get("/healthz")).status_code == 200


async def test_validate_reports_problems_as_data():
    async with client() as c:
        good = (await post(c, "/v1/validate", {"settings": OK})).json()
        assert good == {"valid": True}
        bad = (await post(c, "/v1/validate", {"settings": {"nope": 1}})).json()
        assert bad["valid"] is False
        assert {p["setting"] for p in bad["problems"]} == {"url", "nope"}
        down = await post(c, "/v1/validate", {"settings": {"url": "down"}})
        assert down.json() == {"valid": False, "problems": [{"message": "cannot reach the source"}]}
        assert (await post(c, "/v1/validate", {"nosettings": 1})).status_code == 422


async def test_changes_pages_records_and_keeps_since():
    Notes.count = PAGE_SIZE + 2
    try:
        async with client() as c:
            first = (
                await post(c, "/v1/changes", {"settings": OK, "since": "2026-01-01T00:00:00Z"})
            ).json()
            assert len(first["records"]) == PAGE_SIZE
            second = (
                await post(c, "/v1/changes", {"settings": OK, "cursor": first["next_cursor"]})
            ).json()
            assert "next_cursor" not in second
            assert [r["external_id"] for r in second["records"]] == [
                "n100",
                "n101",
                "big",
                "lazy",
                "gone",
            ]
    finally:
        Notes.count = 3
    assert Notes.seen_since[-2] is not None


async def test_records_carry_data_only_when_small_and_loaded():
    async with client() as c:
        page = (await post(c, "/v1/changes", {"settings": OK})).json()
    records = {r["external_id"]: r for r in page["records"]}
    assert base64.b64decode(records["n0"]["data"]) == b"note 0"
    assert records["n0"]["metadata"] == {"a": "b"}
    assert "data" not in records["big"]
    assert "data" not in records["lazy"]
    assert records["gone"] == {"external_id": "gone", "deleted": True}


async def test_a_foreign_cursor_is_a_problem_of_the_connector():
    async with client() as c:
        response = await post(c, "/v1/changes", {"settings": OK, "cursor": "!!"})
        assert response.status_code == 422
        negative = base64.urlsafe_b64encode(b"-1").decode()
        assert (
            await post(c, "/v1/changes", {"settings": OK, "cursor": negative})
        ).status_code == 422


async def test_connector_errors_and_crashes_map_to_the_contract():
    async with client() as c:
        broken = await post(c, "/v1/changes", {"settings": {"url": "broken"}})
        assert broken.status_code == 422
        assert broken.json() == {"code": "connector_error", "message": "the token is wrong"}
        crashed = await post(c, "/v1/changes", {"settings": {"url": "crash"}})
        assert crashed.status_code == 503
        assert "boom" not in crashed.text
        invalid = await post(c, "/v1/changes", {"settings": {"zzz": 1}})
        assert invalid.status_code == 422
        assert "invalid settings" in invalid.json()["message"]


async def test_content_reads_a_listed_item_and_404s_an_unknown_one():
    async with client() as c:
        lazy = await post(c, "/v1/content", {"settings": OK, "external_id": "lazy"})
        assert (lazy.status_code, lazy.content) == (200, b"lazily")
        assert (
            len((await post(c, "/v1/content", {"settings": OK, "external_id": "big"})).content)
            == 2 << 20
        )
        assert (
            await post(c, "/v1/content", {"settings": OK, "external_id": "gone"})
        ).status_code == 404
        assert (
            await post(c, "/v1/content", {"settings": OK, "external_id": "zz"})
        ).status_code == 404


async def test_search_honours_the_limit():
    async with client() as c:
        body = (await post(c, "/v1/search", {"settings": OK, "query": "q", "limit": 3})).json()
    assert [s["text"] for s in body["snippets"]] == ["q 0", "q 1", "q 2"]
    assert "title" not in body["snippets"][0]
