// internal/adopt/cf570_test.go
package adopt

import (
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
)

func TestCF570_AdoptXRDComplementMatchesAcrossMultipleXRDs(t *testing.T) {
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
	baseBP := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "app"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Version: "v1alpha1",
				Kind:    "XApp",
				Plural:  "xapps",
				Scope:   "Namespaced",
			},
		},
	}

	t.Run("matches second XRD when first XRD has different group", func(t *testing.T) {
		manifest := wrongXRD + "\n---\n" + rightXRD
		bp, report, err := Adopt([]byte(manifest), Options{BaseBlueprint: baseBP})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		if _, ok := bp.Spec.XRD.Parameters["rightParam"]; !ok {
			t.Errorf("expected rightParam from matching platform.example.org XRD; got params=%v", bp.Spec.XRD.Parameters)
		}
		if _, ok := bp.Spec.XRD.Parameters["wrongParam"]; ok {
			t.Errorf("unexpected wrongParam from other.example.org XRD")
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
	})

	t.Run("records unmatched trailing XRD when first XRD matches", func(t *testing.T) {
		manifest := rightXRD + "\n---\n" + wrongXRD
		bp, report, err := Adopt([]byte(manifest), Options{BaseBlueprint: baseBP})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		if _, ok := bp.Spec.XRD.Parameters["rightParam"]; !ok {
			t.Errorf("expected rightParam from matching platform.example.org XRD; got params=%v", bp.Spec.XRD.Parameters)
		}
		var foundDrop bool
		for _, d := range report.Drops {
			if d.Path == "manifest.CompositeResourceDefinition/xapps.other.example.org" && d.Reason == "unmatched XRD omitted from blueprint adoption" {
				foundDrop = true
				break
			}
		}
		if !foundDrop {
			t.Errorf("expected unmatched XRD drop for trailing xapps.other.example.org, got drops=%+v", report.Drops)
		}
	})
}

func TestCF570_AdoptXRDComplementEdgeCases(t *testing.T) {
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
`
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
	speclessXRD := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.specless
`

	t.Run("prefers explicit group match over empty-group XRD", func(t *testing.T) {
		baseBP := &blueprint.Blueprint{
			APIVersion: blueprint.APIVersion,
			Kind:       blueprint.Kind,
			Metadata:   blueprint.Metadata{Name: "app"},
			Spec: blueprint.Spec{
				XRD: blueprint.XRD{
					Group:   "platform.example.org",
					Version: "v1alpha1",
					Kind:    "XApp",
					Plural:  "xapps",
					Scope:   "Namespaced",
				},
			},
		}
		manifest := emptyGroupXRD + "\n---\n" + rightXRD
		bp, report, err := Adopt([]byte(manifest), Options{BaseBlueprint: baseBP})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		if _, ok := bp.Spec.XRD.Parameters["rightParam"]; !ok {
			t.Errorf("expected rightParam from explicit group XRD; got params=%v", bp.Spec.XRD.Parameters)
		}
		if _, ok := bp.Spec.XRD.Parameters["emptyGroupParam"]; ok {
			t.Errorf("unexpected emptyGroupParam from empty-group XRD")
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
	})

	t.Run("matches by group when BaseBlueprint kind is empty", func(t *testing.T) {
		baseBP := &blueprint.Blueprint{
			APIVersion: blueprint.APIVersion,
			Kind:       blueprint.Kind,
			Metadata:   blueprint.Metadata{Name: "app"},
			Spec: blueprint.Spec{
				XRD: blueprint.XRD{
					Group:   "platform.example.org",
					Version: "v1alpha1",
					Scope:   "Namespaced",
				},
			},
		}
		manifest := speclessXRD + "\n---\n" + wrongXRD + "\n---\n" + rightXRD
		bp, report, err := Adopt([]byte(manifest), Options{BaseBlueprint: baseBP})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		if _, ok := bp.Spec.XRD.Parameters["rightParam"]; !ok {
			t.Errorf("expected rightParam from matching group XRD; got params=%v", bp.Spec.XRD.Parameters)
		}
		expectedDrops := map[string]bool{
			"manifest.CompositeResourceDefinition/xapps.specless":          false,
			"manifest.CompositeResourceDefinition/xapps.other.example.org": false,
		}
		for _, d := range report.Drops {
			if d.Reason == "unmatched XRD omitted from blueprint adoption" {
				if _, ok := expectedDrops[d.Path]; ok {
					expectedDrops[d.Path] = true
				}
			}
		}
		for path, found := range expectedDrops {
			if !found {
				t.Errorf("expected unmatched XRD drop for %s, got drops=%+v", path, report.Drops)
			}
		}
	})

	t.Run("matches case-insensitively across group and kind", func(t *testing.T) {
		baseBP := &blueprint.Blueprint{
			APIVersion: blueprint.APIVersion,
			Kind:       blueprint.Kind,
			Metadata:   blueprint.Metadata{Name: "app"},
			Spec: blueprint.Spec{
				XRD: blueprint.XRD{
					Group:   "PLATFORM.EXAMPLE.ORG",
					Version: "v1alpha1",
					Kind:    "xapp",
					Plural:  "xapps",
					Scope:   "Namespaced",
				},
			},
		}
		manifest := wrongXRD + "\n---\n" + rightXRD
		bp, report, err := Adopt([]byte(manifest), Options{BaseBlueprint: baseBP})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		if _, ok := bp.Spec.XRD.Parameters["rightParam"]; !ok {
			t.Errorf("expected rightParam from matching XRD; got params=%v", bp.Spec.XRD.Parameters)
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
	})

	t.Run("returns no Composition error when no XRD matches", func(t *testing.T) {
		baseBP := &blueprint.Blueprint{
			APIVersion: blueprint.APIVersion,
			Kind:       blueprint.Kind,
			Metadata:   blueprint.Metadata{Name: "app"},
			Spec: blueprint.Spec{
				XRD: blueprint.XRD{
					Group:   "platform.example.org",
					Version: "v1alpha1",
					Kind:    "XApp",
					Plural:  "xapps",
					Scope:   "Namespaced",
				},
			},
		}
		_, _, err := Adopt([]byte(wrongXRD), Options{BaseBlueprint: baseBP})
		if err == nil || err.Error() != "no Composition document found in manifest" {
			t.Fatalf("expected 'no Composition document found in manifest', got: %v", err)
		}
	})
}
