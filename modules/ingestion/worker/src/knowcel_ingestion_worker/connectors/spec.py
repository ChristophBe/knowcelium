"""A connector instance as the runtime runs it.

Instances are not configured in a file: administrators add them on the
Connectors page and the ingestion service hands them out with
`ListManagedConnectors` (docs/adr/0017-connectors-are-services.md). A `ConnectorSpec`
is one of them with what the runtime needs to call its service."""

from dataclasses import dataclass, field
from typing import Any

from google.protobuf import json_format
from knowcel.ingestion.v1 import ingestion_pb2

# Names the runtime uses as they are in the keys of its state; any other name
# is encoded there (see state.py).
NAME_PATTERN = r"[a-z0-9][a-z0-9_-]{0,62}"


@dataclass(frozen=True)
class ConnectorSpec:
    name: str
    # The kind of the service the instance belongs to.
    kind: str = ""
    # The platform admin the instance runs as: documents it creates are owned by this user.
    owner: str = ""
    enabled: bool = True
    # Teams the documents are shared with, or everyone when `public`.
    team_ids: list[str] = field(default_factory=list)
    public: bool = False
    # Copy the source into documents on a schedule.
    sync: bool = True
    # Seconds between the start of two syncs.
    interval_seconds: int = 300
    # Whether the service lists every item on each sync (the runtime then deletes
    # the documents of items it did not see).
    complete: bool = False
    # Where the service is, and the bearer secret it takes ("" for none).
    url: str = ""
    secret: str = field(default="", repr=False)
    # The settings of the instance, secrets included; sent with every call.
    settings: dict[str, Any] = field(default_factory=dict, repr=False)


def from_managed(managed: ingestion_pb2.ManagedConnector) -> ConnectorSpec:
    instance = managed.instance
    return ConnectorSpec(
        name=instance.name,
        kind=managed.service_kind,
        owner=instance.owner_id,
        team_ids=list(instance.team_ids),
        public=instance.public,
        sync=instance.sync,
        interval_seconds=instance.interval_seconds,
        complete=managed.complete,
        url=managed.service_url,
        secret=managed.service_secret,
        settings=json_format.MessageToDict(managed.settings),
    )
