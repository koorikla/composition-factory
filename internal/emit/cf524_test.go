package emit

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/cache"
)

const cf524S3Provider = "ghcr.io/crossplane-contrib/provider-aws-s3:v2.7.0"

func cf524S3Blueprint(fields map[string]blueprint.Field) *blueprint.Blueprint {
	return &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "cf524-repro"},
		Spec: blueprint.Spec{
			Sources: []blueprint.Source{
				{Provider: cf524S3Provider},
			},
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Kind:    "XBucketSSE",
				Plural:  "xbucketsse",
				Version: "v1alpha1",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"providerName":  {Type: "string", Required: true},
					"optBucketName": {Type: "string", Required: false},
					"optKmsKey":     {Type: "string", Required: false},
					"optRegion":     {Type: "string", Required: false},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "bucket-sse",
					Kind:     "BucketServerSideEncryptionConfiguration",
					Provider: cf524S3Provider,
					Fields:   fields,
				},
			},
		},
	}
}

func TestCF524_SoloOptionalWireUnderOptionalParentObjectDoesNotWarn(t *testing.T) {
	cacheDir, err := filepath.Abs("../../tests/fixtures/cache")
	if err != nil {
		t.Fatalf("resolve cache dir: %v", err)
	}
	store := cache.New(cacheDir)

	bp := cf524S3Blueprint(map[string]blueprint.Field{
		"region":         {Value: "us-east-1"},
		"bucketRef.name": {From: "params.optBucketName"},
		"rule[0].applyServerSideEncryptionByDefault.sseAlgorithm":           {Value: "AES256"},
		"rule[0].applyServerSideEncryptionByDefault.kmsMasterKeyIdRef.name": {From: "params.optKmsKey"},
	})

	crds, err := cache.LoadSources(store, bp, "")
	if err != nil {
		t.Fatalf("LoadSources: %v", err)
	}

	compBytes, err := Composition(bp, crds)
	if err != nil {
		t.Fatalf("Composition: %v", err)
	}
	comp := string(compBytes)
	if !strings.Contains(comp, `{{- if or (hasKey $spec "optBucketName") }}`) || !strings.Contains(comp, "bucketRef:") {
		t.Fatalf("expected emitted Composition to guard bucketRef with optBucketName hasKey:\n%s", comp)
	}

	if warnings := CheckOptionalParamWires(bp, crds); len(warnings) != 0 {
		t.Fatalf("expected no warnings for solo optional wires under optional parent objects, got: %v", warnings)
	}

	// Control 1: adding a sibling under bucketRef activates the parent branch, so bucketRef.name must warn.
	bpWithSibling := cf524S3Blueprint(map[string]blueprint.Field{
		"region":              {Value: "us-east-1"},
		"bucketRef.name":      {From: "params.optBucketName"},
		"bucketRef.namespace": {Value: "default"},
		"rule[0].applyServerSideEncryptionByDefault.sseAlgorithm":           {Value: "AES256"},
		"rule[0].applyServerSideEncryptionByDefault.kmsMasterKeyIdRef.name": {From: "params.optKmsKey"},
	})
	warnings := CheckOptionalParamWires(bpWithSibling, crds)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "optBucketName") || !strings.Contains(warnings[0], "bucketRef.name") {
		t.Fatalf("expected exactly one warning for bucketRef.name when sibling bucketRef.namespace is set, got: %v", warnings)
	}

	// Control 2: required top-level field (region) fed by optional param still warns.
	bpReqField := cf524S3Blueprint(map[string]blueprint.Field{
		"region":         {From: "params.optRegion"},
		"bucketRef.name": {From: "params.optBucketName"},
	})
	warnings = CheckOptionalParamWires(bpReqField, crds)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "optRegion") || !strings.Contains(warnings[0], "region") {
		t.Fatalf("expected exactly one warning for top-level required field region, got: %v", warnings)
	}
}
