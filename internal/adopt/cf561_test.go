package adopt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/emit"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
)

func TestCF561_AdoptIgnoresUnrelatedBaseBlueprintSourcesAndMetadata(t *testing.T) {
	cronBPBytes, err := os.ReadFile("../examples/k8s-cronjob.cf.yaml")
	if err != nil {
		t.Fatalf("read k8s-cronjob example: %v", err)
	}
	cronBP, err := blueprint.Parse(cronBPBytes)
	if err != nil {
		t.Fatalf("parse k8s-cronjob example: %v", err)
	}
	nativeCRDs, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("load native k8s kinds: %v", err)
	}
	cronCompYAML, err := emit.Composition(cronBP, nativeCRDs)
	if err != nil {
		t.Fatalf("emit k8s-cronjob composition: %v", err)
	}

	s3BPBytes, err := os.ReadFile("../examples/s3-bucket.cf.yaml")
	if err != nil {
		t.Fatalf("read s3-bucket example: %v", err)
	}
	s3BP, err := blueprint.Parse(s3BPBytes)
	if err != nil {
		t.Fatalf("parse s3-bucket example: %v", err)
	}

	t.Run("different group and kind ignores base blueprint sources", func(t *testing.T) {
		adoptedBP, _, err := Adopt(cronCompYAML, Options{
			BaseBlueprint: s3BP,
		})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		if adoptedBP.Spec.XRD.Group != "batch.sparky.ee" || adoptedBP.Spec.XRD.Kind != "XCronTask" {
			t.Fatalf("xrd = %s/%s, want batch.sparky.ee/XCronTask", adoptedBP.Spec.XRD.Group, adoptedBP.Spec.XRD.Kind)
		}
		if len(adoptedBP.Spec.Sources) != 0 {
			t.Fatalf("spec.sources = %+v, want empty (leaked from unrelated s3-bucket BaseBlueprint)", adoptedBP.Spec.Sources)
		}
	})

	t.Run("same kind but different group ignores base blueprint sources and parameters", func(t *testing.T) {
		unrelatedGroupBase := &blueprint.Blueprint{
			APIVersion: blueprint.APIVersion,
			Kind:       blueprint.Kind,
			Metadata:   blueprint.Metadata{Name: "other-queue"},
			Spec: blueprint.Spec{
				Sources: []blueprint.Source{
					{Provider: "ghcr.io/crossplane-contrib/provider-aws-s3:v2.7.0"},
				},
				XRD: blueprint.XRD{
					Group:   "platform.sparky.ee",
					Version: "v1alpha1",
					Kind:    "XQueue",
					Plural:  "xqueues",
					Scope:   "Namespaced",
					Parameters: map[string]blueprint.Parameter{
						"maxMessageSize": {
							Type:    "integer",
							Default: "1024",
						},
					},
				},
			},
		}

		compYAML := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xqueues.example.org
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
    kind: XQueue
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
            {{- $spec := .observed.composite.resource.spec -}}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: cfg
            data:
              maxMessageSize: {{ $spec.maxMessageSize | quote }}
`
		adoptedBP, _, err := Adopt([]byte(compYAML), Options{
			BaseBlueprint: unrelatedGroupBase,
		})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		if len(adoptedBP.Spec.Sources) != 0 {
			t.Fatalf("spec.sources = %+v, want empty when BaseBlueprint group differs", adoptedBP.Spec.Sources)
		}
		if p := adoptedBP.Spec.XRD.Parameters["maxMessageSize"]; p.Type != "string" || p.Default != "" {
			t.Errorf("maxMessageSize = %+v, want inferred string with empty default (not leaked from mismatched-group BaseBlueprint)", p)
		}
	})

	t.Run("matching group and kind preserves base blueprint sources", func(t *testing.T) {
		matchingBase := &blueprint.Blueprint{
			APIVersion: blueprint.APIVersion,
			Kind:       blueprint.Kind,
			Metadata:   blueprint.Metadata{Name: "my-queue"},
			Spec: blueprint.Spec{
				Sources: []blueprint.Source{
					{Provider: "ghcr.io/crossplane-contrib/provider-aws-sqs@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"},
				},
				XRD: blueprint.XRD{
					Group:   "example.org",
					Version: "v1alpha1",
					Kind:    "XQueue",
					Plural:  "xqueues",
					Scope:   "Namespaced",
				},
			},
		}

		compYAML := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xqueues.example.org
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
    kind: XQueue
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
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: cfg
`
		adoptedBP, _, err := Adopt([]byte(compYAML), Options{
			BaseBlueprint: matchingBase,
		})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		if len(adoptedBP.Spec.Sources) != 1 || adoptedBP.Spec.Sources[0].Provider != matchingBase.Spec.Sources[0].Provider {
			t.Fatalf("spec.sources = %+v, want %+v", adoptedBP.Spec.Sources, matchingBase.Spec.Sources)
		}
	})
}

