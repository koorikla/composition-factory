package emit

import (
	"bytes"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/schema"
)

func TestCF560_FileSystemTemplateFilesIncludeCompositeStatus(t *testing.T) {
	crds, err := schema.ParseCRDs([][]byte{[]byte(`
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata: {name: queues.sqs.aws.m.upbound.io}
spec:
  group: sqs.aws.m.upbound.io
  scope: Namespaced
  names: {kind: Queue, plural: queues, categories: [managed]}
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
              providerConfigRef:
                type: object
                required: [kind, name]
                properties:
                  kind: {type: string}
                  name: {type: string}
          status:
            properties:
              atProvider:
                properties:
                  arn: {type: string}
`)})
	if err != nil {
		t.Fatalf("ParseCRDs: %v", err)
	}

	b := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "cf560-fs-status"},
		Spec: blueprint.Spec{
			Emit:    &blueprint.Emit{TemplateSource: blueprint.TemplateSourceFileSystem},
			Sources: []blueprint.Source{{Provider: "xpkg.upbound.io/upbound/provider-aws-sqs:v1.0.0"}},
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Kind:    "XQueue",
				Plural:  "xqueues",
				Version: "v1alpha1",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"providerName": {Type: "string", Required: true},
				},
				Status: map[string]blueprint.Parameter{
					"endpoint": {Type: "string", From: "resources.primary-queue.status.atProvider.arn"},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "primary-queue",
					Kind:     "Queue",
					Provider: "xpkg.upbound.io/upbound/provider-aws-sqs:v1.0.0",
					Fields: map[string]blueprint.Field{
						"region": {Value: "eu-north-1"},
					},
				},
			},
		},
	}

	inline, err := inlineTemplateBody(b, crds)
	if err != nil {
		t.Fatalf("inlineTemplateBody failed: %v", err)
	}
	files, err := TemplateFiles(b, crds)
	if err != nil {
		t.Fatalf("TemplateFiles failed: %v", err)
	}

	var combined bytes.Buffer
	for _, f := range files {
		combined.Write(f.Body)
	}
	if !bytes.Equal(combined.Bytes(), inline) {
		t.Fatalf("concatenated TemplateFiles (%d bytes) != inlineTemplateBody (%d bytes):\ngot:\n%s\nwant:\n%s",
			combined.Len(), len(inline), combined.String(), string(inline))
	}

	rt, err := RuntimeDoc(b, crds)
	if err != nil {
		t.Fatalf("RuntimeDoc failed: %v", err)
	}
	if !strings.Contains(string(rt), "kind: XQueue") || !strings.Contains(string(rt), "endpoint:") {
		t.Fatalf("RuntimeDoc missing composite status template:\n%s", string(rt))
	}
}

func TestCF560_FileSystemGenerateAndEmptyOrUnwiredStatus(t *testing.T) {
	crds, err := schema.ParseCRDs([][]byte{[]byte(`
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata: {name: queues.sqs.aws.m.upbound.io}
spec:
  group: sqs.aws.m.upbound.io
  scope: Namespaced
  names: {kind: Queue, plural: queues, categories: [managed]}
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
              providerConfigRef:
                type: object
                required: [kind, name]
                properties:
                  kind: {type: string}
                  name: {type: string}
          status:
            properties:
              atProvider:
                properties:
                  arn: {type: string}
`)})
	if err != nil {
		t.Fatalf("ParseCRDs: %v", err)
	}

	makeBP := func(status map[string]blueprint.Parameter) *blueprint.Blueprint {
		return &blueprint.Blueprint{
			APIVersion: blueprint.APIVersion,
			Kind:       blueprint.Kind,
			Metadata:   blueprint.Metadata{Name: "cf560-fs-status"},
			Spec: blueprint.Spec{
				Emit:    &blueprint.Emit{TemplateSource: blueprint.TemplateSourceFileSystem},
				Sources: []blueprint.Source{{Provider: "xpkg.upbound.io/upbound/provider-aws-sqs:v1.0.0"}},
				XRD: blueprint.XRD{
					Group:   "platform.example.org",
					Kind:    "XQueue",
					Plural:  "xqueues",
					Version: "v1alpha1",
					Scope:   "Namespaced",
					Parameters: map[string]blueprint.Parameter{
						"providerName": {Type: "string", Required: true},
					},
					Status: status,
				},
				Resources: []blueprint.Resource{
					{
						Name:     "primary-queue",
						Kind:     "Queue",
						Provider: "xpkg.upbound.io/upbound/provider-aws-sqs:v1.0.0",
						Fields: map[string]blueprint.Field{
							"region": {Value: "eu-north-1"},
						},
					},
				},
			},
		}
	}

	t.Run("Generate includes 002-status.yaml in templates and runtime ConfigMap", func(t *testing.T) {
		bp := makeBP(map[string]blueprint.Parameter{
			"endpoint": {Type: "string", From: "resources.primary-queue.status.atProvider.arn"},
		})
		outs, err := Generate(bp, crds, "out")
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		var statusOut, rtOut []byte
		for _, o := range outs {
			switch o.Path {
			case "out/templates/xqueues.platform.example.org/002-status.yaml":
				statusOut = o.Body
			case "out/runtime/xqueues.platform.example.org.yaml":
				rtOut = o.Body
			}
		}
		if len(statusOut) == 0 {
			t.Fatal("missing out/templates/xqueues.platform.example.org/002-status.yaml")
		}
		if !strings.Contains(string(statusOut), "kind: XQueue") || !strings.Contains(string(statusOut), "endpoint:") {
			t.Fatalf("unexpected 002-status.yaml:\n%s", statusOut)
		}
		if !strings.Contains(string(rtOut), "002-status.yaml: |") {
			t.Fatalf("runtime ConfigMap missing 002-status.yaml:\n%s", rtOut)
		}
	})

	for name, status := range map[string]map[string]blueprint.Parameter{
		"empty status": nil,
		"unwired status": {
			"note": {Type: "string"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			bp := makeBP(status)
			inline, err := inlineTemplateBody(bp, crds)
			if err != nil {
				t.Fatalf("inlineTemplateBody: %v", err)
			}
			files, err := TemplateFiles(bp, crds)
			if err != nil {
				t.Fatalf("TemplateFiles: %v", err)
			}
			if len(files) != 2 {
				t.Fatalf("expected 2 template files (context + resource), got %d", len(files))
			}
			var combined bytes.Buffer
			for _, f := range files {
				combined.Write(f.Body)
			}
			if !bytes.Equal(combined.Bytes(), inline) {
				t.Fatalf("concatenated TemplateFiles != inlineTemplateBody:\ngot:\n%s\nwant:\n%s", combined.String(), string(inline))
			}
		})
	}
}
