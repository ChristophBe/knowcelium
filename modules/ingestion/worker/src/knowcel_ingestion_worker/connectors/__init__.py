"""Connectors: sync external systems into documents on a schedule.

A connector is a service that speaks the HTTP contract of connector-api/openapi.yaml
(docs/adr/0017-connectors-are-services.md). `remote` is the `Source` that calls one,
`spec` how an instance of it reaches the runtime, `runner` the sync runtime, `service`
the schedules and `library` where synced content goes. `folder` and the showcase
connectors are classes of the connector SDK that await their move to services."""

from .model import ConnectorError, Record, Snippet, Source
from .remote import RemoteSource
from .runner import Outcome, Runner, run_schedule
from .sdk import Connector
from .spec import ConnectorSpec

__all__ = [
    "Connector",
    "ConnectorError",
    "ConnectorSpec",
    "Outcome",
    "Record",
    "RemoteSource",
    "Runner",
    "Snippet",
    "Source",
    "run_schedule",
]
