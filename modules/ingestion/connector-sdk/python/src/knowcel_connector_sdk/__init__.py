"""Python SDK for Knowcelium connector services.

Subclass `Connector`, then `serve(YourConnector)`. The service speaks the
contract in connector-api/openapi.yaml, registers itself when configured to,
and `check_service` (in `knowcel_connector_sdk.testkit`) verifies it. See
docs/connectors.md."""

from .app import create_app
from .connector import Connector
from .model import ConnectorError, Record, Snippet
from .serve import serve

__all__ = ["Connector", "ConnectorError", "Record", "Snippet", "create_app", "serve"]
