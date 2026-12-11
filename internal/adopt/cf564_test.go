// internal/adopt/cf564_test.go
package adopt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
)

func TestCF564_AdoptAndAdoptTreeMatchXRDByGroupAndKind(t *testing.T) {
	wrongXRD := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.other.example.org
spec:
  group: other.example.org
  names:
    kind: XApp
    plural: xapps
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
                wrongParam:
                  type: string
`
	rightXRD := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.platform.example.org
spec:
  group: platform.example.org
  names:
    kind: XApp
    plural: xapps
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
                rightParam:
                  type: string
`
	comp := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xapps.platform.example.org
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XApp
  mode: Pipeline
  pipeline:
    - step: render-templates
      functionRef:
        name: function-go-templating
      input:
        apiVersion: gotemplating.fn.crossplane.io/v1beta1
        kind: GoTemplate
        source: Inline
        inline:
          template: |
            {{- $spec := .observed.composite.resource.spec -}}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: cm-{{ $spec.rightParam }}
              annotations:
                {{ setResourceNameAnnotation "app-cm" }}
`

	t.Run("Adopt matches XRD by Group and Kind", func(t *testing.T) {
		manifest := wrongXRD + "\n---\n" + rightXRD + "\n---\n" + comp
		bp, report, err := Adopt([]byte(manifest), Options{})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		if _, ok := bp.Spec.XRD.Parameters["rightParam"]; !ok {
			t.Errorf("expected rightParam from matching platform.example.org XRD")
		}
		if _, ok := bp.Spec.XRD.Parameters["wrongParam"]; ok {
			t.Errorf("wrongParam leaked from mismatched other.example.org XRD; drops=%+v", report.Drops)
		}
	})

	t.Run("AdoptTree matches XRD by Group and Kind", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "xrds"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "compositions"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "xrds", "01-wrong.yaml"), []byte(wrongXRD), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "xrds", "02-right.yaml"), []byte(rightXRD), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "compositions", "comp.yaml"), []byte(comp), 0o644); err != nil {
			t.Fatal(err)
		}

		bp, report, err := AdoptTree(dir, Options{})
		if err != nil {
			t.Fatalf("AdoptTree failed: %v", err)
		}
		if _, ok := bp.Spec.XRD.Parameters["rightParam"]; !ok {
			t.Errorf("expected rightParam from matching platform.example.org XRD")
		}
		if _, ok := bp.Spec.XRD.Parameters["wrongParam"]; ok {
			t.Errorf("wrongParam leaked from mismatched other.example.org XRD; drops=%+v", report.Drops)
		}
	})
}

func TestCF564_SingleMismatchedGroupXRDIsOmittedAndTreatedAsXRDless(t *testing.T) {
	wrongXRD := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.other.example.org
spec:
  group: other.example.org
  names:
    kind: XApp
    plural: xapps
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
                wrongParam:
                  type: string
`
	comp := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xapps.platform.example.org
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XApp
  mode: Pipeline
  pipeline:
    - step: render-templates
      functionRef:
        name: function-go-templating
      input:
        apiVersion: gotemplating.fn.crossplane.io/v1beta1
        kind: GoTemplate
        source: Inline
        inline:
          template: |
            {{- $spec := .observed.composite.resource.spec -}}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: cm-{{ $spec.rightParam }}
              annotations:
                {{ setResourceNameAnnotation "app-cm" }}
`
	baseWithOrphan := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "xapps"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Version: "v1alpha1",
				Kind:    "XApp",
				Plural:  "xapps",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"orphanFromBase": {Type: "string"},
				},
			},
		},
	}

	assertXRDlessResult := func(t *testing.T, bp *blueprint.Blueprint, report *LossReport) {
		t.Helper()
		if _, ok := bp.Spec.XRD.Parameters["wrongParam"]; ok {
			t.Errorf("wrongParam leaked from mismatched single XRD")
		}
		if _, ok := bp.Spec.XRD.Parameters["orphanFromBase"]; ok {
			t.Errorf("orphanFromBase should be pruned when no matching XRD is present")
		}
		if _, ok := bp.Spec.XRD.Parameters["rightParam"]; !ok {
			t.Errorf("expected rightParam inferred from Composition template")
		}
		var foundDrop bool
		for _, d := range report.Drops {
			if d.Path == "manifest.CompositeResourceDefinition/xapps.other.example.org" && d.Reason == "unmatched XRD omitted from blueprint adoption" {
				foundDrop = true
				break
			}
		}
		if !foundDrop {
			t.Errorf("expected unmatched XRD drop for xapps.other.example.org, got drops=%+v", report.Drops)
		}
		var foundXRDless bool
		for _, d := range report.Drops {
			if strings.Contains(d.Reason, "no XRD") || strings.Contains(d.Path, "xrd.") {
				foundXRDless = true
				break
			}
		}
		if !foundXRDless {
			t.Errorf("expected XRD-less evidence drops when no XRD matched, got drops=%+v", report.Drops)
		}
	}

	t.Run("Adopt single mismatched XRD", func(t *testing.T) {
		manifest := wrongXRD + "\n---\n" + comp
		bp, report, err := Adopt([]byte(manifest), Options{BaseBlueprint: baseWithOrphan})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		assertXRDlessResult(t, bp, report)
	})

	t.Run("AdoptTree single mismatched XRD", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "xrds"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "xrds", "01-wrong.yaml"), []byte(wrongXRD), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "comp.yaml"), []byte(comp), 0o644); err != nil {
			t.Fatal(err)
		}
		bp, report, err := AdoptTree(dir, Options{BaseBlueprint: baseWithOrphan})
		if err != nil {
			t.Fatalf("AdoptTree failed: %v", err)
		}
		assertXRDlessResult(t, bp, report)
	})
}

func TestCF564_CaseInsensitiveGroupAndKindMatching(t *testing.T) {
	wrongXRD := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.other.example.org
spec:
  group: other.example.org
  names:
    kind: XApp
    plural: xapps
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
                wrongParam:
                  type: string
`
	xrd := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.platform.example.org
spec:
  group: Platform.Example.ORG
  names:
    kind: xapp
    plural: xapps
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
                rightParam:
                  type: string
                xrdOnlyParam:
                  type: string
`
	comp := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xapps.platform.example.org
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XApp
  mode: Pipeline
  pipeline:
    - step: render-templates
      functionRef:
        name: function-go-templating
      input:
        apiVersion: gotemplating.fn.crossplane.io/v1beta1
        kind: GoTemplate
        source: Inline
        inline:
          template: |
            {{- $spec := .observed.composite.resource.spec -}}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: cm-{{ $spec.rightParam }}
              annotations:
                {{ setResourceNameAnnotation "app-cm" }}
`

	assertMatch := func(t *testing.T, bp *blueprint.Blueprint, report *LossReport) {
		t.Helper()
		if _, ok := bp.Spec.XRD.Parameters["rightParam"]; !ok {
			t.Errorf("expected rightParam from case-insensitive match; drops=%+v", report.Drops)
		}
		if _, ok := bp.Spec.XRD.Parameters["xrdOnlyParam"]; !ok {
			t.Errorf("expected xrdOnlyParam from matched XRD (not XRD-less inference); drops=%+v", report.Drops)
		}
		if _, ok := bp.Spec.XRD.Parameters["wrongParam"]; ok {
			t.Errorf("wrongParam leaked from mismatched other.example.org XRD; drops=%+v", report.Drops)
		}
	}

	t.Run("Adopt", func(t *testing.T) {
		bp, report, err := Adopt([]byte(wrongXRD+"\n---\n"+xrd+"\n---\n"+comp), Options{})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		assertMatch(t, bp, report)
	})

	t.Run("AdoptTree", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "01-wrong.yaml"), []byte(wrongXRD), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "02-xrd.yaml"), []byte(xrd), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "comp.yaml"), []byte(comp), 0o644); err != nil {
			t.Fatal(err)
		}
		bp, report, err := AdoptTree(dir, Options{})
		if err != nil {
			t.Fatalf("AdoptTree failed: %v", err)
		}
		assertMatch(t, bp, report)
	})
}

