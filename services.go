package ecosystems

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/ecosyste-ms/ecosystems-go/advisories"
	"github.com/ecosyste-ms/ecosystems-go/commits"
	"github.com/ecosyste-ms/ecosystems-go/issues"
	"github.com/ecosyste-ms/ecosystems-go/packages"
)

const (
	defaultPerPage       = 100
	defaultMaxPages      = 20
	defaultAcceptContent = "application/json"
)

// LookupPackagesByPURL looks up package records matching a PURL.
func (c *Client) LookupPackagesByPURL(ctx context.Context, purl string) ([]packages.PackageWithRegistry, error) {
	resp, err := c.packagesClient.LookupPackageWithResponse(ctx, &packages.LookupPackageParams{
		PURL: &purl,
	})
	if err != nil {
		return nil, fmt.Errorf("lookup packages by purl: %w", err)
	}
	if resp.StatusCode() == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, fmt.Errorf("lookup packages by purl failed with status %d", resp.StatusCode())
	}
	if resp.JSON200 == nil {
		return nil, nil
	}
	return appendLinkedPages(c, ctx, *resp.JSON200, resp.HTTPResponse, 0)
}

// LookupPackagesByRepositoryURL looks up package records published from a source repository.
func (c *Client) LookupPackagesByRepositoryURL(ctx context.Context, repositoryURL string, maxItems int) ([]packages.PackageWithRegistry, error) {
	resp, err := c.packagesClient.LookupPackageWithResponse(ctx, &packages.LookupPackageParams{
		RepositoryURL: &repositoryURL,
	})
	if err != nil {
		return nil, fmt.Errorf("lookup packages by repository url: %w", err)
	}
	if resp.StatusCode() == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, fmt.Errorf("lookup packages by repository url failed with status %d", resp.StatusCode())
	}
	if resp.JSON200 == nil {
		return nil, nil
	}
	return appendLinkedPages(c, ctx, *resp.JSON200, resp.HTTPResponse, maxItems)
}

// CompactPackage is the reduced package record ecosyste.ms returns when a
// request sets compact=true. It keeps package identity, registry name and
// counts, while omitting large fields such as repository tags and maintainers.
type CompactPackage struct {
	ID                       int64                        `json:"id"`
	UpdatedAt                time.Time                    `json:"updated_at"`
	Name                     string                       `json:"name"`
	Ecosystem                string                       `json:"ecosystem"`
	Registry                 CompactRegistry              `json:"registry"`
	Description              nullable.Nullable[string]    `json:"description"`
	LatestReleaseNumber      nullable.Nullable[string]    `json:"latest_release_number"`
	LatestReleasePublishedAt nullable.Nullable[time.Time] `json:"latest_release_published_at"`
	RepositoryURL            nullable.Nullable[string]    `json:"repository_url"`
	RepoMetadata             CompactRepoMetadata          `json:"repo_metadata"`
	DependentPackagesCount   nullable.Nullable[int]       `json:"dependent_packages_count"`
	DependentReposCount      nullable.Nullable[int]       `json:"dependent_repos_count"`
	Downloads                nullable.Nullable[int64]     `json:"downloads"`
	DownloadsPeriod          nullable.Nullable[string]    `json:"downloads_period"`
	Licenses                 nullable.Nullable[string]    `json:"licenses"`
	Status                   nullable.Nullable[string]    `json:"status"`
	Critical                 nullable.Nullable[bool]      `json:"critical"`
	PURL                     nullable.Nullable[string]    `json:"purl"`
	PackageURL               string                       `json:"package_url"`
}

// CompactRegistry is the registry reference in a CompactPackage.
type CompactRegistry struct {
	Name string `json:"name"`
}

// CompactRepoMetadata is the repository metadata kept in a CompactPackage.
type CompactRepoMetadata struct {
	ID   nullable.Nullable[int64] `json:"id"`
	Fork nullable.Nullable[bool]  `json:"fork"`
}

// LookupCompactPackagesByRepositoryURL looks up packages published from a
// source repository and returns compact records. Use it when only package
// identity and registry name are needed, for example to fetch dependents.
// Pagination and maxItems behave as in LookupPackagesByRepositoryURL.
func (c *Client) LookupCompactPackagesByRepositoryURL(ctx context.Context, repositoryURL string, maxItems int) ([]CompactPackage, error) {
	resp, err := c.packagesClient.LookupPackage(ctx, &packages.LookupPackageParams{
		RepositoryURL: &repositoryURL,
	}, withCompact)
	if err != nil {
		return nil, fmt.Errorf("lookup compact packages by repository url: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("lookup compact packages by repository url failed with status %d", resp.StatusCode)
	}
	var first []CompactPackage
	if err := json.NewDecoder(resp.Body).Decode(&first); err != nil {
		return nil, fmt.Errorf("decode compact packages: %w", err)
	}
	return appendLinkedPages(c, ctx, first, resp, maxItems)
}

// withCompact asks the packages API for CompactPackage records.
func withCompact(_ context.Context, req *http.Request) error {
	q := req.URL.Query()
	q.Set("compact", "true")
	req.URL.RawQuery = q.Encode()
	return nil
}

// GetAdvisoriesByRepoURL returns advisories associated with a source repository.
func (c *Client) GetAdvisoriesByRepoURL(ctx context.Context, repositoryURL string, maxItems int) ([]advisories.Advisory, error) {
	perPage := perPageForCap(maxItems)
	resp, err := c.advisoriesClient.GetAdvisoriesWithResponse(ctx, &advisories.GetAdvisoriesParams{
		RepositoryURL: &repositoryURL,
		PerPage:       &perPage,
	})
	if err != nil {
		return nil, fmt.Errorf("get advisories by repository url: %w", err)
	}
	if resp.StatusCode() == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, fmt.Errorf("get advisories by repository url failed with status %d", resp.StatusCode())
	}
	if resp.JSON200 == nil {
		return nil, nil
	}
	return appendLinkedPages(c, ctx, *resp.JSON200, resp.HTTPResponse, maxItems)
}

