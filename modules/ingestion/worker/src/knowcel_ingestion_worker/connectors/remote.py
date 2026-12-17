"""A connector service as a `Source`: the runtime's view of a system it syncs
from, implemented over `/v1/changes` and `/v1/content` of the connector
contract (connector-api/openapi.yaml)."""

import base64
import binascii
import logging
from collections.abc import AsyncIterator
from datetime import datetime
from typing import Any

import httpx

from .model import ConnectorError, Record
from .spec import ConnectorSpec

log = logging.getLogger(__name__)

# Pages a listing may have at most, so that a service that never ends its
# cursors cannot hold a sync forever.
MAX_PAGES = 10_000
_MAX_MESSAGE = 300


class ItemGoneError(Exception):
    """The service no longer has the item (it was removed after it was listed)."""


async def call(http: httpx.AsyncClient, spec: ConnectorSpec, path: str, body: dict[str, Any]):
    """POSTs to the service of `spec`. Raises `ConnectorError` for what an
    administrator can act on: an unreachable service, a refused secret, a
    problem the service names. The message never repeats settings."""
    try:
        resp = await http.post(
            spec.url.rstrip("/") + path,
            json=body,
            headers={"Authorization": f"Bearer {spec.secret}"} if spec.secret else {},
        )
    except httpx.HTTPError as err:
        raise ConnectorError(
            f"the connector service cannot be reached: {type(err).__name__}"
        ) from err
    if resp.status_code < 300:
        return resp
    if resp.status_code in (401, 403):
        raise ConnectorError(f"the connector service refused its secret (HTTP {resp.status_code})")
    if resp.status_code == 404 and path == "/v1/content":
        raise ItemGoneError
    if resp.status_code == 422:
        raise ConnectorError(_message(resp) or "the connector service rejected the settings")
    if resp.status_code == 503:
        raise ConnectorError(_message(resp) or "the connector service is unavailable")
    raise ConnectorError(f"the connector service answered HTTP {resp.status_code}")


def _message(resp: httpx.Response) -> str:
    try:
        message = resp.json().get("message", "")
    except (ValueError, AttributeError):
        return ""
    return message[:_MAX_MESSAGE] if isinstance(message, str) else ""


class RemoteSource:
    """Lists the changes of one instance of a connector service."""

    def __init__(self, http: httpx.AsyncClient, spec: ConnectorSpec) -> None:
        self._http = http
        self._spec = spec
        self.complete = spec.complete

    async def list_changes(self, since: datetime | None) -> AsyncIterator[Record]:
        cursor: str | None = None
        for _ in range(MAX_PAGES):
            body: dict[str, Any] = {"settings": self._spec.settings}
            if since is not None:
                body["since"] = since.isoformat()
            if cursor:
                body["cursor"] = cursor
            resp = await call(self._http, self._spec, "/v1/changes", body)
            page = _json(resp)
            records = page.get("records") or []
            for raw in records:
                yield self._record(raw)
            cursor = page.get("next_cursor") or None
            if not cursor:
                return
            if not records:
                raise ConnectorError("the connector service sent an empty page with a cursor")
        raise ConnectorError("the connector service never ended its listing")

    def _record(self, raw: Any) -> Record:
        if not isinstance(raw, dict) or not isinstance(raw.get("external_id"), str):
            raise ConnectorError("the connector service sent a record without an external_id")
        external_id: str = raw["external_id"]
        data = None
        if raw.get("data") is not None:
            try:
                data = base64.b64decode(raw["data"], validate=True)
            except (binascii.Error, TypeError, ValueError) as err:
                raise ConnectorError(f"{external_id}: the content is not valid base64") from err
        return Record(
            external_id=external_id,
            filename=raw.get("filename") or "",
            title=raw.get("title") or "",
            content_type=raw.get("content_type") or "",
            data=data,
            load=None if data is not None or raw.get("deleted") else self._loader(external_id),
            source_url=raw.get("source_url") or "",
            metadata={str(k): str(v) for k, v in (raw.get("metadata") or {}).items()},
            version=raw.get("version") or "",
            deleted=bool(raw.get("deleted")),
        )

    def _loader(self, external_id: str):
        async def load() -> bytes:
            try:
                resp = await call(
                    self._http,
                    self._spec,
                    "/v1/content",
                    {"settings": self._spec.settings, "external_id": external_id},
                )
            except ItemGoneError:
                raise RuntimeError("the item was removed from the source while syncing") from None
            return resp.content

        return load


def _json(resp: httpx.Response) -> dict[str, Any]:
    try:
        page = resp.json()
    except ValueError:
        page = None
    if not isinstance(page, dict):
        raise ConnectorError("the connector service did not answer as a connector service")
    return page
