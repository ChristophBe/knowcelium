# Build a connector service

A connector connects Knowcelium to a system that holds content: a wiki, a drive, a ticket tracker. It is a small web service that runs on its own and speaks the HTTP/JSON contract in [`connector-api/openapi.yaml`](../connector-api/openapi.yaml) ([ADR 0017](adr/0017-connectors-are-services.md)). You can write it in any language. The Python SDK lets you write a small class and serves the contract for you; this page walks through that.

A connector works in one or both of two modes:

- **Sync** copies the source into documents on a schedule. Everything downstream (search, chat, access rules) then works as for an upload. Implement `list_changes`; this is all a connector needs.
- **Live search** asks the source at question time and copies nothing, for content that is too large or too volatile to mirror. Implement `search` in addition; the service then lists `search` among its capabilities and an administrator turns it on per connector instance. Chat then asks the connector whenever someone asks a question and cites what it returns, next to document passages.

The SDK lives in `modules/ingestion/connector-sdk/python/` (package `knowcel_connector_sdk`):

| Name | What it is |
|---|---|
| `Connector` | the base class you subclass |
| `Record`, `Snippet`, `ConnectorError` | what `list_changes` yields, what `search` returns, and the error an administrator can fix |
| `serve(YourConnector)` | runs the service (`create_app` gives the ASGI app for tests) |
| `knowcel_connector_sdk.testkit.check_service` | the conformance kit |
| `knowcel-connector` | the command line: `new` scaffolds a service, `check` checks a running one |

## Start from the scaffold

```sh
task connector:new -- wiki
```

This creates `connectors/wiki/`:

| File | What it is |
|---|---|
| `src/knowcel_connector_wiki/connector.py` | the connector: settings model and `list_changes` (one hello-world record) |
| `src/knowcel_connector_wiki/__main__.py` | `serve(WikiConnector)` |
| `tests/test_connector.py` | a contract test with `check_service` |
| `Dockerfile` | the image; build it from the repository root |
| `compose.snippet.yaml` | the service for a compose file next to Knowcelium |
| `pyproject.toml` | the package, a member of the repository's uv workspace |

`task test` passes unchanged. Replace the TODOs, then run it:

```sh
KNOWCEL_CONNECTOR_SECRET=dev-secret uv run python -m knowcel_connector_wiki
knowcel-connector check http://localhost:8080 --secret dev-secret --settings '{"greeting": "Hi"}'
```

Names are lowercase letters, digits and `_`, starting with a letter, up to 32 characters. The name is the connector's `kind`.

## The shape of a connector

```python
class WikiSettings(BaseModel):
    model_config = ConfigDict(extra="forbid")
    url: str
    token: SecretStr  # a secret: stored encrypted, never shown again


class WikiConnector(Connector[WikiSettings]):
    kind = "wiki"
    title = "Wiki"
    config_model = WikiSettings
    complete = True

    async def list_changes(self, since: datetime | None) -> AsyncIterator[Record]: ...
```

### Settings

`config_model` is a Pydantic model for the settings of one instance. The service holds no instance state: the settings travel in the body of every request, so one service can serve many instances. The model's JSON Schema is the `settings_schema` of `GET /v1/info` and drives the form an administrator fills in; a `SecretStr` field becomes a write-only secret. Use `extra="forbid"` so that typos are caught, and validators for what only your source can check. Your `__init__` receives the validated model as `self.config`.

Override `check()` to test that the source can be reached with the settings (raise `ConnectorError` naming the setting to fix). It is what `POST /v1/validate` runs after the settings validated.

### `list_changes(since)`

An async generator that yields one `Record` per item of the source:

| Field | Meaning |
|---|---|
| `external_id` | Identifies the item in your source and never changes: a renamed or edited item updates its document instead of adding one. Unique within the instance. |
| `filename` | The file the document is made of; its extension decides how the text is read (`.md`, `.txt`, `.html`, `.pdf`, `.docx`). |
| `title`, `content_type`, `metadata` | Shown to people and kept with the document. |
| `source_url` | Where people open the original; only `http` and `https` are followed. |
| `version` | A cheap fingerprint of the item (a modification time, an etag). While it is unchanged, Knowcelium does not read the content again. |
| `data` or `load` | The content as bytes, or a coroutine that reads it. With `load`, listing stays cheap and only changed items are read. |
| `deleted` | The item no longer exists; its document is deleted. |