func TestCF561_AdoptTreeIgnoresUnrelatedBaseBlueprintSources(t *testing.T) {
	s3BPBytes, err := os.ReadFile("../examples/s3-bucket.cf.yaml")
	if err != nil {
		t.Fatalf("read s3-bucket example: %v", err)
	}
	s3BP, err := blueprint.Parse(s3BPBytes)
	if err != nil {
		t.Fatalf("parse s3-bucket example: %v", err)
	}

	treeDir := t.TempDir()
	crossplaneYAML := `apiVersion: meta.pkg.crossplane.io/v1
kind: Configuration
metadata:
  name: cron-config
spec:
  crossplane:
    version: ">=v1.14.0-0"
`
	compYAML := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xcrontasks.batch.sparky.ee
spec:
  compositeTypeRef:
    apiVersion: batch.sparky.ee/v1alpha1
    kind: XCronTask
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
            {{- $spec := .observed.composite.resource.spec -}}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: cfg
            data:
              schedule: {{ $spec.schedule | quote }}
`
	if err := os.WriteFile(filepath.Join(treeDir, "crossplane.yaml"), []byte(crossplaneYAML), 0644); err != nil {
		t.Fatalf("write crossplane.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(treeDir, "composition.yaml"), []byte(compYAML), 0644); err != nil {
		t.Fatalf("write composition.yaml: %v", err)
	}

	adoptedBP, _, err := AdoptTree(treeDir, Options{
		BaseBlueprint: s3BP,
	})
	if err != nil {
		t.Fatalf("AdoptTree failed: %v", err)
	}
	if len(adoptedBP.Spec.Sources) != 0 {
		t.Fatalf("spec.sources = %+v, want empty when BaseBlueprint targets different group/kind", adoptedBP.Spec.Sources)
	}

	// Same Kind, different Group must also be ignored in AdoptTree
	sameKindDiffGroup := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "other-cron"},
		Spec: blueprint.Spec{
			Sources: []blueprint.Source{
				{Provider: "ghcr.io/crossplane-contrib/provider-aws-s3:v2.7.0"},
			},
			XRD: blueprint.XRD{
				Group:   "other.sparky.ee",
				Version: "v1alpha1",
				Kind:    "XCronTask",
				Plural:  "xcrontasks",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"schedule": {Type: "integer", Default: "5"},
				},
			},
		},
	}
	adoptedSameKind, _, err := AdoptTree(treeDir, Options{
		BaseBlueprint: sameKindDiffGroup,
	})
	if err != nil {
		t.Fatalf("AdoptTree (same kind, diff group) failed: %v", err)
	}
	if len(adoptedSameKind.Spec.Sources) != 0 {
		t.Fatalf("spec.sources = %+v, want empty when BaseBlueprint group differs", adoptedSameKind.Spec.Sources)
	}
	if p := adoptedSameKind.Spec.XRD.Parameters["schedule"]; p.Type != "string" || p.Default != "" {
		t.Errorf("schedule = %+v, want inferred string with empty default (not leaked from mismatched-group BaseBlueprint)", p)
	}
}

func TestCF561_AdoptXRDComplementRejectsMismatchedGroup(t *testing.T) {
	baseBP := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "xqueue"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group:   "platform.sparky.ee",
				Version: "v1alpha1",
				Kind:    "XQueue",
				Plural:  "xqueues",
				Scope:   "Namespaced",
			},
		},
	}

	mismatchedGroupXRD := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xqueues.example.org
spec:
  group: example.org
  names:
    kind: XQueue
    plural: xqueues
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
                region:
                  type: string
`
	_, _, err := Adopt([]byte(mismatchedGroupXRD), Options{
		BaseBlueprint: baseBP,
	})
	if err == nil {
		t.Fatalf("expected error when complementing XRD of mismatched group, got nil")
	}
	if !strings.Contains(err.Error(), "no Composition document found in manifest") {
		t.Errorf("error = %v, want 'no Composition document found in manifest'", err)
	}

	matchingGroupXRD := strings.ReplaceAll(mismatchedGroupXRD, "example.org", "platform.sparky.ee")
	complemented, _, err := Adopt([]byte(matchingGroupXRD), Options{
		BaseBlueprint: baseBP,
	})
	if err != nil {
		t.Fatalf("expected matching-group XRD complement to succeed, got: %v", err)
	}
	if _, ok := complemented.Spec.XRD.Parameters["region"]; !ok {
		t.Errorf("expected region parameter from matching XRD complement")
	}
}
