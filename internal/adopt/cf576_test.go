// internal/adopt/cf576_test.go
package adopt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCF576_AdoptCompositeStatusUnknownObservedResource(t *testing.T) {
	manifest := `apiVersion: apiextensions.k8s.io/v1
kind: Composition
metadata:
  name: test-cf576
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XApp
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
            {{- $xr := .observed.composite.resource.metadata.name -}}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: {{ $xr }}-cm
              annotations:
                {{ setResourceNameAnnotation "cm" }}
            data:
              ok: "true"
            ---
            apiVersion: platform.example.org/v1alpha1
            kind: XApp
            status:
              ghostArn: {{ .observed.resources.ghost.resource.status.atProvider.arn | quote }}
`
	bp, report, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if _, exists := bp.Spec.XRD.Status["ghostArn"]; exists {
		t.Fatalf("expected unknown observed resource status field ghostArn to be omitted, got %+v", bp.Spec.XRD.Status["ghostArn"])
	}
	var foundDrop bool
	for _, d := range report.Drops {
		if d.Path == "xrd.status.ghostArn" && strings.Contains(d.Reason, "ghost") {
			foundDrop = true
			break
		}
	}
	if !foundDrop {
		t.Errorf("expected LossReport drop for xrd.status.ghostArn naming unknown resource \"ghost\", got drops=%+v", report.Drops)
	}
}

func TestCF576_AdoptCompositeStatusUnknownAndForwardRefs(t *testing.T) {
	manifest := `apiVersion: apiextensions.k8s.io/v1
kind: Composition
metadata:
  name: test-cf576-forward-and-pruning
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XApp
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
            {{- $xr := .observed.composite.resource.metadata.name -}}
            {{- $spec := .observed.composite.resource.spec -}}
            apiVersion: platform.example.org/v1alpha1
            kind: XApp
            status:
              validForward: {{ (index $.observed.resources "My_Queue").resource.status.atProvider.url | quote }}
              ghostUnquoted: {{ .observed.resources.ghost.resource.status.atProvider.count }}
              loopedRef: {{ .observed.resources.workers.resource.status.atProvider.id | quote }}
              nestedAllGhost:
                a: {{ .observed.resources.ghostA.resource.status.atProvider.arn | quote }}
                inner:
                  b: {{ .observed.resources.ghostB.resource.status.atProvider.val }}
              nestedMixed:
                keepMe: {{ (index $.observed.resources "My_Queue").resource.status.atProvider.arn | quote }}
                dropMe: {{ .observed.resources.ghostMixed.resource.status.atProvider.arn | quote }}
            ---
            apiVersion: sqs.aws.m.upbound.io/v1beta1
            kind: Queue
            metadata:
              annotations:
                {{ setResourceNameAnnotation "my-queue" }}
            spec:
              forProvider:
                region: eu-north-1
            ---
            apiVersion: sqs.aws.m.upbound.io/v1beta1
            kind: Queue
            metadata:
              annotations:
                {{ setResourceNameAnnotation "My_Queue" }}
            spec:
              forProvider:
                region: eu-north-1
            ---
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: {{ printf "%s-worker-%d" $xr $i }}
              annotations:
                {{ setResourceNameAnnotation (printf "workers-%d" $i) }}
            data:
              idx: "{{ $i }}"
            {{- end }}
`
	bp, report, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	if got := bp.Spec.XRD.Status["validForward"]; got.Type != "string" || got.From != "resources.my-queue-2.status.atProvider.url" {
		t.Errorf("validForward = %+v, want Type=string From=resources.my-queue-2.status.atProvider.url", got)
	}
	if _, exists := bp.Spec.XRD.Status["ghostUnquoted"]; exists {
		t.Errorf("expected ghostUnquoted to be omitted, got %+v", bp.Spec.XRD.Status["ghostUnquoted"])
	}
	if _, exists := bp.Spec.XRD.Status["loopedRef"]; exists {
		t.Errorf("expected loopedRef to be omitted, got %+v", bp.Spec.XRD.Status["loopedRef"])
	}
	if _, exists := bp.Spec.XRD.Status["nestedAllGhost"]; exists {
		t.Errorf("expected empty parent nestedAllGhost to be pruned, got %+v", bp.Spec.XRD.Status["nestedAllGhost"])
	}
	mixed, ok := bp.Spec.XRD.Status["nestedMixed"]
	if !ok {
		t.Fatalf("expected nestedMixed to survive with keepMe")
	}
	if _, exists := mixed.Properties["dropMe"]; exists {
		t.Errorf("expected nestedMixed.dropMe to be omitted, got %+v", mixed.Properties["dropMe"])
	}
	if got := mixed.Properties["keepMe"]; got.Type != "string" || got.From != "resources.my-queue-2.status.atProvider.arn" {
		t.Errorf("nestedMixed.keepMe = %+v, want Type=string From=resources.my-queue-2.status.atProvider.arn", got)
	}

	wantDrops := map[string]string{
		"xrd.status.ghostUnquoted":                                "ghost",
		"xrd.status.loopedRef":                                    "workers",
		"xrd.status.nestedAllGhost.properties.a":                  "ghostA",
		"xrd.status.nestedAllGhost.properties.inner.properties.b": "ghostB",
		"xrd.status.nestedMixed.properties.dropMe":                "ghostMixed",
	}
	for path, needle := range wantDrops {
		found := false
		for _, d := range report.Drops {
			if d.Path == path && strings.Contains(d.Reason, needle) {
				found = true
			}
			if d.Path == path && strings.Contains(d.Reason, "rendered unquoted") {
				t.Errorf("unexpected type-inference drop on omitted field %s: %+v", path, d)
			}
		}
		if !found {
			t.Errorf("expected drop at %s mentioning %q; drops=%+v", path, needle, report.Drops)
		}
	}
}