The SDK pages the listing (100 records per page, with a cursor), sends `data` up to 1 MiB inside the record and leaves it out otherwise; Knowcelium then reads it with `POST /v1/content`, which by default lists the source and finds the record. Override `read_content(external_id)` when your source can fetch one item directly, and return `None` for an item that is gone.

`since` is the start of the last successful sync, or `None` for the first. Returning more than changed is fine. Raise `ConnectorError` for a problem the administrator can fix (a wrong token, an unreachable server): the service answers 422 with your message, and the run fails without deleting anything.

`complete` says how removals work:

- `complete = True`: you list every item that exists, on every call. Knowcelium deletes the documents of items it did not see, but only after a run that did not fail and never when the listing is empty while documents exist. Make sure an unreachable source raises instead of looking empty.
- `complete = False` (the default): you list only what changed since `since`, and report removals as records with `deleted=True`. This is the safe default for a connector that stops at the first change.

### `search(query, limit)` (optional)

```python
async def search(self, query: str, limit: int) -> list[Snippet]: ...
```

Return up to `limit` `Snippet`s (`text`, `source_url`, optional `title` and `external_id`) that match the query, best first; the service cuts the list at `limit`. A connector without it returns nothing and the service answers 501 to `/v1/search`.

Things to know when you write one:

- **The query is the user's question**, as typed. Turn it into what your source understands (keywords, filters).
- **You do not learn who is asking.** The connector runs with its own credentials, and everyone allowed to read the instance gets whatever you return. Only expose in `search` what all of them may see; the administrator has to opt in per instance.
- **Be quick.** A search that takes longer than the timeout (5 s by default) is dropped and the answer notes that the connector was unavailable. Any exception other than `ConnectorError` is logged and answered with 503.

## How Knowcelium finds and trusts the service

Knowcelium calls the service with `Authorization: Bearer <secret>`, and the service refuses every other call with 401. There are two ways to give it that secret:

- **Registration.** Set `KNOWCEL_REGISTRY_URL` (the ingestion service's registration address), `KNOWCEL_REGISTRATION_TOKEN` (issued by an administrator) and `KNOWCEL_CONNECTOR_URL` (where Knowcelium reaches the service). The service registers on start and sends a heartbeat every `KNOWCEL_HEARTBEAT_SECONDS` (30). While Knowcelium is not reachable it retries with a growing delay (1 s, doubling, up to 60 s). The service stays `pending` until an administrator approves it; the registry then hands it the secret in the answer to a heartbeat.
- **Added by URL.** An administrator adds the service's URL and its secret. Start the service with `KNOWCEL_CONNECTOR_SECRET` set to that secret.

Other settings: `KNOWCEL_CONNECTOR_HOST` (default `0.0.0.0`) and `KNOWCEL_CONNECTOR_PORT` (default `8080`). `GET /healthz` needs no secret and is meant for container health checks. Serve the service over https when it is not on a private network: the settings of an instance, secrets included, travel in every request.

## Test it

`check_service` checks a service against contract v1, either a running one (its URL) or the app directly:

```python
async def test_contract():
    await check_service(
        create_app(WikiConnector, secret="test-secret"),
        secret="test-secret",
        settings={"url": "https://wiki.example", "token": "t"},
        invalid=[{}, {"url": 3}],
    )
```

It checks that `/v1/info` is valid and the service refuses calls without the secret, that the settings validate and every one of `invalid` is rejected with a problem (not an error status), that `/v1/changes` pages end, never return an empty page with a cursor, carry non-empty and unique external ids and valid records, that an item listed without `data` can be read with `/v1/content` and an unknown item gives 404, and that `/v1/search` honours `limit` (or answers 501 when `search` is not a capability). It fails with an `AssertionError` that says which rule is broken. The same check runs against a deployed service with `knowcel-connector check <url> --secret <secret> --settings '<json>' --invalid '<json>'`.

Test your connector's own logic (parsing, pagination of your source, error cases) in ordinary tests next to it.

## Deploy

Build the image from the repository root (`docker build -f connectors/wiki/Dockerfile .`) and run it next to Knowcelium with the registration settings from `compose.snippet.yaml`. A service in another language implements the same contract; run `knowcel-connector check` against it to see whether it conforms.
