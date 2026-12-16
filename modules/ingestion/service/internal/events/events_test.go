package events

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	documentv1 "github.com/ChristophBe/knowcelium/modules/document/api/go/documentv1"
	ingestionv1 "github.com/ChristophBe/knowcelium/modules/ingestion/api/go/ingestionv1"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/app"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/connectors"
)

type fakeJobs struct {
	calls    []string
	id       uuid.UUID
	runs     []int32
	count    int32
	why      string
	stage    ingestionv1.JobStage
	progress int32
	err      error
}

func (f *fakeJobs) ApplyProgress(_ context.Context, id uuid.UUID, run int32, stage ingestionv1.JobStage, progress int32) error {
	f.calls, f.id, f.runs = append(f.calls, "progress"), id, append(f.runs, run)
	f.stage, f.progress = stage, progress
	return f.err
}

func (f *fakeJobs) ApplyStarted(_ context.Context, id uuid.UUID, run int32) error {
	f.calls, f.id, f.runs = append(f.calls, "started"), id, append(f.runs, run)
	return f.err
}

func (f *fakeJobs) ApplyProcessed(_ context.Context, id uuid.UUID, run, n int32) error {
	f.calls, f.id, f.runs, f.count = append(f.calls, "processed"), id, append(f.runs, run), n
	return f.err
}

func (f *fakeJobs) ApplyFailed(_ context.Context, id uuid.UUID, run int32, why string) error {
	f.calls, f.id, f.runs, f.why = append(f.calls, "failed"), id, append(f.runs, run), why
	return f.err
}

