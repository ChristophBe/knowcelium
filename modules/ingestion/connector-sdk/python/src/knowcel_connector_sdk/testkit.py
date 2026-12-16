"""The contract every connector service has to meet, as a helper for its test.

    async def test_contract():
        await check_service(
            create_app(MyConnector, secret="s3cret"),
            secret="s3cret",
            settings={"url": "https://example.com"},
            invalid=[{}],
        )

`check_service` talks to a running service (a URL) or to an ASGI app directly
and raises an `AssertionError` that says which rule of the contract is broken.
Import it from tests and the CLI only."""

import base64
import binascii
from collections.abc import Mapping, Sequence
from typing import Any

import httpx
import knowcel_connector_api as api
from pydantic import ValidationError

# Pages to follow before concluding that a listing does not end.
MAX_PAGES = 1000


async def check_service(
    service: str | Any,
    *,
    secret: str,
    settings: Mapping[str, Any],
    invalid: Sequence[Mapping[str, Any]] = (),
    query: str = "knowcelium",
) -> api.Info:
    """Checks `service` (its base URL, or an ASGI app) against contract v1 and
    returns its `/v1/info`. `settings` must be valid for the service and
    `invalid` ones must be rejected by `/v1/validate`. `query` is what the
    search of a searchable service is asked."""
    if isinstance(service, str):
        client = httpx.AsyncClient(base_url=service.rstrip("/"), timeout=30)
    else:
        client = httpx.AsyncClient(
            transport=httpx.ASGITransport(app=service), base_url="http://service", timeout=30
        )
    async with client:
        return await _check(client, secret, dict(settings), [dict(i) for i in invalid], query)


async def _check(
    client: httpx.AsyncClient,
    secret: str,
    settings: dict[str, Any],
    invalid: list[dict[str, Any]],
    query: str,
) -> api.Info:
    auth = {"Authorization": f"Bearer {secret}"}

    async def call(method: str, path: str, body: Any = None, *, headers: Any = auth):
        return await client.request(method, path, json=body, headers=headers)

    # Authentication
    for headers in ({}, {"Authorization": "Bearer wrong-secret"}):
        rejected = await call("GET", "/v1/info", headers=headers)
        assert rejected.status_code == 401, (
            f"/v1/info answered {rejected.status_code} to a call without the right "
            "bearer secret; it must answer 401"
        )

    # Discovery
    response = await call("GET", "/v1/info")
    assert response.status_code == 200, f"/v1/info answered {response.status_code}: {response.text}"
    try:
        info = api.Info.model_validate(response.json())
    except (ValidationError, ValueError) as err:
        raise AssertionError(f"/v1/info is not a valid Info: {err}") from err
    assert "v1" in info.contract_versions, "contract_versions does not list v1"
    assert info.capabilities, "capabilities is empty: the service does nothing"
    assert info.settings_schema.get("type") == "object", "settings_schema is not an object schema"

    valid = await _validate(call, settings)
    assert valid.valid, f"/v1/validate rejects the settings: {valid.problems}"
    for bad in invalid:
        outcome = await _validate(call, bad)
        assert not outcome.valid, f"/v1/validate accepts the invalid settings {bad!r}"
        assert outcome.problems, f"/v1/validate rejects {bad!r} without naming a problem"

    if api.Capability.sync in info.capabilities:
        await _check_sync(call, settings)
    if api.Capability.search in info.capabilities:
        await _check_search(call, settings, query)
    else:
        response = await call(
            "POST", "/v1/search", {"settings": settings, "query": "x", "limit": 1}
        )
        assert response.status_code == 501, (
            f"/v1/search answered {response.status_code} although `search` is not a "
            "capability; it must answer 501"
        )
    return info


async def _validate(call: Any, settings: dict[str, Any]) -> api.ValidateResponse:
    response = await call("POST", "/v1/validate", {"settings": settings})
    assert response.status_code == 200, (
        f"/v1/validate must answer 200 and report problems in the body, "
        f"got {response.status_code}: {response.text}"
    )
    return api.ValidateResponse.model_validate(response.json())


async def _check_sync(call: Any, settings: dict[str, Any]) -> None:
    records: list[dict[str, Any]] = []
    cursor: str | None = None
    for _ in range(MAX_PAGES):
        body: dict[str, Any] = {"settings": settings}
        if cursor:
            body["cursor"] = cursor
        response = await call("POST", "/v1/changes", body)
        assert response.status_code == 200, (
            f"/v1/changes answered {response.status_code}: {response.text}"
        )
        page = response.json()
        assert isinstance(page.get("records"), list), "/v1/changes has no `records` list"
        for record in page["records"]:
            _check_record(record)
        records.extend(page["records"])
        cursor = page.get("next_cursor")
        if not cursor:
            break
        assert page["records"], "/v1/changes returned an empty page with a next_cursor"
    else:
        raise AssertionError(f"/v1/changes did not end after {MAX_PAGES} pages")

    ids = [r["external_id"] for r in records]
    duplicates = sorted({i for i in ids if ids.count(i) > 1})
    assert not duplicates, f"/v1/changes lists external ids more than once: {duplicates}"

    for record in records:
        if record.get("deleted") or "data" in record:
            continue
        response = await call(
            "POST", "/v1/content", {"settings": settings, "external_id": record["external_id"]}
        )
        assert response.status_code == 200, (
            f"/v1/content for {record['external_id']!r}, listed without data, "
            f"answered {response.status_code}"
        )
        break  # one is enough to show the endpoint works
    missing = await call(
        "POST", "/v1/content", {"settings": settings, "external_id": "no-such-item\x00"}
    )
    assert missing.status_code == 404, (
        f"/v1/content for an unknown item answered {missing.status_code}; it must answer 404"
    )


def _check_record(record: dict[str, Any]) -> None:
    external_id = record.get("external_id")
    assert isinstance(external_id, str), "a record has no external_id"
    assert external_id, "a record has an empty external_id"
    data = record.pop("data", None)
    try:
        api.Record.model_validate(record)
    except ValidationError as err:
        raise AssertionError(f"record {external_id!r} is not a valid Record: {err}") from err
    if data is not None:
        try:
            base64.b64decode(data, validate=True)
        except (binascii.Error, TypeError) as err:
            raise AssertionError(f"record {external_id!r} has data that is not base64") from err
        record["data"] = data


async def _check_search(call: Any, settings: dict[str, Any], query: str) -> None:
    for limit in (1, 3):
        response = await call(
            "POST", "/v1/search", {"settings": settings, "query": query, "limit": limit}
        )
        assert response.status_code == 200, (
            f"/v1/search answered {response.status_code}: {response.text}"
        )
        snippets = api.SearchResponse.model_validate(response.json()).snippets
        assert len(snippets) <= limit, (
            f"/v1/search returned {len(snippets)} snippets for limit {limit}: the limit is ignored"
        )
