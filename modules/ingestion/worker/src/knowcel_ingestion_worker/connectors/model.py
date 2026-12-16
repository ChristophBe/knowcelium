"""What a connector hands to the runtime: records, not documents.

`Record`, `Snippet` and `ConnectorError` live in the connector SDK
(`knowcel_connector_sdk`) and are re-exported here; `Source` is the worker's view
of a system it syncs from."""

from collections.abc import AsyncIterator
from datetime import datetime
from typing import Protocol

from knowcel_connector_sdk.model import ConnectorError, Loader, Record, Snippet

__all__ = ["ConnectorError", "Loader", "Record", "Snippet", "Source"]


class Source(Protocol):
    """A system the runtime syncs from, created from a connector's settings."""

    # True when `list_changes` always lists every item that exists, changed or
    # not: the runtime then deletes the documents of items it did not see. A
    # source that only lists what changed since `since` reports removals as
    # records with `deleted` set instead.
    complete: bool

    def list_changes(self, since: datetime | None) -> AsyncIterator[Record]:
        """The items that changed since `since`, the start of the last
        successful sync (None for the first). Returning more than changed is
        fine: the runtime compares versions and content and skips what is
        unchanged."""
        ...
