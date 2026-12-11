package manifest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/schema"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
	"github.com/koorikla/compositionfactory/internal/testfixture"
)

func deploymentNodes(t *testing.T) []*schema.Node {
	t.Helper()
	return kindNodes(t, "Deployment")
}

func kindNodes(t *testing.T, kind string) []*schema.Node {
	t.Helper()
	kinds, err := k8s.Kinds()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range kinds {
		if c.Kind == kind {
			nodes, err := c.FieldTree()
			if err != nil {
				t.Fatal(err)
			}
			return nodes
		}
	}
	t.Fatalf("no %s", kind)
	return nil
}

func starter() map[string]blueprint.Field {
	return map[string]blueprint.Field{
		"spec.replicas":                                               {From: "params.replicas"},
		"spec.selector.matchLabels[app]":                              {Value: "web"},
		"spec.template.metadata.labels[app]":                          {Value: "web"},
		"spec.template.spec.containers[0].name":                       {Value: "web"},
		"spec.template.spec.containers[0].image":                      {Value: "nginx:1.27"},
		"spec.template.spec.containers[0].ports[0].containerPort":     {Value: "80"},
		"spec.template.spec.containers[0].resources.requests[cpu]":    {Value: "100m"},
		"spec.template.spec.containers[0].resources.requests[memory]": {Value: "128Mi"},
		"spec.template.spec.containers[0].env[1].name":                {Value: "B"},
		"spec.template.spec.containers[0].env[0].name":                {Value: "A"},
		"spec.template.spec.containers[0].env[0].value":               {From: "resources.queue.status.atProvider.url"},
		"spec.template.spec.containers[0].command":                    {Value: "sh,-c"},
		"metadata.annotations[app.kubernetes.io/part-of]":             {Value: "shop"},
	}
}

func TestRenderNestsFieldsInManifestShape(t *testing.T) {
	out, err := Render(deploymentNodes(t), starter())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"spec:\n", "  replicas: {from: params.replicas}\n", "    matchLabels:\n      app: web\n",
		"      containers:\n        - command: [sh, -c]\n", "          image: nginx:1.27\n",
		"          ports:\n            - containerPort: 80\n", "            requests:\n              cpu: 100m\n",
		"          env:\n            - name: A\n              value: {from: resources.queue.status.atProvider.url}\n            - name: B\n",
		"metadata:\n  annotations:\n    app.kubernetes.io/part-of: shop\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered manifest lacks %q:\n%s", want, out)
		}
	}
}

