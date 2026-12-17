package connectors

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	ingestionv1 "github.com/ChristophBe/knowcelium/modules/ingestion/api/go/ingestionv1"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/registry"
)

type fakeInstances struct {
	list []registry.Managed
	err  error
}

func (f fakeInstances) Managed(context.Context) ([]registry.Managed, error) { return f.list, f.err }

// fakeServices answers by service URL: a snippet list, an error, or nothing
// until the context ends (a service that hangs).
type fakeServices struct {
	mu    sync.Mutex
	found map[string][]registry.Snippet
	fail  map[string]error
	hang  map[string]bool
	asked []string
	limit int
	conf  map[string]any
	token string
}

func (f *fakeServices) Search(ctx context.Context, baseURL, secret string, settings map[string]any, query string, limit int) ([]registry.Snippet, error) {
	f.mu.Lock()
	f.asked = append(f.asked, baseURL+"|"+query)
	f.limit, f.conf, f.token = limit, settings, secret
	f.mu.Unlock()
	if f.hang[baseURL] {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return f.found[baseURL], f.fail[baseURL]
}

func instance(name, url string, teams ...uuid.UUID) registry.Managed {
	return registry.Managed{
		Instance:      registry.Instance{Name: name, LiveSearch: true, Public: len(teams) == 0, TeamIDs: teams},
		Service:       registry.Service{URL: url, Capabilities: []string{"sync", "search"}},
		ServiceSecret: "s3cret",
		Settings:      map[string]any{"token": "t"},
	}
}

func snip(text string) registry.Snippet {
	return registry.Snippet{Text: text, SourceURL: "https://x/" + text}
}

func names(r *ingestionv1.ConnectorSearchReply) (found, unavailable, searched []string) {
	for _, s := range r.GetSnippets() {
		found = append(found, s.GetConnector()+":"+s.GetText())
	}
	return found, r.GetUnavailableConnectors(), r.GetSearchedConnectors()
}

func search(t *testing.T, list []registry.Managed, svc *fakeServices, req *ingestionv1.ConnectorSearchRequest) *ingestionv1.ConnectorSearchReply {
	t.Helper()
	got, err := NewSearcher(fakeInstances{list: list}, svc, 200*time.Millisecond, slog.New(slog.DiscardHandler)).Search(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestSearchCallsEachInstanceWithItsSecretAndSettings(t *testing.T) {
	svc := &fakeServices{found: map[string][]registry.Snippet{"http://a": {snip("one"), snip("two")}, "http://b": {snip("three")}}}
	got := search(t, []registry.Managed{instance("a", "http://a"), instance("b", "http://b")}, svc, &ingestionv1.ConnectorSearchRequest{Query: "boxes", Limit: 3})
	found, unavailable, searched := names(got)
	// The best of each instance first.
	if want := []string{"a:one", "b:three", "a:two"}; !reflect.DeepEqual(found, want) {
		t.Errorf("snippets = %v, want %v", found, want)
	}
	if len(unavailable) != 0 || !reflect.DeepEqual(searched, []string{"a", "b"}) {
		t.Errorf("unavailable %v, searched %v", unavailable, searched)
	}
	if svc.token != "s3cret" || svc.conf["token"] != "t" || svc.limit != 3 {
		t.Errorf("called with secret %q settings %v limit %d", svc.token, svc.conf, svc.limit)
	}
}

func TestAnOfflineInstanceIsNamedWhileTheOthersStillAnswer(t *testing.T) {
	svc := &fakeServices{
		found: map[string][]registry.Snippet{"http://ok": {snip("fine")}},
		fail:  map[string]error{"http://down": errors.New("the service cannot be reached")},
		hang:  map[string]bool{"http://slow": true},
	}
	list := []registry.Managed{instance("down", "http://down"), instance("ok", "http://ok"), instance("slow", "http://slow")}
	got := search(t, list, svc, &ingestionv1.ConnectorSearchRequest{Query: "q"})
	found, unavailable, searched := names(got)
	if !reflect.DeepEqual(found, []string{"ok:fine"}) {
		t.Errorf("snippets = %v", found)
	}
	if !reflect.DeepEqual(unavailable, []string{"down", "slow"}) || len(searched) != 3 {
		t.Errorf("unavailable %v, searched %v", unavailable, searched)
	}
}

func TestOnlyInstancesTheCallerMayReadAndThatAllowLiveSearchAreAsked(t *testing.T) {
	t1, t2, t3 := uuid.New(), uuid.New(), uuid.New()
	off := instance("off", "http://off")
	off.Instance.LiveSearch = false
	noSearch := instance("nosearch", "http://nosearch")
	noSearch.Service.Capabilities = []string{"sync"}
	list := []registry.Managed{
		instance("public", "http://public"), instance("team1", "http://team1", t1), instance("team2", "http://team2", t2),
		instance("team3", "http://team3", t3), off, noSearch,
	}
	svc := &fakeServices{}
	req := func(r *ingestionv1.ConnectorSearchRequest) []string {
		_, _, searched := names(search(t, list, svc, r))
		return searched
	}
	if got := req(&ingestionv1.ConnectorSearchRequest{Query: "q"}); !reflect.DeepEqual(got, []string{"public"}) {
		t.Errorf("without teams: %v", got)
	}
	member := []string{t1.String(), t2.String()}
	if got := req(&ingestionv1.ConnectorSearchRequest{Query: "q", MemberTeamIds: member}); !reflect.DeepEqual(got, []string{"public", "team1", "team2"}) {
		t.Errorf("as a member: %v", got)
	}
	if got := req(&ingestionv1.ConnectorSearchRequest{Query: "q", MemberTeamIds: member, ScopeTeamIds: []string{t2.String()}}); !reflect.DeepEqual(got, []string{"team2"}) {
		t.Errorf("within a scope: %v", got)
	}
	if got := req(&ingestionv1.ConnectorSearchRequest{Query: "q", MemberTeamIds: member, ConnectorIds: []string{"team1", "off"}}); !reflect.DeepEqual(got, []string{"team1"}) {
		t.Errorf("by name: %v", got)
	}
}

func TestSearchLimitsTheSnippetsAndSkipsEmptyOnes(t *testing.T) {
	svc := &fakeServices{found: map[string][]registry.Snippet{"http://a": {snip("1"), {}, snip("2"), snip("3")}}}
	got := search(t, []registry.Managed{instance("a", "http://a")}, svc, &ingestionv1.ConnectorSearchRequest{Query: "q", Limit: 2})
	if found, _, _ := names(got); !reflect.DeepEqual(found, []string{"a:1", "a:2"}) {
		t.Errorf("snippets = %v", found)
	}
	search(t, []registry.Managed{instance("a", "http://a")}, svc, &ingestionv1.ConnectorSearchRequest{Query: "q", Limit: 500})
	if svc.limit != maxLimit {
		t.Errorf("a service was asked for %d, want at most %d", svc.limit, maxLimit)
	}
}

func TestSearchIsUnavailableWhenTheInstancesCannotBeRead(t *testing.T) {
	_, err := NewSearcher(fakeInstances{err: errors.New("db down")}, &fakeServices{}, time.Second, slog.New(slog.DiscardHandler)).
		Search(t.Context(), &ingestionv1.ConnectorSearchRequest{Query: "q"})
	if !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}
}

func TestACanceledSearchReturnsTheCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	svc := &fakeServices{hang: map[string]bool{"http://a": true}}
	_, err := NewSearcher(fakeInstances{list: []registry.Managed{instance("a", "http://a")}}, svc, time.Second, slog.New(slog.DiscardHandler)).
		Search(ctx, &ingestionv1.ConnectorSearchRequest{Query: "q"})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}
