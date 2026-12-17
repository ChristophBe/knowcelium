package registry

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func infoHandler(wantSecret string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if wantSecret != "" && r.Header.Get("Authorization") != "Bearer "+wantSecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/info":
			_, _ = w.Write([]byte(`{"kind":"wiki","title":"Wiki","contract_versions":["v1"],"capabilities":["sync","search","bogus"],"complete":true,
				"settings_schema":{"properties":{"token":{"type":"string","writeOnly":true}}}}`))
		case "/v1/validate":
			var body struct {
				Settings map[string]any `json:"settings"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Settings["token"] == "good" {
				_, _ = w.Write([]byte(`{"valid":true}`))
				return
			}
			_, _ = w.Write([]byte(`{"valid":false,"problems":[{"setting":"token","message":"The wiki refused the token."}]}`))
		case "/v1/search":
			var body struct {
				Settings map[string]any `json:"settings"`
				Query    string         `json:"query"`
				Limit    int            `json:"limit"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Settings["token"] != "good" || body.Query != "boxes" || body.Limit != 3 {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			_, _ = w.Write([]byte(`{"snippets":[{"text":"40 boxes","source_url":"https://wiki/1","title":"Stock","external_id":"p1"},{"text":"bare","source_url":"https://wiki/2"}]}`))
		case "/redirect":
			http.Redirect(w, r, "http://169.254.169.254/", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}
}

func TestHTTPClientInfoAndValidate(t *testing.T) {
	srv := httptest.NewServer(infoHandler("the-secret"))
	defer srv.Close()
	c := NewHTTPClient()

	info, err := c.Info(t.Context(), srv.URL, "the-secret")
	if err != nil {
		t.Fatal(err)
	}
	if info.Kind != "wiki" || !info.Complete || strings.Join(info.Capabilities, ",") != "sync,search" {
		t.Errorf("info = %+v", info)
	}

	var se *ServiceError
	if _, err := c.Info(t.Context(), srv.URL, "wrong"); !errors.As(err, &se) || se.Status != 401 || !strings.Contains(se.Message, "refused the secret") {
		t.Errorf("wrong secret: %v", err)
	}
	if _, err := c.Info(t.Context(), srv.URL+"/nope", "the-secret"); !errors.As(err, &se) {
		t.Errorf("404: %v", err)
	}
	if err := c.do(t.Context(), http.MethodGet, srv.URL+"/redirect", "the-secret", nil, &struct{}{}); !errors.As(err, &se) || se.Status != http.StatusFound {
		t.Errorf("a redirect was followed or not reported: %v", err)
	}

	problems, err := c.Validate(t.Context(), srv.URL, "the-secret", map[string]any{"token": "bad"})
	if err != nil || len(problems) != 1 || problems[0].Setting != "token" {
		t.Errorf("problems = %+v, %v", problems, err)
	}
	if problems, err := c.Validate(t.Context(), srv.URL, "the-secret", map[string]any{"token": "good"}); err != nil || problems != nil {
		t.Errorf("good settings: %+v, %v", problems, err)
	}
}

func TestHTTPClientRefusesBlockedAddresses(t *testing.T) {
	c := NewHTTPClient()
	_, err := c.Info(t.Context(), "http://169.254.169.254", "")
	var se *ServiceError
	if !errors.As(err, &se) || !strings.Contains(se.Message, "refused") {
		t.Errorf("err = %v, want the dial refused", err)
	}
}

func TestHTTPClientRejectsNonConnectorAnswers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }))
	defer srv.Close()
	if _, err := NewHTTPClient().Info(t.Context(), srv.URL, ""); err == nil || !strings.Contains(err.Error(), "did not answer as a connector service") {
		t.Errorf("err = %v", err)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"kind":"X","title":"t","contract_versions":["v1"],"capabilities":[],"complete":false,"settings_schema":{}}`))
	}))
	defer bad.Close()
	if _, err := NewHTTPClient().Info(t.Context(), bad.URL, ""); err == nil {
		t.Error("an invalid kind was accepted")
	}
}

func TestHTTPClientSearch(t *testing.T) {
	srv := httptest.NewServer(infoHandler("the-secret"))
	defer srv.Close()
	c := NewHTTPClient()
	got, err := c.Search(t.Context(), srv.URL, "the-secret", map[string]any{"token": "good"}, "boxes", 3)
	if err != nil {
		t.Fatal(err)
	}
	want := []Snippet{{Text: "40 boxes", SourceURL: "https://wiki/1", Title: "Stock", ExternalID: "p1"}, {Text: "bare", SourceURL: "https://wiki/2"}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("snippets = %+v", got)
	}
	var se *ServiceError
	if _, err := c.Search(t.Context(), srv.URL, "the-secret", map[string]any{"token": "bad"}, "boxes", 3); !errors.As(err, &se) || se.Status != 422 {
		t.Errorf("a service that rejects the search: %v", err)
	}
}
