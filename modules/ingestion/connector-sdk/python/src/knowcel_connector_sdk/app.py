"""The ASGI app that serves the connector contract (connector-api/openapi.yaml)
for one `Connector` class."""

import base64
import binascii
import contextlib
import hmac
import logging
from collections.abc import AsyncGenerator, AsyncIterator
from typing import Any

import knowcel_connector_api as api
from pydantic import BaseModel, ValidationError
from starlette.applications import Starlette
from starlette.requests import Request
from starlette.responses import JSONResponse, Response
from starlette.routing import Route

from .connector import Connector
from .model import ConnectorError, Record
from .registration import Registrar, Secret

log = logging.getLogger(__name__)

CONTRACT_VERSION = "v1"
# Records per page of `/v1/changes`.
PAGE_SIZE = 100
# Content up to this size travels inside the record; larger content is read with `/v1/content`.
INLINE_LIMIT = 1 << 20


def _error(status: int, code: str, message: str) -> JSONResponse:
    return JSONResponse({"code": code, "message": message}, status_code=status)


def info_of(connector: type[Connector[Any]]) -> api.Info:
    """What `GET /v1/info` says about `connector`."""
    capabilities = [api.Capability.sync]
    if connector.searchable():
        capabilities.append(api.Capability.search)
    return api.Info(
        kind=connector.kind,
        title=connector.title,
        description=connector.description or None,
        version=connector.version or None,
        contract_versions=[CONTRACT_VERSION],
        capabilities=capabilities,
        complete=connector.complete,
        settings_schema=connector.config_model.model_json_schema(),
    )


def _record(record: Record, data: bytes | None) -> dict[str, Any]:
    fields: dict[str, Any] = {
        "external_id": record.external_id,
        "filename": record.filename,
        "title": record.title,
        "content_type": record.content_type,
        "source_url": record.source_url,
        "metadata": dict(record.metadata),
        "version": record.version,
        "deleted": record.deleted,
    }
    out = {key: value for key, value in fields.items() if value not in ("", {}, False)}
    if data is not None and len(data) <= INLINE_LIMIT:
        out["data"] = base64.b64encode(data).decode()
    return out


def _offset(cursor: str | None) -> int:
    if not cursor:
        return 0
    try:
        offset = int(base64.urlsafe_b64decode(cursor.encode()))
    except (ValueError, binascii.Error):
        raise ConnectorError("the cursor is not one this service issued") from None
    if offset < 0:
        raise ConnectorError("the cursor is not one this service issued")
    return offset


def _cursor(offset: int) -> str:
    return base64.urlsafe_b64encode(str(offset).encode()).decode()