func TestParseRoundTripsRender(t *testing.T) {
	nodes := deploymentNodes(t)
	in := starter()
	out, err := Render(nodes, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(nodes, out)
	if err != nil {
		t.Fatalf("Parse: %v\n%s", err, out)
	}
	if len(got) != len(in) {
		t.Fatalf("round trip changed field count: got %d want %d\n%v", len(got), len(in), got)
	}
	for p, f := range in {
		if got[p] != f {
			t.Errorf("%s: got %+v want %+v", p, got[p], f)
		}
	}
}

func TestParseUnknownKeyReportsPathAndLine(t *testing.T) {
	_, err := Parse(deploymentNodes(t), "spec:\n  replicas: 2\n  template:\n    spec:\n      containers:\n        - imagee: x\n")
	var me *Error
	if !asError(err, &me) {
		t.Fatalf("want *Error, got %T %v", err, err)
	}
	if me.Path != "spec.template.spec.containers[0].imagee" || me.Line != 6 {
		t.Errorf("got path %q line %d, want containers[0].imagee at line 6", me.Path, me.Line)
	}
}

func TestParseScalarAtObjectIsAnError(t *testing.T) {
	_, err := Parse(deploymentNodes(t), "spec:\n  selector: '{app: web}'\n")
	var me *Error
	if !asError(err, &me) || me.Path != "spec.selector" || me.Line != 2 {
		t.Fatalf("want error at spec.selector line 2, got %v", err)
	}
	if !strings.Contains(me.Error(), "{raw:") {
		t.Errorf("message should point at the explicit raw form: %s", me.Error())
	}
}

func TestParseExplicitRawAtMapNode(t *testing.T) {
	got, err := Parse(deploymentNodes(t), "spec:\n  selector:\n    matchLabels: {raw: \"{app: web}\"}\n")
	if err != nil {
		t.Fatal(err)
	}
	if got["spec.selector.matchLabels"].Raw != "{app: web}" {
		t.Errorf("got %+v", got)
	}
}

func TestParseWrapperWithTwoKeysIsAnError(t *testing.T) {
	_, err := Parse(deploymentNodes(t), "spec:\n  replicas: {from: params.a, value: 2}\n")
	if err == nil {
		t.Fatal("want error for a two-key wrapper")
	}
}

func TestParseNullLeavesUnset(t *testing.T) {
	got, err := Parse(deploymentNodes(t), "spec:\n  replicas:\n  paused: false\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["spec.replicas"]; ok {
		t.Error("null scalar must not create a field")
	}
	if got["spec.paused"].Value != "false" {
		t.Errorf("got %+v", got)
	}
}

func TestRenderEmptyFieldsIsEmptyDocument(t *testing.T) {
	out, err := Render(deploymentNodes(t), nil)
	if err != nil || strings.TrimSpace(out) != "{}" {
		t.Fatalf("got %q err %v", out, err)
	}
}

func asError(err error, target **Error) bool {
	e, ok := err.(*Error)
	if ok {
		*target = e
	}
	return ok
}

// roundTrip renders fields and parses the text back, failing on any loss.
func roundTrip(t *testing.T, nodes []*schema.Node, in map[string]blueprint.Field) string {
	t.Helper()
	out, err := Render(nodes, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(nodes, out)
	if err != nil {
		t.Fatalf("Parse: %v\n%s", err, out)
	}
	if len(got) != len(in) {
		t.Fatalf("round trip changed field count: got %d want %d\n%s\n%v", len(got), len(in), out, got)
	}
	for p, f := range in {
		if got[p] != f {
			t.Errorf("%s: got %+v want %+v\n%s", p, got[p], f, out)
		}
	}
	return out
}

// A map entry or object member whose key happens to be a wrapper key must
// not read back as a wrapper for its parent: Render writes the literal as
// {value: x} so Parse sees an entry.
func TestRenderSingleWrapperKeyedEntryStaysAnEntry(t *testing.T) {
	nodes := deploymentNodes(t)
	out := roundTrip(t, nodes, map[string]blueprint.Field{
		"metadata.annotations[from]":                    {Value: "x"},
		"spec.template.spec.containers[0].env[0].value": {Value: "only"},
	})
	for _, want := range []string{"    from: {value: x}\n", "            - value: {value: only}\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered manifest lacks %q:\n%s", want, out)
		}
	}
}

// When EVERY entry of a mapping is named like a wrapper key, each scalar is
// wrapped too: {from: x, value: y} is otherwise refused by Parse as a
// two-key wrapper.
func TestRenderAllWrapperKeyedEntriesStayEntries(t *testing.T) {
	nodes := deploymentNodes(t)
	out := roundTrip(t, nodes, map[string]blueprint.Field{
		"metadata.annotations[from]":  {Value: "x"},
		"metadata.annotations[value]": {Value: "y"},
	})
	if !strings.Contains(out, "  annotations:\n    from: {value: x}\n    value: {value: y}\n") {
		t.Errorf("entries not wrapped:\n%s", out)
	}
}

// A literal at a branch position (a whole map, object or list) is written as
// an explicit wrapper, since a bare scalar there is refused by Parse.
func TestRenderLiteralAtBranchIsAnExplicitWrapper(t *testing.T) {
	nodes := deploymentNodes(t)
	out := roundTrip(t, nodes, map[string]blueprint.Field{
		"spec.selector.matchLabels":              {Value: "whole"},
		"spec.template.spec.containers[1].env":   {Raw: "[{name: A, value: '1'}]"},
		"spec.template.spec.containers[1].image": {Value: "second"},
	})
	if !strings.Contains(out, "    matchLabels: {value: whole}\n") {
		t.Errorf("whole-map literal not wrapped:\n%s", out)
	}
	if !strings.Contains(out, "        - {}\n        - env: {raw:") {
		t.Errorf("gap element and raw list not rendered as expected:\n%s", out)
	}
}

