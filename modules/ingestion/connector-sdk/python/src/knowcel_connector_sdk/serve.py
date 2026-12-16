"""Runs a connector service."""

import os
from typing import Any

import uvicorn
from starlette.applications import Starlette

from .app import create_app
from .connector import Connector
from .registration import Registrar, RegistryConfig


def app_from_env(connector: type[Connector[Any]], env: dict[str, str] | None = None) -> Starlette:
    """The app of `connector`, configured from the environment: the secret from
    `KNOWCEL_CONNECTOR_SECRET` (for a service an administrator adds by URL) and
    self-registration when `KNOWCEL_REGISTRY_URL` is set."""
    env = dict(os.environ) if env is None else env
    config = RegistryConfig.from_env(env)
    return create_app(
        connector,
        secret=env.get("KNOWCEL_CONNECTOR_SECRET") or None,
        registrar=Registrar(config) if config else None,
    )


def serve(connector: type[Connector[Any]]) -> None:
    """Runs `connector` as a service on `KNOWCEL_CONNECTOR_HOST:KNOWCEL_CONNECTOR_PORT`
    (0.0.0.0:8080). Call it from the service's `__main__`."""
    uvicorn.run(
        app_from_env(connector),
        host=os.environ.get("KNOWCEL_CONNECTOR_HOST", "0.0.0.0"),
        port=int(os.environ.get("KNOWCEL_CONNECTOR_PORT", "8080")),
        log_level="info",
    )
