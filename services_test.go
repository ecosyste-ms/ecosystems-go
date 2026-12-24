package ecosystems

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLookupPackagesByRepositoryURLFollowsLinkAndCaps(t *testing.T) {
	var sawNextUserAgent bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/packages/lookup" {
			t.Fatalf("path = %q, want /packages/lookup", r.URL.Path)
		}
		if r.URL.Query().Get("page") == "2" {
			sawNextUserAgent = r.Header.Get("User-Agent") == "test-agent/1.0"
			writeTestJSON(w, `[
				{"purl":"pkg:npm/b","name":"b","ecosystem":"npm"},
				{"purl":"pkg:npm/c","name":"c","ecosystem":"npm"}
			]`)
			return
		}
		if got := r.URL.Query().Get("repository_url"); got != "https://github.com/acme/widget" {
			t.Fatalf("repository_url = %q", got)
		}
		w.Header().Set("Link", fmt.Sprintf(`<%s/packages/lookup?page=2>; rel="next"`, "http://"+r.Host))
		writeTestJSON(w, `[{"purl":"pkg:npm/a","name":"a","ecosystem":"npm"}]`)
	}))
	defer srv.Close()

	client, err := NewClient("test-agent/1.0", WithPackagesServer(srv.URL))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	got, err := client.LookupPackagesByRepositoryURL(context.Background(), "https://github.com/acme/widget", 2)
	if err != nil {
		t.Fatalf("LookupPackagesByRepositoryURL() error = %v", err)
	}
	if len(got) != 2 || got[0].PURL != "pkg:npm/a" || got[1].PURL != "pkg:npm/b" {
		t.Fatalf("packages = %+v, want first two linked rows", got)
	}
	if !sawNextUserAgent {
		t.Fatal("linked request did not carry configured User-Agent")
	}
}

func TestLookupPackagesByRepositoryURLSignalsPageCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next := r.URL.Query().Get("page")
		if next == "" {
			next = "1"
		}
		w.Header().Set("Link", fmt.Sprintf(`<%s/packages/lookup?page=%s>; rel="next"`, "http://"+r.Host, next+"x"))
		writeTestJSON(w, `[{"purl":"pkg:npm/a","name":"a","ecosystem":"npm"}]`)
	}))
	defer srv.Close()

	client, err := NewClient("test-agent/1.0", WithPackagesServer(srv.URL))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	_, err = client.LookupPackagesByRepositoryURL(context.Background(), "https://github.com/acme/widget", 0)
	if err == nil || !strings.Contains(err.Error(), "pagination exceeded max pages") {
		t.Fatalf("error = %v, want pagination cap error", err)
	}
}

func TestLookupCompactPackagesByRepositoryURLFollowsLinkAndCaps(t *testing.T) {
	var requests, compactRequests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/packages/lookup" {
			t.Fatalf("path = %q, want /packages/lookup", r.URL.Path)
		}
		requests++
		if r.URL.Query().Get("compact") == "true" {
			compactRequests++
		}
		if r.URL.Query().Get("page") == "2" {
			if r.Header.Get("User-Agent") != "test-agent/1.0" {
				t.Errorf("linked request User-Agent = %q", r.Header.Get("User-Agent"))
			}
			writeTestJSON(w, `[
				{"id":2,"name":"b","ecosystem":"npm","registry":{"name":"npmjs.org"},"purl":"pkg:npm/b","repo_metadata":{"id":7,"fork":false}},
				{"id":3,"name":"c","ecosystem":"npm","registry":{"name":"npmjs.org"},"purl":"pkg:npm/c","repo_metadata":{"id":7,"fork":false}}
			]`)
			return
		}
		if got := r.URL.Query().Get("repository_url"); got != "https://github.com/acme/widget" {
			t.Fatalf("repository_url = %q", got)
		}
		w.Header().Set("Link", fmt.Sprintf(`<%s/packages/lookup?compact=true&page=2>; rel="next"`, "http://"+r.Host))
		writeTestJSON(w, `[{"id":1,"updated_at":"2026-12-01T00:00:00Z","name":"a","ecosystem":"npm","registry":{"name":"npmjs.org"},"purl":"pkg:npm/a","repository_url":"https://github.com/acme/widget","repo_metadata":{"id":7,"fork":false},"description":null}]`)
	}))
	defer srv.Close()

	client, err := NewClient("test-agent/1.0", WithPackagesServer(srv.URL))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	got, err := client.LookupCompactPackagesByRepositoryURL(context.Background(), "https://github.com/acme/widget", 2)
	if err != nil {
		t.Fatalf("LookupCompactPackagesByRepositoryURL() error = %v", err)
	}
	if requests != 2 || compactRequests != 2 {
		t.Fatalf("requests = %d, compact requests = %d, want 2 compact requests", requests, compactRequests)
	}
	if len(got) != 2 {
		t.Fatalf("len(packages) = %d, want 2 (capped)", len(got))
	}
	first := got[0]
	if first.Name != "a" || first.Ecosystem != "npm" || first.Registry.Name != "npmjs.org" || first.PURL.MustGet() != "pkg:npm/a" {
		t.Fatalf("first package = %+v, want a from npmjs.org", first)
	}
	if first.RepositoryURL.MustGet() != "https://github.com/acme/widget" || !first.Description.IsNull() {
		t.Fatalf("first package nullable fields = %+v", first)
	}
	if first.UpdatedAt.IsZero() || first.RepoMetadata.ID.MustGet() != 7 {
		t.Fatalf("first package updated_at or repo_metadata not decoded: %+v", first)
	}
	if got[1].Name != "b" || got[1].Registry.Name != "npmjs.org" {
		t.Fatalf("second package = %+v, want b from the linked page", got[1])
	}
}

