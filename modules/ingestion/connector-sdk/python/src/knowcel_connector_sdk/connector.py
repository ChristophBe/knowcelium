"""The class a connector author subclasses."""

from abc import ABC, abstractmethod
from collections.abc import AsyncIterator
from datetime import datetime
from typing import ClassVar

from pydantic import BaseModel

from .model import Record, Snippet


class Connector[C: BaseModel](ABC):
    """A system Knowcelium syncs from and searches. Subclass it, set `kind`,
    `title` and `config_model`, implement `list_changes`, and pass the class
    to `serve`."""

    # Names the type of source (lowercase letters, digits and `_`), unique among
    # the services registered with one Knowcelium.
    kind: ClassVar[str]
    # What the administrator reads on the Connectors page.
    title: ClassVar[str]
    description: ClassVar[str] = ""
    # The service's own version, shown to administrators.
    version: ClassVar[str] = ""

    # The settings of one instance, validated before `__init__` runs. It becomes
    # the `settings_schema` of `/v1/info`; a `SecretStr` field is a write-only
    # secret that Knowcelium stores encrypted.
    config_model: ClassVar[type[BaseModel]]

    # True when `list_changes` always lists every item that exists, changed or
    # not: Knowcelium then deletes the documents of items it did not see. The
    # default is the safe one: a connector that lists only what changed has to
    # report removals as records with `deleted=True`.
    complete: bool = False

    def __init__(self, config: C) -> None:
        self.config = config

    @abstractmethod
    def list_changes(self, since: datetime | None) -> AsyncIterator[Record]:
        """The items that changed since `since`, the start of the last
        successful sync (None for the first). Implement it as an async
        generator that yields `Record`s. Returning more than changed is fine:
        Knowcelium compares versions and content and skips what is unchanged.
        Raise `ConnectorError` for a problem the administrator can fix (a wrong
        token, an unreachable server); the run then fails without deleting
        anything."""
        ...

    async def check(self) -> None:  # noqa: B027
        """Called by `/v1/validate` after the settings validated: raise
        `ConnectorError` if the source cannot be reached with them. The
        default accepts them."""

    async def read_content(self, external_id: str) -> bytes | None:
        """The bytes of one item that `/v1/changes` listed without `data`, or
        None when it no longer exists. The default lists the source and reads
        the record; override it when the source can fetch one item directly."""
        async for record in self.list_changes(None):
            if record.external_id == external_id and not record.deleted:
                return await record.read()
        return None

    async def search(self, query: str, limit: int) -> list[Snippet]:
        """Live retrieval: up to `limit` snippets of the source that match
        `query`, each with the URL it came from. Override it to be queried
        without syncing; the default finds nothing."""
        return []

    @classmethod
    def searchable(cls) -> bool:
        """True when the connector overrides `search`."""
        return cls.search is not Connector.search
