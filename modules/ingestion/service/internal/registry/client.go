package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/ChristophBe/knowcelium/connector-api/go/connectorapi"
)

const (
	callTimeout = 15 * time.Second
	maxResponse = 1 << 20
)

// Client calls connector services over the HTTP contract.
type Client interface {
	// Info fetches /v1/info; secret is the bearer secret, empty for none.
	Info(ctx context.Context, baseURL, secret string) (Info, error)
	// Validate asks /v1/validate whether settings (secrets included) are good.
	Validate(ctx context.Context, baseURL, secret string, settings map[string]any) ([]Problem, error)
}

// Problem is a thing to fix in the settings of an instance.
type Problem struct {
	Setting string
	Message string
}

// HTTPClient implements Client. It never follows redirects and never
// connects to a blocked address, whatever name led there.
type HTTPClient struct{ http *http.Client }

func NewHTTPClient() *HTTPClient {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: safeControl}
	return &HTTPClient{http: &http.Client{
		Timeout:       callTimeout,
		Transport:     &http.Transport{DialContext: dialer.DialContext, Proxy: nil, MaxIdleConns: 10, IdleConnTimeout: time.Minute},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *HTTPClient) Info(ctx context.Context, baseURL, secret string) (Info, error) {
	var raw connectorapi.Info
	if err := c.do(ctx, http.MethodGet, baseURL+"/v1/info", secret, nil, &raw); err != nil {
		return Info{}, err
	}
	return infoFromAPI(raw)
}

func (c *HTTPClient) Validate(ctx context.Context, baseURL, secret string, settings map[string]any) ([]Problem, error) {
	var resp connectorapi.ValidateResponse
	if err := c.do(ctx, http.MethodPost, baseURL+"/v1/validate", secret, connectorapi.ValidateRequest{Settings: settings}, &resp); err != nil {
		return nil, err
	}
	if resp.Valid {
		return nil, nil
	}
	var problems []Problem
	if resp.Problems != nil {
		for _, p := range *resp.Problems {
			problem := Problem{Message: p.Message}
			if p.Setting != nil {
				problem.Setting = *p.Setting
			}
			problems = append(problems, problem)
		}
	}
	if len(problems) == 0 {
		problems = []Problem{{Message: "The service rejected the settings without saying why."}}
	}
	return problems, nil
}

// ServiceError is a failed call to a service. Its text names what happened
// without repeating anything that was sent.
type ServiceError struct {
	Status  int
	Message string
}

func (e *ServiceError) Error() string { return e.Message }

func (c *HTTPClient) do(ctx context.Context, method, target, secret string, body, out any) error {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// The error text of net/http names the URL and the cause, never the body.
		var ue interface{ Unwrap() error }
		if errors.As(err, &ue) && ue.Unwrap() != nil {
			err = ue.Unwrap()
		}
		return &ServiceError{Message: "the service cannot be reached: " + err.Error()}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return &ServiceError{Status: resp.StatusCode, Message: "the service's answer could not be read"}
	}
	if len(data) > maxResponse {
		return &ServiceError{Status: resp.StatusCode, Message: "the service's answer is too large"}
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return &ServiceError{Status: resp.StatusCode, Message: "the service refused the secret (HTTP " + fmt.Sprint(resp.StatusCode) + ")"}
	case resp.StatusCode >= 300:
		return &ServiceError{Status: resp.StatusCode, Message: fmt.Sprintf("the service answered HTTP %d", resp.StatusCode)}
	}
	if err := json.Unmarshal(data, out); err != nil {
		return &ServiceError{Status: resp.StatusCode, Message: "the service did not answer as a connector service (invalid JSON)"}
	}
	return nil
}

// infoFromAPI converts and checks a /v1/info answer.
func infoFromAPI(raw connectorapi.Info) (Info, error) {
	info := Info{Title: raw.Title, Kind: raw.Kind, Complete: raw.Complete, Schema: raw.SettingsSchema}
	if raw.Description != nil {
		info.Description = *raw.Description
	}
	if raw.Version != nil {
		info.Version = *raw.Version
	}
	for _, c := range raw.Capabilities {
		if c.Valid() {
			info.Capabilities = append(info.Capabilities, string(c))
		}
	}
	if err := ValidateInfo(raw.ContractVersions, info); err != nil {
		return Info{}, err
	}
	return info, nil
}

// Snippet is a passage a service found for a live search.
type Snippet struct {
	Text, SourceURL, Title, ExternalID string
}

// Search asks /v1/search of an instance of the service for up to limit
// passages. The deadline is the context's.
func (c *HTTPClient) Search(ctx context.Context, baseURL, secret string, settings map[string]any, query string, limit int) ([]Snippet, error) {
	var resp connectorapi.SearchResponse
	req := connectorapi.SearchRequest{Settings: settings, Query: query, Limit: limit}
	if err := c.do(ctx, http.MethodPost, baseURL+"/v1/search", secret, req, &resp); err != nil {
		return nil, err
	}
	out := make([]Snippet, 0, len(resp.Snippets))
	for _, s := range resp.Snippets {
		snip := Snippet{Text: s.Text, SourceURL: s.SourceUrl}
		if s.Title != nil {
			snip.Title = *s.Title
		}
		if s.ExternalId != nil {
			snip.ExternalID = *s.ExternalId
		}
		out = append(out, snip)
	}
	return out, nil
}
