package catalogue

import "testing"

// TestEmbeddedCatalogueHasUpjetFamilyServices pins the fix for this
// catalogue's "searching for provider-aws-rds finds nothing" gap: the upjet
// provider families (provider-upjet-aws, provider-upjet-gcp, ...) publish
// per-service ghcr.io/crossplane-contrib/provider-<cloud>-<service> images
// with no GitHub repository of their own, so scripts/build-catalogue has to
// synthesize an entry for each one (see scripts/build-catalogue/family.go)
// rather than only ever enumerating GitHub repositories.
//
// These three are pinned directly, by name, with a non-empty Ref: all three
// are established, actively published AWS/GCP service packages (this
// project's own testdata and README install
// ghcr.io/crossplane-contrib/provider-aws-sqs — a sibling of
// provider-aws-rds and provider-aws-s3 from the very same family) stable
// enough not to disappear from crossplane-contrib's catalogue between
// regenerations, unlike a specific version tag, which this test
// deliberately does not pin.
func TestEmbeddedCatalogueHasUpjetFamilyServices(t *testing.T) {
	entries, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	byName := make(map[string]Provider, len(entries))
	for _, e := range entries {
		byName[e.Name] = e
	}

	for _, name := range []string{"provider-aws-rds", "provider-aws-s3", "provider-gcp-storage"} {
		e, ok := byName[name]
		if !ok {
			t.Errorf("%s is missing from the embedded catalogue entirely", name)
			continue
		}
		if e.Ref == "" {
			t.Errorf("%s has an empty Ref — want a resolved, pullable ghcr.io image reference", name)
		}
	}
}

// TestEmbeddedCatalogueIsValid is the gate scripts/build-catalogue's own
// output has to clear: the file actually committed at
// catalogue/providers.json parses, is non-empty, and is sorted by Name with
// no duplicates. This is what "Tests: ... catalogue validity
// (parses/sorted/non-empty)" means in practice — running it here, against
// the real embedded file, is what makes a regenerated-but-broken
// providers.json fail `go test ./...` instead of only failing at request
// time.
func TestEmbeddedCatalogueIsValid(t *testing.T) {
	entries, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("catalogue/providers.json is empty")
	}
	if err := Validate(entries); err != nil {
		t.Fatalf("embedded catalogue is invalid: %v", err)
	}
}

// TestValidateCatchesEachInvariant pins each of Validate's three checks
// (empty, blank name, sort/duplicate order) against small hand-built slices
// — a network-free complement to TestEmbeddedCatalogueIsValid, which only
// ever exercises the "everything is fine" path against the real file.
func TestValidateCatchesEachInvariant(t *testing.T) {
	cases := []struct {
		name    string
		entries []Provider
		wantErr bool
	}{
		{"empty", nil, true},
		{"blank name", []Provider{{Name: ""}}, true},
		{"out of order", []Provider{{Name: "b"}, {Name: "a"}}, true},
		{"duplicate name", []Provider{{Name: "a"}, {Name: "a"}}, true},
		{"valid", []Provider{{Name: "a"}, {Name: "b"}, {Name: "c"}}, false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(tt.entries)
			if tt.wantErr && err == nil {
				t.Errorf("Validate(%+v) = nil, want an error", tt.entries)
			}
			if !tt.wantErr && err != nil {
				t.Errorf("Validate(%+v) = %v, want nil", tt.entries, err)
			}
		})
	}
}

