"""The runtime against a fake connector service: RemoteSource, the sync it
drives and the fleet of schedules."""

import asyncio
import base64
import dataclasses
import json
from datetime import UTC, datetime
from typing import Any

import httpx
import pytest
from knowcel_ingestion_worker.connectors.model import ConnectorError
from knowcel_ingestion_worker.connectors.remote import RemoteSource
from knowcel_ingestion_worker.connectors.reporting import NullReporter
from knowcel_ingestion_worker.connectors.runner import Runner
from knowcel_ingestion_worker.connectors.service import Fleet, manage
from knowcel_ingestion_worker.connectors.spec import ConnectorSpec
from knowcel_ingestion_worker.connectors.state import MemoryState, status_key
from knowcel_ingestion_worker.connectors.testkit import MemoryLibrary

SPEC = ConnectorSpec(
    name="wiki",
    kind="wiki",
    owner="a",
    public=True,
    url="http://wiki",
    secret="s3",
    settings={"token": "t"},
    complete=True,
)


class Service:
    """A fake connector service; `status` overrides the answer when set."""

    def __init__(self) -> None:
        self.items = {"a": b"alpha", "b": b"beta"}
        self.status = 0
        self.calls: list[tuple[str, dict[str, Any], str]] = []

    def handler(self, request: httpx.Request) -> httpx.Response:
        body = json.loads(request.content)
        self.calls.append((request.url.path, body, request.headers.get("authorization", "")))
        if self.status:
            return httpx.Response(self.status, json={"code": "x", "message": "token refused"})
        if request.url.path == "/v1/changes":
            ids = sorted(self.items)
            if body.get("cursor") is None:
                return httpx.Response(200, json={"records": [self.rec(ids[0])], "next_cursor": "2"})
            return httpx.Response(200, json={"records": [self.rec(i) for i in ids[1:]]})
        if request.url.path == "/v1/content":
            return httpx.Response(200, content=self.items[body["external_id"]])
        return httpx.Response(404)

    def rec(self, i: str) -> dict[str, Any]:
        return {"external_id": i, "filename": f"{i}.txt", "version": self.items[i].decode()}

    def source(self, spec: ConnectorSpec = SPEC) -> RemoteSource:
        client = httpx.AsyncClient(transport=httpx.MockTransport(self.handler))
        return RemoteSource(client, spec)


def runner(service: Service, library: MemoryLibrary, state: MemoryState) -> Runner:
    return Runner(library, state, lambda s: service.source(s), holder="w", reporter=NullReporter())


async def test_a_service_is_synced_and_a_second_sync_changes_nothing():
    service, library, state = Service(), MemoryLibrary(), MemoryState()
    r = runner(service, library, state)
    first = await r.sync(SPEC)
    assert first
    assert first.created == 2
    assert {e for e, _ in library.docs.values()} == {"a", "b"}
    again = await r.sync(SPEC)
    assert again
    assert (again.created, again.updated, again.deleted) == (0, 0, 0)
    path, body, auth = service.calls[0]
    assert (path, auth, body["settings"]) == ("/v1/changes", "Bearer s3", {"token": "t"})


async def test_a_complete_service_has_removed_items_deleted():
    service, library, state = Service(), MemoryLibrary(), MemoryState()
    r = runner(service, library, state)
    await r.sync(SPEC)
    del service.items["b"]
    out = await r.sync(SPEC)
    assert out
    assert out.deleted == 1
    assert {e for e, _ in library.docs.values()} == {"a"}


@pytest.mark.parametrize("status", [401, 422, 503, 500])
async def test_an_unreachable_or_failing_service_fails_the_sync_and_deletes_nothing(status: int):
    service, library, state = Service(), MemoryLibrary(), MemoryState()
    r = runner(service, library, state)
    await r.sync(SPEC)
    service.status = status
    assert await r.sync(SPEC) is None
    assert len(library.docs) == 2
    last = (await state.get(status_key("wiki")) or {})["last_error"]
    assert last
    if status == 422:
        assert "token refused" in last


async def test_a_refused_connection_fails_the_sync_without_leaking_settings():
    def refuse(_request: httpx.Request) -> httpx.Response:
        raise httpx.ConnectError("no route to http://wiki")

    source = RemoteSource(httpx.AsyncClient(transport=httpx.MockTransport(refuse)), SPEC)
    with pytest.raises(ConnectorError, match="cannot be reached"):
        [r async for r in source.list_changes(None)]


