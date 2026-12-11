// internal/adopt/cf562_test.go
package adopt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/cache"
)

func TestCF562_AdoptTreeExtractsSpecEnvironmentConfigsWithoutBogusDrop(t *testing.T) {
	dir := t.TempDir()
	compDir := filepath.Join(dir, "compositions")
	if err := os.MkdirAll(compDir, 0o755); err != nil {
		t.Fatalf("mkdir compositions: %v", err)
	}

	compYAML := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xapps.platform.example.org
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XApp
  environment:
    environmentConfigs:
      - type: Reference
        ref:
          name: shared-env
  mode: Pipeline
  pipeline:
    - step: environment-configs
      functionRef:
        name: function-environment-configs
    - step: render
      functionRef:
        name: function-go-templating
      input:
        apiVersion: gotemplating.fn.crossplane.io/v1beta1
        kind: GoTemplate
        source: Inline
        inline:
          template: |
            {{- $env := index .context "apiextensions.crossplane.io/environment" | default dict -}}
            ---
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: app-cm
              annotations:
                {{ setResourceNameAnnotation "app-cm" }}
            data:
              region: {{ index $env "region" | quote }}
`
	if err := os.WriteFile(filepath.Join(compDir, "comp.yaml"), []byte(compYAML), 0o644); err != nil {
		t.Fatalf("write comp.yaml: %v", err)
	}

	bp, report, err := AdoptTree(dir, Options{})
	if err != nil {
		t.Fatalf("AdoptTree failed: %v", err)
	}

	if len(bp.Spec.EnvironmentConfigs) != 1 || bp.Spec.EnvironmentConfigs[0].Name != "shared-env" {
		t.Fatalf("expected bp.Spec.EnvironmentConfigs to contain shared-env, got %+v", bp.Spec.EnvironmentConfigs)
	}

	for _, d := range report.Drops {
		if d.Path == "spec.environment" {
			t.Errorf("unexpected bogus drop for supported spec.environment.environmentConfigs: %+v", d)
		}
	}

	// Single-file Adopt must also not emit a bogus spec.environment drop when only environmentConfigs is present.
	bpSingle, reportSingle, err := Adopt([]byte(compYAML), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if len(bpSingle.Spec.EnvironmentConfigs) != 1 || bpSingle.Spec.EnvironmentConfigs[0].Name != "shared-env" {
		t.Fatalf("expected single-file Adopt bp.Spec.EnvironmentConfigs to contain shared-env, got %+v", bpSingle.Spec.EnvironmentConfigs)
	}
	for _, d := range reportSingle.Drops {
		if d.Path == "spec.environment" {
			t.Errorf("single-file Adopt recorded bogus drop for supported spec.environment.environmentConfigs: %+v", d)
		}
	}

	// Unsupported spec.environment subfields (e.g. patches) must still be recorded in LossReport.
	compUnsupported := strings.Replace(compYAML, "  mode: Pipeline", "    patches:\n      - fromFieldPath: spec.region\n        toFieldPath: status.region\n  mode: Pipeline", 1)
	_, reportUnsupported, err := Adopt([]byte(compUnsupported), Options{})
	if err != nil {
		t.Fatalf("Adopt with unsupported spec.environment.patches failed: %v", err)
	}
	foundUnsupported := false
	for _, d := range reportUnsupported.Drops {
		if strings.HasPrefix(d.Path, "spec.environment") {
			foundUnsupported = true
			break
		}
	}
	if !foundUnsupported {
		t.Errorf("expected LossReport drop for unsupported spec.environment.patches, got drops: %+v", reportUnsupported.Drops)
	}
}

func TestCF562_AdoptTreeReportsEnvironmentSchemaContradictionWithoutAnnotation(t *testing.T) {
	cacheDir, err := filepath.Abs("../../tests/fixtures/cache")
	if err != nil {
		t.Fatalf("resolve cache dir: %v", err)
	}

	dir := t.TempDir()
	compDir := filepath.Join(dir, "compositions")
	if err := os.MkdirAll(compDir, 0o755); err != nil {
		t.Fatalf("mkdir compositions: %v", err)
	}

	compYAML := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xenvqueues.platform.sparky.ee
spec:
  compositeTypeRef:
    apiVersion: platform.sparky.ee/v1alpha1
    kind: XEnvQueue
  mode: Pipeline
  pipeline:
    - step: environment-configs
      functionRef:
        name: function-environment-configs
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
            {{- $xr := .observed.composite.resource.metadata.name -}}
            {{- $env := index .context "apiextensions.crossplane.io/environment" | default dict -}}
            ---
            apiVersion: sqs.aws.upbound.io/v1beta1
            kind: Queue
            metadata:
              name: {{ $xr }}-main-queue
            spec:
              forProvider:
                region: eu-north-1
                delaySeconds: {{ ternary (index $env "delaySeconds") 30 (hasKey $env "delaySeconds") }}
    - step: auto-ready
      functionRef:
        name: function-auto-ready
`
	if err := os.WriteFile(filepath.Join(compDir, "comp.yaml"), []byte(compYAML), 0o644); err != nil {
		t.Fatalf("write comp.yaml: %v", err)
	}

	store := cache.New(cacheDir)
	adoptedBP, report, err := AdoptTree(dir, Options{
		CacheDir:           cacheDir,
		Store:              store,
		DefaultProviderRef: "ghcr.io/crossplane-contrib/provider-aws-sqs:v2.7.0",
	})
	if err != nil {
		t.Fatalf("AdoptTree failed: %v", err)
	}

	envKey, ok := adoptedBP.Spec.Environment["delaySeconds"]
	if !ok {
		t.Fatalf("missing delaySeconds in adopted environment")
	}
	if envKey.Type != "string" {
		t.Errorf("without annotation, delaySeconds inferred type = %q, want %q", envKey.Type, "string")
	}

	found := false
	for _, drop := range report.Drops {
		if drop.Path == "environment.delaySeconds" && strings.Contains(drop.Reason, "contradicts") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected AdoptTree drop for environment.delaySeconds mentioning contradiction, got drops: %+v", report.Drops)
	}
}

