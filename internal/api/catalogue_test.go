package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/catalogue"
)

// TestCatalogueServesTheEmbeddedList checks the route against the real
// embedded catalogue (there is no seam to swap it — see catalogue.go's doc
// comment on why it is a package-level var, not something Options carries):
// every entry is present, and each has the five documented fields.
func TestCatalogueServesTheEmbeddedList(t *testing.T) {
	want, err := catalogue.Load()
	if err != nil {
		t.Fatalf("catalogue.Load: %v", err)
	}

	var got struct {
		Providers []catalogue.Provider `json:"providers"`
	}
	if code := getJSON(t, testHandler(t), "/api/catalogue", &got); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(got.Providers) != len(want) {
		t.Fatalf("got %d providers, want %d (the whole embedded catalogue)", len(got.Providers), len(want))
	}
	for i, p := range got.Providers {
		if p.Name == "" {
			t.Errorf("entry %d has an empty name", i)
		}
		if p != want[i] {
			t.Errorf("entry %d = %+v, want %+v", i, p, want[i])
		}
	}
}

// TestCatalogueQFiltersByNameOrDescription pins the ?q= contract: a
// case-insensitive substring match against name OR description, same style
// as GET /api/kinds.
func TestCatalogueQFiltersByNameOrDescription(t *testing.T) {
	h := testHandler(t)

	var byName struct {
		Providers []catalogue.Provider `json:"providers"`
	}
	if code := getJSON(t, h, "/api/catalogue?q=function-go-templating", &byName); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(byName.Providers) != 1 || byName.Providers[0].Name != "function-go-templating" {
		t.Fatalf("q=function-go-templating = %+v, want exactly the one matching entry", byName.Providers)
	}

	// Every entry with "aws" in its name, description, or neither must be
	// handled consistently: this just checks the query returns a strict
	// subset of the full list and every returned entry actually matches.
	all, err := catalogue.Load()
	if err != nil {
		t.Fatalf("catalogue.Load: %v", err)
	}
	var byAws struct {
		Providers []catalogue.Provider `json:"providers"`
	}
	if code := getJSON(t, h, "/api/catalogue?q=aws", &byAws); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(byAws.Providers) == 0 || len(byAws.Providers) >= len(all) {
		t.Fatalf("q=aws returned %d of %d entries, want a non-empty strict subset", len(byAws.Providers), len(all))
	}
	for _, p := range byAws.Providers {
		if !strings.Contains(strings.ToLower(p.Name), "aws") && !strings.Contains(strings.ToLower(p.Description), "aws") {
			t.Errorf("q=aws matched %+v, which contains \"aws\" in neither name nor description", p)
		}
	}

	var none struct {
		Providers []catalogue.Provider `json:"providers"`
	}
	if code := getJSON(t, h, "/api/catalogue?q=this-matches-nothing-at-all", &none); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(none.Providers) != 0 {
		t.Errorf("q=this-matches-nothing-at-all = %+v, want an empty list", none.Providers)
	}
}

// TestCatalogueEmptyQMatchesEverything checks the "no q" fallback matches
// GET /api/kinds' own: an absent query string returns the whole list, not
// an empty one.
func TestCatalogueEmptyQMatchesEverything(t *testing.T) {
	want, err := catalogue.Load()
	if err != nil {
		t.Fatalf("catalogue.Load: %v", err)
	}
	var got struct {
		Providers []catalogue.Provider `json:"providers"`
	}
	if code := getJSON(t, testHandler(t), "/api/catalogue", &got); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(got.Providers) != len(want) {
		t.Errorf("got %d providers with no q, want all %d", len(got.Providers), len(want))
	}
}

