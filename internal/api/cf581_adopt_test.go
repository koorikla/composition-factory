package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/cache"
	"github.com/koorikla/compositionfactory/internal/xpkg"
)

const cf581QueueCRDYAML = `
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: queues.sqs.aws.m.upbound.io
spec:
  group: sqs.aws.m.upbound.io
  scope: Namespaced
  names:
    kind: Queue
    plural: queues
    categories: [managed]
  versions:
  - name: v1beta1
    served: true
    storage: true
    schema:
      openAPIV3Schema:
        properties:
          spec:
            properties:
              forProvider:
                required: [region]
                properties:
                  region: {type: string}
                  maxMessageSize: {type: number}
              providerConfigRef:
                type: object
                required: [name]
                properties:
                  kind: {type: string}
                  name: {type: string}
          status:
            properties:
              atProvider:
                properties:
                  arn: {type: string}
`

func cf581BlankBlueprintPath(t *testing.T) string {
	t.Helper()
	bpPath := filepath.Join(t.TempDir(), "doc.cf.yaml")
	const blank = `apiVersion: factory.crossplane.io/v1alpha1
kind: Blueprint
metadata:
  name: blank
spec:
  xrd:
    group: example.org
    kind: XBlank
    plural: xblanks
    version: v1alpha1
    scope: Namespaced
`
	if err := os.WriteFile(bpPath, []byte(blank), 0o644); err != nil {
		t.Fatalf("write blank blueprint: %v", err)
	}
	return bpPath
}

func TestCF581AdoptHydratesUncachedProviderAndGenerates(t *testing.T) {
	goldenManifest, err := os.ReadFile("../../testdata/xqueue-pipeline.composition.golden.yaml")
	if err != nil {
		t.Fatalf("read golden composition: %v", err)
	}

	const sqsRef = "ghcr.io/crossplane-contrib/provider-aws-sqs:v2.7.0"

	t.Run("persist true hydrates uncached provider and generate succeeds", func(t *testing.T) {
		store := cache.New(t.TempDir())
		idx, err := BuildIndex(store, nil, nil, "")
		if err != nil {
			t.Fatalf("BuildIndex: %v", err)
		}

		fetchCalls := 0
		o := Options{
			Index:     idx,
			Store:     store,
			Blueprint: cf581BlankBlueprintPath(t),
			OutDir:    t.TempDir(),
			Lock:      filepath.Join(t.TempDir(), ".cf.lock"),
			fetch: func(ref string) (*xpkg.Package, error) {
				fetchCalls++
				if ref != sqsRef {
					return nil, errors.New("unexpected provider ref: " + ref)
				}
				return &xpkg.Package{
					Ref:    ref,
					Digest: "sha256:cf581test",
					Docs:   [][]byte{[]byte(cf581QueueCRDYAML)},
				}, nil
			},
		}
		h, err := New(o)
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		reqBody, _ := json.Marshal(map[string]any{
			"manifest": string(goldenManifest),
			"persist":  true,
		})
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/blueprint/adopt", bytes.NewReader(reqBody))
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("POST /api/blueprint/adopt status = %d, want 200, body: %s", rec.Code, rec.Body.String())
		}

		var res adoptResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal adopt response: %v", err)
		}
		if !res.Persisted {
			t.Errorf("expected persisted=true")
		}

		param, ok := res.Blueprint.Spec.XRD.Parameters["maxMessageSize"]
		if !ok {
			t.Fatalf("parameter maxMessageSize missing from adopted blueprint")
		}
		if param.Type != "number" {
			t.Errorf("maxMessageSize type = %q, want %q", param.Type, "number")
		}
		if res.LossReport != nil {
			for _, d := range res.LossReport.Drops {
				if d.Path == "xrd.parameters.maxMessageSize" && strings.Contains(d.Reason, "type") {
					t.Errorf("unexpected type loss recorded for maxMessageSize: %s", d.Reason)
				}
			}
		}
		if _, err := store.Load(sqsRef); err != nil {
			t.Errorf("expected %s to be cached after adopt: %v", sqsRef, err)
		}
		if fetchCalls != 1 {
			t.Errorf("fetchCalls = %d, want 1", fetchCalls)
		}

		genRec := do(t, h, http.MethodPost, "/api/generate", `{"write":false}`)
		if genRec.Code != http.StatusOK {
			t.Fatalf("POST /api/generate status = %d, want 200, body: %s", genRec.Code, genRec.Body.String())
		}
	})

	t.Run("persist false with fetchCtx hydrates uncached provider", func(t *testing.T) {
		store := cache.New(t.TempDir())
		idx, err := BuildIndex(store, nil, nil, "")
		if err != nil {
			t.Fatalf("BuildIndex: %v", err)
		}

		o := Options{
			Index:     idx,
			Store:     store,
			Blueprint: cf581BlankBlueprintPath(t),
			OutDir:    t.TempDir(),
			Lock:      filepath.Join(t.TempDir(), ".cf.lock"),
			fetchCtx: func(_ context.Context, ref string) (*xpkg.Package, error) {
				if ref != sqsRef {
					return nil, errors.New("unexpected provider ref: " + ref)
				}
				return &xpkg.Package{
					Ref:    ref,
					Digest: "sha256:cf581ctx",
					Docs:   [][]byte{[]byte(cf581QueueCRDYAML)},
				}, nil
			},
		}
		h, err := New(o)
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		reqBody, _ := json.Marshal(map[string]any{
			"manifest": string(goldenManifest),
			"persist":  false,
		})
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/blueprint/adopt", bytes.NewReader(reqBody))
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("POST /api/blueprint/adopt status = %d, want 200, body: %s", rec.Code, rec.Body.String())
		}
		var res adoptResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal adopt response: %v", err)
		}
		if res.Persisted {
			t.Errorf("expected persisted=false")
		}
		if got := res.Blueprint.Spec.XRD.Parameters["maxMessageSize"].Type; got != "number" {
			t.Errorf("maxMessageSize type = %q, want %q", got, "number")
		}
	})

	t.Run("fetch failure continues offline with string fallback", func(t *testing.T) {
		store := cache.New(t.TempDir())
		idx, err := BuildIndex(store, nil, nil, "")
		if err != nil {
			t.Fatalf("BuildIndex: %v", err)
		}

		o := Options{
			Index:     idx,
			Store:     store,
			Blueprint: cf581BlankBlueprintPath(t),
			OutDir:    t.TempDir(),
			Lock:      filepath.Join(t.TempDir(), ".cf.lock"),
			fetch: func(ref string) (*xpkg.Package, error) {
				return nil, errors.New("offline")
			},
		}
		h, err := New(o)
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		reqBody, _ := json.Marshal(map[string]any{
			"manifest": string(goldenManifest),
			"persist":  false,
		})
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/blueprint/adopt", bytes.NewReader(reqBody))
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("POST /api/blueprint/adopt status = %d, want 200, body: %s", rec.Code, rec.Body.String())
		}
		var res adoptResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal adopt response: %v", err)
		}
		if got := res.Blueprint.Spec.XRD.Parameters["maxMessageSize"].Type; got != "string" {
			t.Errorf("offline fallback maxMessageSize type = %q, want %q", got, "string")
		}
	})
}
