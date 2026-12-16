"""Self-registration of a connector service with Knowcelium.

On start the service announces itself to `KNOWCEL_REGISTRY_URL` with a
registration token an administrator issued, then sends a heartbeat. It stays
`pending` until an administrator approves it; the registry then hands it the
secret Knowcelium uses to call it, in the answer to a register or heartbeat
call. Until the registry is reachable the service retries with backoff.

The calls (`POST /v1/register`, `POST /v1/heartbeat`, both with
`Authorization: Bearer <registration token>` and a JSON body with the
service's `url`, and `info` for register) answer `{"status": "pending" |
"approved", "secret": "<secret>"}`; the secret comes with `approved`."""

import asyncio
import contextlib
import logging
import os
from collections.abc import AsyncIterator, Awaitable, Callable
from dataclasses import dataclass
from typing import Any

import httpx
import knowcel_connector_api as api

log = logging.getLogger(__name__)


class Secret:
    """The bearer secret the service accepts; it may arrive after start."""

    def __init__(self, value: str | None = None) -> None:
        self.value = value or None


@dataclass(frozen=True)
class RegistryConfig:
    registry_url: str
    token: str
    # The address Knowcelium reaches this service at (not necessarily the one it listens on).
    service_url: str
    heartbeat_seconds: float = 30.0
    # Backoff between failed attempts: doubles from `backoff_start` up to `backoff_max`.
    backoff_start: float = 1.0
    backoff_max: float = 60.0

    @classmethod
    def from_env(cls, env: dict[str, str] | None = None) -> "RegistryConfig | None":
        """The registration settings from the environment, or None when
        `KNOWCEL_REGISTRY_URL` is unset (the service is then added by URL)."""
        env = dict(os.environ) if env is None else env
        url = env.get("KNOWCEL_REGISTRY_URL", "").strip()
        if not url:
            return None
        token = env.get("KNOWCEL_REGISTRATION_TOKEN", "").strip()
        service_url = env.get("KNOWCEL_CONNECTOR_URL", "").strip()
        if not token or not service_url:
            raise ValueError(
                "KNOWCEL_REGISTRY_URL needs KNOWCEL_REGISTRATION_TOKEN (issued on the "
                "Connectors page) and KNOWCEL_CONNECTOR_URL (where Knowcelium reaches this service)"
            )
        return cls(
            registry_url=url.rstrip("/"),
            token=token,
            service_url=service_url,
            heartbeat_seconds=float(env.get("KNOWCEL_HEARTBEAT_SECONDS", "30")),
        )


Sleep = Callable[[float], Awaitable[None]]


class Registrar:
    """Registers the service and keeps it alive while `running` is open."""

    def __init__(
        self,
        config: RegistryConfig,
        *,
        client: httpx.AsyncClient | None = None,
        sleep: Sleep = asyncio.sleep,
    ) -> None:
        self.config = config
        self._client = client
        self._sleep = sleep
        # Whether the registry has accepted the registration.
        self.registered = False

    async def _post(
        self, client: httpx.AsyncClient, secret: Secret, path: str, body: dict[str, Any]
    ) -> bool:
        """One call; True when the registry answered. Updates the secret."""
        response = await client.post(
            f"{self.config.registry_url}{path}",
            json=body,
            headers={"Authorization": f"Bearer {self.config.token}"},
        )
        if response.status_code == 404 and path == "/v1/heartbeat":
            self.registered = False
            return False
        response.raise_for_status()
        answer = response.json()
        if answer.get("status") == "approved" and answer.get("secret"):
            secret.value = str(answer["secret"])
        return True

    async def run(self, info: api.Info, secret: Secret) -> None:
        """Registers (retrying with backoff while the registry is unreachable or
        refuses), then sends heartbeats until cancelled. A heartbeat the
        registry does not know registers again."""
        owns = self._client is None
        client = self._client or httpx.AsyncClient(timeout=10)
        delay = self.config.backoff_start
        try:
            while True:
                try:
                    if not self.registered:
                        body = {
                            "url": self.config.service_url,
                            "info": info.model_dump(mode="json", exclude_none=True),
                        }
                        self.registered = await self._post(client, secret, "/v1/register", body)
                        log.info("registered with %s", self.config.registry_url)
                    else:
                        await self._post(
                            client, secret, "/v1/heartbeat", {"url": self.config.service_url}
                        )
                    delay = self.config.backoff_start
                    await self._sleep(self.config.heartbeat_seconds)
                except httpx.HTTPError as err:
                    log.warning(
                        "registry %s: %s; retrying in %.0fs", self.config.registry_url, err, delay
                    )
                    await self._sleep(delay)
                    delay = min(delay * 2, self.config.backoff_max)
        finally:
            if owns:
                await client.aclose()

    @contextlib.asynccontextmanager
    async def running(self, info: api.Info, secret: Secret) -> AsyncIterator[None]:
        task = asyncio.create_task(self.run(info, secret))
        try:
            yield
        finally:
            task.cancel()
            with contextlib.suppress(asyncio.CancelledError):
                await task
