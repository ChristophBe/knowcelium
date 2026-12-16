import asyncio
from typing import Any

import httpx
import knowcel_connector_api as api
import pytest
from knowcel_connector_sdk.registration import Registrar, RegistryConfig, Secret
from knowcel_connector_sdk.serve import app_from_env

from .test_service import HEADERS, SECRET, Notes

INFO = api.Info(
    kind="notes",
    title="Notes",
    contract_versions=["v1"],
    capabilities=[api.Capability.sync],
    complete=False,
    settings_schema={"type": "object"},
)


def config(**overrides: Any) -> RegistryConfig:
    return RegistryConfig(
        registry_url="http://knowcelium:8090",
        token="reg-token",
        service_url="http://notes:8080",
        **overrides,
    )


class Registry:
    """A fake registry: refuses while `down`, approves after `approve_after` calls."""

    def __init__(self, *, fail: int = 0, unknown_heartbeat: bool = False) -> None:
        self.fail = fail
        self.unknown_heartbeat = unknown_heartbeat
        self.calls: list[tuple[str, dict[str, Any], str]] = []

    def __call__(self, request: httpx.Request) -> httpx.Response:
        import json

        body = json.loads(request.content)
        self.calls.append((request.url.path, body, request.headers["authorization"]))
        if self.fail:
            self.fail -= 1
            raise httpx.ConnectError("not reachable")
        if request.url.path == "/v1/heartbeat" and self.unknown_heartbeat:
            self.unknown_heartbeat = False
            return httpx.Response(404)
        if request.url.path == "/v1/heartbeat":
            return httpx.Response(200, json={"status": "approved", "secret": "issued"})
        return httpx.Response(200, json={"status": "pending"})


class Clock:
    """Replaces asyncio.sleep: records the delays and stops the loop after `limit`."""

    def __init__(self, limit: int) -> None:
        self.delays: list[float] = []
        self.limit = limit

    async def __call__(self, delay: float) -> None:
        self.delays.append(delay)
        if len(self.delays) >= self.limit:
            raise asyncio.CancelledError


async def run(registry: Registry, secret: Secret, sleeps: int) -> Clock:
    clock = Clock(sleeps)
    async with httpx.AsyncClient(transport=httpx.MockTransport(registry)) as http:
        registrar = Registrar(config(), client=http, sleep=clock)
        with pytest.raises(asyncio.CancelledError):
            await registrar.run(INFO, secret)
    return clock


async def test_registration_retries_with_backoff_while_knowcelium_is_unreachable():
    registry = Registry(fail=4)
    secret = Secret()
    clock = await run(registry, secret, sleeps=7)
    assert clock.delays[:5] == [1.0, 2.0, 4.0, 8.0, 30.0]
    paths = [path for path, _, _ in registry.calls]
    assert paths[:5] == ["/v1/register"] * 5
    assert paths[5] == "/v1/heartbeat"
    assert all(auth == "Bearer reg-token" for _, _, auth in registry.calls)
    assert registry.calls[4][1]["url"] == "http://notes:8080"
    assert registry.calls[4][1]["info"]["kind"] == "notes"
    # approval arrives with a heartbeat
    assert secret.value == "issued"


async def test_backoff_is_capped():
    registry = Registry(fail=100)
    clock = Clock(9)
    async with httpx.AsyncClient(transport=httpx.MockTransport(registry)) as http:
        registrar = Registrar(config(backoff_max=10), client=http, sleep=clock)
        with pytest.raises(asyncio.CancelledError):
            await registrar.run(INFO, Secret())
    assert max(clock.delays) == 10


async def test_an_unknown_heartbeat_registers_again():
    registry = Registry(unknown_heartbeat=True)
    await run(registry, Secret(), sleeps=4)
    assert [p for p, _, _ in registry.calls][:4] == [
        "/v1/register",
        "/v1/heartbeat",
        "/v1/register",
        "/v1/heartbeat",
    ]


async def test_the_app_registers_while_it_runs_and_uses_the_issued_secret():
    registry = Registry()
    http = httpx.AsyncClient(transport=httpx.MockTransport(registry))
    registrar = Registrar(config(heartbeat_seconds=0.01), client=http)
    from knowcel_connector_sdk import create_app

    app = create_app(Notes, registrar=registrar)
    async with app.router.lifespan_context(app):
        for _ in range(100):
            if len(registry.calls) > 1:
                break
            await asyncio.sleep(0.01)
        transport = httpx.ASGITransport(app=app)
        async with httpx.AsyncClient(transport=transport, base_url="http://svc") as c:
            assert (
                await c.get("/v1/info", headers={"Authorization": "Bearer issued"})
            ).status_code == 200
            assert (await c.get("/v1/info", headers=HEADERS)).status_code == 401
    await http.aclose()
    assert registry.calls[0][0] == "/v1/register"


async def test_the_registrar_owns_its_client_when_given_none():
    registrar = Registrar(config(backoff_start=0.001))
    async with registrar.running(INFO, Secret()):
        await asyncio.sleep(0.01)  # nothing listens on knowcelium:8090


def test_config_from_env():
    assert RegistryConfig.from_env({}) is None
    cfg = RegistryConfig.from_env(
        {
            "KNOWCEL_REGISTRY_URL": "http://k:1/",
            "KNOWCEL_REGISTRATION_TOKEN": "t",
            "KNOWCEL_CONNECTOR_URL": "http://me:8080",
            "KNOWCEL_HEARTBEAT_SECONDS": "5",
        }
    )
    assert cfg
    assert (cfg.registry_url, cfg.token, cfg.heartbeat_seconds) == ("http://k:1", "t", 5.0)
    with pytest.raises(ValueError, match="KNOWCEL_REGISTRATION_TOKEN"):
        RegistryConfig.from_env({"KNOWCEL_REGISTRY_URL": "http://k:1"})


async def test_app_from_env_uses_the_static_secret():
    app = app_from_env(Notes, {"KNOWCEL_CONNECTOR_SECRET": SECRET})
    async with httpx.AsyncClient(
        transport=httpx.ASGITransport(app=app), base_url="http://svc"
    ) as c:
        assert (await c.get("/v1/info", headers=HEADERS)).status_code == 200