func TestCF576_AdoptCompositeStatusPreservesXRDSchemaParamsOnGhostWire(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.platform.example.org
spec:
  group: platform.example.org
  names:
    kind: XApp
    plural: xapps
  scope: Namespaced
  versions:
  - name: v1alpha1
    served: true
    referenceable: true
    schema:
      openAPIV3Schema:
        type: object
        properties:
          spec:
            type: object
            properties:
              providerName:
                type: string
          status:
            type: object
            properties:
              xrdScalarGhost:
                type: string
                description: Declared on XRD
              xrdObj:
                type: object
                description: Object on XRD
                properties:
                  xrdChildGhost:
                    type: integer
---
apiVersion: apiextensions.k8s.io/v1
kind: Composition
metadata:
  name: test-cf576-with-xrd
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XApp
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
            {{- $xr := .observed.composite.resource.metadata.name -}}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: {{ $xr }}-cm
              annotations:
                {{ setResourceNameAnnotation "cm" }}
            data:
              ok: "true"
            ---
            apiVersion: platform.example.org/v1alpha1
            kind: XApp
            status:
              xrdScalarGhost: {{ .observed.resources.ghost.resource.status.atProvider.arn | quote }}
              compOnlyGhost: {{ .observed.resources.ghost.resource.status.atProvider.id | quote }}
              xrdObj:
                xrdChildGhost: {{ .observed.resources.ghost.resource.status.atProvider.count }}
                compOnlyChildGhost: {{ .observed.resources.ghost.resource.status.atProvider.extra | quote }}
`
	bp, report, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	scalar, ok := bp.Spec.XRD.Status["xrdScalarGhost"]
	if !ok {
		t.Fatalf("expected XRD-defined xrdScalarGhost to be preserved")
	}
	if scalar.From != "" || scalar.Type != "string" || scalar.Description != "Declared on XRD" {
		t.Errorf("xrdScalarGhost = %+v, want Type=string Description='Declared on XRD' From=''", scalar)
	}

	if _, exists := bp.Spec.XRD.Status["compOnlyGhost"]; exists {
		t.Errorf("expected composition-only compOnlyGhost to be omitted, got %+v", bp.Spec.XRD.Status["compOnlyGhost"])
	}

	xrdObj, ok := bp.Spec.XRD.Status["xrdObj"]
	if !ok {
		t.Fatalf("expected XRD-defined xrdObj to be preserved")
	}
	if xrdObj.Description != "Object on XRD" {
		t.Errorf("xrdObj.Description = %q, want 'Object on XRD'", xrdObj.Description)
	}
	if _, exists := xrdObj.Properties["compOnlyChildGhost"]; exists {
		t.Errorf("expected composition-only compOnlyChildGhost to be omitted, got %+v", xrdObj.Properties["compOnlyChildGhost"])
	}
	child, ok := xrdObj.Properties["xrdChildGhost"]
	if !ok {
		t.Fatalf("expected XRD-defined xrdChildGhost to be preserved")
	}
	if child.From != "" || child.Type != "integer" {
		t.Errorf("xrdChildGhost = %+v, want Type=integer From=''", child)
	}

	for _, path := range []string{
		"xrd.status.xrdScalarGhost",
		"xrd.status.compOnlyGhost",
		"xrd.status.xrdObj.properties.xrdChildGhost",
		"xrd.status.xrdObj.properties.compOnlyChildGhost",
	} {
		found := false
		for _, d := range report.Drops {
			if d.Path == path && strings.Contains(d.Reason, "ghost") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected drop at %s naming ghost; drops=%+v", path, report.Drops)
		}
	}
}

func TestCF576_AdoptTreeCompositeStatusUnknownAndCrossStepForwardRef(t *testing.T) {
	dir := t.TempDir()
	tmplDir := filepath.Join(dir, "templates", "xapps.platform.example.org")
	if err := os.MkdirAll(tmplDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	statusTmpl := `apiVersion: platform.example.org/v1alpha1
kind: XApp
status:
  ghostArn: {{ .observed.resources.ghost.resource.status.atProvider.arn | quote }}
  cmName: {{ .observed.resources.cm.resource.status.phase | quote }}
`
	if err := os.WriteFile(filepath.Join(tmplDir, "000-status.yaml"), []byte(statusTmpl), 0o644); err != nil {
		t.Fatalf("WriteFile status template: %v", err)
	}
	cmTmpl := `{{- $xr := .observed.composite.resource.metadata.name -}}
apiVersion: v1
kind: ConfigMap
metadata:
  name: {{ $xr }}-cm
  annotations:
    {{ setResourceNameAnnotation "cm" }}
data:
  ok: "true"
`
	if err := os.WriteFile(filepath.Join(tmplDir, "010-cm.yaml"), []byte(cmTmpl), 0o644); err != nil {
		t.Fatalf("WriteFile cm template: %v", err)
	}
	compYAML := `apiVersion: apiextensions.k8s.io/v1
kind: Composition
metadata:
  name: xapps.platform.example.org
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XApp
  mode: Pipeline
  pipeline:
    - step: render
      functionRef:
        name: function-go-templating
      input:
        apiVersion: gotemplating.fn.crossplane.io/v1beta1
        kind: GoTemplate
        source: FileSystem
        fileSystem:
          dir: templates/xapps.platform.example.org
`
	if err := os.WriteFile(filepath.Join(dir, "composition.yaml"), []byte(compYAML), 0o644); err != nil {
		t.Fatalf("WriteFile composition.yaml: %v", err)
	}

	bp, report, err := AdoptTree(dir, Options{})
	if err != nil {
		t.Fatalf("AdoptTree failed: %v", err)
	}
	if _, exists := bp.Spec.XRD.Status["ghostArn"]; exists {
		t.Fatalf("expected ghostArn omitted, got %+v", bp.Spec.XRD.Status["ghostArn"])
	}
	if got := bp.Spec.XRD.Status["cmName"]; got.Type != "string" || got.From != "resources.cm.status.phase" {
		t.Fatalf("cmName = %+v, want Type=string From=resources.cm.status.phase", got)
	}
	var foundDrop bool
	for _, d := range report.Drops {
		if d.Path == "xrd.status.ghostArn" && strings.Contains(d.Reason, "ghost") {
			foundDrop = true
			break
		}
	}
	if !foundDrop {
		t.Errorf("expected drop for xrd.status.ghostArn naming ghost, got %+v", report.Drops)
	}
}
