// internal/emit/cf548_test.go
package emit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/cache"
)

func TestCF548_DefaultedOptionalXRDParamsDoNotWarn(t *testing.T) {
	cacheDir, err := filepath.Abs("../../tests/fixtures/cache")
	if err != nil {
		t.Fatalf("resolve cache dir: %v", err)
	}
	store := cache.New(cacheDir)

	// 1. Shipped s3-bucket starter declares region with default: eu-north-1 (required: false)
	s3Bytes, err := os.ReadFile("../../internal/examples/s3-bucket.cf.yaml")
	if err != nil {
		t.Fatalf("read s3-bucket.cf.yaml: %v", err)
	}
	s3BP, err := blueprint.Parse(s3Bytes)
	if err != nil {
		t.Fatalf("parse s3-bucket.cf.yaml: %v", err)
	}
	s3CRDs, err := cache.LoadSources(store, s3BP, "")
	if err != nil {
		t.Fatalf("LoadSources: %v", err)
	}
	if warnings := CheckOptionalParamWires(s3BP, s3CRDs); len(warnings) != 0 {
		t.Fatalf("expected 0 warnings for defaulted optional params in s3-bucket.cf.yaml, got: %v", warnings)
	}

	// 2. Nested parameter tests
	crds := planTestCRDs(t)
	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "cf548-nested"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group: "platform.example.org", Kind: "XTest", Plural: "xtests", Version: "v1alpha1", Scope: "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"providerName": {Type: "string", Required: true},
					"reqObj": {
						Type:     "object",
						Required: true,
						Properties: map[string]blueprint.Parameter{
							"defaultedLeaf": {Type: "string", Required: false, Default: "us-east-1"},
						},
					},
					"optObj": {
						Type:     "object",
						Required: false,
						Properties: map[string]blueprint.Parameter{
							"defaultedLeaf": {Type: "string", Required: false, Default: "us-east-1"},
						},
					},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:   "res",
					Kind:   "TestBucket",
					Fields: map[string]blueprint.Field{"region": {From: "params.reqObj.defaultedLeaf"}},
				},
			},
		},
	}
	if warnings := CheckOptionalParamWires(bp, crds); len(warnings) != 0 {
		t.Fatalf("expected 0 warnings for defaulted leaf under required parent object, got: %v", warnings)
	}

	// Control: defaulted leaf under optional parent without default MUST still warn.
	bp.Spec.Resources[0].Fields["region"] = blueprint.Field{From: "params.optObj.defaultedLeaf"}
	warnings := CheckOptionalParamWires(bp, crds)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "optObj.defaultedLeaf") {
		t.Fatalf("expected 1 warning for defaulted leaf under optional parent object, got: %v", warnings)
	}
}

func TestCF548_CronJobAndDeepNesting(t *testing.T) {
	cacheDir, err := filepath.Abs("../../tests/fixtures/cache")
	if err != nil {
		t.Fatalf("resolve cache dir: %v", err)
	}
	store := cache.New(cacheDir)

	cronBytes, err := os.ReadFile("../../internal/examples/k8s-cronjob.cf.yaml")
	if err != nil {
		t.Fatalf("read k8s-cronjob.cf.yaml: %v", err)
	}
	cronBP, err := blueprint.Parse(cronBytes)
	if err != nil {
		t.Fatalf("parse k8s-cronjob.cf.yaml: %v", err)
	}
	cronCRDs, err := cache.LoadSources(store, cronBP, "")
	if err != nil {
		t.Fatalf("LoadSources: %v", err)
	}
	if warnings := CheckOptionalParamWires(cronBP, cronCRDs); len(warnings) != 0 {
		t.Fatalf("expected 0 warnings for defaulted optional params in k8s-cronjob.cf.yaml, got: %v", warnings)
	}

	crds := planTestCRDs(t)
	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "cf548-deep"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group: "platform.example.org", Kind: "XTest", Plural: "xtests", Version: "v1alpha1", Scope: "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"providerName": {Type: "string", Required: true},
					"a": {
						Type:     "object",
						Required: true,
						Properties: map[string]blueprint.Parameter{
							"reqMid": {
								Type:     "object",
								Required: true,
								Properties: map[string]blueprint.Parameter{
									"defaultedLeaf": {Type: "string", Required: false, Default: "us-east-1"},
								},
							},
							"optMid": {
								Type:     "object",
								Required: false,
								Properties: map[string]blueprint.Parameter{
									"defaultedLeaf": {Type: "string", Required: false, Default: "us-east-1"},
								},
							},
						},
					},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:   "res",
					Kind:   "TestBucket",
					Fields: map[string]blueprint.Field{"region": {From: "params.a.reqMid.defaultedLeaf"}},
				},
			},
		},
	}
	if warnings := CheckOptionalParamWires(bp, crds); len(warnings) != 0 {
		t.Fatalf("expected 0 warnings for defaulted leaf under required ancestor chain, got: %v", warnings)
	}

	bp.Spec.Resources[0].Fields["region"] = blueprint.Field{From: "params.a.optMid.defaultedLeaf"}
	warnings := CheckOptionalParamWires(bp, crds)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "a.optMid.defaultedLeaf") {
		t.Fatalf("expected 1 warning for defaulted leaf under optional middle ancestor, got: %v", warnings)
	}
}