func TestLookupPackagesByRepositoryURLStaysFull(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("compact") {
			t.Errorf("full lookup sent compact=%q", r.URL.Query().Get("compact"))
		}
		writeTestJSON(w, `[{"purl":"pkg:npm/a","name":"a","ecosystem":"npm"}]`)
	}))
	defer srv.Close()

	client, err := NewClient("test-agent/1.0", WithPackagesServer(srv.URL))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if _, err := client.LookupPackagesByRepositoryURL(context.Background(), "https://github.com/acme/widget", 0); err != nil {
		t.Fatalf("LookupPackagesByRepositoryURL() error = %v", err)
	}
}

func TestLookupCompactPackagesByRepositoryURLStatus(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		wantErr string
	}{
		{name: "not found", status: http.StatusNotFound},
		{name: "server error", status: http.StatusInternalServerError, wantErr: "status 500"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
			}))
			defer srv.Close()

			client, err := NewClient("test-agent/1.0", WithPackagesServer(srv.URL))
			if err != nil {
				t.Fatalf("NewClient() error = %v", err)
			}
			got, err := client.LookupCompactPackagesByRepositoryURL(context.Background(), "https://github.com/acme/widget", 0)
			if tt.wantErr == "" {
				if err != nil || got != nil {
					t.Fatalf("got %+v, %v; want nil, nil", got, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestLookupPackagesByPURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("purl"); got != "pkg:gem/rake" {
			t.Fatalf("purl = %q", got)
		}
		writeTestJSON(w, `[{"purl":"pkg:gem/rake","name":"rake","ecosystem":"rubygems","repository_url":"https://github.com/ruby/rake"}]`)
	}))
	defer srv.Close()

	client, err := NewClient("test-agent/1.0", WithPackagesServer(srv.URL))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	got, err := client.LookupPackagesByPURL(context.Background(), "pkg:gem/rake")
	if err != nil {
		t.Fatalf("LookupPackagesByPURL() error = %v", err)
	}
	if len(got) != 1 || !got[0].RepositoryURL.IsSpecified() || got[0].RepositoryURL.MustGet() != "https://github.com/ruby/rake" {
		t.Fatalf("packages = %+v", got)
	}
}

func TestGetDependentPackagesFollowsLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/registries/npmjs.org/packages/lodash/dependent_packages" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("page") == "2" {
			writeTestJSON(w, `[{"purl":"pkg:npm/downstream-b","name":"downstream-b","ecosystem":"npm"}]`)
			return
		}
		w.Header().Set("Link", fmt.Sprintf(`<%s/registries/npmjs.org/packages/lodash/dependent_packages?page=2>; rel=next`, "http://"+r.Host))
		writeTestJSON(w, `[{"purl":"pkg:npm/downstream-a","name":"downstream-a","ecosystem":"npm"}]`)
	}))
	defer srv.Close()

	client, err := NewClient("test-agent/1.0", WithPackagesServer(srv.URL))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	got, err := client.GetDependentPackages(context.Background(), "npmjs.org", "lodash", 0)
	if err != nil {
		t.Fatalf("GetDependentPackages() error = %v", err)
	}
	if len(got) != 2 || got[1].PURL != "pkg:npm/downstream-b" {
		t.Fatalf("dependents = %+v", got)
	}
}

func TestGetAdvisoriesByRepoURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("repository_url"); got != "https://github.com/rails/rails" {
			t.Fatalf("repository_url = %q", got)
		}
		writeTestJSON(w, `[{"uuid":"GHSA-1","repository_url":"https://github.com/rails/rails"}]`)
	}))
	defer srv.Close()

	client, err := NewClient("test-agent/1.0", WithAdvisoriesServer(srv.URL))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	got, err := client.GetAdvisoriesByRepoURL(context.Background(), "https://github.com/rails/rails", 10)
	if err != nil {
		t.Fatalf("GetAdvisoriesByRepoURL() error = %v", err)
	}
	if len(got) != 1 || got[0].UUID == nil || *got[0].UUID != "GHSA-1" {
		t.Fatalf("advisories = %+v", got)
	}
}

