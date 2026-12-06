// cmd/cf/cf485_blank_blueprint_providers_test.go
package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/koorikla/compositionfactory/internal/api"
	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/cache"
	"github.com/koorikla/compositionfactory/internal/index"
)

func TestCF485BlankBlueprintExcludesUndeclaredCachedProviders(t *testing.T) {
	dir, _, cacheDir := seed(t)
	blankPath := filepath.Join(dir, "blank.cf.yaml")
	created, err := ensureBlueprint(blankPath)
	if err != nil || !created {
		t.Fatalf("ensureBlueprint failed: created=%v err=%v", created, err)
	}

	store := cache.New(cacheDir)
	got := AssembleProviders(store, &blueprint.Blueprint{}, nil, false)
	if len(got) != 0 {
		t.Errorf("AssembleProviders(empty sources) = %v, want empty", got)
	}

	o, err := buildAPIOptions(blankPath, cacheDir, dir, filepath.Join(dir, ".cf.lock"), nil, false)
	if err != nil {
		t.Fatalf("buildAPIOptions: %v", err)
	}
	if len(o.Providers) != 0 {
		t.Errorf("opts.Providers = %v, want empty", o.Providers)
	}
	if len(o.CachedProviders) == 0 {
		t.Errorf("opts.CachedProviders is empty, want seeded cached provider")
	}

	h, err := api.New(o)
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/providers", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/providers: %d", rec.Code)
	}
	var provs struct {
		Providers []struct {
			Ref string `json:"ref"`
		} `json:"providers"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&provs); err != nil {
		t.Fatalf("decode /api/providers: %v", err)
	}
	if len(provs.Providers) != 0 {
		t.Errorf("/api/providers returned %+v on blank blueprint, want []", provs.Providers)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/kinds", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/kinds: %d", rec.Code)
	}
	var kindsResp struct{ Kinds []index.Kind }
	if err := json.NewDecoder(rec.Body).Decode(&kindsResp); err != nil {
		t.Fatalf("decode /api/kinds: %v", err)
	}
	for _, k := range kindsResp.Kinds {
		if k.Provider != "k8s" {
			t.Errorf("/api/kinds returned undeclared cached provider kind %s from %s", k.Kind, k.Provider)
		}
	}
}
