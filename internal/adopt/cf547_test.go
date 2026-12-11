package adopt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/emit"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
)

func cf547WriteOutputs(t *testing.T, outputs []emit.Output) {
	t.Helper()
	for _, o := range outputs {
		if err := os.MkdirAll(filepath.Dir(o.Path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(o.Path), err)
		}
		if err := os.WriteFile(o.Path, o.Body, 0o644); err != nil {
			t.Fatalf("write %s: %v", o.Path, err)
		}
	}
}

func TestCF547_AdoptTreePreservesEnvironmentKeyTypesAndDefaultsRoundTrip(t *testing.T) {
	nativeCRDs, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}

	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "env-tree-roundtrip"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Kind:    "XApp",
				Plural:  "xapps",
				Version: "v1alpha1",
				Scope:   "Namespaced",
			},
			Environment: map[string]blueprint.EnvironmentKey{
				"replicas": {
					Type:        "integer",
					Default:     "2",
					Description: "Deployment replica count",
				},
				"paused": {
					Type:        "boolean",
					Default:     "false",
					Description: "Pause deployment rollouts",
				},
				"revisionLimit": {
					Type:        "integer",
					Description: "Optional revision history limit",
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "dep",
					Kind:     "Deployment",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"spec.replicas":                                             {From: "env.replicas"},
						"spec.paused":                                               {From: "env.paused"},
						"spec.revisionHistoryLimit":                                 {From: "env.revisionLimit"},
						"spec.selector.matchLabels[app]":                            {Value: "app"},
						"spec.template.metadata.labels[app]":                        {Value: "app"},
						"spec.template.spec.containers[0].name":                     {Value: "app"},
						"spec.template.spec.containers[0].image":                    {Value: "nginx:1.27"},
						"spec.template.spec.containers[0].resources.limits[memory]": {Value: "128Mi"},
					},
				},
			},
		},
	}

	outDir := filepath.Join(t.TempDir(), "edge-out")
	outputs, err := emit.Generate(bp, nativeCRDs, outDir)
	if err != nil {
		t.Fatalf("initial emit.Generate failed: %v", err)
	}
	cf547WriteOutputs(t, outputs)

	adoptedBP, report, err := AdoptTree(outDir, Options{})
	if err != nil {
		t.Fatalf("AdoptTree failed: %v", err)
	}
	if report.HasTrueLoss() {
		t.Errorf("expected no true loss from AdoptTree, got drops: %+v", report.Drops)
	}

	for name, want := range bp.Spec.Environment {
		got, ok := adoptedBP.Spec.Environment[name]
		if !ok {
			t.Fatalf("missing environment key %q in adopted blueprint", name)
		}
		if got.Type != want.Type {
			t.Errorf("environment[%q].Type = %q, want %q", name, got.Type, want.Type)
		}
		if got.Default != want.Default {
			t.Errorf("environment[%q].Default = %q, want %q", name, got.Default, want.Default)
		}
		if got.Description != want.Description {
			t.Errorf("environment[%q].Description = %q, want %q", name, got.Description, want.Description)
		}
	}

	outDir2 := filepath.Join(t.TempDir(), "edge-out2")
	rtOutputs, err := emit.Generate(adoptedBP, nativeCRDs, outDir2)
	if err != nil {
		t.Fatalf("round-trip emit.Generate failed: %v", err)
	}
	cf547WriteOutputs(t, rtOutputs)

	adoptedBP2, report2, err := AdoptTree(outDir2, Options{})
	if err != nil {
		t.Fatalf("second AdoptTree failed: %v", err)
	}
	if report2.HasTrueLoss() {
		t.Errorf("expected no true loss from second AdoptTree, got drops: %+v", report2.Drops)
	}

	outDir3 := filepath.Join(t.TempDir(), "edge-out3")
	rtOutputs2, err := emit.Generate(adoptedBP2, nativeCRDs, outDir3)
	if err != nil {
		t.Fatalf("second round-trip emit.Generate failed: %v", err)
	}

	findComp := func(outs []emit.Output) string {
		for _, o := range outs {
			if filepath.Base(filepath.Dir(o.Path)) == "compositions" {
				return string(o.Body)
			}
		}
		return ""
	}
	if diff := cmp.Diff(findComp(rtOutputs), findComp(rtOutputs2)); diff != "" {
		t.Errorf("round-trip Composition diff (-rt1 +rt2):\n%s", diff)
	}
}

func TestCF547_AdoptTreePreservesAnnotationOverEnvironmentConfigInference(t *testing.T) {
	nativeCRDs, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}

	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "env-tree-envcfg"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Kind:    "XApp",
				Plural:  "xapps",
				Version: "v1alpha1",
				Scope:   "Namespaced",
			},
			Environment: map[string]blueprint.EnvironmentKey{
				"replicas": {
					Type:        "integer",
					Default:     "2",
					Description: "Deployment replica count",
				},
				"revisionLimit": {
					Type:        "integer",
					Description: "Optional revision history limit",
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "dep",
					Kind:     "Deployment",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"spec.replicas":                                             {From: "env.replicas"},
						"spec.revisionHistoryLimit":                                 {From: "env.revisionLimit"},
						"spec.selector.matchLabels[app]":                            {Value: "app"},
						"spec.template.metadata.labels[app]":                        {Value: "app"},
						"spec.template.spec.containers[0].name":                     {Value: "app"},
						"spec.template.spec.containers[0].image":                    {Value: "nginx:1.27"},
						"spec.template.spec.containers[0].resources.limits[memory]": {Value: "128Mi"},
					},
				},
			},
		},
	}

	outDir := filepath.Join(t.TempDir(), "edge-out")
	outputs, err := emit.Generate(bp, nativeCRDs, outDir)
	if err != nil {
		t.Fatalf("initial emit.Generate failed: %v", err)
	}
	cf547WriteOutputs(t, outputs)

	// Simulate an EnvironmentConfig on disk with null/string scalar values for integer-declared keys.
	envCfgPath := filepath.Join(outDir, "environmentconfigs", "default.yaml")
	envCfgBytes, err := os.ReadFile(envCfgPath)
	if err != nil {
		t.Fatalf("read generated EnvironmentConfig: %v", err)
	}
	modified := strings.ReplaceAll(string(envCfgBytes), "revisionLimit: 0", "revisionLimit: null")
	modified = strings.ReplaceAll(modified, "replicas: 2", `replicas: "2"`)
	if err := os.WriteFile(envCfgPath, []byte(modified), 0o644); err != nil {
		t.Fatalf("write modified EnvironmentConfig: %v", err)
	}

	adoptedBP, report, err := AdoptTree(outDir, Options{})
	if err != nil {
		t.Fatalf("AdoptTree failed: %v", err)
	}
	if report.HasTrueLoss() {
		t.Errorf("expected no true loss from AdoptTree, got drops: %+v", report.Drops)
	}

	for name, want := range bp.Spec.Environment {
		got, ok := adoptedBP.Spec.Environment[name]
		if !ok {
			t.Fatalf("missing environment key %q in adopted blueprint", name)
		}
		if got.Type != want.Type || got.Default != want.Default || got.Description != want.Description {
			t.Errorf("environment[%q] = %+v, want %+v", name, got, want)
		}
	}

	if _, err := emit.Generate(adoptedBP, nativeCRDs, filepath.Join(t.TempDir(), "edge-out2")); err != nil {
		t.Fatalf("round-trip emit.Generate failed: %v", err)
	}
}