func TestCF564_ExplicitGroupPreferredOverEmptyGroupXRD(t *testing.T) {
	emptyGroupXRD := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.unspecified
spec:
  names:
    kind: XApp
    plural: xapps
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
                emptyGroupParam:
                  type: string
`
	rightXRD := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.platform.example.org
spec:
  group: platform.example.org
  names:
    kind: XApp
    plural: xapps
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
                rightParam:
                  type: string
                xrdOnlyParam:
                  type: string
`
	comp := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xapps.platform.example.org
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XApp
  mode: Pipeline
  pipeline:
    - step: render-templates
      functionRef:
        name: function-go-templating
      input:
        apiVersion: gotemplating.fn.crossplane.io/v1beta1
        kind: GoTemplate
        source: Inline
        inline:
          template: |
            {{- $spec := .observed.composite.resource.spec -}}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: cm-{{ $spec.rightParam }}
              annotations:
                {{ setResourceNameAnnotation "app-cm" }}
`

	assertResult := func(t *testing.T, bp *blueprint.Blueprint, report *LossReport) {
		t.Helper()
		if _, ok := bp.Spec.XRD.Parameters["rightParam"]; !ok {
			t.Errorf("expected rightParam from matching platform.example.org XRD; drops=%+v", report.Drops)
		}
		if _, ok := bp.Spec.XRD.Parameters["xrdOnlyParam"]; !ok {
			t.Errorf("expected xrdOnlyParam from matching platform.example.org XRD; drops=%+v", report.Drops)
		}
		if _, ok := bp.Spec.XRD.Parameters["emptyGroupParam"]; ok {
			t.Errorf("emptyGroupParam leaked from empty-group XRD when explicit group matched; drops=%+v", report.Drops)
		}
		var foundDrop bool
		for _, d := range report.Drops {
			if d.Path == "manifest.CompositeResourceDefinition/xapps.unspecified" && d.Reason == "unmatched XRD omitted from blueprint adoption" {
				foundDrop = true
				break
			}
		}
		if !foundDrop {
			t.Errorf("expected unmatched XRD drop for xapps.unspecified, got drops=%+v", report.Drops)
		}
	}

	t.Run("Adopt", func(t *testing.T) {
		bp, report, err := Adopt([]byte(emptyGroupXRD+"\n---\n"+rightXRD+"\n---\n"+comp), Options{})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		assertResult(t, bp, report)
	})

	t.Run("AdoptTree", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "01-empty-group.yaml"), []byte(emptyGroupXRD), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "02-right.yaml"), []byte(rightXRD), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "comp.yaml"), []byte(comp), 0o644); err != nil {
			t.Fatal(err)
		}
		bp, report, err := AdoptTree(dir, Options{})
		if err != nil {
			t.Fatalf("AdoptTree failed: %v", err)
		}
		assertResult(t, bp, report)
	})
}