func TestGetCommitsAndIssuesSummary(t *testing.T) {
	commitsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeTestJSON(w, `{"full_name":"acme/widget","total_commits":42}`)
	}))
	defer commitsSrv.Close()
	issuesSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeTestJSON(w, `{"full_name":"acme/widget","issues_count":7}`)
	}))
	defer issuesSrv.Close()

	client, err := NewClient("test-agent/1.0",
		WithCommitsServer(commitsSrv.URL),
		WithIssuesServer(issuesSrv.URL),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	commits, err := client.GetCommitsSummary(context.Background(), "https://github.com/acme/widget")
	if err != nil {
		t.Fatalf("GetCommitsSummary() error = %v", err)
	}
	if commits == nil || commits.TotalCommits == nil || *commits.TotalCommits != 42 {
		t.Fatalf("commits summary = %+v", commits)
	}
	issues, err := client.GetIssuesSummary(context.Background(), "https://github.com/acme/widget")
	if err != nil {
		t.Fatalf("GetIssuesSummary() error = %v", err)
	}
	if issues == nil || issues.IssuesCount == nil || *issues.IssuesCount != 7 {
		t.Fatalf("issues summary = %+v", issues)
	}
}

func TestGetSummariesAbsentOrError(t *testing.T) {
	methods := []struct {
		name string
		get  func(*Client) (bool, error)
	}{
		{"commits", func(c *Client) (bool, error) {
			got, err := c.GetCommitsSummary(context.Background(), "https://github.com/acme/widget")
			return got == nil, err
		}},
		{"issues", func(c *Client) (bool, error) {
			got, err := c.GetIssuesSummary(context.Background(), "https://github.com/acme/widget")
			return got == nil, err
		}},
	}
	cases := []struct {
		name    string
		status  int
		wantErr bool
	}{
		{"accepted_empty", http.StatusAccepted, false},
		{"not_found", http.StatusNotFound, false},
		{"server_error", http.StatusInternalServerError, true},
		{"forbidden", http.StatusForbidden, true},
	}
	for _, method := range methods {
		for _, tt := range cases {
			t.Run(method.name+"/"+tt.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodGet || r.URL.Path != "/repositories/lookup" || r.URL.Query().Get("url") != "https://github.com/acme/widget" {
						t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					}
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tt.status)
				}))
				defer srv.Close()

				client, err := NewClient("test-agent/1.0", WithCommitsServer(srv.URL), WithIssuesServer(srv.URL))
				if err != nil {
					t.Fatalf("NewClient() error = %v", err)
				}
				absent, err := method.get(client)
				if !absent {
					t.Fatal("summary should be nil")
				}
				if tt.wantErr {
					want := fmt.Sprintf("get %s summary failed with status %d", method.name, tt.status)
					if err == nil || err.Error() != want {
						t.Fatalf("error = %v, want %q", err, want)
					}
				} else if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			})
		}
	}
}

func TestDefaultHTTPClientRetriesGET(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		if hits == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		writeTestJSON(w, `[]`)
	}))
	defer srv.Close()

	client, err := NewClient("test-agent/1.0", WithPackagesServer(srv.URL))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if _, err := client.ListRegistries(context.Background()); err != nil {
		t.Fatalf("ListRegistries() error = %v", err)
	}
	if hits != 2 {
		t.Fatalf("hits = %d, want retry", hits)
	}
}

func TestNextLink(t *testing.T) {
	cases := []struct {
		header string
		want   string
	}{
		{`<https://x/api?page=2>; rel="next"`, "https://x/api?page=2"},
		{`<https://x/api?page=3>; rel="last", <https://x/api?page=2>; rel="next"`, "https://x/api?page=2"},
		{`<https://x/api?page=2>; rel=next`, "https://x/api?page=2"},
		{`<https://x/api?page=9>; rel="last"`, ""},
		{`<https://x/api?page=2&f=a,b,c>; rel="next"`, "https://x/api?page=2&f=a,b,c"},
		{"", ""},
		{"garbage", ""},
		{`<https://x/api?page=2; rel="next"`, ""},
	}
	for _, tt := range cases {
		if got := nextLink(tt.header); got != tt.want {
			t.Errorf("nextLink(%q) = %q, want %q", tt.header, got, tt.want)
		}
	}
}

func TestLookupWrapperReportsStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	client, err := NewClient("test-agent/1.0", WithPackagesServer(srv.URL))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	_, err = client.LookupPackagesByPURL(context.Background(), "pkg:npm/lodash")
	if err == nil || !strings.Contains(err.Error(), "status 500") {
		t.Fatalf("error = %v, want status 500", err)
	}
}

func writeTestJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(body))
}