// A numeric bracket under a map is a key, not an index (a ConfigMap's
// data[0] is the key "0"); keys that would read as another YAML type are
// quoted.
func TestNumericMapKeyIsAKeyNotAnIndex(t *testing.T) {
	nodes := deploymentNodes(t)
	out := roundTrip(t, nodes, map[string]blueprint.Field{
		"metadata.labels[0]":    {Value: "zero"},
		"metadata.labels[true]": {Value: "t"},
	})
	if !strings.Contains(out, "  labels:\n    \"0\": zero\n    \"true\": t\n") {
		t.Errorf("map keys not rendered as quoted strings:\n%s", out)
	}
}

// An integer literal at an IntOrString position reads unquoted, the way
// the emitter writes it; a name there stays a plain string.
func TestRenderIntOrStringIntegerIsUnquoted(t *testing.T) {
	nodes := kindNodes(t, "Service")
	out := roundTrip(t, nodes, map[string]blueprint.Field{
		"spec.ports[0].port":       {Value: "80"},
		"spec.ports[0].targetPort": {Value: "8080"},
		"spec.ports[1].port":       {Value: "443"},
		"spec.ports[1].targetPort": {Value: "https"},
	})
	if !strings.Contains(out, "      targetPort: 8080\n") || !strings.Contains(out, "      targetPort: https\n") {
		t.Errorf("unexpected targetPort rendering:\n%s", out)
	}
}

func TestRenderTypedScalarsAndLookalikeStrings(t *testing.T) {
	nodes := deploymentNodes(t)
	out := roundTrip(t, nodes, map[string]blueprint.Field{
		"spec.paused":                                      {Value: "true"},
		"spec.template.spec.containers[0].name":            {Value: "80"},
		"spec.template.spec.containers[0].image":           {Value: "true"},
		"spec.template.spec.containers[0].imagePullPolicy": {Value: ""},
	})
	for _, want := range []string{"  paused: true\n", "          name: \"80\"\n", "        - image: \"true\"\n", "          imagePullPolicy: \"\"\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered manifest lacks %q:\n%s", want, out)
		}
	}
}

func TestRenderNumberTypedFieldOmitsFloatTagOnWholeNumbers(t *testing.T) {
	nodes := []*schema.Node{
		{Name: "allocatedStorage", Type: "number"},
		{Name: "port", Type: "number"},
		{Name: "backupRetentionPeriod", Type: "number"},
		{Name: "weight", Type: "number"},
		{Name: "wholeDecimal", Type: "number"},
		{Name: "scientific", Type: "number"},
		{Name: "delta", Type: "number"},
		{Name: "zero", Type: "number"},
		{Name: "signedPlus", Type: "number"},
		{Name: "negZero", Type: "number"},
		{Name: "trailingDot", Type: "number"},
		{Name: "leadingDot", Type: "number"},
		{Name: "uint64Max", Type: "number"},
		{Name: "leadingZeroEight", Type: "number"},
		{Name: "underscored", Type: "number"},
		{Name: "beyondUint64", Type: "number"},
	}
	out := roundTrip(t, nodes, map[string]blueprint.Field{
		"allocatedStorage":      {Value: "20"},
		"port":                  {Value: "5432"},
		"backupRetentionPeriod": {Value: "7"},
		"weight":                {Value: "20.5"},
		"wholeDecimal":          {Value: "20.0"},
		"scientific":            {Value: "1e5"},
		"delta":                 {Value: "-3"},
		"zero":                  {Value: "0"},
		"signedPlus":            {Value: "+20"},
		"negZero":               {Value: "-0"},
		"trailingDot":           {Value: "20."},
		"leadingDot":            {Value: ".5"},
		"uint64Max":             {Value: "18446744073709551615"},
		"leadingZeroEight":      {Value: "08"},
		"underscored":           {Value: "1_000"},
		"beyondUint64":          {Value: "99999999999999999999"},
	})
	if strings.Contains(out, "!!") {
		t.Fatalf("rendered manifest must not contain explicit YAML tags:\n%s", out)
	}
	for _, want := range []string{
		"allocatedStorage: 20\n",
		"backupRetentionPeriod: 7\n",
		"beyondUint64: 99999999999999999999\n",
		"delta: -3\n",
		"leadingDot: .5\n",
		"leadingZeroEight: 08\n",
		"negZero: -0\n",
		"port: 5432\n",
		"scientific: 1e5\n",
		"signedPlus: +20\n",
		"trailingDot: 20.\n",
		"uint64Max: 18446744073709551615\n",
		"underscored: 1_000\n",
		"weight: 20.5\n",
		"wholeDecimal: 20.0\n",
		"zero: 0\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered manifest lacks %q:\n%s", want, out)
		}
	}
}