// TestCatalogueParticipatesInETagCaching verifies GET /api/catalogue goes
// through wrap like every other GET — an If-None-Match echoing the previous
// response's validator is answered 304 with no body.
func TestCatalogueParticipatesInETagCaching(t *testing.T) {
	h := testHandler(t)

	first := httptest.NewRecorder()
	h.ServeHTTP(first, httptest.NewRequest("GET", "/api/catalogue", nil))
	if first.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", first.Code)
	}
	tag := first.Header().Get("ETag")
	if tag == "" {
		t.Fatal("no ETag on GET /api/catalogue")
	}

	req := httptest.NewRequest("GET", "/api/catalogue", nil)
	req.Header.Set("If-None-Match", tag)
	second := httptest.NewRecorder()
	h.ServeHTTP(second, req)
	if second.Code != http.StatusNotModified {
		t.Errorf("status = %d with matching If-None-Match, want 304", second.Code)
	}
}

// TestCatalogueTypeFilter verifies filtering by type=function and type=provider.
func TestCatalogueTypeFilter(t *testing.T) {
	h := testHandler(t)

	var fns struct {
		Providers []catalogue.Provider `json:"providers"`
	}
	if code := getJSON(t, h, "/api/catalogue?type=function", &fns); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(fns.Providers) == 0 {
		t.Fatal("type=function returned 0 results")
	}
	for _, p := range fns.Providers {
		if !strings.HasPrefix(p.Name, "function-") {
			t.Errorf("type=function matched non-function: %s", p.Name)
		}
	}

	var provs struct {
		Providers []catalogue.Provider `json:"providers"`
	}
	if code := getJSON(t, h, "/api/catalogue?type=provider", &provs); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(provs.Providers) == 0 {
		t.Fatal("type=provider returned 0 results")
	}
	for _, p := range provs.Providers {
		if strings.HasPrefix(p.Name, "function-") {
			t.Errorf("type=provider matched function: %s", p.Name)
		}
	}
}

// TestCatalogueRejectsUnknownTypeParameter verifies that invalid type parameter
// values return HTTP 400 Bad Request while valid values return 200 OK (CF-239, #143).
func TestCatalogueRejectsUnknownTypeParameter(t *testing.T) {
	h := testHandler(t)

	for _, invalid := range []string{"bogus", "functions"} {
		t.Run("invalid_"+invalid, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/catalogue?type="+invalid, nil))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("GET /api/catalogue?type=%s returned status %d, want 400", invalid, rec.Code)
			}
			var errBody errorBody
			if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
				t.Fatalf("error response not JSON: %v (%s)", err, rec.Body)
			}
			wantMsg := fmt.Sprintf("invalid type: %q (must be \"function\" or \"provider\")", invalid)
			if errBody.Error != wantMsg {
				t.Errorf("error body = %q, want %q", errBody.Error, wantMsg)
			}
		})
	}

	for _, valid := range []string{"", "function", "provider", "Function", "PROVIDER"} {
		t.Run("valid_"+valid, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/catalogue?type="+valid, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("GET /api/catalogue?type=%s returned status %d, want 200", valid, rec.Code)
			}
		})
	}
}

