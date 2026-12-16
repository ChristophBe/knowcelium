"""What a connector hands to the service: records and snippets, not documents.

A connector knows its source system and nothing about Knowcelium. It yields one
`Record` per item (a file, a ticket, a part) with a stable external id; the
service turns them into the pages of `POST /v1/changes`."""

import mimetypes
from collections.abc import Awaitable, Callable, Mapping
from dataclasses import dataclass, field

Loader = Callable[[], Awaitable[bytes]]


@dataclass(frozen=True)
class Record:
    """One item of a source system."""

    # Identifies the item within its connector and never changes, so a rename
    # or an edit in the source updates the document instead of adding one.
    external_id: str
    # The file a document is made of; its extension decides how the text is read.
    filename: str = ""
    title: str = ""
    content_type: str = ""
    # The content, or a coroutine that reads it. A loader lets a source list
    # many items cheaply and read only those that changed (see `version`).
    data: bytes | None = None
    load: Loader | None = None
    # Where the item lives in the source, for people who want to open the original.
    source_url: str = ""
    metadata: Mapping[str, str] = field(default_factory=dict)
    # A cheap fingerprint of the item's state in the source (a modification time,
    # an etag). While it is unchanged Knowcelium does not read the content again.
    version: str = ""
    # The item no longer exists in the source: its document is deleted.
    deleted: bool = False

    async def read(self) -> bytes:
        if self.data is not None:
            return self.data
        if self.load is not None:
            return await self.load()
        return b""

    def media_type(self) -> str:
        if self.content_type:
            return self.content_type
        guessed, _ = mimetypes.guess_type(self.filename)
        return guessed or "application/octet-stream"


@dataclass(frozen=True)
class Snippet:
    """A passage a connector found when searched live (`Connector.search`)."""

    text: str
    # Where to open the original; shown as the citation.
    source_url: str
    title: str = ""
    external_id: str = ""


class ConnectorError(Exception):
    """A connector cannot run because of its settings or permissions. The
    message is what the administrator reads, so it names the setting to fix."""
