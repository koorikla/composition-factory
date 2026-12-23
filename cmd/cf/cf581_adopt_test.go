package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/xpkg"
)

const cf581QueueCRDYAML = `
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: queues.sqs.aws.m.upbound.io
spec:
  group: sqs.aws.m.upbound.io
  scope: Namespaced
  names:
    kind: Queue
    plural: queues
    categories: [managed]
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
                  maxMessageSize: {type: number}
              providerConfigRef:
                type: object
                required: [name]
                properties:
                  kind: {type: string}
                  name: {type: string}
          status:
            properties:
              atProvider:
                properties:
                  arn: {type: string}
`

func TestCF581AdoptCLIEmptyCacheHydratesScalarType(t *testing.T) {
	goldenPath := filepath.Join("..", "..", "testdata", "xqueue-pipeline.composition.golden.yaml")
	cacheDir := t.TempDir()
	const sqsRef = "ghcr.io/crossplane-contrib/provider-aws-sqs:v2.7.0"

	fetchCalls := 0
	var out bytes.Buffer
	var errOut bytes.Buffer

	cmd := &AdoptCmd{
		Composition: goldenPath,
		CacheDir:    cacheDir,
		errOut:      &errOut,
		fetch: func(ref string) (*xpkg.Package, error) {
			fetchCalls++
			if ref != sqsRef {
				return nil, errors.New("unexpected provider ref: " + ref)
			}
			return &xpkg.Package{
				Ref:    ref,
				Digest: "sha256:cf581cli",
				Docs:   [][]byte{[]byte(cf581QueueCRDYAML)},
			}, nil
		},
	}

	code, err := cmd.run(&out)
	if err != nil {
		t.Fatalf("cmd.run failed: %v", err)
	}
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (XRD-less adopt still loses default/enum/description)", code)
	}
	if fetchCalls != 1 {
		t.Errorf("fetchCalls = %d, want 1", fetchCalls)
	}

	yamlOut := out.String()
	bp, err := blueprint.Parse([]byte(yamlOut))
	if err != nil {
		t.Fatalf("parse emitted blueprint YAML: %v\n%s", err, yamlOut)
	}
	if got := bp.Spec.XRD.Parameters["maxMessageSize"].Type; got != "number" {
		t.Errorf("maxMessageSize type = %q, want %q\n%s", got, "number", yamlOut)
	}
	if strings.Contains(errOut.String(), "type (rendered unquoted") {
		t.Errorf("unexpected type loss reported on stderr:\n%s", errOut.String())
	}
	// Ensure no .cf.lock file was created in the working directory by adopt.
	if _, err := os.Stat(".cf.lock"); err == nil {
		t.Errorf("cf adopt unexpectedly wrote .cf.lock in cwd")
	}
}
