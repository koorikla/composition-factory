package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/cache"
	"github.com/koorikla/compositionfactory/internal/cluster"
	"github.com/koorikla/compositionfactory/internal/schema"
	"github.com/koorikla/compositionfactory/internal/xpkg"
)

// saveTestProvider caches a test provider package with one dummy CRD in the store.
func saveTestProvider(t *testing.T, store *cache.Store, ref string) {
	t.Helper()
	pkg := &xpkg.Package{Ref: ref, Digest: "sha256:dummy"}
	crds := []schema.CRD{
		{
			Group:      "example.org",
			Kind:       "TestResource",
			Plural:     "testresources",
			Categories: []string{"managed"},
			Versions: []schema.Version{
				{Name: "v1alpha1", Served: true, Storage: true},
			},
		},
	}
	if err := store.Save(pkg, crds); err != nil {
		t.Fatalf("saveTestProvider %s: %v", ref, err)
	}
}

func TestAssembleProvidersDeduplicatesSources(t *testing.T) {
	dir := t.TempDir()
	store := cache.New(filepath.Join(dir, "cache"))
	ref := "example.org/provider-a:v1"
	saveTestProvider(t, store, ref)

	bp := &blueprint.Blueprint{
		Spec: blueprint.Spec{
			Sources: []blueprint.Source{
				{Provider: ref},
				{Provider: ref},
				{Provider: ref},
			},
		},
	}

	got := AssembleProviders(store, bp, nil, false)
	want := []string{ref}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("AssembleProviders() = %v, want %v", got, want)
	}
}

func TestAssembleProvidersWarnsOnCacheMisses(t *testing.T) {
	dir := t.TempDir()
	store := cache.New(filepath.Join(dir, "cache"))
	refCached := "example.org/provider-cached:v1"
	refMissing := "example.org/provider-missing:v1"
	saveTestProvider(t, store, refCached)

	bp := &blueprint.Blueprint{
		Spec: blueprint.Spec{
			Sources: []blueprint.Source{
				{Provider: refCached},
				{Provider: refMissing},
			},
		},
	}

	// Capture stderr
	oldStderr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stderr = w

	got := AssembleProviders(store, bp, nil, false)

	_ = w.Close()
	os.Stderr = oldStderr
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	stderrOutput := buf.String()

	want := []string{refCached}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("AssembleProviders() = %v, want %v", got, want)
	}

	expectedWarning := fmt.Sprintf("cf: warning: provider %q is not in the cache — continuing without it; schemas load on demand", refMissing)
	if !strings.Contains(stderrOutput, expectedWarning) {
		t.Errorf("stderr = %q, want it to contain %q", stderrOutput, expectedWarning)
	}
}