// TestCatalogueQFiltersByKindName verifies that searching the catalogue via HTTP
// by kind name returns the providing package.
func TestCatalogueQFiltersByKindName(t *testing.T) {
	h := testHandler(t)

	cases := []struct {
		kind        string
		wantPackage string
	}{
		{"DatabaseInstance", "provider-gcp-sql"},
		{"CloudSQL", "provider-gcp-sql"},
		{"Bucket", "provider-aws-s3"},
		{"Topic", "provider-aws-sns"},
		{"ServiceAccount", "provider-gcp-iam"},
	}

	for _, tt := range cases {
		t.Run(tt.kind, func(t *testing.T) {
			var res struct {
				Providers []catalogue.Provider `json:"providers"`
			}
			if code := getJSON(t, h, "/api/catalogue?q="+tt.kind, &res); code != 200 {
				t.Fatalf("status %d", code)
			}
			found := false
			for _, p := range res.Providers {
				if p.Name == tt.wantPackage {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("GET /api/catalogue?q=%s did not return %s in results: %+v",
					tt.kind, tt.wantPackage, res.Providers)
			}
		})
	}
}

// TestCatalogueQFiltersByServiceAndEngineWords verifies that searching the catalogue
// via GET /api/catalogue?q= for engine/service words ("postgres", "sql") returns
// provider-aws-rds. (CF-142, #27)
func TestCatalogueQFiltersByServiceAndEngineWords(t *testing.T) {
	h := testHandler(t)

	for _, q := range []string{"postgres", "sql"} {
		t.Run(q, func(t *testing.T) {
			var res struct {
				Providers []catalogue.Provider `json:"providers"`
			}
			if code := getJSON(t, h, "/api/catalogue?q="+q, &res); code != 200 {
				t.Fatalf("status %d", code)
			}
			found := false
			for _, p := range res.Providers {
				if p.Name == "provider-aws-rds" {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("GET /api/catalogue?q=%s did not return provider-aws-rds in results: %+v",
					q, res.Providers)
			}
		})
	}
}

// TestCatalogueQReturnsMatchedKind verifies that searching the catalogue via GET /api/catalogue?q=
// populates matchedKind for rows matching on served CRD kinds (CF-491).
func TestCatalogueQReturnsMatchedKind(t *testing.T) {
	h := testHandler(t)

	var res struct {
		Providers []catalogue.Provider `json:"providers"`
	}
	if code := getJSON(t, h, "/api/catalogue?q=rds", &res); code != 200 {
		t.Fatalf("status %d", code)
	}

	var foundDns bool
	for _, p := range res.Providers {
		if p.Name == "provider-gcp-dns" {
			foundDns = true
			if p.MatchedKind != "RecordSet" {
				t.Errorf("provider-gcp-dns matchedKind = %q, want \"RecordSet\"", p.MatchedKind)
			}
		}
	}
	if !foundDns {
		t.Fatalf("GET /api/catalogue?q=rds did not return provider-gcp-dns in results: %+v", res.Providers)
	}
}

// TestCatalogueQPostgresDistinguishesAliasFromKind verifies that GET /api/catalogue?q=postgres
// returns matchedAlias and matchedAliasKind rather than labeling "Postgres" as matchedKind (CF-522).
func TestCatalogueQPostgresDistinguishesAliasFromKind(t *testing.T) {
	h := testHandler(t)

	var res struct {
		Providers []catalogue.Provider `json:"providers"`
	}
	if code := getJSON(t, h, "/api/catalogue?q=postgres", &res); code != 200 {
		t.Fatalf("status %d", code)
	}

	byName := make(map[string]catalogue.Provider, len(res.Providers))
	for _, p := range res.Providers {
		byName[p.Name] = p
	}

	rds, ok := byName["provider-aws-rds"]
	if !ok {
		t.Fatalf("GET /api/catalogue?q=postgres did not return provider-aws-rds: %+v", res.Providers)
	}
	if rds.MatchedKind != "" {
		t.Errorf("provider-aws-rds matchedKind = %q, want empty", rds.MatchedKind)
	}
	if rds.MatchedAlias != "Postgres" || rds.MatchedAliasKind != "Instance" {
		t.Errorf("provider-aws-rds alias = (%q, %q), want (\"Postgres\", \"Instance\")",
			rds.MatchedAlias, rds.MatchedAliasKind)
	}

	gcpSQL, ok := byName["provider-gcp-sql"]
	if !ok {
		t.Fatalf("GET /api/catalogue?q=postgres did not return provider-gcp-sql: %+v", res.Providers)
	}
	if gcpSQL.MatchedKind != "" {
		t.Errorf("provider-gcp-sql matchedKind = %q, want empty", gcpSQL.MatchedKind)
	}
	if gcpSQL.MatchedAlias != "Postgres" || gcpSQL.MatchedAliasKind != "DatabaseInstance" {
		t.Errorf("provider-gcp-sql alias = (%q, %q), want (\"Postgres\", \"DatabaseInstance\")",
			gcpSQL.MatchedAlias, gcpSQL.MatchedAliasKind)
	}
}