// TestSearchByKindName verifies reverse kind-to-package lookup for representative
// kinds and services.
func TestSearchByKindName(t *testing.T) {
	entries, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	cases := []struct {
		query       string
		wantPackage string
	}{
		{"DatabaseInstance", "provider-gcp-sql"},
		{"CloudSQL", "provider-gcp-sql"},
		{"Bucket", "provider-aws-s3"},
		{"Topic", "provider-aws-sns"},
		{"ServiceAccount", "provider-gcp-iam"},
		{"Queue", "provider-aws-sqs"},
		{"Table", "provider-aws-dynamodb"},
		{"VPC", "provider-aws-ec2"},
	}

	for _, tt := range cases {
		t.Run(tt.query, func(t *testing.T) {
			results := Search(entries, tt.query, "provider")
			found := false
			for _, r := range results {
				if r.Name == tt.wantPackage {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("Search(%q) did not return expected package %q; got %d results: %+v",
					tt.query, tt.wantPackage, len(results), results)
			}
		})
	}
}

func TestKindsAndPackagesForKind(t *testing.T) {
	kinds := Kinds("provider-gcp-sql")
	if len(kinds) == 0 {
		t.Fatal("Kinds(provider-gcp-sql) returned empty slice")
	}
	hasDBInstance := false
	for _, k := range kinds {
		if k == "DatabaseInstance" {
			hasDBInstance = true
			break
		}
	}
	if !hasDBInstance {
		t.Errorf("Kinds(provider-gcp-sql) = %v, want DatabaseInstance", kinds)
	}

	pkgs := PackagesForKind("DatabaseInstance")
	found := false
	for _, p := range pkgs {
		if p == "provider-gcp-sql" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("PackagesForKind(DatabaseInstance) = %v, want provider-gcp-sql", pkgs)
	}
}

// TestSearchFindsRDSByServiceAndEngineWords verifies that searching the catalogue
// for common service and engine words a platform engineer knows ("postgres", "postgresql",
// "sql", "mysql", "mariadb", "aurora") finds provider-aws-rds. (CF-142, #27)
func TestSearchFindsRDSByServiceAndEngineWords(t *testing.T) {
	entries, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	queries := []string{"postgres", "postgresql", "sql", "mysql", "mariadb", "aurora"}
	for _, q := range queries {
		t.Run(q, func(t *testing.T) {
			results := Search(entries, q, "provider")
			found := false
			for _, r := range results {
				if r.Name == "provider-aws-rds" {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("Search(%q) did not return provider-aws-rds; got %d results", q, len(results))
			}
		})
	}
}

// TestMatchedKind verifies that MatchedKind returns only actual CRD kinds matching q (CF-491, CF-522).
func TestMatchedKind(t *testing.T) {
	cases := []struct {
		pkgName  string
		query    string
		wantKind string
	}{
		{"provider-gcp-dns", "rds", "RecordSet"},
		{"provider-gcp-dns", "dns", ""},
		{"provider-gcp-dns", "ManagedZone", "ManagedZone"},
		{"provider-gcp-dns", "nomatch", ""},
		{"provider-gcp-sql", "databaseinstance", "DatabaseInstance"},
		{"provider-gcp-artifact", "iam", "RepositoryIAMMember"},
		{"provider-aws-rds", "postgres", ""},
		{"provider-aws-rds", "instance", "Instance"},
	}

	for _, tt := range cases {
		t.Run(tt.pkgName+"_"+tt.query, func(t *testing.T) {
			got := MatchedKind(Provider{Name: tt.pkgName}, tt.query)
			if got != tt.wantKind {
				t.Errorf("MatchedKind(%q, %q) = %q, want %q", tt.pkgName, tt.query, got, tt.wantKind)
			}
		})
	}
}

// TestMatchedAlias verifies that MatchedAlias returns matching non-CRD service/engine
// aliases alongside their corresponding real CRD kind (CF-522).
func TestMatchedAlias(t *testing.T) {
	cases := []struct {
		pkgName   string
		query     string
		wantAlias string
		wantKind  string
	}{
		{"provider-aws-rds", "postgres", "Postgres", "Instance"},
		{"provider-aws-rds", "postgresql", "PostgreSQL", "Instance"},
		{"provider-aws-rds", "mysql", "MySQL", "Instance"},
		{"provider-aws-rds", "aurora", "Aurora", "Cluster"},
		{"provider-aws-rds", "dbinstance", "DBInstance", "Instance"},
		{"provider-aws-rds", "instance", "", ""},
		{"provider-gcp-sql", "postgres", "Postgres", "DatabaseInstance"},
		{"provider-gcp-dns", "dns", "DNS", ""},
		{"provider-aws-s3", "s3bucket", "S3Bucket", "Bucket"},
		{"provider-gcp-dns", "nomatch", "", ""},
	}

	for _, tt := range cases {
		t.Run(tt.pkgName+"_"+tt.query, func(t *testing.T) {
			gotAlias, gotKind := MatchedAlias(Provider{Name: tt.pkgName}, tt.query)
			if gotAlias != tt.wantAlias || gotKind != tt.wantKind {
				t.Errorf("MatchedAlias(%q, %q) = (%q, %q), want (%q, %q)",
					tt.pkgName, tt.query, gotAlias, gotKind, tt.wantAlias, tt.wantKind)
			}
		})
	}
}

// TestSearchPopulatesMatchedKind verifies that Search populates the MatchedKind field on matching entries (CF-491).
func TestSearchPopulatesMatchedKind(t *testing.T) {
	entries, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	results := Search(entries, "rds", "provider")
	var foundDns bool
	for _, r := range results {
		if r.Name == "provider-gcp-dns" {
			foundDns = true
			if r.MatchedKind != "RecordSet" {
				t.Errorf("provider-gcp-dns MatchedKind = %q, want \"RecordSet\"", r.MatchedKind)
			}
			if r.MatchedAlias != "" {
				t.Errorf("provider-gcp-dns MatchedAlias = %q, want \"\"", r.MatchedAlias)
			}
		}
	}
	if !foundDns {
		t.Error("Search(\"rds\") did not return provider-gcp-dns")
	}
}

// TestSearchDistinguishesAliasFromKind verifies that searching for a non-CRD alias like
// "postgres" sets MatchedAlias and MatchedAliasKind rather than MatchedKind (CF-522).
func TestSearchDistinguishesAliasFromKind(t *testing.T) {
	entries, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	results := Search(entries, "postgres", "provider")
	byName := make(map[string]Provider, len(results))
	for _, r := range results {
		byName[r.Name] = r
	}

	rds, ok := byName["provider-aws-rds"]
	if !ok {
		t.Fatal("Search(\"postgres\") did not return provider-aws-rds")
	}
	if rds.MatchedKind != "" {
		t.Errorf("provider-aws-rds MatchedKind = %q, want \"\"", rds.MatchedKind)
	}
	if rds.MatchedAlias != "Postgres" || rds.MatchedAliasKind != "Instance" {
		t.Errorf("provider-aws-rds alias = (%q, %q), want (\"Postgres\", \"Instance\")",
			rds.MatchedAlias, rds.MatchedAliasKind)
	}

	gcpSQL, ok := byName["provider-gcp-sql"]
	if !ok {
		t.Fatal("Search(\"postgres\") did not return provider-gcp-sql")
	}
	if gcpSQL.MatchedKind != "" {
		t.Errorf("provider-gcp-sql MatchedKind = %q, want \"\"", gcpSQL.MatchedKind)
	}
	if gcpSQL.MatchedAlias != "Postgres" || gcpSQL.MatchedAliasKind != "DatabaseInstance" {
		t.Errorf("provider-gcp-sql alias = (%q, %q), want (\"Postgres\", \"DatabaseInstance\")",
			gcpSQL.MatchedAlias, gcpSQL.MatchedAliasKind)
	}
}
