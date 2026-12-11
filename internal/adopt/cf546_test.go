// internal/adopt/cf546_test.go
package adopt

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/cache"
	"github.com/koorikla/compositionfactory/internal/emit"
	"github.com/koorikla/compositionfactory/internal/schema"
)

func cf546LoadCRDsAndStore(t *testing.T) (*cache.Store, []schema.CRD) {
	t.Helper()
	store := cache.New(filepath.Join("..", "..", "tests", "fixtures", "cache"))
	crds, err := store.Load("ghcr.io/crossplane-contrib/provider-aws-sqs:v2.7.0")
	if err != nil {
		t.Fatalf("store.Load: %v", err)
	}
	return store, crds
}

func cf546Blueprint() *blueprint.Blueprint {
	return &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "xstatusqueues.platform.example.org"},
		Spec: blueprint.Spec{
			Sources: []blueprint.Source{{Provider: "ghcr.io/crossplane-contrib/provider-aws-sqs:v2.7.0"}},
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Version: "v1alpha1",
				Kind:    "XStatusQueue",
				Plural:  "xstatusqueues",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"providerName": {Type: "string", Required: true, Default: "default"},
				},
				Status: map[string]blueprint.Parameter{
					"queueUrl": {
						Type: "string",
						From: "resources.main-queue.status.atProvider.url",
					},
					"details": {
						Type: "object",
						Properties: map[string]blueprint.Parameter{
							"maxSize": {
								Type: "number",
								From: "resources.main-queue.status.atProvider.maxMessageSize",
							},
						},
					},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "main-queue",
					Provider: "ghcr.io/crossplane-contrib/provider-aws-sqs:v2.7.0",
					Kind:     "Queue",
					Fields: map[string]blueprint.Field{
						"region": {Value: "eu-north-1"},
					},
				},
			},
		},
	}
}

func cf546FindOutput(outputs []emit.Output, rel string) []byte {
	for _, o := range outputs {
		if filepath.ToSlash(o.Path) == rel {
			return o.Body
		}
	}
	return nil
}

