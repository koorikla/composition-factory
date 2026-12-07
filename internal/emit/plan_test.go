package emit

import (
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/schema"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
)

func planTestCRDs(t *testing.T) []schema.CRD {
	t.Helper()
	doc := []byte(`
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata: {name: buckets.s3.aws.m.upbound.io}
spec:
  group: s3.aws.m.upbound.io
  scope: Namespaced
  names: {kind: TestBucket, plural: testbuckets, categories: [managed]}
  versions:
  - name: v1beta1
    served: true
    storage: true
    schema:
      openAPIV3Schema:
        properties:
          spec:
            properties:
              forProvider:
                required: [region]
                properties:
                  region: {type: string}
                  bucketRef:
                    type: object
                    required: [name]
                    properties:
                      name: {type: string}
                      namespace: {type: string}
                  nestedReq:
                    type: object
                    properties:
                      other: {type: string}
                      innerReq:
                        type: object
                        required: [leaf]
                        properties:
                          leaf: {type: string}
                      innerOpt:
                        type: object
                        required: [leaf]
                        properties:
                          leaf: {type: string}
                    required: [innerReq]
                  env:
                    type: array
                    items:
                      type: object
                      required: [name]
                      properties:
                        name: {type: string}
                        value: {type: string}
                  optMapParent:
                    type: object
                    required: [labels]
                    properties:
                      other: {type: string}
                      labels:
                        type: object
                        additionalProperties: {type: string}
`)
	crds, err := schema.ParseCRDs([][]byte{doc})
	if err != nil {
		t.Fatalf("ParseCRDs: %v", err)
	}
	native, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}
	return append(crds, native...)
}

func planTestBlueprint(res blueprint.Resource) *blueprint.Blueprint {
	return &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "plan-test"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Kind:    "XTest",
				Plural:  "xtests",
				Version: "v1alpha1",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"providerName": {Type: "string", Required: true},
					"reqParam":     {Type: "string", Required: true},
					"optA":         {Type: "string", Required: false},
					"optB":         {Type: "string", Required: false},
				},
			},
			Resources: []blueprint.Resource{res},
		},
	}
}

