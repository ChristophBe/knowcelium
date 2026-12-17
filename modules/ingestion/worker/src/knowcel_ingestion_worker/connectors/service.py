"""Starts the connector runtime inside the worker process.

The runtime syncs the connector instances the ingestion service manages
(`ListManagedConnectors`): one schedule per instance that syncs, started,
restarted or stopped when `connectors_changed` says the registry changed, and
every few minutes in case the event was lost. Live search does not pass
through the worker: the ingestion service asks the services itself."""

import asyncio
import contextlib
import logging
from collections.abc import Awaitable, Callable

import httpx
from knowcel.document.v1 import document_pb2_grpc
from knowcel.iam.v1 import iam_pb2_grpc
from knowcel.ingestion.v1 import ingestion_pb2, ingestion_pb2_grpc
from knowcel_platform.grpc import channel
from nats.aio.client import Client
from nats.aio.msg import Msg
from nats.js import JetStreamContext

from ..config import Settings
from .library import GrpcLibrary
from .remote import RemoteSource
from .reporting import EventReporter, Publish, Reporter
from .runner import Runner, now, run_schedule
from .spec import ConnectorSpec, from_managed
from .state import KvState

log = logging.getLogger(__name__)

# Seconds a document, ingestion or connector service call may take; the file
# upload is the slowest.
_HTTP_TIMEOUT = 120
# Seconds between two reads of the managed connectors, which are also the
# announcements of the configured ones.
ANNOUNCE_SECONDS = 300
# Seconds before the managed connectors are read again after that failed.
RETRY_SECONDS = 15
# Core subscription: the event is published to JetStream, every worker sees it.
SUBJECT_CHANGED = "knowcel.ingestion.connectors_changed"

Load = Callable[[], Awaitable[list[ConnectorSpec]]]


async def run(
    settings: Settings,
    nc: Client,
    js: JetStreamContext,
    documents: document_pb2_grpc.DocumentServiceStub,
    publish: Publish,
    stop: asyncio.Event,
) -> None:
    """Syncs the managed connectors until `stop` is set, reporting their
    status through `publish`."""
    reporter = EventReporter(publish)
    async with (
        channel(settings.ingestion_addr) as ingestion_ch,
        channel(settings.iam_addr) as iam_ch,
        httpx.AsyncClient(timeout=_HTTP_TIMEOUT) as http,
    ):
        ingestion = ingestion_pb2_grpc.IngestionServiceStub(ingestion_ch)
        library = GrpcLibrary(
            ingestion,
            documents,
            iam_pb2_grpc.IamServiceStub(iam_ch),
            http,
            settings.connectors_upload_endpoint,
        )
        state = await KvState.open(js)
        runner = Runner(library, state, lambda spec: RemoteSource(http, spec), reporter=reporter)
        fleet = Fleet(runner)
        changed = asyncio.Event()

        async def on_changed(_msg: Msg) -> None:
            changed.set()

        async def load() -> list[ConnectorSpec]:
            reply = await ingestion.ListManagedConnectors(
                ingestion_pb2.ListManagedConnectorsRequest()
            )
            return [from_managed(m) for m in reply.connectors]

        subscription = await nc.subscribe(SUBJECT_CHANGED, cb=on_changed)
        try:
            await manage(load, fleet, reporter, changed, stop)
        finally:
            await subscription.unsubscribe()
            await fleet.close()


async def manage(
    load: Load,
    fleet: "Fleet",
    reporter: Reporter,
    changed: asyncio.Event,
    stop: asyncio.Event,
    every: float = ANNOUNCE_SECONDS,
    retry: float = RETRY_SECONDS,
) -> None:
    """Reads the managed connectors at start, when `changed` is set and every
    `every` seconds until `stop` is set. What runs is kept when they cannot be
    read, and nothing is announced then: an empty announcement would make the
    service forget every connector."""
    while not stop.is_set():
        changed.clear()
        delay = every
        try:
            specs = await load()
        except Exception as err:
            log.warning("cannot read the managed connectors, retrying in %ss: %s", retry, err)
            delay = retry
        else:
            fleet.apply(specs)
            log.info(
                "running %d connectors that sync, %d managed",
                sum(1 for s in specs if s.sync),
                len(specs),
            )
            await reporter.configured(specs, now())
        await _wait(delay, changed, stop)


async def _wait(delay: float, changed: asyncio.Event, stop: asyncio.Event) -> None:
    waiting = {asyncio.ensure_future(changed.wait()), asyncio.ensure_future(stop.wait())}
    try:
        await asyncio.wait(waiting, timeout=delay, return_when=asyncio.FIRST_COMPLETED)
    finally:
        for task in waiting:
            task.cancel()


class Fleet:
    """The schedules of the instances that sync, one task each."""

    def __init__(self, runner: Runner) -> None:
        self._runner = runner
        # name -> (spec, stop event, task) of each schedule
        self.running: dict[str, tuple[ConnectorSpec, asyncio.Event, asyncio.Task[None]]] = {}

    def apply(self, specs: list[ConnectorSpec]) -> None:
        """Starts the schedules of new instances, restarts those whose
        configuration changed and stops those that are gone or no longer sync.
        A schedule that stops finishes the sync it is in first."""
        wanted = {s.name: s for s in specs if s.enabled and s.sync}
        previous: dict[str, asyncio.Task[None]] = {}
        for name, (spec, stop, task) in list(self.running.items()):
            if wanted.get(name) != spec:
                stop.set()
                previous[name] = task
                del self.running[name]
        for name, spec in wanted.items():
            if name not in self.running:
                stop = asyncio.Event()
                task = asyncio.create_task(self._schedule(spec, stop, previous.get(name)))
                self.running[name] = (spec, stop, task)

    async def _schedule(
        self, spec: ConnectorSpec, stop: asyncio.Event, after: asyncio.Task[None] | None
    ) -> None:
        if after is not None:  # never two syncs of one instance at once
            with contextlib.suppress(Exception):
                await after
        await run_schedule(self._runner, spec, stop)

    async def close(self) -> None:
        """Asks every schedule to stop and waits for the syncs in progress."""
        tasks = [task for _, _, task in self.running.values()]
        for _, stop, _ in self.running.values():
            stop.set()
        self.running.clear()
        await asyncio.gather(*tasks, return_exceptions=True)