func TestCF546_AdoptPreservesCompositeXRDStatus(t *testing.T) {
	store, crds := cf546LoadCRDsAndStore(t)
	bp := cf546Blueprint()

	// 1. Directory round-trip: emit.Generate -> write -> AdoptTree -> emit.Generate
	outDir := filepath.Join(t.TempDir(), "out")
	origOutputs, err := emit.Generate(bp, crds, outDir)
	if err != nil {
		t.Fatalf("emit.Generate: %v", err)
	}
	for _, o := range origOutputs {
		if err := os.MkdirAll(filepath.Dir(o.Path), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(o.Path, o.Body, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}

	adoptedTree, reportTree, err := AdoptTree(outDir, Options{Store: store, CacheDir: store.Root})
	if err != nil {
		t.Fatalf("AdoptTree: %v", err)
	}
	if reportTree != nil && len(reportTree.Drops) > 0 {
		t.Fatalf("AdoptTree unexpected drops: %+v", reportTree.Drops)
	}
	if len(adoptedTree.Spec.Resources) != 1 || adoptedTree.Spec.Resources[0].Name != "main-queue" {
		t.Fatalf("AdoptTree unexpected resources: %+v", adoptedTree.Spec.Resources)
	}
	if adoptedTree.Spec.XRD.Status["queueUrl"].From != "resources.main-queue.status.atProvider.url" ||
		adoptedTree.Spec.XRD.Status["queueUrl"].Type != "string" {
		t.Fatalf("AdoptTree queueUrl status = %+v", adoptedTree.Spec.XRD.Status["queueUrl"])
	}
	if adoptedTree.Spec.XRD.Status["details"].Properties["maxSize"].From != "resources.main-queue.status.atProvider.maxMessageSize" ||
		adoptedTree.Spec.XRD.Status["details"].Properties["maxSize"].Type != "number" {
		t.Fatalf("AdoptTree details.maxSize status = %+v", adoptedTree.Spec.XRD.Status["details"])
	}

	origRelOutputs, err := emit.Generate(bp, crds, "")
	if err != nil {
		t.Fatalf("emit.Generate(orig): %v", err)
	}
	rtOutputs, err := emit.Generate(adoptedTree, crds, "")
	if err != nil {
		t.Fatalf("emit.Generate(adoptedTree): %v", err)
	}
	compRel := "compositions/xstatusqueues.platform.example.org.yaml"
	xrdRel := "xrds/xstatusqueues.platform.example.org.yaml"
	if !bytes.Equal(cf546FindOutput(origRelOutputs, compRel), cf546FindOutput(rtOutputs, compRel)) {
		t.Fatalf("AdoptTree composition round-trip mismatch:\n--- want ---\n%s\n--- got ---\n%s",
			cf546FindOutput(origRelOutputs, compRel), cf546FindOutput(rtOutputs, compRel))
	}
	if !bytes.Equal(cf546FindOutput(origRelOutputs, xrdRel), cf546FindOutput(rtOutputs, xrdRel)) {
		t.Fatalf("AdoptTree XRD round-trip mismatch:\n--- want ---\n%s\n--- got ---\n%s",
			cf546FindOutput(origRelOutputs, xrdRel), cf546FindOutput(rtOutputs, xrdRel))
	}

	// 2. Single-file / multi-doc stream: Adopt(xrd + composition) -> emit.Composition
	stream := append(append([]byte{}, cf546FindOutput(origRelOutputs, xrdRel)...), []byte("\n---\n")...)
	stream = append(stream, cf546FindOutput(origRelOutputs, compRel)...)
	adoptedSingle, reportSingle, err := Adopt(stream, Options{Store: store, CacheDir: store.Root})
	if err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	if reportSingle != nil && len(reportSingle.Drops) > 0 {
		t.Fatalf("Adopt unexpected drops: %+v", reportSingle.Drops)
	}
	if len(adoptedSingle.Spec.Resources) != 1 || adoptedSingle.Spec.Resources[0].Name != "main-queue" {
		t.Fatalf("Adopt unexpected resources: %+v", adoptedSingle.Spec.Resources)
	}
	if adoptedSingle.Spec.XRD.Status["queueUrl"].From != "resources.main-queue.status.atProvider.url" {
		t.Fatalf("Adopt queueUrl status = %+v", adoptedSingle.Spec.XRD.Status["queueUrl"])
	}
	if _, err := emit.Composition(adoptedSingle, crds); err != nil {
		t.Fatalf("emit.Composition(adoptedSingle): %v", err)
	}
}

func TestCF546_StandaloneCompositionStatusTypeRecovery(t *testing.T) {
	store, crds := cf546LoadCRDsAndStore(t)
	bp := cf546Blueprint()

	compBytes, err := emit.Composition(bp, crds)
	if err != nil {
		t.Fatalf("emit.Composition: %v", err)
	}

	// Standalone Composition with CRD store: recovers both quoted (string) and unquoted (number) types without status drops.
	adopted, report, err := Adopt(compBytes, Options{Store: store, CacheDir: store.Root})
	if err != nil {
		t.Fatalf("Adopt(standalone, store): %v", err)
	}
	if report != nil {
		for _, d := range report.Drops {
			if d.Path != "pipeline.auto-ready" {
				t.Fatalf("unexpected drop with store: %+v", d)
			}
		}
	}
	if adopted.Spec.XRD.Status["queueUrl"].Type != "string" || adopted.Spec.XRD.Status["queueUrl"].From != "resources.main-queue.status.atProvider.url" {
		t.Fatalf("queueUrl = %+v", adopted.Spec.XRD.Status["queueUrl"])
	}
	if adopted.Spec.XRD.Status["details"].Properties["maxSize"].Type != "number" ||
		adopted.Spec.XRD.Status["details"].Properties["maxSize"].From != "resources.main-queue.status.atProvider.maxMessageSize" {
		t.Fatalf("details.maxSize = %+v", adopted.Spec.XRD.Status["details"])
	}

	// XRD complement merge after standalone Composition adoption preserves From wires and XRD metadata.
	xrdBytes, err := emit.XRD(bp)
	if err != nil {
		t.Fatalf("emit.XRD: %v", err)
	}
	merged, mergeReport, err := Adopt(xrdBytes, Options{BaseBlueprint: adopted, Store: store, CacheDir: store.Root})
	if err != nil {
		t.Fatalf("Adopt(xrd complement): %v", err)
	}
	if mergeReport != nil && len(mergeReport.Drops) > 0 {
		t.Fatalf("unexpected drops on XRD complement: %+v", mergeReport.Drops)
	}
	if merged.Spec.XRD.Status["queueUrl"].From != "resources.main-queue.status.atProvider.url" ||
		merged.Spec.XRD.Status["details"].Properties["maxSize"].From != "resources.main-queue.status.atProvider.maxMessageSize" {
		t.Fatalf("XRD complement lost status wires: %+v", merged.Spec.XRD.Status)
	}

	// Standalone Composition without CRD store: quoted field stays string without drop; unquoted falls back to string with loss reported.
	adoptedNoStore, reportNoStore, err := Adopt(compBytes, Options{})
	if err != nil {
		t.Fatalf("Adopt(standalone, no store): %v", err)
	}
	if adoptedNoStore.Spec.XRD.Status["queueUrl"].Type != "string" {
		t.Fatalf("no-store queueUrl type = %q, want string", adoptedNoStore.Spec.XRD.Status["queueUrl"].Type)
	}
	if adoptedNoStore.Spec.XRD.Status["details"].Properties["maxSize"].Type != "string" {
		t.Fatalf("no-store maxSize type = %q, want string", adoptedNoStore.Spec.XRD.Status["details"].Properties["maxSize"].Type)
	}
	foundMaxSizeLoss := false
	for _, d := range reportNoStore.Drops {
		if d.Path == "xrd.status.details.properties.maxSize" {
			foundMaxSizeLoss = true
		}
	}
	if !foundMaxSizeLoss {
		t.Fatalf("expected type loss for unquoted maxSize without store, got %+v", reportNoStore.Drops)
	}
}

func TestCF546_RewriteStatusReferencesInXRDStatus(t *testing.T) {
	store, _ := cf546LoadCRDsAndStore(t)
	compYAML := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xstatusqueues.platform.example.org
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XStatusQueue
  mode: Pipeline
  pipeline:
  - step: render
    functionRef:
      name: function-go-templating
    input:
      apiVersion: gotemplating.fn.crossplane.io/v1beta1
      kind: GoTemplate
      source: Inline
      inline:
        template: |
          ---
          apiVersion: platform.example.org/v1alpha1
          kind: XStatusQueue
          status:
            queueUrl: {{ (index $.observed.resources "My_Queue").resource.status.atProvider.url | quote }}
            nested:
              maxSize: {{ (index $.observed.resources "My_Queue").resource.status.atProvider.maxMessageSize }}
          ---
          apiVersion: sqs.aws.m.upbound.io/v1beta1
          kind: Queue
          metadata:
            annotations:
              crossplane.io/composition-resource-name: my-queue
          spec:
            forProvider:
              region: eu-north-1
          ---
          apiVersion: sqs.aws.m.upbound.io/v1beta1
          kind: Queue
          metadata:
            annotations:
              crossplane.io/composition-resource-name: My_Queue
          spec:
            forProvider:
              region: eu-north-1
`
	bp, report, err := Adopt([]byte(compYAML), Options{Store: store, CacheDir: store.Root})
	if err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	if report != nil && len(report.Drops) > 0 {
		t.Fatalf("unexpected drops: %+v", report.Drops)
	}
	if bp.Spec.XRD.Status["queueUrl"].From != "resources.my-queue-2.status.atProvider.url" {
		t.Fatalf("queueUrl.From = %q, want resources.my-queue-2.status.atProvider.url", bp.Spec.XRD.Status["queueUrl"].From)
	}
	if bp.Spec.XRD.Status["nested"].Properties["maxSize"].From != "resources.my-queue-2.status.atProvider.maxMessageSize" ||
		bp.Spec.XRD.Status["nested"].Properties["maxSize"].Type != "number" {
		t.Fatalf("nested.maxSize = %+v", bp.Spec.XRD.Status["nested"].Properties["maxSize"])
	}
}

func TestCF546_FileSystemRoundTripAndRecursiveKindExclusion(t *testing.T) {
	store, crds := cf546LoadCRDsAndStore(t)
	bp := cf546Blueprint()
	bp.Spec.Emit = &blueprint.Emit{TemplateSource: blueprint.TemplateSourceFileSystem}

	outDir := filepath.Join(t.TempDir(), "fs-out")
	origOutputs, err := emit.Generate(bp, crds, outDir)
	if err != nil {
		t.Fatalf("emit.Generate: %v", err)
	}
	for _, o := range origOutputs {
		if err := os.MkdirAll(filepath.Dir(o.Path), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(o.Path, o.Body, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}

	adopted, report, err := AdoptTree(outDir, Options{Store: store, CacheDir: store.Root})
	if err != nil {
		t.Fatalf("AdoptTree(FileSystem): %v", err)
	}
	if report != nil && len(report.Drops) > 0 {
		t.Fatalf("unexpected drops: %+v", report.Drops)
	}

	// Verify FileSystem template loading recovers composite XRD status when present in templates/.
	statusTmplPath := filepath.Join(outDir, "templates", "xstatusqueues.platform.example.org", "999-status.yaml")
	statusTmpl := `---
apiVersion: platform.example.org/v1alpha1
kind: XStatusQueue
status:
  queueUrl: {{ (index $.observed.resources "main-queue").resource.status.atProvider.url | quote }}
`
	if err := os.WriteFile(statusTmplPath, []byte(statusTmpl), 0o644); err != nil {
		t.Fatalf("WriteFile status template: %v", err)
	}
	adoptedWithFSStatus, reportFS, err := AdoptTree(outDir, Options{Store: store, CacheDir: store.Root})
	if err != nil {
		t.Fatalf("AdoptTree(FileSystem + status): %v", err)
	}
	if reportFS != nil && len(reportFS.Drops) > 0 {
		t.Fatalf("unexpected drops with FileSystem status: %+v", reportFS.Drops)
	}
	if adoptedWithFSStatus.Spec.XRD.Status["queueUrl"].From != "resources.main-queue.status.atProvider.url" {
		t.Fatalf("FileSystem queueUrl = %+v", adoptedWithFSStatus.Spec.XRD.Status["queueUrl"])
	}
	_ = adopted

	// Ensure a composed resource with matching Kind/apiVersion but with composition-resource-name
	// and spec is NOT misclassified as a composite XRD status document.
	if isCompositeXRDStatusDoc(map[string]any{
		"apiVersion": "platform.example.org/v1alpha1",
		"kind":       "XStatusQueue",
		"metadata": map[string]any{
			"annotations": map[string]any{
				"crossplane.io/composition-resource-name": "child-xr",
			},
		},
		"spec":   map[string]any{"providerName": "default"},
		"status": map[string]any{"queueUrl": "x"},
	}, bp, nil) {
		t.Fatal("composed resource with spec and composition-resource-name misclassified as composite status doc")
	}
}