func TestCheckOptionalParamWires_EffectiveRequiredness(t *testing.T) {
	crds := planTestCRDs(t)

	tests := []struct {
		name         string
		resource     blueprint.Resource
		wantWarnings int
		wantSubstr   string
	}{
		{
			name: "top-level required field fed by optional param warns",
			resource: blueprint.Resource{
				Name: "res",
				Kind: "TestBucket",
				Fields: map[string]blueprint.Field{
					"region": {From: "params.optA"},
				},
			},
			wantWarnings: 1,
			wantSubstr:   `"region"`,
		},
		{
			name: "top-level required field fed by required param does not warn",
			resource: blueprint.Resource{
				Name: "res",
				Kind: "TestBucket",
				Fields: map[string]blueprint.Field{
					"region": {From: "params.reqParam"},
				},
			},
			wantWarnings: 0,
		},
		{
			name: "solo optional wire under optional object does not warn",
			resource: blueprint.Resource{
				Name: "res",
				Kind: "TestBucket",
				Fields: map[string]blueprint.Field{
					"region":         {Value: "us-east-1"},
					"bucketRef.name": {From: "params.optA"},
				},
			},
			wantWarnings: 0,
		},
		{
			name: "optional wire with unconditional sibling under optional object warns",
			resource: blueprint.Resource{
				Name: "res",
				Kind: "TestBucket",
				Fields: map[string]blueprint.Field{
					"region":              {Value: "us-east-1"},
					"bucketRef.name":      {From: "params.optA"},
					"bucketRef.namespace": {Value: "default"},
				},
			},
			wantWarnings: 1,
			wantSubstr:   `"bucketRef.name"`,
		},
		{
			name: "optional wire with optional sibling under optional object warns",
			resource: blueprint.Resource{
				Name: "res",
				Kind: "TestBucket",
				Fields: map[string]blueprint.Field{
					"region":              {Value: "us-east-1"},
					"bucketRef.name":      {From: "params.optA"},
					"bucketRef.namespace": {From: "params.optB"},
				},
			},
			wantWarnings: 1,
			wantSubstr:   `"bucketRef.name"`,
		},
		{
			name: "solo optional wire under required child of inactive optional parent does not warn",
			resource: blueprint.Resource{
				Name: "res",
				Kind: "TestBucket",
				Fields: map[string]blueprint.Field{
					"region":                  {Value: "us-east-1"},
					"nestedReq.innerReq.leaf": {From: "params.optA"},
				},
			},
			wantWarnings: 0,
		},
		{
			name: "solo optional wire under required child of active optional parent warns",
			resource: blueprint.Resource{
				Name: "res",
				Kind: "TestBucket",
				Fields: map[string]blueprint.Field{
					"region":                  {Value: "us-east-1"},
					"nestedReq.other":         {Value: "present"},
					"nestedReq.innerReq.leaf": {From: "params.optA"},
				},
			},
			wantWarnings: 1,
			wantSubstr:   `"nestedReq.innerReq.leaf"`,
		},
		{
			name: "solo optional wire under optional child of active optional parent does not warn",
			resource: blueprint.Resource{
				Name: "res",
				Kind: "TestBucket",
				Fields: map[string]blueprint.Field{
					"region":                  {Value: "us-east-1"},
					"nestedReq.other":         {Value: "present"},
					"nestedReq.innerOpt.leaf": {From: "params.optA"},
				},
			},
			wantWarnings: 0,
		},
		{
			name: "solo optional wire in optional array element does not warn even with sibling element",
			resource: blueprint.Resource{
				Name: "res",
				Kind: "TestBucket",
				Fields: map[string]blueprint.Field{
					"region":      {Value: "us-east-1"},
					"env[0].name": {From: "params.optA"},
					"env[1].name": {Value: "LOG_LEVEL"},
				},
			},
			wantWarnings: 0,
		},
		{
			name: "optional wire in array element with sibling field in same element warns",
			resource: blueprint.Resource{
				Name: "res",
				Kind: "TestBucket",
				Fields: map[string]blueprint.Field{
					"region":       {Value: "us-east-1"},
					"env[0].name":  {From: "params.optA"},
					"env[0].value": {Value: "info"},
				},
			},
			wantWarnings: 1,
			wantSubstr:   `"env[0].name"`,
		},
		{
			name: "map key containing dots under inactive optional parent does not warn",
			resource: blueprint.Resource{
				Name: "res",
				Kind: "TestBucket",
				Fields: map[string]blueprint.Field{
					"region": {Value: "us-east-1"},
					"optMapParent.labels[app.kubernetes.io/name]": {From: "params.optA"},
				},
			},
			wantWarnings: 0,
		},
		{
			name: "map key under active optional parent with required map warns when solo",
			resource: blueprint.Resource{
				Name: "res",
				Kind: "TestBucket",
				Fields: map[string]blueprint.Field{
					"region":             {Value: "us-east-1"},
					"optMapParent.other": {Value: "present"},
					"optMapParent.labels[app.kubernetes.io/name]": {From: "params.optA"},
				},
			},
			wantWarnings: 1,
			wantSubstr:   `"optMapParent.labels[app.kubernetes.io/name]"`,
		},
		{
			name: "map key under active optional parent does not warn when unconditional sibling map entry exists",
			resource: blueprint.Resource{
				Name: "res",
				Kind: "TestBucket",
				Fields: map[string]blueprint.Field{
					"region":             {Value: "us-east-1"},
					"optMapParent.other": {Value: "present"},
					"optMapParent.labels[app.kubernetes.io/name]": {From: "params.optA"},
					"optMapParent.labels[app.kubernetes.io/part]": {Value: "core"},
				},
			},
			wantWarnings: 0,
		},
		{
			name: "native Deployment solo container name under inactive template.spec does not warn",
			resource: blueprint.Resource{
				Name:     "app",
				Kind:     "Deployment",
				Provider: blueprint.NativeProvider,
				Fields: map[string]blueprint.Field{
					"spec.selector.matchLabels[app]":        {Value: "web"},
					"spec.template.metadata.labels[app]":    {Value: "web"},
					"spec.template.spec.containers[0].name": {From: "params.optA"},
				},
			},
			wantWarnings: 0,
		},
		{
			name: "native Deployment container name with active restartPolicy and no other container warns",
			resource: blueprint.Resource{
				Name:     "app",
				Kind:     "Deployment",
				Provider: blueprint.NativeProvider,
				Fields: map[string]blueprint.Field{
					"spec.selector.matchLabels[app]":        {Value: "web"},
					"spec.template.metadata.labels[app]":    {Value: "web"},
					"spec.template.spec.restartPolicy":      {Value: "Always"},
					"spec.template.spec.containers[0].name": {From: "params.optA"},
				},
			},
			wantWarnings: 1,
			wantSubstr:   `"spec.template.spec.containers[0].name"`,
		},
		{
			name: "native Deployment solo container name with active restartPolicy and unconditional second container does not warn",
			resource: blueprint.Resource{
				Name:     "app",
				Kind:     "Deployment",
				Provider: blueprint.NativeProvider,
				Fields: map[string]blueprint.Field{
					"spec.selector.matchLabels[app]":        {Value: "web"},
					"spec.template.metadata.labels[app]":    {Value: "web"},
					"spec.template.spec.restartPolicy":      {Value: "Always"},
					"spec.template.spec.containers[0].name": {From: "params.optA"},
					"spec.template.spec.containers[1].name": {Value: "sidecar"},
				},
			},
			wantWarnings: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bp := planTestBlueprint(tc.resource)
			got := CheckOptionalParamWires(bp, crds)
			if len(got) != tc.wantWarnings {
				t.Fatalf("CheckOptionalParamWires() got %d warnings %v, want %d", len(got), got, tc.wantWarnings)
			}
			if tc.wantSubstr != "" && !strings.Contains(got[0], tc.wantSubstr) {
				t.Fatalf("warning %q does not contain %q", got[0], tc.wantSubstr)
			}
		})
	}
}
