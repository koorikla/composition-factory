package adopt

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/cache"
	"github.com/koorikla/compositionfactory/internal/emit"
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

func TestCF581HydratesUncachedSourcesBeforeTypeInference(t *testing.T) {
	goldenManifest, err := os.ReadFile("../../testdata/xqueue-pipeline.composition.golden.yaml")
	if err != nil {
		t.Fatalf("read golden composition: %v", err)
	}
	const sqsRef = "ghcr.io/crossplane-contrib/provider-aws-sqs:v2.7.0"

	t.Run("Adopt with CacheDir hydrates missing source and infers number", func(t *testing.T) {
		cacheDir := t.TempDir()
		fetchCalls := 0
		bp, report, err := Adopt(goldenManifest, Options{
			CacheDir: cacheDir,
			Fetch: func(ref string) (*xpkg.Package, error) {
				fetchCalls++
				if ref != sqsRef {
					return nil, errors.New("unexpected provider ref: " + ref)
				}
				return &xpkg.Package{
					Ref:    ref,
					Digest: "sha256:cf581adopt",
					Docs:   [][]byte{[]byte(cf581QueueCRDYAML)},
				}, nil
			},
		})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}

		p := bp.Spec.XRD.Parameters["maxMessageSize"]
		if p.Type != "number" {
			t.Errorf("maxMessageSize type = %q, want %q", p.Type, "number")
		}
		for _, d := range report.Drops {
			if d.Path == "xrd.parameters.maxMessageSize" && strings.Contains(d.Reason, "type") {
				t.Errorf("unexpected type loss recorded for maxMessageSize: %s", d.Reason)
			}
		}
		if fetchCalls != 1 {
			t.Errorf("fetchCalls = %d, want 1", fetchCalls)
		}

		crds, err := cache.New(cacheDir).Load(sqsRef)
		if err != nil {
			t.Fatalf("expected %s to be cached: %v", sqsRef, err)
		}
		if _, err := emit.Generate(bp, crds, t.TempDir(), emit.WithDraftPreview()); err != nil {
			t.Errorf("emit.Generate failed on adopted blueprint: %v", err)
		}
	})

	t.Run("AdoptTree with Store hydrates missing source and infers number", func(t *testing.T) {
		treeDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(treeDir, "composition.yaml"), goldenManifest, 0o644); err != nil {
			t.Fatalf("write composition.yaml: %v", err)
		}

		store := cache.New(t.TempDir())
		fetchCalls := 0
		bp, report, err := AdoptTree(treeDir, Options{
			Store: store,
			Fetch: func(ref string) (*xpkg.Package, error) {
				fetchCalls++
				if ref != sqsRef {
					return nil, errors.New("unexpected provider ref: " + ref)
				}
				return &xpkg.Package{
					Ref:    ref,
					Digest: "sha256:cf581tree",
					Docs:   [][]byte{[]byte(cf581QueueCRDYAML)},
				}, nil
			},
		})
		if err != nil {
			t.Fatalf("AdoptTree failed: %v", err)
		}
		if got := bp.Spec.XRD.Parameters["maxMessageSize"].Type; got != "number" {
			t.Errorf("maxMessageSize type = %q, want %q", got, "number")
		}
		for _, d := range report.Drops {
			if d.Path == "xrd.parameters.maxMessageSize" && strings.Contains(d.Reason, "type") {
				t.Errorf("unexpected type loss recorded for maxMessageSize: %s", d.Reason)
			}
		}
		if fetchCalls != 1 {
			t.Errorf("fetchCalls = %d, want 1", fetchCalls)
		}
	})

	t.Run("Adopt without store or cacheDir does not fetch", func(t *testing.T) {
		fetchCalled := false
		bp, _, err := Adopt(goldenManifest, Options{
			Fetch: func(ref string) (*xpkg.Package, error) {
				fetchCalled = true
				return nil, errors.New("should not be called when no store is configured")
			},
		})
		if err != nil {
			t.Fatalf("Adopt without store failed: %v", err)
		}
		if fetchCalled {
			t.Errorf("expected no fetch call when no store or CacheDir is configured")
		}
		if got := bp.Spec.XRD.Parameters["maxMessageSize"].Type; got != "string" {
			t.Errorf("without store, maxMessageSize type = %q, want %q", got, "string")
		}
	})

	t.Run("fetch failure is tried once and falls back to string", func(t *testing.T) {
		fetchCalls := 0
		bp, report, err := Adopt(goldenManifest, Options{
			CacheDir: t.TempDir(),
			Fetch: func(ref string) (*xpkg.Package, error) {
				fetchCalls++
				return nil, errors.New("offline registry")
			},
		})
		if err != nil {
			t.Fatalf("Adopt offline fallback failed: %v", err)
		}
		if fetchCalls != 1 {
			t.Errorf("fetchCalls = %d, want 1 (no retry loop)", fetchCalls)
		}
		if got := bp.Spec.XRD.Parameters["maxMessageSize"].Type; got != "string" {
			t.Errorf("offline fallback maxMessageSize type = %q, want %q", got, "string")
		}
		if !report.HasTrueLoss() {
			t.Errorf("expected loss report when fetch fails without XRD")
		}
	})
}