// GetDependentPackages returns packages that depend on registry/name.
func (c *Client) GetDependentPackages(ctx context.Context, registry, name string, maxItems int) ([]packages.Package, error) {
	perPage := perPageForCap(maxItems)
	resp, err := c.packagesClient.GetRegistryPackageDependentPackagesWithResponse(
		ctx,
		registry,
		name,
		&packages.GetRegistryPackageDependentPackagesParams{PerPage: &perPage},
	)
	if err != nil {
		return nil, fmt.Errorf("get dependent packages: %w", err)
	}
	if resp.StatusCode() == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, fmt.Errorf("get dependent packages failed with status %d", resp.StatusCode())
	}
	if resp.JSON200 == nil {
		return nil, nil
	}
	return appendLinkedPages(c, ctx, *resp.JSON200, resp.HTTPResponse, maxItems)
}

// GetCommitsSummary looks up commit summary metadata for a source repository.
// It returns nil without an error when synchronization is queued or the repository is not found.
func (c *Client) GetCommitsSummary(ctx context.Context, repositoryURL string) (*commits.Repository, error) {
	resp, err := c.commitsClient.RepositoriesLookupWithResponse(ctx, &commits.RepositoriesLookupParams{
		URL: repositoryURL,
	})
	if err != nil {
		return nil, fmt.Errorf("get commits summary: %w", err)
	}
	if resp.StatusCode() == http.StatusAccepted || resp.StatusCode() == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, fmt.Errorf("get commits summary failed with status %d", resp.StatusCode())
	}
	return resp.JSON200, nil
}

// GetIssuesSummary looks up issue and pull-request summary metadata for a source repository.
// It returns nil without an error when synchronization is queued or the repository is not found.
func (c *Client) GetIssuesSummary(ctx context.Context, repositoryURL string) (*issues.Repository, error) {
	resp, err := c.issuesClient.RepositoriesLookupWithResponse(ctx, &issues.RepositoriesLookupParams{
		URL: repositoryURL,
	})
	if err != nil {
		return nil, fmt.Errorf("get issues summary: %w", err)
	}
	if resp.StatusCode() == http.StatusAccepted || resp.StatusCode() == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, fmt.Errorf("get issues summary failed with status %d", resp.StatusCode())
	}
	return resp.JSON200, nil
}

func perPageForCap(maxItems int) int {
	if maxItems > 0 && maxItems < defaultPerPage {
		return maxItems
	}
	return defaultPerPage
}

func appendLinkedPages[T any](c *Client, ctx context.Context, first []T, resp *http.Response, maxItems int) ([]T, error) {
	out, capped := capItems(first, maxItems)
	if resp == nil || capped {
		return out, nil
	}
	next := nextLink(resp.Header.Get("Link"))
	for page := 1; next != "" && page < defaultMaxPages; page++ {
		var batch []T
		nextResp, err := c.getJSON(ctx, next, &batch)
		if err != nil {
			return nil, err
		}
		out = append(out, batch...)
		out, capped = capItems(out, maxItems)
		if capped {
			return out, nil
		}
		next = nextLink(nextResp.Header.Get("Link"))
	}
	if next != "" {
		return out, fmt.Errorf("pagination exceeded max pages %d", defaultMaxPages)
	}
	return out, nil
}

func capItems[T any](items []T, maxItems int) ([]T, bool) {
	if maxItems <= 0 || len(items) <= maxItems {
		return items, false
	}
	return items[:maxItems], true
}

func (c *Client) getJSON(ctx context.Context, rawURL string, out any) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	c.setHeaders(req)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get %s failed with status %d", rawURL, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *Client) setHeaders(req *http.Request) {
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", defaultAcceptContent)
	if c.fromEmail != "" {
		req.Header.Set("From", c.fromEmail)
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
}

// nextLink extracts the URL of the rel="next" entry from an RFC 8288 Link header.
func nextLink(header string) string {
	_, rest, found := strings.Cut(header, "<")
	for found {
		u, after, closed := strings.Cut(rest, ">")
		if !closed {
			return ""
		}
		var params string
		params, rest, found = strings.Cut(after, "<")
		if strings.Contains(params, `rel="next"`) || strings.Contains(params, "rel=next") {
			return u
		}
	}
	return ""
}
