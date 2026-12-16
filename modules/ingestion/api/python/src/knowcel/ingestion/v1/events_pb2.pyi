import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from knowcel.ingestion.v1 import ingestion_pb2 as _ingestion_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SyncOutcome(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SYNC_OUTCOME_UNSPECIFIED: _ClassVar[SyncOutcome]
    SYNC_OUTCOME_SUCCEEDED: _ClassVar[SyncOutcome]
    SYNC_OUTCOME_PARTIAL: _ClassVar[SyncOutcome]
    SYNC_OUTCOME_FAILED: _ClassVar[SyncOutcome]
SYNC_OUTCOME_UNSPECIFIED: SyncOutcome
SYNC_OUTCOME_SUCCEEDED: SyncOutcome
SYNC_OUTCOME_PARTIAL: SyncOutcome
SYNC_OUTCOME_FAILED: SyncOutcome

class DocumentUploaded(_message.Message):
    __slots__ = ("job_id", "document_id", "filename", "content_type", "run", "team_ids")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    FILENAME_FIELD_NUMBER: _ClassVar[int]
    CONTENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    RUN_FIELD_NUMBER: _ClassVar[int]
    TEAM_IDS_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    document_id: str
    filename: str
    content_type: str
    run: int
    team_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, job_id: _Optional[str] = ..., document_id: _Optional[str] = ..., filename: _Optional[str] = ..., content_type: _Optional[str] = ..., run: _Optional[int] = ..., team_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ProcessingStarted(_message.Message):
    __slots__ = ("job_id", "document_id", "run")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    RUN_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    document_id: str
    run: int
    def __init__(self, job_id: _Optional[str] = ..., document_id: _Optional[str] = ..., run: _Optional[int] = ...) -> None: ...

class ProcessingProgress(_message.Message):
    __slots__ = ("job_id", "document_id", "run", "stage", "progress")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    RUN_FIELD_NUMBER: _ClassVar[int]
    STAGE_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    document_id: str
    run: int
    stage: _ingestion_pb2.JobStage
    progress: int
    def __init__(self, job_id: _Optional[str] = ..., document_id: _Optional[str] = ..., run: _Optional[int] = ..., stage: _Optional[_Union[_ingestion_pb2.JobStage, str]] = ..., progress: _Optional[int] = ...) -> None: ...

class DocumentProcessed(_message.Message):
    __slots__ = ("job_id", "document_id", "chunk_count", "run", "owner_id")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    CHUNK_COUNT_FIELD_NUMBER: _ClassVar[int]
    RUN_FIELD_NUMBER: _ClassVar[int]
    OWNER_ID_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    document_id: str
    chunk_count: int
    run: int
    owner_id: str
    def __init__(self, job_id: _Optional[str] = ..., document_id: _Optional[str] = ..., chunk_count: _Optional[int] = ..., run: _Optional[int] = ..., owner_id: _Optional[str] = ...) -> None: ...

class ProcessingFailed(_message.Message):
    __slots__ = ("job_id", "document_id", "error", "run")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    RUN_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    document_id: str
    error: str
    run: int
    def __init__(self, job_id: _Optional[str] = ..., document_id: _Optional[str] = ..., error: _Optional[str] = ..., run: _Optional[int] = ...) -> None: ...

class ConnectorSynced(_message.Message):
    __slots__ = ("name", "outcome", "start_time", "end_time", "documents", "error", "kind", "enabled", "interval_seconds")
    NAME_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    START_TIME_FIELD_NUMBER: _ClassVar[int]
    END_TIME_FIELD_NUMBER: _ClassVar[int]
    DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    INTERVAL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    name: str
    outcome: SyncOutcome
    start_time: _timestamp_pb2.Timestamp
    end_time: _timestamp_pb2.Timestamp
    documents: int
    error: str
    kind: str
    enabled: bool
    interval_seconds: int
    def __init__(self, name: _Optional[str] = ..., outcome: _Optional[_Union[SyncOutcome, str]] = ..., start_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., end_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., documents: _Optional[int] = ..., error: _Optional[str] = ..., kind: _Optional[str] = ..., enabled: _Optional[bool] = ..., interval_seconds: _Optional[int] = ...) -> None: ...

class ConnectorConfig(_message.Message):
    __slots__ = ("name", "kind", "enabled", "interval_seconds", "error")
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    INTERVAL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    name: str
    kind: str
    enabled: bool
    interval_seconds: int
    error: str
    def __init__(self, name: _Optional[str] = ..., kind: _Optional[str] = ..., enabled: _Optional[bool] = ..., interval_seconds: _Optional[int] = ..., error: _Optional[str] = ...) -> None: ...

class ConnectorsConfigured(_message.Message):
    __slots__ = ("connectors", "time")
    CONNECTORS_FIELD_NUMBER: _ClassVar[int]
    TIME_FIELD_NUMBER: _ClassVar[int]
    connectors: _containers.RepeatedCompositeFieldContainer[ConnectorConfig]
    time: _timestamp_pb2.Timestamp
    def __init__(self, connectors: _Optional[_Iterable[_Union[ConnectorConfig, _Mapping]]] = ..., time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ConnectorSearchRequest(_message.Message):
    __slots__ = ("query", "connector_ids", "limit", "member_team_ids", "scope_team_ids", "timeout_seconds")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    CONNECTOR_IDS_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    MEMBER_TEAM_IDS_FIELD_NUMBER: _ClassVar[int]
    SCOPE_TEAM_IDS_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    query: str
    connector_ids: _containers.RepeatedScalarFieldContainer[str]
    limit: int
    member_team_ids: _containers.RepeatedScalarFieldContainer[str]
    scope_team_ids: _containers.RepeatedScalarFieldContainer[str]
    timeout_seconds: float
    def __init__(self, query: _Optional[str] = ..., connector_ids: _Optional[_Iterable[str]] = ..., limit: _Optional[int] = ..., member_team_ids: _Optional[_Iterable[str]] = ..., scope_team_ids: _Optional[_Iterable[str]] = ..., timeout_seconds: _Optional[float] = ...) -> None: ...

class ConnectorSearchReply(_message.Message):
    __slots__ = ("snippets", "unavailable_connectors", "searched_connectors")
    SNIPPETS_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_CONNECTORS_FIELD_NUMBER: _ClassVar[int]
    SEARCHED_CONNECTORS_FIELD_NUMBER: _ClassVar[int]
    snippets: _containers.RepeatedCompositeFieldContainer[_ingestion_pb2.ConnectorSnippet]
    unavailable_connectors: _containers.RepeatedScalarFieldContainer[str]
    searched_connectors: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, snippets: _Optional[_Iterable[_Union[_ingestion_pb2.ConnectorSnippet, _Mapping]]] = ..., unavailable_connectors: _Optional[_Iterable[str]] = ..., searched_connectors: _Optional[_Iterable[str]] = ...) -> None: ...

class ConnectorsChanged(_message.Message):
    __slots__ = ("service_ids", "instance_ids", "time")
    SERVICE_IDS_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_IDS_FIELD_NUMBER: _ClassVar[int]
    TIME_FIELD_NUMBER: _ClassVar[int]
    service_ids: _containers.RepeatedScalarFieldContainer[str]
    instance_ids: _containers.RepeatedScalarFieldContainer[str]
    time: _timestamp_pb2.Timestamp
    def __init__(self, service_ids: _Optional[_Iterable[str]] = ..., instance_ids: _Optional[_Iterable[str]] = ..., time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...