func TestCF562_ContractEdgeCases(t *testing.T) {
	t.Run("AdoptTree prefers environment-configs annotation over spec.environment", func(t *testing.T) {
		dir := t.TempDir()
		compDir := filepath.Join(dir, "compositions")
		if err := os.MkdirAll(compDir, 0o755); err != nil {
			t.Fatalf("mkdir compositions: %v", err)
		}
		compYAML := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xapps.platform.example.org
  annotations:
    factory.crossplane.io/environment-configs: '[{"name":"annotated-env"}]'
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XApp
  environment:
    environmentConfigs:
      - type: Reference
        ref:
          name: shared-env
  mode: Pipeline
  pipeline:
    - step: environment-configs
      functionRef:
        name: function-environment-configs
    - step: render
      functionRef:
        name: function-go-templating
      input:
        apiVersion: gotemplating.fn.crossplane.io/v1beta1
        kind: GoTemplate
        source: Inline
        inline:
          template: |
            {{- $env := index .context "apiextensions.crossplane.io/environment" | default dict -}}
            ---
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: app-cm
              annotations:
                {{ setResourceNameAnnotation "app-cm" }}
            data:
              region: {{ index $env "region" | quote }}
`
		if err := os.WriteFile(filepath.Join(compDir, "comp.yaml"), []byte(compYAML), 0o644); err != nil {
			t.Fatalf("write comp.yaml: %v", err)
		}

		bp, report, err := AdoptTree(dir, Options{})
		if err != nil {
			t.Fatalf("AdoptTree failed: %v", err)
		}
		if len(bp.Spec.EnvironmentConfigs) != 1 || bp.Spec.EnvironmentConfigs[0].Name != "annotated-env" {
			t.Fatalf("expected annotation to win with annotated-env, got %+v", bp.Spec.EnvironmentConfigs)
		}
		for _, d := range report.Drops {
			if strings.HasPrefix(d.Path, "spec.environment") {
				t.Errorf("unexpected spec.environment drop: %+v", d)
			}
		}
	})

	t.Run("AdoptTree prunes EnvironmentConfigs with drop when no environment keys exist", func(t *testing.T) {
		dir := t.TempDir()
		compDir := filepath.Join(dir, "compositions")
		if err := os.MkdirAll(compDir, 0o755); err != nil {
			t.Fatalf("mkdir compositions: %v", err)
		}
		compYAML := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xapps.platform.example.org
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XApp
  environment:
    environmentConfigs:
      - type: Reference
        ref:
          name: shared-env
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
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: app-cm
              annotations:
                {{ setResourceNameAnnotation "app-cm" }}
            data:
              static: ok
`
		if err := os.WriteFile(filepath.Join(compDir, "comp.yaml"), []byte(compYAML), 0o644); err != nil {
			t.Fatalf("write comp.yaml: %v", err)
		}

		bp, report, err := AdoptTree(dir, Options{})
		if err != nil {
			t.Fatalf("AdoptTree failed: %v", err)
		}
		if len(bp.Spec.EnvironmentConfigs) != 0 {
			t.Fatalf("expected EnvironmentConfigs to be pruned when no env keys exist, got %+v", bp.Spec.EnvironmentConfigs)
		}
		foundDrop := false
		for _, d := range report.Drops {
			if d.Path == "environmentConfig.shared-env" {
				foundDrop = true
				break
			}
		}
		if !foundDrop {
			t.Errorf("expected environmentConfig.shared-env drop, got drops: %+v", report.Drops)
		}
	})

	t.Run("checkCompositionSpecFields records non-map spec.environment and unsupported subfields", func(t *testing.T) {
		reportNonMap := &LossReport{}
		checkCompositionSpecFields(map[string]any{
			"compositeTypeRef": map[string]any{},
			"environment":      "invalid",
		}, reportNonMap)
		if len(reportNonMap.Drops) != 1 || reportNonMap.Drops[0].Path != "spec.environment" {
			t.Errorf("expected spec.environment drop for non-map value, got %+v", reportNonMap.Drops)
		}

		reportPolicy := &LossReport{}
		checkCompositionSpecFields(map[string]any{
			"compositeTypeRef": map[string]any{},
			"environment": map[string]any{
				"environmentConfigs": []any{},
				"policy":             map[string]any{"resolution": "Optional"},
			},
		}, reportPolicy)
		if len(reportPolicy.Drops) != 1 || reportPolicy.Drops[0].Path != "spec.environment.policy" {
			t.Errorf("expected spec.environment.policy drop, got %+v", reportPolicy.Drops)
		}
	})
}
