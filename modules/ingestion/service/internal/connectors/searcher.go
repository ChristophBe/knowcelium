package connectors

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	ingestionv1 "github.com/ChristophBe/knowcelium/modules/ingestion/api/go/ingestionv1"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/registry"
)

// A live search asks the services of the connector instances over HTTP
// (/v1/search of connector-api/openapi.yaml, docs/adr/0017-connectors-are-services.md).

// ErrUnavailable means the connector instances cannot be read, so nothing can be searched.
var ErrUnavailable = errors.New("the connector registry is not available")

const (
	// maxLimit is the most snippets a search returns and a service is asked for.
	maxLimit = 20
	// capSearch is the capability a service needs for its instances to be searched.
	capSearch = "search"
)

// Instances lists the connector instances with what it takes to call them;
// *registry.Registry does.
type Instances interface {
	Managed(ctx context.Context) ([]registry.Managed, error)
}

// Caller asks a service to search one of its instances; *registry.HTTPClient does.
type Caller interface {
	Search(ctx context.Context, baseURL, secret string, settings map[string]any, query string, limit int) ([]registry.Snippet, error)
}

// Searcher searches the instances that allow live search.
type Searcher struct {
	instances Instances
	caller    Caller
	log       *slog.Logger
	// timeout bounds the whole search. An instance gets a bit less of it, so
	// that a slow one is reported by name instead of failing the search.
	timeout time.Duration
}

func NewSearcher(instances Instances, caller Caller, timeout time.Duration, log *slog.Logger) *Searcher {
	return &Searcher{instances: instances, caller: caller, timeout: timeout, log: log}
}

// Search asks every instance the request names (all of them when it names
// none) that the caller may read, concurrently, and merges what they find. An
// instance that fails or is too slow is named in UnavailableConnectors and
// never fails the search.
func (s *Searcher) Search(ctx context.Context, req *ingestionv1.ConnectorSearchRequest) (*ingestionv1.ConnectorSearchReply, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	managed, err := s.instances.Managed(ctx)
	if err != nil {
		if ctx.Err() != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, ctx.Err()
		}
		s.log.WarnContext(ctx, "list connector instances for a search", "error", err)
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	var asked []registry.Managed
	for _, m := range managed {
		if asks(m, req) {
			asked = append(asked, m)
		}
	}
	limit := min(max(int(req.GetLimit()), 1), maxLimit)
	each, cancelEach := context.WithTimeout(ctx, s.timeout*4/5)
	defer cancelEach()
	results := make([][]*ingestionv1.ConnectorSnippet, len(asked))
	failed := make([]bool, len(asked))
	var wg sync.WaitGroup
	for i, m := range asked {
		wg.Add(1)
		go func() {
			defer wg.Done()
			found, err := s.caller.Search(each, m.Service.URL, m.ServiceSecret, m.Settings, req.GetQuery(), limit)
			if err != nil {
				// The error names what happened, never the settings that were sent.
				s.log.WarnContext(ctx, "live search of a connector failed", "connector", m.Instance.Name, "error", err)
				failed[i] = true
				return
			}
			for _, f := range found {
				if f.Text == "" {
					continue
				}
				if len(results[i]) == limit {
					break
				}
				results[i] = append(results[i], &ingestionv1.ConnectorSnippet{
					Connector: m.Instance.Name, Title: f.Title, Text: f.Text, SourceUrl: f.SourceURL, ExternalId: f.ExternalID,
				})
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); errors.Is(err, context.Canceled) {
		return nil, err
	}
	reply := &ingestionv1.ConnectorSearchReply{}
	var lists [][]*ingestionv1.ConnectorSnippet
	for i, m := range asked {
		reply.SearchedConnectors = append(reply.SearchedConnectors, m.Instance.Name)
		if failed[i] {
			reply.UnavailableConnectors = append(reply.UnavailableConnectors, m.Instance.Name)
			continue
		}
		lists = append(lists, results[i])
	}
	reply.Snippets = interleave(lists)
	if len(reply.Snippets) > limit {
		reply.Snippets = reply.Snippets[:limit]
	}
	return reply, nil
}

// asks reports whether a search for this caller asks the instance: it allows
// live search and its service can, it was named (when names are given), it is
// within the scope (when teams are given) and the caller may read it.
func asks(m registry.Managed, req *ingestionv1.ConnectorSearchRequest) bool {
	i := m.Instance
	if !i.LiveSearch || !slices.Contains(m.Service.Capabilities, capSearch) {
		return false
	}
	if len(req.GetConnectorIds()) > 0 && !slices.Contains(req.GetConnectorIds(), i.Name) {
		return false
	}
	shared := func(teams []string) bool {
		return slices.ContainsFunc(i.TeamIDs, func(id uuid.UUID) bool { return slices.Contains(teams, id.String()) })
	}
	if len(req.GetScopeTeamIds()) > 0 {
		return shared(req.GetScopeTeamIds()) && shared(req.GetMemberTeamIds())
	}
	return i.Public || shared(req.GetMemberTeamIds())
}

// interleave puts the best of each instance first: round robin over the lists.
func interleave(lists [][]*ingestionv1.ConnectorSnippet) []*ingestionv1.ConnectorSnippet {
	var merged []*ingestionv1.ConnectorSnippet
	for rank := 0; ; rank++ {
		more := false
		for _, l := range lists {
			if rank < len(l) {
				merged = append(merged, l[rank])
				more = true
			}
		}
		if !more {
			return merged
		}
	}
}