func TestAssembleProvidersLoadsClusterCRDsIfClientPresent(t *testing.T) {
	t.Run("SyncClusterNow", func(t *testing.T) {
		dir := t.TempDir()
		store := cache.New(filepath.Join(dir, "cache"))
		ref := "example.org/provider-a:v1"
		saveTestProvider(t, store, ref)

		mockCRD := `{
			"apiVersion": "apiextensions.k8s.io/v1",
			"kind": "CustomResourceDefinition",
			"metadata": {"name": "widgets.example.org"},
			"spec": {
				"group": "example.org",
				"names": {"kind": "Widget", "plural": "widgets"},
				"versions": [{"name": "v1", "served": true, "storage": true}]
			}
		}`

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/apis/apiextensions.k8s.io/v1/customresourcedefinitions" {
				w.Header().Set("Content-Type", "application/json")
				resp := map[string]any{
					"items": []json.RawMessage{json.RawMessage(mockCRD)},
				}
				_ = json.NewEncoder(w).Encode(resp)
				return
			}
			http.NotFound(w, r)
		}))
		defer srv.Close()

		kubeconfigYAML := fmt.Sprintf(`
apiVersion: v1
clusters:
- cluster:
    server: %s
    insecure-skip-tls-verify: true
  name: test-cluster
contexts:
- context:
    cluster: test-cluster
    user: test-user
  name: test-ctx
current-context: test-ctx
users:
- name: test-user
  user:
    token: test-token
`, srv.URL)

		cl, err := cluster.FromKubeconfig([]byte(kubeconfigYAML), "")
		if err != nil {
			t.Fatalf("FromKubeconfig: %v", err)
		}

		bp := &blueprint.Blueprint{
			Spec: blueprint.Spec{
				Sources: []blueprint.Source{
					{Provider: ref},
				},
			},
		}

		got := AssembleProviders(store, bp, cl, true)
		want := []string{ref, cluster.ProviderLabel}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("AssembleProviders() = %v, want %v", got, want)
		}

		// Verify that cluster CRDs were saved to store
		cachedCluster, err := store.Load(cluster.ProviderLabel)
		if err != nil || len(cachedCluster) == 0 {
			t.Fatalf("expected cluster CRDs to be saved in store: %v (count %d)", err, len(cachedCluster))
		}
	})

	t.Run("CachedClusterWithoutSync", func(t *testing.T) {
		dir := t.TempDir()
		store := cache.New(filepath.Join(dir, "cache"))
		ref := "example.org/provider-a:v1"
		saveTestProvider(t, store, ref)

		// Save cluster CRDs in cache ahead of time
		clusterCRDs := []schema.CRD{
			{
				Group: "cluster.example.org",
				Kind:  "ClusterThing",
				Versions: []schema.Version{
					{Name: "v1", Served: true, Storage: true},
				},
			},
		}
		if err := store.SaveCRDs(cluster.ProviderLabel, "test-ctx", clusterCRDs); err != nil {
			t.Fatalf("SaveCRDs: %v", err)
		}

		dummyKubeconfig := `
apiVersion: v1
clusters:
- cluster:
    server: http://127.0.0.1:1
  name: test-cluster
contexts:
- context:
    cluster: test-cluster
  name: test-ctx
current-context: test-ctx
`
		cl, err := cluster.FromKubeconfig([]byte(dummyKubeconfig), "")
		if err != nil {
			t.Fatalf("FromKubeconfig: %v", err)
		}

		bp := &blueprint.Blueprint{
			Spec: blueprint.Spec{
				Sources: []blueprint.Source{
					{Provider: ref},
				},
			},
		}

		got := AssembleProviders(store, bp, cl, false)
		want := []string{ref, cluster.ProviderLabel}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("AssembleProviders() = %v, want %v", got, want)
		}
	})
}

func TestAssembleProvidersExcludesCachedWhenSourcesEmpty(t *testing.T) {
	dir := t.TempDir()
	store := cache.New(filepath.Join(dir, "cache"))
	refA := "example.org/provider-a:v1"
	refB := "example.org/provider-b:v1"
	saveTestProvider(t, store, refA)
	saveTestProvider(t, store, refB)

	t.Run("NilBlueprint", func(t *testing.T) {
		got := AssembleProviders(store, nil, nil, false)
		if len(got) != 0 {
			t.Errorf("AssembleProviders(nil) = %v, want empty", got)
		}
	})

	t.Run("EmptySourcesInBlueprint", func(t *testing.T) {
		bp := &blueprint.Blueprint{
			Spec: blueprint.Spec{
				Sources: []blueprint.Source{},
			},
		}
		got := AssembleProviders(store, bp, nil, false)
		if len(got) != 0 {
			t.Errorf("AssembleProviders(empty sources) = %v, want empty", got)
		}
	})
}

