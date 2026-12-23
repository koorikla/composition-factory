// internal/adopt/cf575_test.go
package adopt

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
)

func TestCF575_AdoptTreeXRDComplementMode(t *testing.T) {
	dir := t.TempDir()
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
	if err := os.WriteFile(filepath.Join(dir, "01-wrong-xrd.yaml"), []byte(wrongXRD), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "02-right-xrd.yaml"), []byte(rightXRD), 0o600); err != nil {
		t.Fatal(err)
	}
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

	bp, report, err := AdoptTree(dir, Options{BaseBlueprint: baseBP})
	if err != nil {
		t.Fatalf("AdoptTree failed: %v", err)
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
}

func TestCF575_AdoptTreeXRDComplementEdgeCases(t *testing.T) {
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

	t.Run("errors when directory has no XRDs and no Composition", func(t *testing.T) {
		dir := t.TempDir()
		_, _, err := AdoptTree(dir, Options{BaseBlueprint: baseBP})
		want := fmt.Sprintf("no Composition document found in tree %s", dir)
		if err == nil || err.Error() != want {
			t.Fatalf("expected %q, got: %v", want, err)
		}
	})

	t.Run("errors when BaseBlueprint is nil and directory has only XRD", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "xrd.yaml"), []byte(wrongXRD), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := AdoptTree(dir, Options{})
		want := fmt.Sprintf("no Composition document found in tree %s", dir)
		if err == nil || err.Error() != want {
			t.Fatalf("expected %q, got: %v", want, err)
		}
	})

	t.Run("errors when no XRD in directory matches BaseBlueprint", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "xrd.yaml"), []byte(wrongXRD), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := AdoptTree(dir, Options{BaseBlueprint: baseBP})
		want := fmt.Sprintf("no Composition document found in tree %s", dir)
		if err == nil || err.Error() != want {
			t.Fatalf("expected %q, got: %v", want, err)
		}
	})

	t.Run("matches by group when BaseBlueprint kind is empty", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "xrd.yaml"), []byte(wrongXRD), 0o600); err != nil {
			t.Fatal(err)
		}
		groupOnlyBP := &blueprint.Blueprint{
			APIVersion: blueprint.APIVersion,
			Kind:       blueprint.Kind,
			Metadata:   blueprint.Metadata{Name: "app"},
			Spec: blueprint.Spec{
				XRD: blueprint.XRD{
					Group:   "other.example.org",
					Version: "v1alpha1",
					Scope:   "Namespaced",
				},
			},
		}
		bp, _, err := AdoptTree(dir, Options{BaseBlueprint: groupOnlyBP})
		if err != nil {
			t.Fatalf("AdoptTree failed: %v", err)
		}
		if _, ok := bp.Spec.XRD.Parameters["wrongParam"]; !ok {
			t.Errorf("expected wrongParam from matching group XRD; got params=%v", bp.Spec.XRD.Parameters)
		}
	})
}