class _Service:
    def __init__(self, connector: type[Connector[Any]], secret: Secret) -> None:
        self.connector = connector
        self.secret = secret
        self.info = info_of(connector)

    def authorized(self, request: Request) -> bool:
        expected = self.secret.value
        scheme, _, given = request.headers.get("authorization", "").partition(" ")
        if not expected or scheme.lower() != "bearer":
            return False
        return hmac.compare_digest(given.strip().encode(), expected.encode())

    async def handle[R: BaseModel](
        self, request: Request, model: type[R] | None, call: Any
    ) -> Response:
        """Authenticates, parses the body as `model` and maps failures to the contract's errors."""
        if not self.authorized(request):
            return _error(401, "unauthorized", "the bearer secret is missing or wrong")
        body: R | None = None
        if model is not None:
            try:
                body = model.model_validate_json(await request.body())
            except ValidationError as err:
                return _error(422, "invalid_request", _problems(err)[0].message)
        try:
            return await call(body)
        except ConnectorError as err:
            return _error(422, "connector_error", str(err))
        except Exception:
            log.exception("%s failed", request.url.path)
            return _error(503, "unavailable", "the connector failed; see the service's log")

    def instance(self, settings: api.Settings) -> Connector[Any]:
        try:
            return self.connector(self.connector.config_model.model_validate(settings.model_dump()))
        except ValidationError as err:
            problems = "; ".join(p.message for p in _problems(err))
            raise ConnectorError(f"invalid settings: {problems}") from err

    async def get_info(self, request: Request) -> Response:
        async def call(_: None) -> Response:
            return _ok(self.info.model_dump(mode="json", exclude_none=True))

        return await self.handle(request, None, call)

    async def validate(self, request: Request) -> Response:
        async def call(body: api.ValidateRequest) -> Response:
            try:
                model = self.connector.config_model.model_validate(body.settings.model_dump())
            except ValidationError as err:
                return _ok(
                    {
                        "valid": False,
                        "problems": [p.model_dump(exclude_none=True) for p in _problems(err)],
                    }
                )
            try:
                await self.connector(model).check()
            except ConnectorError as err:
                return _ok({"valid": False, "problems": [{"message": str(err)}]})
            return _ok({"valid": True})

        return await self.handle(request, api.ValidateRequest, call)

    async def changes(self, request: Request) -> Response:
        async def call(body: api.ChangesRequest) -> Response:
            instance = self.instance(body.settings)
            offset = _offset(body.cursor)
            records: list[dict[str, Any]] = []
            more = False
            seen = 0
            listing = instance.list_changes(body.since)
            try:
                async for record in listing:
                    if seen < offset:
                        seen += 1
                        continue
                    if len(records) == PAGE_SIZE:
                        more = True
                        break
                    records.append(_record(record, record.data))
                    seen += 1
            finally:
                if isinstance(listing, AsyncGenerator):
                    await listing.aclose()
            page: dict[str, Any] = {"records": records}
            if more:
                page["next_cursor"] = _cursor(offset + PAGE_SIZE)
            return _ok(page)

        return await self.handle(request, api.ChangesRequest, call)

    async def content(self, request: Request) -> Response:
        async def call(body: api.ContentRequest) -> Response:
            data = await self.instance(body.settings).read_content(body.external_id)
            if data is None:
                return _error(404, "not_found", f"no item {body.external_id!r}")
            return Response(data, media_type="application/octet-stream")

        return await self.handle(request, api.ContentRequest, call)

    async def search(self, request: Request) -> Response:
        async def call(body: api.SearchRequest) -> Response:
            if not self.connector.searchable():
                return _error(501, "not_supported", "this service does not support search")
            snippets = await self.instance(body.settings).search(body.query, body.limit)
            return _ok(
                {
                    "snippets": [
                        {
                            key: value
                            for key, value in {
                                "text": s.text,
                                "source_url": s.source_url,
                                "title": s.title,
                                "external_id": s.external_id,
                            }.items()
                            if value
                        }
                        for s in snippets[: body.limit]
                    ]
                }
            )

        return await self.handle(request, api.SearchRequest, call)


def _ok(body: dict[str, Any]) -> JSONResponse:
    return JSONResponse(body)


def _problems(err: ValidationError) -> list[api.SettingProblem]:
    return [
        api.SettingProblem(setting=".".join(str(p) for p in e["loc"]) or None, message=e["msg"])
        for e in err.errors()
    ]


def create_app(
    connector: type[Connector[Any]],
    *,
    secret: str | None = None,
    registrar: Registrar | None = None,
) -> Starlette:
    """The ASGI app of `connector`.

    Requests need `Authorization: Bearer <secret>`. The secret is `secret`, or
    the one the registry hands out when `registrar` registers the service; with
    neither, every request is refused. `GET /healthz` needs no secret."""
    holder = Secret(secret)
    service = _Service(connector, holder)

    @contextlib.asynccontextmanager
    async def lifespan(_: Starlette) -> AsyncIterator[None]:
        if registrar is None:
            yield
            return
        async with registrar.running(service.info, holder):
            yield

    async def healthz(_: Request) -> Response:
        return JSONResponse({"status": "ok"})

    return Starlette(
        routes=[
            Route("/healthz", healthz, methods=["GET"]),
            Route("/v1/info", service.get_info, methods=["GET"]),
            Route("/v1/validate", service.validate, methods=["POST"]),
            Route("/v1/changes", service.changes, methods=["POST"]),
            Route("/v1/content", service.content, methods=["POST"]),
            Route("/v1/search", service.search, methods=["POST"]),
        ],
        lifespan=lifespan,
    )