func TestRenderRefusesAWholeValueBesideItsMembers(t *testing.T) {
	_, err := Render(deploymentNodes(t), map[string]blueprint.Field{
		"spec.selector":                  {Raw: "{matchLabels: {app: web}}"},
		"spec.selector.matchLabels[app]": {Value: "web"},
	})
	var me *Error
	if !asError(err, &me) || me.Path != "spec.selector.matchLabels[app]" {
		t.Fatalf("want a conflict error naming the member path, got %v", err)
	}
}

func TestParseDuplicateKeyIsAnError(t *testing.T) {
	for _, tc := range []struct {
		yaml, path string
		line       int
	}{
		{"spec:\n  replicas: 1\n  paused: true\n  replicas: 2\n", "spec.replicas", 4},
		{"spec:\n  template:\n    spec:\n      containers:\n        - name: a\n        - name: b\n          image: x\n          name: c\n", "spec.template.spec.containers[1].name", 8},
		{"metadata:\n  labels:\n    a: 1\n    b: 2\n    a: 3\n", "metadata.labels[a]", 5},
	} {
		_, err := Parse(deploymentNodes(t), tc.yaml)
		var me *Error
		if !asError(err, &me) || me.Path != tc.path || me.Line != tc.line || !strings.Contains(me.Msg, "duplicate") {
			t.Errorf("%q: want duplicate error at %s line %d, got %v", tc.yaml, tc.path, tc.line, err)
		}
	}
}

func TestParseScalarTypeMismatchReportsPathAndLine(t *testing.T) {
	for _, tc := range []struct {
		yaml, path string
		line       int
	}{
		{"spec:\n  replicas: two\n", "spec.replicas", 2},
		{"spec:\n  paused: yes\n", "spec.paused", 2},
		{"spec:\n  template:\n    spec:\n      containers:\n        - name: web\n          ports:\n            - containerPort: 80a\n", "spec.template.spec.containers[0].ports[0].containerPort", 7},
	} {
		_, err := Parse(deploymentNodes(t), tc.yaml)
		var me *Error
		if !asError(err, &me) || me.Path != tc.path || me.Line != tc.line {
			t.Errorf("%q: want error at %s line %d, got %v", tc.yaml, tc.path, tc.line, err)
		}
	}
	// A wrapper is not type-checked here: {value: two} at an integer leaf
	// is the CRD validation's call, the same as through the fields API.
	if _, err := Parse(deploymentNodes(t), "spec:\n  replicas: {value: two}\n"); err != nil {
		t.Errorf("wrapper must pass Parse untyped, got %v", err)
	}
}

func TestParseUnknownKeySuggestsTheClosestSibling(t *testing.T) {
	_, err := Parse(deploymentNodes(t), "spec:\n  replicaz: 3\n")
	if err == nil || !strings.HasSuffix(err.Error(), `spec.replicaz: unknown field; did you mean "replicas"?`) {
		t.Fatalf("want a sibling hint, got %v", err)
	}
}