func TestAssembleInspectProvidersFallsBackToStoreListWhenSourcesEmpty(t *testing.T) {
	dir := t.TempDir()
	store := cache.New(filepath.Join(dir, "cache"))
	refA := "example.org/provider-a:v1"
	refB := "example.org/provider-b:v1"
	saveTestProvider(t, store, refA)
	saveTestProvider(t, store, refB)

	want := []string{refA, refB}

	t.Run("NilBlueprint", func(t *testing.T) {
		got := assembleInspectProviders(store, nil)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("assembleInspectProviders(nil) = %v, want %v", got, want)
		}
	})

	t.Run("EmptySourcesInBlueprint", func(t *testing.T) {
		bp := &blueprint.Blueprint{
			Spec: blueprint.Spec{
				Sources: []blueprint.Source{},
			},
		}
		got := assembleInspectProviders(store, bp)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("assembleInspectProviders(empty sources) = %v, want %v", got, want)
		}
	})

	t.Run("DeclaredSourcesExcludeUndeclaredCache", func(t *testing.T) {
		bp := &blueprint.Blueprint{
			Spec: blueprint.Spec{
				Sources: []blueprint.Source{
					{Provider: refA},
				},
			},
		}
		got := assembleInspectProviders(store, bp)
		wantDeclared := []string{refA}
		if !reflect.DeepEqual(got, wantDeclared) {
			t.Errorf("assembleInspectProviders(declared) = %v, want %v", got, wantDeclared)
		}
	})

	t.Run("KindsAndFieldsInspectCachedProvidersOnBlankBlueprint", func(t *testing.T) {
		seedDir, _, seedCacheDir := seed(t)
		bpPath := filepath.Join(seedDir, "blank.cf.yaml")
		if _, err := ensureBlueprint(bpPath); err != nil {
			t.Fatalf("ensureBlueprint: %v", err)
		}

		var kindsOut bytes.Buffer
		kCmd := &KindsCmd{CacheDir: seedCacheDir, Blueprint: bpPath}
		if err := kCmd.Run(&kindsOut); err != nil {
			t.Fatalf("KindsCmd.Run: %v", err)
		}
		if !strings.Contains(kindsOut.String(), "Queue") {
			t.Errorf("KindsCmd output missing cached Queue:\n%s", kindsOut.String())
		}

		var fieldsOut bytes.Buffer
		fCmd := &FieldsCmd{CacheDir: seedCacheDir, Blueprint: bpPath, Kind: "Queue"}
		if err := fCmd.Run(&fieldsOut); err != nil {
			t.Fatalf("FieldsCmd.Run: %v", err)
		}
		if !strings.Contains(fieldsOut.String(), "KIND:       Queue") {
			t.Errorf("FieldsCmd output missing KIND: Queue:\n%s", fieldsOut.String())
		}
	})
}

func TestAssembleProvidersExcludesUndeclaredCachedProvidersWhenSourcesPresent(t *testing.T) {
	dir := t.TempDir()
	store := cache.New(filepath.Join(dir, "cache"))
	refDeclared := "example.org/provider-declared:v1"
	refCached := "example.org/provider-cached-extra:v1"
	saveTestProvider(t, store, refDeclared)
	saveTestProvider(t, store, refCached)

	bp := &blueprint.Blueprint{
		Spec: blueprint.Spec{
			Sources: []blueprint.Source{
				{Provider: refDeclared},
			},
		},
	}

	got := AssembleProviders(store, bp, nil, false)
	want := []string{refDeclared}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("AssembleProviders() = %v, want %v", got, want)
	}
}

func TestBuildAPIOptionsPopulatesCachedProvidersWithUndeclaredCache(t *testing.T) {
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	store := cache.New(cacheDir)
	refDeclared := "example.org/provider-declared:v1"
	refCached := "example.org/provider-cached-extra:v1"
	saveTestProvider(t, store, refDeclared)
	saveTestProvider(t, store, refCached)

	bpPath := filepath.Join(dir, "blueprint.cf.yaml")
	bpYAML := fmt.Sprintf(`apiVersion: factory.crossplane.io/v1alpha1
kind: Blueprint
metadata:
  name: test-bp
spec:
  sources:
    - provider: %s
  xrd:
    group: example.org
    kind: XTest
    plural: xtests
    version: v1alpha1
    scope: Namespaced
`, refDeclared)
	if err := os.WriteFile(bpPath, []byte(bpYAML), 0o644); err != nil {
		t.Fatalf("write blueprint: %v", err)
	}

	opts, err := buildAPIOptions(bpPath, cacheDir, filepath.Join(dir, "out"), filepath.Join(dir, ".cf.lock"), nil, false)
	if err != nil {
		t.Fatalf("buildAPIOptions: %v", err)
	}

	wantProviders := []string{refDeclared}
	if !reflect.DeepEqual(opts.Providers, wantProviders) {
		t.Errorf("opts.Providers = %v, want %v", opts.Providers, wantProviders)
	}

	wantCached := []string{refCached}
	if !reflect.DeepEqual(opts.CachedProviders, wantCached) {
		t.Errorf("opts.CachedProviders = %v, want %v", opts.CachedProviders, wantCached)
	}
}