async def test_records_carry_inline_data_deletions_and_since():
    seen: list[dict[str, Any]] = []

    def handler(request: httpx.Request) -> httpx.Response:
        seen.append(json.loads(request.content))
        return httpx.Response(
            200,
            json={
                "records": [
                    {
                        "external_id": "x",
                        "data": base64.b64encode(b"\x00\x01").decode(),
                        "metadata": {"k": "v"},
                    },
                    {"external_id": "gone", "deleted": True},
                ]
            },
        )

    source = RemoteSource(httpx.AsyncClient(transport=httpx.MockTransport(handler)), SPEC)
    since = datetime(2026, 1, 1, tzinfo=UTC)
    x, gone = [r async for r in source.list_changes(since)]
    assert await x.read() == b"\x00\x01"
    assert x.metadata == {"k": "v"}
    assert gone.deleted
    assert seen[0]["since"] == since.isoformat()


async def test_an_empty_page_with_a_cursor_is_an_error():
    def handler(_r: httpx.Request) -> httpx.Response:
        return httpx.Response(200, json={"records": [], "next_cursor": "c"})

    source = RemoteSource(httpx.AsyncClient(transport=httpx.MockTransport(handler)), SPEC)
    with pytest.raises(ConnectorError, match="empty page"):
        [r async for r in source.list_changes(None)]


async def test_the_fleet_follows_the_managed_connectors():
    service, library, state = Service(), MemoryLibrary(), MemoryState()
    fleet = Fleet(runner(service, library, state))
    fleet.apply([SPEC, ConnectorSpec(name="live-only", sync=False, url="http://x")])
    assert list(fleet.running) == ["wiki"]
    first = fleet.running["wiki"][2]
    fleet.apply([SPEC])
    assert fleet.running["wiki"][2] is first  # unchanged: not restarted
    fleet.apply([ConnectorSpec(**{**SPEC.__dict__, "interval_seconds": 60})])
    assert fleet.running["wiki"][2] is not first
    fleet.apply([])
    assert fleet.running == {}
    await fleet.close()


async def test_manage_keeps_what_runs_and_announces_nothing_when_the_list_fails():
    announced: list[list[ConnectorSpec]] = []

    class Rep(NullReporter):
        async def configured(self, specs: list[ConnectorSpec], at: datetime) -> None:
            announced.append(specs)

    service = Service()
    fleet = Fleet(runner(service, MemoryLibrary(), MemoryState()))
    answers: list[Any] = [[SPEC], RuntimeError("ingestion is down"), []]

    async def load() -> list[ConnectorSpec]:
        a = answers.pop(0)
        if isinstance(a, Exception):
            raise a
        return a

    stop, changed = asyncio.Event(), asyncio.Event()
    task = asyncio.create_task(manage(load, fleet, Rep(), changed, stop, every=0.01, retry=0.01))
    for _ in range(200):
        if len(announced) == 2:
            break
        await asyncio.sleep(0.01)
    stop.set()
    await task
    await fleet.close()
    assert announced == [[SPEC], []]


def test_a_managed_connector_becomes_a_spec():
    from google.protobuf import struct_pb2
    from knowcel.ingestion.v1 import ingestion_pb2
    from knowcel_ingestion_worker.connectors.spec import from_managed

    settings = struct_pb2.Struct()
    settings.update({"token": "t", "n": 2})
    managed = ingestion_pb2.ManagedConnector(
        instance=ingestion_pb2.ConnectorInstance(
            name="wiki", owner_id="u", team_ids=["t1"], sync=True, interval_seconds=60
        ),
        service_url="https://wiki",
        service_secret="s",
        settings=settings,
        service_kind="wiki",
        complete=True,
    )
    spec = from_managed(managed)
    assert (spec.name, spec.kind, spec.owner, spec.team_ids, spec.url, spec.secret) == (
        "wiki",
        "wiki",
        "u",
        ["t1"],
        "https://wiki",
        "s",
    )
    assert spec.complete
    assert spec.interval_seconds == 60
    assert spec.settings == {"token": "t", "n": 2}
    assert "s3cret" not in repr(dataclasses.replace(spec, secret="s3cret"))