func TestParseWrapperWithNullIsAnError(t *testing.T) {
	_, err := Parse(deploymentNodes(t), "spec:\n  replicas: {from: }\n")
	var me *Error
	if !asError(err, &me) || me.Path != "spec.replicas" || me.Line != 2 {
		t.Fatalf("want error at spec.replicas line 2, got %v", err)
	}
}

// yaml.v3's own message already names the line; Error() must not name it a
// second time ("line 2: line 2: ...").
func TestParseSyntaxErrorCarriesLineExactlyOnce(t *testing.T) {
	_, err := Parse(deploymentNodes(t), "spec:\n  replicas: 1\n bad: [\n")
	var me *Error
	if !asError(err, &me) || me.Line == 0 {
		t.Fatalf("want a syntax error with a line, got %v", err)
	}
	msg := me.Error()
	prefix := fmt.Sprintf("line %d: ", me.Line)
	if !strings.HasPrefix(msg, prefix) || strings.Contains(msg[len(prefix):], prefix) {
		t.Errorf("message must carry %q exactly once: %q", prefix, msg)
	}
}

func TestParseWholeDocumentForms(t *testing.T) {
	nodes := deploymentNodes(t)
	for _, text := range []string{"", "{}\n", "# nothing yet\n", "---\n"} {
		got, err := Parse(nodes, text)
		if err != nil || len(got) != 0 {
			t.Errorf("%q: got %v err %v, want no fields", text, got, err)
		}
	}
	if _, err := Parse(nodes, "- a\n"); err == nil {
		t.Error("a top-level list must be refused")
	}
}

// A second document would be silently dropped by a single decode; it is
// refused at the line of its --- marker instead.
func TestParseRefusesMultiDocumentInput(t *testing.T) {
	_, err := Parse(deploymentNodes(t), "spec:\n  replicas: 1\n---\nspec:\n  replicas: 2\n")
	var me *Error
	if !asError(err, &me) || me.Line != 3 || me.Path != "" || !strings.Contains(me.Msg, "one YAML document") {
		t.Fatalf("want a one-document error at line 3, got %v", err)
	}
}

func TestParseAnchorsAndAliasesResolve(t *testing.T) {
	got, err := Parse(deploymentNodes(t), "metadata:\n  labels:\n    a: &v x\n    b: *v\nspec:\n  replicas: &r 2\n  minReadySeconds: *r\n  template:\n    spec:\n      containers:\n        - &c {name: web}\n        - *c\n")
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{
		"metadata.labels[a]": "x", "metadata.labels[b]": "x",
		"spec.replicas": "2", "spec.minReadySeconds": "2",
		"spec.template.spec.containers[0].name": "web", "spec.template.spec.containers[1].name": "web",
	} {
		if got[p].Value != want {
			t.Errorf("%s: got %+v want %q", p, got[p], want)
		}
	}
}

func TestParseMergeKeyIsRefused(t *testing.T) {
	for _, text := range []string{"spec:\n  <<: {replicas: 1}\n", "metadata:\n  labels:\n    <<: {a: b}\n"} {
		_, err := Parse(deploymentNodes(t), text)
		var me *Error
		if !asError(err, &me) || me.Line != 2+strings.Count(text, "labels") || !strings.Contains(me.Msg, "merge keys") {
			t.Errorf("%q: want a merge-key error, got %v", text, err)
		}
	}
}

// A mapping that is shaped like a wrapper but malformed gets the wrapper
// message, not a generic one: a wrapper key with a list or object value, or
// several wrapper keys with scalar values.
func TestParseWrapperShapedMistakes(t *testing.T) {
	for _, tc := range []struct{ yaml, path string }{
		{"spec:\n  template:\n    spec:\n      containers:\n        - command: {value: [a, b]}\n", "spec.template.spec.containers[0].command"},
		{"spec:\n  replicas: {value: {x: 1}}\n", "spec.replicas"},
		{"spec:\n  replicas: {from: a, value: b, raw: c}\n", "spec.replicas"},
	} {
		_, err := Parse(deploymentNodes(t), tc.yaml)
		var me *Error
		if !asError(err, &me) || me.Path != tc.path || !strings.Contains(me.Msg, "with a scalar value") {
			t.Errorf("%q: want the wrapper message at %s, got %v", tc.yaml, tc.path, err)
		}
	}
}

