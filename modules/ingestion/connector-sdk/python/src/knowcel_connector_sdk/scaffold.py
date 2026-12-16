"""Creates a connector service from the template: `task connector:new -- <name>`.

Writes `connectors/<name>/` with the connector, its entry point, a passing
contract test, a Dockerfile and a compose snippet."""

import keyword
import re
from pathlib import Path

NAME = re.compile(r"[a-z][a-z0-9_]{0,31}")


class ScaffoldError(Exception):
    """The service cannot be created; the message says why."""


PYPROJECT = """[project]
name = "knowcel-connector-{dash}"
version = "0.1.0"
description = "Knowcelium connector service: {name}"
requires-python = ">=3.13"
dependencies = ["knowcel-connector-sdk"]

[tool.uv.sources]
knowcel-connector-sdk = {{ workspace = true }}

[build-system]
requires = ["hatchling"]
build-backend = "hatchling.build"

[tool.hatch.build.targets.wheel]
packages = ["src/knowcel_connector_{name}"]
"""

INIT = '''"""The {name} connector service."""
'''

MAIN = '''"""Runs the service: `python -m knowcel_connector_{name}`."""

from knowcel_connector_sdk import serve

from .connector import {cls}Connector

if __name__ == "__main__":
    serve({cls}Connector)
'''

CONNECTOR = '''"""The {name} connector. TODO: say what it syncs."""

from collections.abc import AsyncIterator
from datetime import datetime

from knowcel_connector_sdk import Connector, Record
from pydantic import BaseModel, ConfigDict


class {cls}Settings(BaseModel):
    """The settings of one instance, as an administrator enters them. Use
    `pydantic.SecretStr` for a secret: Knowcelium then stores it encrypted."""

    model_config = ConfigDict(extra="forbid")

    # TODO: replace with the settings your source needs (url, token, ...).
    greeting: str = "Hello"


class {cls}Connector(Connector[{cls}Settings]):
    kind = "{name}"
    title = "{title}"
    config_model = {cls}Settings
    # TODO: True when list_changes always lists every item, so that missing ones are deleted.
    complete = True

    async def list_changes(self, since: datetime | None) -> AsyncIterator[Record]:
        # TODO: list the items of your source; `since` is the start of the last
        # successful sync, or None for the first.
        yield Record(
            external_id="hello",
            filename="hello.md",
            title="Hello",
            data=f"{{self.config.greeting}} from the {name} connector.".encode(),
            version="1",
        )
'''

TEST = """from knowcel_connector_{name}.connector import {cls}Connector
from knowcel_connector_sdk import create_app
from knowcel_connector_sdk.testkit import check_service

SECRET = "test-secret"


async def test_{name}_meets_the_connector_contract():
    await check_service(
        create_app({cls}Connector, secret=SECRET),
        secret=SECRET,
        settings={{"greeting": "Hi"}},
        invalid=[{{"unknown": 1}}],
    )
"""

DOCKERFILE = """# Image of the {name} connector service. Build from the repository root:
#   docker build -f connectors/{name}/Dockerfile -t knowcel-connector-{dash} .
FROM python:3.13-slim
RUN pip install --no-cache-dir uv==0.11.14
ENV UV_LINK_MODE=copy \\
    UV_COMPILE_BYTECODE=1 \\
    UV_PROJECT_ENVIRONMENT=/opt/venv \\
    PATH=/opt/venv/bin:$PATH \\
    PYTHONUNBUFFERED=1
WORKDIR /app
COPY pyproject.toml uv.lock .python-version ./
COPY connector-api/python connector-api/python
COPY modules/ingestion/connector-sdk/python modules/ingestion/connector-sdk/python
COPY connectors/{name} connectors/{name}
RUN uv sync --frozen --no-dev --package knowcel-connector-{dash}
USER nobody
EXPOSE 8080
CMD ["python", "-m", "knowcel_connector_{name}"]
"""

COMPOSE = """# Add to a compose file that runs next to Knowcelium (see docs/connectors.md).
# Issue a registration token on the Connectors page, then approve the service there.
services:
  connector-{dash}:
    build:
      context: .
      dockerfile: connectors/{name}/Dockerfile
    environment:
      KNOWCEL_REGISTRY_URL: http://ingestion:8090
      KNOWCEL_REGISTRATION_TOKEN: ${{KNOWCEL_REGISTRATION_TOKEN}}
      # Where Knowcelium reaches this service.
      KNOWCEL_CONNECTOR_URL: http://connector-{dash}:8080
    restart: unless-stopped
"""


def scaffold(root: Path, name: str) -> Path:
    """Writes `connectors/<name>` under `root`; returns its directory."""
    if not NAME.fullmatch(name) or keyword.iskeyword(name):
        raise ScaffoldError(
            f"{name!r} is not a usable name: lowercase letters, digits and _, "
            "starting with a letter, at most 32 characters"
        )
    target = root / "connectors" / name
    if target.exists():
        raise ScaffoldError(f"{target} already exists")
    values = {
        "name": name,
        "dash": name.replace("_", "-"),
        "cls": "".join(part.capitalize() for part in name.split("_")),
        "title": " ".join(part.capitalize() for part in name.split("_")),
    }
    package = target / "src" / f"knowcel_connector_{name}"
    files = {
        target / "pyproject.toml": PYPROJECT,
        target / "Dockerfile": DOCKERFILE,
        target / "compose.snippet.yaml": COMPOSE,
        package / "__init__.py": INIT,
        package / "__main__.py": MAIN,
        package / "connector.py": CONNECTOR,
        target / "tests" / "test_connector.py": TEST,
    }
    for path, template in files.items():
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(template.format(**values), encoding="utf-8")
    return target