func marshal(t *testing.T, msg proto.Message) []byte {
	t.Helper()
	data, err := proto.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestApplyDecodesEachEvent(t *testing.T) {
	id := uuid.New()
	jobs := &fakeJobs{}
	if err := apply(t.Context(), jobs, SubjectStarted, marshal(t, &ingestionv1.ProcessingStarted{JobId: id.String(), Run: 1})); err != nil {
		t.Fatal(err)
	}
	progress := &ingestionv1.ProcessingProgress{JobId: id.String(), Run: 1, Stage: ingestionv1.JobStage_JOB_STAGE_EMBEDDING, Progress: 42}
	if err := apply(t.Context(), jobs, SubjectProgress, marshal(t, progress)); err != nil {
		t.Fatal(err)
	}
	if err := apply(t.Context(), jobs, SubjectProcessed, marshal(t, &ingestionv1.DocumentProcessed{JobId: id.String(), ChunkCount: 3, Run: 2})); err != nil {
		t.Fatal(err)
	}
	if err := apply(t.Context(), jobs, SubjectFailed, marshal(t, &ingestionv1.ProcessingFailed{JobId: id.String(), Error: "boom", Run: 3})); err != nil {
		t.Fatal(err)
	}
	if len(jobs.calls) != 4 || jobs.id != id || jobs.count != 3 || jobs.why != "boom" ||
		jobs.stage != ingestionv1.JobStage_JOB_STAGE_EMBEDDING || jobs.progress != 42 {
		t.Errorf("jobs = %+v", jobs)
	}
	if want := []int32{1, 1, 2, 3}; !slices.Equal(jobs.runs, want) {
		t.Errorf("runs = %v, want %v", jobs.runs, want)
	}
}

func TestApplyDropsMalformedJobIDs(t *testing.T) {
	for subject, msg := range map[string]proto.Message{
		SubjectStarted:   &ingestionv1.ProcessingStarted{JobId: "nope"},
		SubjectProgress:  &ingestionv1.ProcessingProgress{JobId: "nope"},
		SubjectProcessed: &ingestionv1.DocumentProcessed{JobId: "nope"},
		SubjectFailed:    &ingestionv1.ProcessingFailed{JobId: "nope"},
	} {
		jobs := &fakeJobs{}
		if err := apply(t.Context(), jobs, subject, marshal(t, msg)); err != nil {
			t.Errorf("%s: %v", subject, err)
		}
		if len(jobs.calls) != 0 {
			t.Errorf("%s: applied %v", subject, jobs.calls)
		}
	}
}

func TestApplyReturnsErrorsSoTheEventIsRedelivered(t *testing.T) {
	jobs := &fakeJobs{err: errors.New("database down")}
	err := apply(t.Context(), jobs, SubjectStarted, marshal(t, &ingestionv1.ProcessingStarted{JobId: uuid.NewString()}))
	if !errors.Is(err, jobs.err) {
		t.Fatalf("err = %v", err)
	}
	if err := apply(t.Context(), jobs, SubjectUploaded, nil); err == nil {
		t.Fatal("unexpected subject: want an error")
	}
}

type fakeSender struct {
	subject, id string
	msg         proto.Message
}

func (f *fakeSender) Publish(_ context.Context, subject string, msg proto.Message, id string) error {
	f.subject, f.msg, f.id = subject, msg, id
	return nil
}

func TestPublishUploaded(t *testing.T) {
	team := uuid.New()
	job := app.Job{ID: uuid.New(), DocumentID: uuid.New(), TeamIDs: []uuid.UUID{team}, Filename: "a.md", ContentType: "text/markdown", Run: 2}
	sender := &fakeSender{}
	if err := NewPublisher(sender).PublishUploaded(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	ev, ok := sender.msg.(*ingestionv1.DocumentUploaded)
	if sender.subject != SubjectUploaded || sender.id != job.ID.String()+":2" || !ok {
		t.Fatalf("sent %q %q %T", sender.subject, sender.id, sender.msg)
	}
	if ev.GetJobId() != job.ID.String() || ev.GetDocumentId() != job.DocumentID.String() || ev.GetFilename() != "a.md" || ev.GetContentType() != "text/markdown" || ev.GetRun() != 2 || !slices.Equal(ev.GetTeamIds(), []string{team.String()}) {
		t.Errorf("event = %v", ev)
	}
}

type fakeReindexer struct {
	owner string
	id    uuid.UUID
	calls int
	err   error
}

func (f *fakeReindexer) ReindexDocument(_ context.Context, owner string, id uuid.UUID) error {
	f.owner, f.id, f.calls = owner, id, f.calls+1
	return f.err
}

func TestReindexPassesTheOwnerAndDocumentOn(t *testing.T) {
	id := uuid.New()
	f := &fakeReindexer{}
	ev := &documentv1.DocumentReindexRequested{DocumentId: id.String(), OwnerId: "alice", EmbeddingModel: "m"}
	if err := reindex(t.Context(), f, marshal(t, ev)); err != nil {
		t.Fatal(err)
	}
	if f.owner != "alice" || f.id != id || f.calls != 1 {
		t.Errorf("reindexer = %+v", f)
	}
	f.err = app.ErrReindexBusy
	if err := reindex(t.Context(), f, marshal(t, ev)); !errors.Is(err, app.ErrReindexBusy) {
		t.Errorf("err = %v, want busy so that the event is retried", err)
	}
}

func TestReindexDropsMalformedEvents(t *testing.T) {
	f := &fakeReindexer{}
	for name, data := range map[string][]byte{
		"not protobuf": {0xff, 0xff},
		"bad id":       marshal(t, &documentv1.DocumentReindexRequested{DocumentId: "x", OwnerId: "alice"}),
		"no owner":     marshal(t, &documentv1.DocumentReindexRequested{DocumentId: uuid.NewString()}),
	} {
		if err := reindex(t.Context(), f, data); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if f.calls != 0 {
		t.Errorf("reindexer called %d times", f.calls)
	}
}

type fakeStatus struct {
	configs []connectors.Config
	at      time.Time
	synced  []connectors.Sync
	err     error
}

func (f *fakeStatus) ApplyConfigured(_ context.Context, c []connectors.Config, at time.Time) error {
	f.configs, f.at = c, at
	return f.err
}

func (f *fakeStatus) ApplySynced(_ context.Context, s connectors.Sync) error {
	f.synced = append(f.synced, s)
	return f.err
}

func TestApplyConnectorDecodesConfiguredEvents(t *testing.T) {
	status := &fakeStatus{}
	at := time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)
	ev := &ingestionv1.ConnectorsConfigured{Time: timestamppb.New(at), Connectors: []*ingestionv1.ConnectorConfig{
		{Name: "docs", Kind: "folder", Enabled: true, IntervalSeconds: 300},
		{Name: "#2", Error: "unknown kind"},
	}}
	if err := applyConnector(t.Context(), status, SubjectConnectorsConfigured, marshal(t, ev)); err != nil {
		t.Fatal(err)
	}
	want := []connectors.Config{{Name: "docs", Kind: "folder", Enabled: true, Interval: 5 * time.Minute}, {Name: "#2", Error: "unknown kind"}}
	if !slices.Equal(status.configs, want) || !status.at.Equal(at) {
		t.Errorf("configs = %+v at %v", status.configs, status.at)
	}
}

func TestApplyConnectorDecodesSyncEvents(t *testing.T) {
	status := &fakeStatus{}
	start := time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)
	docs := int32(4)
	ev := &ingestionv1.ConnectorSynced{
		Name: "docs", Outcome: ingestionv1.SyncOutcome_SYNC_OUTCOME_PARTIAL, Documents: &docs, Error: "1 items failed",
		StartTime: timestamppb.New(start), EndTime: timestamppb.New(start.Add(time.Minute)),
		Kind: "folder", Enabled: true, IntervalSeconds: 300,
	}
	if err := applyConnector(t.Context(), status, SubjectConnectorSynced, marshal(t, ev)); err != nil {
		t.Fatal(err)
	}
	got := status.synced[0]
	if len(status.synced) != 1 || got.Name != "docs" || got.Outcome != ingestionv1.SyncOutcome_SYNC_OUTCOME_PARTIAL ||
		!got.Start.Equal(start) || !got.End.Equal(start.Add(time.Minute)) || got.Documents == nil || *got.Documents != 4 ||
		got.Error != "1 items failed" || got.Kind != "folder" || !got.Enabled || got.Interval != 5*time.Minute {
		t.Errorf("synced = %+v", status.synced)
	}
	// A run that failed before it started has no start time.
	// An unknown document count stays unknown.
	ev.StartTime, ev.Documents = nil, nil
	if err := applyConnector(t.Context(), status, SubjectConnectorSynced, marshal(t, ev)); err != nil ||
		!status.synced[1].Start.IsZero() || status.synced[1].Documents != nil {
		t.Errorf("without start: %+v, %v", status.synced, err)
	}
}

func TestApplyConnectorDropsMalformedAndReturnsErrors(t *testing.T) {
	status := &fakeStatus{}
	noEnd := &ingestionv1.ConnectorSynced{Name: "docs"}
	noName := &ingestionv1.ConnectorSynced{EndTime: timestamppb.Now()}
	for _, ev := range []*ingestionv1.ConnectorSynced{noEnd, noName} {
		if err := applyConnector(t.Context(), status, SubjectConnectorSynced, marshal(t, ev)); err != nil {
			t.Errorf("malformed event: err = %v, want it dropped", err)
		}
	}
	if len(status.synced) != 0 {
		t.Errorf("synced = %+v", status.synced)
	}
	if err := applyConnector(t.Context(), status, SubjectConnectorSynced, []byte{0xff}); err == nil {
		t.Error("garbage payload was accepted")
	}
	if err := applyConnector(t.Context(), status, SubjectConnectorsConfigured, []byte{0xff}); err == nil {
		t.Error("garbage payload was accepted")
	}
	if err := applyConnector(t.Context(), status, SubjectUploaded, nil); err == nil {
		t.Error("unexpected subject was accepted")
	}
	status.err = errors.New("db down")
	ev := &ingestionv1.ConnectorSynced{Name: "docs", EndTime: timestamppb.Now()}
	if err := applyConnector(t.Context(), status, SubjectConnectorSynced, marshal(t, ev)); err == nil {
		t.Error("a failing store must fail the event so it is redelivered")
	}
}

func TestConnectorsChangedNamesIdsOnly(t *testing.T) {
	sender := &fakeSender{}
	if err := NewPublisher(sender).ConnectorsChanged(t.Context(), []string{"s1"}, []string{"i1", "i2"}); err != nil {
		t.Fatal(err)
	}
	ev, ok := sender.msg.(*ingestionv1.ConnectorsChanged)
	if sender.subject != "knowcel.ingestion.connectors_changed" || !ok || sender.id == "" {
		t.Fatalf("sent %q %q %T", sender.subject, sender.id, sender.msg)
	}
	if !slices.Equal(ev.GetServiceIds(), []string{"s1"}) || !slices.Equal(ev.GetInstanceIds(), []string{"i1", "i2"}) || ev.GetTime() == nil {
		t.Errorf("event = %v", ev)
	}
}