// An unknown top-level envelope key points at what the generator owns
// instead of hunting for a sibling.
func TestParseEnvelopeKeysGetADedicatedHint(t *testing.T) {
	_, err := Parse(deploymentNodes(t), "apiVersion: apps/v1\nkind: Deployment\nspec: {}\n")
	var me *Error
	if !asError(err, &me) || me.Path != "apiVersion" || me.Line != 1 || !strings.Contains(me.Msg, "omit apiVersion and kind") {
		t.Fatalf("native: got %v", err)
	}
	queue := testfixture.QueueCRDs(t)[0]
	nodes, ferr := queue.FieldTree()
	if ferr != nil {
		t.Fatal(ferr)
	}
	_, err = Parse(nodes, "spec:\n  forProvider:\n    region: eu-west-1\n")
	if !asError(err, &me) || me.Path != "spec" || me.Line != 1 || !strings.Contains(me.Msg, "paste only the spec.forProvider body") {
		t.Fatalf("managed: got %v", err)
	}
	// A plain unknown key on a managed kind still gets the sibling hint.
	_, err = Parse(nodes, "regionn: x\n")
	if !asError(err, &me) || !strings.HasSuffix(me.Error(), `unknown field; did you mean "region"?`) {
		t.Fatalf("managed sibling hint: got %v", err)
	}

	// A crds:-sourced kind is object-rooted like a native one but its tree
	// usually has only spec (and status): the caller says so explicitly, and
	// the tree's shape must not turn that into the forProvider hint.
	crdsSourced := []*schema.Node{
		{Name: "spec", Type: "object", Children: []*schema.Node{{Name: "size", Type: "integer"}}},
		{Name: "status", Type: "object", Children: []*schema.Node{{Name: "ready", Type: "boolean"}}},
	}
	rooted := Options{ObjectRooted: true}
	_, err = ParseWith(crdsSourced, "apiVersion: example.org/v1\nspec: {size: 1}\n", rooted)
	if !asError(err, &me) || me.Path != "apiVersion" || !strings.Contains(me.Msg, "omit apiVersion and kind") {
		t.Fatalf("crds-sourced apiVersion: got %v", err)
	}
	_, err = ParseWith(crdsSourced, "metadata: {}\nspec: {size: 1}\n", rooted)
	if !asError(err, &me) || me.Path != "metadata" || strings.Contains(me.Msg, "forProvider") {
		t.Fatalf("crds-sourced metadata must not get the managed hint: got %v", err)
	}
	// And a managed tree stays managed when the caller says so, whatever it holds.
	_, err = ParseWith(nodes, "spec:\n  forProvider: {}\n", Options{ObjectRooted: false})
	if !asError(err, &me) || me.Path != "spec" || !strings.Contains(me.Msg, "paste only the spec.forProvider body") {
		t.Fatalf("explicit managed: got %v", err)
	}
}

// An all-wrapper-key mapping wraps a list-valued member too: Parse treats
// {value: [a, b]} as a malformed wrapper, so Render writes {value: "a,b"}.
func TestRenderAllWrapperKeyedArrayMemberStaysAnEntry(t *testing.T) {
	nodes := []*schema.Node{{Name: "x", Type: "object", Children: []*schema.Node{{Name: "value", Type: "array"}}}}
	out := roundTrip(t, nodes, map[string]blueprint.Field{"x.value": {Value: "a,b"}})
	if !strings.Contains(out, "x:\n  value: {value: ") {
		t.Errorf("array member not wrapped:\n%s", out)
	}
}
