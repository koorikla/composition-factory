package emit

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/schema"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
)

// Composition renders the Composition for b, resolving each resource's kind
// against crds.
func Composition(b *blueprint.Blueprint, crds []schema.CRD) ([]byte, error) {
	fsDir := ""
	if b.TemplateSource() == blueprint.TemplateSourceFileSystem && b.Engine() == blueprint.EngineGoTemplating {
		fsDir = templatesDirPath(b)
	}
	return composition(b, crds, fsDir)
}

func composition(b *blueprint.Blueprint, crds []schema.CRD, fsDir string) ([]byte, error) {
	if err := b.Validate(); err != nil {
		return nil, err
	}
	warnings, err := ValidatePipelineInputs(b, crds)
	if err != nil {
		return nil, err
	}
	x := b.Spec.XRD
	wantNamespaced := x.Scope == "Namespaced"

	d := NewDoc()
	header(d, blueprintSource(b))
	for _, w := range warnings {
		d.Comment("WARNING: %s", w)
	}
	d.Line(0, "apiVersion: apiextensions.crossplane.io/v1")
	d.Line(0, "kind: Composition")
	d.Line(0, "metadata:")
	d.Line(1, "name: %s.%s", x.Plural, x.Group)
	hasEnvKeys := len(b.Spec.Environment) > 0
	hasEnvConfigs := len(b.Spec.EnvironmentConfigs) > 0
	if hasEnvKeys || hasEnvConfigs {
		d.Line(1, "annotations:")
		if hasEnvConfigs {
			configsJSON, err := json.Marshal(b.Spec.EnvironmentConfigs)
			if err != nil {
				return nil, err
			}
			d.Line(2, "%s: %s", blueprint.EnvironmentConfigsAnnotation, quoteYAML(string(configsJSON)))
		}
		if hasEnvKeys {
			envJSON, err := json.Marshal(b.Spec.Environment)
			if err != nil {
				return nil, err
			}
			d.Line(2, "%s: %s", blueprint.EnvironmentKeysAnnotation, quoteYAML(string(envJSON)))
		}
	}
	d.Line(0, "spec:")
	d.Line(1, "compositeTypeRef:")
	d.Line(2, "apiVersion: %s/%s", x.Group, x.Version)
	d.Line(2, "kind: %s", x.Kind)
	d.Line(1, "mode: Pipeline")
	d.Line(1, "pipeline:")

	// Blueprint-declared steps surround the built-in templating step:
	// before-steps here, after-steps at the bottom, declaration order
	// preserved within each side. A blueprint that declares no pipeline gets
	// the default auto-ready step (see effectivePipeline).
	beforeSteps, afterSteps := splitPipeline(effectivePipeline(b))
	for _, s := range beforeSteps {
		if err := writePipelineStep(d, s); err != nil {
			return nil, err
		}
	}

	if b.Engine() == blueprint.EngineKCL {
		d.Line(1, "- step: %s", blueprint.TemplatingStepName)
		d.Line(2, "functionRef:")
		d.Line(3, "name: %s", blueprint.KCLFunctionName)
		d.Line(2, "input:")
		d.Line(3, "apiVersion: krm.kcl.dev/v1alpha1")
		d.Line(3, "kind: KCLInput")
		d.Line(3, "spec:")
		d.Line(4, "source: |")
		kclBody, err := kclTemplateBody(b, crds)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(strings.TrimRight(kclBody, "\n"), "\n") {
			if line == "" {
				d.Line(0, "")
			} else {
				d.Line(5, "%s", line)
			}
		}
	} else if b.Engine() == blueprint.EnginePython {
		d.Line(1, "- step: %s", blueprint.TemplatingStepName)
		d.Line(2, "functionRef:")
		d.Line(3, "name: %s", blueprint.PythonFunctionName)
		d.Line(2, "input:")
		d.Line(3, "apiVersion: python.fn.crossplane.io/v1beta1")
		d.Line(3, "kind: Script")
		d.Line(3, "script: |")
		pyBody, err := pythonTemplateBody(b, crds)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(strings.TrimRight(pyBody, "\n"), "\n") {
			if line == "" {
				d.Line(0, "")
			} else {
				d.Line(4, "%s", line)
			}
		}
	} else {
		d.Line(1, "- step: %s", blueprint.TemplatingStepName)
		d.Line(2, "functionRef:")
		d.Line(3, "name: %s", blueprint.TemplatingFunctionName)
		d.Line(2, "input:")
		d.Line(3, "apiVersion: gotemplating.fn.crossplane.io/v1beta1")
		d.Line(3, "kind: GoTemplate")
		if fsDir != "" {
			d.Line(3, "source: FileSystem")
			// same missingkey discipline as inline — options is a sibling of the
			// source stanza either way
			d.Line(3, `options: ["missingkey=error"]`)
			d.Line(3, "fileSystem:")
			d.Line(4, "dirPath: %s", fsDir)
			// the template body still gates emission: every resource is
			// resolved and checked exactly as the inline form would be, the
			// bytes just ship in the templates/ folder instead
			if _, err := inlineTemplateBody(b, crds); err != nil {
				return nil, err
			}
		} else {
			d.Line(3, "source: Inline")
			// options is a SIBLING of inline, not nested inside it. The function's own
			// README shows it nested; that is a fatal runtime error. Without this
			// option, a missing field renders the literal string "<no value>" into a
			// live managed resource, and because that string is legal YAML the whole
			// validate -> render -> validate pipeline still exits 0.
			d.Line(3, `options: ["missingkey=error"]`)
			d.Line(3, "inline:")
			d.Line(4, "template: |")

			const ti = 5 // template body indent level

			if err := writeTemplateBody(d, ti, b, crds, wantNamespaced); err != nil {
				return nil, err
			}
		}
	}

	for _, s := range afterSteps {
		if err := writePipelineStep(d, s); err != nil {
			return nil, err
		}
	}
	return d.Bytes(), nil
}

// writeTemplateBody renders the whole go-template body — user-defined
// define blocks, the context preamble, one document per resource — into d
// at indent ti. Composition inlines it at the block-scalar column; the
// FileSystem export renders it at column zero and splits it into files
// whose "\n---\n" concatenation (exactly what the function's FileSystem
// source reassembles) is byte-identical to the inline body.
func writeTemplateBody(d *Doc, ti int, b *blueprint.Blueprint, crds []schema.CRD, wantNamespaced bool) error {
	writeTemplatePreamble(d, ti, b)
	for _, r := range b.Spec.Resources {
		if err := writeResourceTemplate(d, ti, r, b, crds, wantNamespaced); err != nil {
			return err
		}
	}
	if len(b.Spec.XRD.Status) > 0 {
		if err := writeCompositeStatusTemplate(d, ti, b, crds, wantNamespaced); err != nil {
			return err
		}
	}
	return nil
}

func writeTemplatePreamble(d *Doc, ti int, b *blueprint.Blueprint) {
	// User-defined templates head the template body as {{- define }} blocks,
	// in sorted name order (determinism). The lines come from
	// blueprint.TemplateBlockLines — the SAME assembly Validate parsed under
	// the real engine contract, so what was validated is what ships. Every
	// declared template is emitted whether or not anything calls it: a define
	// block renders nothing by itself, and pruning "unused" ones would make
	// emission depend on reference analysis it does not need.
	tmplNames := make([]string, 0, len(b.Spec.Templates))
	for n := range b.Spec.Templates {
		tmplNames = append(tmplNames, n)
	}
	sort.Strings(tmplNames)
	for _, n := range tmplNames {
		for _, line := range blueprint.TemplateBlockLines(n, b.Spec.Templates[n]) {
			d.Line(ti, "%s", line)
		}
	}

	d.Line(ti, "{{- $spec := .observed.composite.resource.spec -}}")
	d.Line(ti, "{{- $xr := .observed.composite.resource.metadata.name -}}")
	// The XR's whole metadata, for template context: namespace (where the
	// composed native objects land — a fact of the XR, never a parameter),
	// labels, annotations, uid. Always present on an observed composite.
	d.Line(ti, "{{- $xrMeta := .observed.composite.resource.metadata -}}")
	if len(b.Spec.Environment) > 0 {
		d.Line(ti, `{{- $env := index .context "apiextensions.crossplane.io/environment" | default dict -}}`)
	} else if len(b.Spec.Templates) > 0 || len(b.Spec.Conventions) > 0 {
		d.Line(ti, "{{- $env := dict -}}")
	}
}

// collectStatusGuards traverses fields and annotations to collect and deduplicate
// all status wire guards required by the resource. The returned slice is sorted deterministically.
func collectStatusGuards(fieldLists ...[]forProviderField) []string {
	return collectStatusGuardExprs(func(f forProviderField) string {
		return f.guard
	}, fieldLists...)
}

// collectStatusGuardExprs traverses fields and annotations to collect and deduplicate
// status wire guard expressions formatted by formatGuard, sorted deterministically.
func collectStatusGuardExprs(formatGuard func(forProviderField) string, fieldLists ...[]forProviderField) []string {
	var guards []string
	seen := make(map[string]bool)
	var walk func(flds []forProviderField)
	walk = func(flds []forProviderField) {
		for _, f := range flds {
			if f.structured.kind == rhsStatus && f.guard != "" {
				if g := formatGuard(f); g != "" && !seen[g] {
					seen[g] = true
					guards = append(guards, g)
				}
			}
			if f.isMap && len(f.entries) > 0 {
				walk(f.entries)
			}
		}
	}
	for _, flds := range fieldLists {
		walk(flds)
	}
	sort.Strings(guards)
	return guards
}

func writeResourceTemplate(d *Doc, ti int, r blueprint.Resource, b *blueprint.Blueprint, crds []schema.CRD, wantNamespaced bool) error {
	pres, err := planSingleResource(r, b, crds, wantNamespaced)
	if err != nil {
		return err
	}
	crd := pres.CRD
	apiVersion := pres.APIVersion
	annPlan := pres.AnnPlan
	metaPlan := pres.MetaPlan
	bodyPlan := pres.BodyPlan
	envPlan := pres.EnvPlan
	_ = envPlan

	// forEach wraps the resource's WHOLE document in a range over the
	// loop count, so every line below — separator, envelope,
	// providerConfigRef — repeats per iteration; fields render exactly
	// as they do outside a loop. The count is an integer XRD parameter
	// (params.<name>: blueprint.Validate pins the type to integer and
	// requires required-or-default, which is what makes the bare $spec
	// dereference below safe under missingkey=error: a required key is
	// present on any admitted XR, and a defaulted one is injected by the
	// API server's schema defaulting before the function runs) or another
	// resource's observed status integer (resources.<name>.status.<path>
	// — see the guarded form below). The (int ...) cast is load-bearing,
	// not defensive:
	// function-go-templating receives the observed composite over
	// protobuf, whose Struct type carries every number as a float64, and
	// sprig's until takes an int — text/template converts between
	// integer kinds but never float64 → int, so `until $spec.n` is a
	// render-time error. sprig's int (cast.ToInt) handles the float64.
	//
	// `range $i := ...` binds $i to the ELEMENT, not the index — but
	// until yields [0 1 ... n-1], so the element IS the iteration index.
	// when wraps the resource's WHOLE document — OUTSIDE the forEach
	// range, so a false condition skips every iteration (and the range's
	// own loop-bound dereference) in one test rather than testing an
	// invariant condition once per iteration. The dereference is bare
	// and unguarded on purpose: blueprint.Validate pins the parameter to
	// required-or-default (the same rule as the loop bound below), which
	// is what makes it safe under missingkey=error.
	conditional := r.When != ""
	if conditional {
		cond, err := whenCondition(r.When, b)
		if err != nil {
			return fmt.Errorf("resource %q: %w", r.Name, err)
		}
		d.Line(ti, "{{- if %s }}", cond)
	}
	statusGuards := collectStatusGuards(annPlan, metaPlan, bodyPlan)
	statusGuarded := len(statusGuards) > 0
	if statusGuarded {
		var statusCond string
		if len(statusGuards) == 1 {
			statusCond = statusGuards[0]
		} else {
			statusCond = "and (" + strings.Join(statusGuards, ") (") + ")"
		}
		d.Line(ti, "{{- if %s }}", statusCond)
	}
	looped := r.ForEach != ""
	loopGuarded := false
	if looped {
		if ref, perr := blueprint.ParseFrom(r.ForEach); perr == nil && ref.Resource != "" {
			guard, expr, err := forEachStatusBound(ref, r, b, crds, wantNamespaced)
			if err != nil {
				return err
			}
			d.Line(ti, "{{- if %s }}", guard)
			d.Line(ti, "{{- range $i := until (int %s) }}", expr)
			loopGuarded = true
		} else if envKey, ok := blueprint.EnvRef(r.ForEach); ok {
			if envDecl, ok := b.Spec.Environment[envKey]; ok && envDecl.Default != "" {
				d.Line(ti, "{{- range $i := until (int (%s)) }}", envDefaultExpr(envKey, envDecl))
			} else {
				d.Line(ti, "{{- if hasKey $env %q }}", envKey)
				d.Line(ti, "{{- range $i := until (int $env.%s) }}", envKey)
				loopGuarded = true
			}
		} else {
			d.Line(ti, "{{- range $i := until (int $spec.%s) }}", strings.TrimPrefix(r.ForEach, "params."))
		}
	}
	d.Line(ti, "---")
	d.Line(ti, "apiVersion: %s", apiVersion)
	d.Line(ti, "kind: %s", crd.Kind)

	d.Line(ti, "metadata:")
	if crd.Native {
		var metaName *forProviderField
		for i := range metaPlan {
			if metaPlan[i].path == "metadata.name" || metaPlan[i].path == "name" {
				metaName = &metaPlan[i]
				break
			}
		}
		if metaName != nil {
			if metaName.guard != "" {
				d.Line(ti, "  {{- if %s }}", metaName.guard)
			}
			if looped {
				d.Line(ti, "  name: %s", goLoopedMetaName(metaName))
			} else {
				d.Line(ti, "  name: %s", metaName.rhs)
			}
			if metaName.guard != "" {
				d.Line(ti, "  {{- else }}")
				if looped {
					d.Line(ti, `  name: {{ printf "%%s-%s-%%d" $xr $i }}`, r.Name)
				} else {
					d.Line(ti, "  name: {{ $xr }}-%s", r.Name)
				}
				d.Line(ti, "  {{- end }}")
			}
		} else {
			if looped {
				d.Line(ti, `  name: {{ printf "%%s-%s-%%d" $xr $i }}`, r.Name)
			} else {
				d.Line(ti, "  name: {{ $xr }}-%s", r.Name)
			}
		}
	}
	d.Line(ti, "  annotations:")
	if looped {
		// Indexed, per the §8 rule: the composition-resource-name
		// annotation is how Crossplane keys composed resources, so a
		// constant name inside a range collapses every iteration into
		// ONE resource — silently, since the collapsed document is
		// legal. r.Name is a validated DNS label (resourceNameRE), so
		// interpolating it bare inside the printf format is safe.
		d.Line(ti, `    {{ setResourceNameAnnotation (printf "%s-%%d" $i) }}`, r.Name)
	} else {
		d.Line(ti, "    {{ setResourceNameAnnotation %q }}", r.Name)
	}
	// Blueprint-authored annotations follow the function-set line, sorted
	// by key. The setResourceNameAnnotation line above is unconditional,
	// so this block can never render empty however many entries are
	// guarded — no writeMapField-style {} fallback is needed here.
	writeAnnotations(d, ti, annPlan)

	if crd.Native {
		otherMeta := otherNativeMetadata(metaPlan)
		if len(otherMeta) > 0 {
			if err := writeNativeFields(d, ti+1, r.Name, otherMeta); err != nil {
				return err
			}
		}
		// template: fields are refused on native resources (v1 ruling, see
		// blueprint.Validate): templateCallRHS re-indents its output to the
		// fixed forProvider column (templateFieldNindent), which a native
		// leaf at an arbitrary nesting depth breaks. Enforced here too
		// because Composition is exported.
		for _, fld := range bodyPlan {
			if f, ok := r.Fields[fld.path]; ok && f.Template != "" {
				return fmt.Errorf("resource %q field %q: template: fields are not supported on "+
					"native Kubernetes kind %q in v1 -- the template call's output re-indents to the "+
					"fixed forProvider column, which a native field at an arbitrary nesting depth "+
					"breaks (see blueprint.Validate)", r.Name, fld.path, r.Kind)
			}
		}
		if err := writeNativeFields(d, ti, r.Name, bodyPlan); err != nil {
			return err
		}
	} else {
		d.Line(ti, "spec:")
		// M1 assumes a forProvider-shaped spec envelope for MANAGED
		// resources, and this is the one place that assumption is written
		// down as code (native kinds branch off above, before any envelope
		// exists to assume).
		//
		// Global Constraint 8 says never hard-code the managed-resource spec
		// envelope: compute `envelope = spec.properties - {forProvider,
		// initProvider}` and render what remains from its own schema. That is
		// deliberately DEFERRED TO M2. internal/schema already computes it
		// (CRD.Envelope), but rendering an arbitrary envelope subtree means
		// deciding, per node, what a blueprint may set and what the generator
		// must supply, which is a design problem M1 does not need to solve to
		// generate a single upjet managed resource.
		//
		// What M1 does instead is refuse to guess. checkFieldPaths above
		// errors when the resolved CRD has no forProvider at all (a real
		// case: provider-kubernetes' ObservedObjectCollection), rather than
		// emitting a `forProvider: {}` this resource has no such field for
		// and letting the API server prune the lot. The only other envelope
		// key emitted below, providerConfigRef, is likewise hard-coded to the
		// v2 namespaced shape -- which is why blueprint.Validate refuses
		// scope: Cluster outright rather than letting a cluster-scoped
		// blueprint through this function.
		if err := writeForProviderTree(d, ti, ti+2, r.Name, bodyPlan); err != nil {
			return err
		}
		// The rest of the spec envelope: blueprint-authored entries merged
		// with the computed providerConfigRef (namespaced only — the v2
		// namespaced envelope requires both kind and name there; the
		// cluster-scoped variant instead takes {name, policy}). deletionPolicy
		// is never emitted for a namespaced MR: it is absent from that
		// envelope (0 of 102 EC2 m-variants surveyed carry it), and
		// checkEnvelopePaths rejects a blueprint that asks for it. An
		// envelope-free resource renders byte-identically to before this
		// grammar existed: just the providerConfigRef block.
		writeEnvelope(d, ti, envPlan, wantNamespaced)
	}
	if looped {
		d.Line(ti, "{{- end }}")
		if loopGuarded {
			// The observed-bound guard closes AFTER the range and before
			// any when: condition-outside-guard-outside-range, mirroring
			// the opening order above.
			d.Line(ti, "{{- end }}")
		}
	}
	if statusGuarded {
		d.Line(ti, "{{- end }}")
	}
	if conditional {
		d.Line(ti, "{{- end }}")
	}
	return nil
}

// checkFieldPaths resolves every blueprint field path for r against the
// resolved kind's settable-field schema — spec.forProvider for a managed
// resource, the object's own vendored schema for a native kind — erroring on
// any path the schema does not define.
//
// This closes a silent-wrongness path of exactly the kind this project
// treats as its central defect class. A typo'd `visibiltyTimeout` used to be
// emitted verbatim: the Composition is valid YAML, `crossplane composition
// render` renders it happily (it does not schema-check composed resources),
// every gate exits 0 -- and then the API server silently PRUNES the unknown
// field on apply. The queue comes up with a default visibility timeout and
// nothing anywhere says why. Checking here, against the provider's own
// schema, is the only layer that can catch it: blueprint.Validate does not
// have the CRDs, and the API server does not report what it pruned.
//
// It is also what makes internal/schema/tree.go's Leaves a live code path
// rather than a tested-but-uncalled package.
//
// Branch paths are accepted, not just leaves. A leaf set alone would reject
// `redrivePolicy: {raw: ...}` -- setting a whole subtree with the raw escape
// hatch is legitimate -- so every dotted ancestor of every leaf is admitted
// too. What is rejected is a path that matches nothing in the schema at any
// depth, which is the typo case.
// arrayIdxRE matches a numeric array index in a field path. Every element
// of an array shares the [0] element's schema, so indices normalize to [0]
// for schema lookups; map-entry brackets (tags[team]) never match.
var arrayIdxRE = regexp.MustCompile(`\[\d+\]`)

func checkFieldPaths(r blueprint.Resource, crd schema.CRD) error {
	// FieldTree branches on what "the settable fields" means: the
	// spec.forProvider subtree for a managed resource, the object's own
	// (object-rooted) schema for a native kind — so a native blueprint path
	// like spec.template.spec.containers[0].image validates against the
	// vendored Kubernetes schema through the same known-set logic below.
	nodes, err := crd.FieldTree()
	if err != nil {
		return fmt.Errorf("resource %q (kind %q): %w", r.Name, r.Kind, err)
	}
	if len(nodes) == 0 {
		if crd.Native {
			// Unlike the forProvider case below this is never a legitimate
			// schema shape: every vendored native kind has settable fields,
			// so an empty tree means the vendored subset itself is broken.
			return fmt.Errorf("resource %q: native kind %q resolved to an empty vendored schema; "+
				"this is a defect in the vendored OpenAPI subset (internal/schema/k8s), not in the blueprint", r.Name, r.Kind)
		}
		// Not an internal error: provider-kubernetes' ObservedObjectCollection
		// genuinely has no forProvider. M1 cannot compose such a resource
		// (see the envelope comment in Composition), and saying so is far
		// better than emitting `spec: {forProvider: {}}` against a schema
		// with no such key, which the API server prunes without a word.
		return fmt.Errorf("resource %q: kind %q has no spec.forProvider properties in its CRD; "+
			"M1 can only compose forProvider-shaped managed resources "+
			"(computing the full spec envelope is M2 work)", r.Name, r.Kind)
	}
	where := crd.Kind + " spec.forProvider"
	if crd.Native {
		where = "the native " + crd.Kind + " schema"
	}

	leaves := schema.Leaves(nodes, "")
	known := make(map[string]bool, len(leaves)*2)
	suggestions := make([]string, 0, len(leaves)*2)
	seenSugg := make(map[string]bool)
	for _, l := range leaves {
		known[l.Path] = true
		if !seenSugg[l.Path] {
			seenSugg[l.Path] = true
			suggestions = append(suggestions, l.Path)
		}
		for _, ancestor := range ancestorPaths(l.Path) {
			known[ancestor] = true
			if !seenSugg[ancestor] {
				seenSugg[ancestor] = true
				suggestions = append(suggestions, ancestor)
			}
		}
	}

	paths := make([]string, 0, len(r.Fields))
	for p := range r.Fields {
		paths = append(paths, p)
	}
	sort.Strings(paths) // deterministic: the same blueprint names the same field first
	type unknownField struct {
		path     string
		basePath string
		target   string
		isMap    bool
	}
	var unknowns []unknownField
	for _, p := range paths {
		basePath, _, isMap := blueprint.ParseFieldPath(p)
		// The schema tree addresses array elements as [0] (every element
		// shares the element schema), so any numeric index normalizes to
		// [0] for the lookup: env[1].name checks against env[0].name, and
		// containers[1].resources.requests[cpu] checks against
		// containers[0].resources.requests.
		lookup := arrayIdxRE.ReplaceAllString(p, "[0]")
		normBase := arrayIdxRE.ReplaceAllString(basePath, "[0]")
		if known[lookup] || (isMap && known[normBase]) {
			continue
		}
		target := p
		if isMap {
			target = basePath
		}
		unknowns = append(unknowns, unknownField{
			path:     p,
			basePath: basePath,
			target:   target,
			isMap:    isMap,
		})
	}
	if len(unknowns) == 0 {
		return nil
	}
	if len(unknowns) == 1 {
		u := unknowns[0]
		if u.path == "when" || (u.isMap && u.basePath == "when") {
			return fmt.Errorf("resource %q: field %q is not in %s; when: is a resource-level field (placed directly under the resource, not under fields:)", r.Name, u.path, where)
		}
		if s := closestPath(arrayIdxRE.ReplaceAllString(u.target, "[0]"), suggestions); s != "" {
			return fmt.Errorf("resource %q: field %q is not in %s; did you mean %q? "+
				"(an unknown field is silently pruned by the API server on apply, so it must be "+
				"caught here)", r.Name, u.path, where, s)
		}
		return fmt.Errorf("resource %q: field %q is not in %s "+
			"(an unknown field is silently pruned by the API server on apply, so it must be "+
			"caught here)", r.Name, u.path, where)
	}

	quoted := make([]string, len(unknowns))
	for i, u := range unknowns {
		quoted[i] = fmt.Sprintf("%q", u.path)
	}
	return fmt.Errorf("resource %q: fields %s are not in %s "+
		"(an unknown field is silently pruned by the API server on apply, so it must be "+
		"caught here)", r.Name, strings.Join(quoted, ", "), where)
}

// templateFieldNindent is the inner-document column a template call's output
// is re-indented to. Every field line is written at childIndent = ti+2 Doc
// levels, which lands at column 4 of the INNER document (the block scalar
// strips ti levels), so the field's children belong at column 6. nindent
// makes both output shapes land correctly there: a scalar becomes the
// field's next-line value ("name:\n      myqueue" parses as name: myqueue),
// and a multi-line mapping nests under the key. If writeMapField's
// childIndent ever moves, this must move with it.
const templateFieldNindent = 6

// templateCallRHS renders a field's template: <name> as an include call with
// the documented minimal context — .spec (the composite's spec), .xr (its
// metadata.name), .resource (the composed resource's name), .field (the
// field path being set) and .env ($env, from composition context or empty dict).
// trim strips the define block's own leading/trailing newlines so nindent's
// re-indentation is exact for scalars and blocks alike. resource is a
// validated DNS label and field a schema-checked path, so the %q
// interpolations are exact.
func templateCallRHS(name, resource, field string) string {
	return fmt.Sprintf(`{{ include %q (dict "spec" $spec "xr" $xr "xrMeta" $xrMeta "observed" $.observed "resource" %q "field" %q "env" $env) | trim | nindent %d }}`,
		name, resource, field, templateFieldNindent)
}

var goLoopIndexVarRE = regexp.MustCompile(`(?:^|[^a-zA-Z0-9_$])\$i\b`)

// goTemplateHasLoopIndex reports whether a Go-template string already
// references the loop index variable $i inside a {{ ... }} action.
func goTemplateHasLoopIndex(s string) bool {
	for {
		start := strings.Index(s, "{{")
		if start < 0 {
			return false
		}
		s = s[start+2:]
		end := strings.Index(s, "}}")
		action := s
		if end >= 0 {
			action = s[:end]
			s = s[end+2:]
		} else {
			s = ""
		}
		if goLoopIndexVarRE.MatchString(action) {
			return true
		}
	}
}

// goLoopedMetaName formats a custom metadata.name expression incorporating the
// loop index $i when emitting a looped resource (CF-301).
func goLoopedMetaName(metaName *forProviderField) string {
	if metaName.structured.rawExpr != "" {
		if metaName.structured.kind == rhsMetadata {
			return fmt.Sprintf(`{{ printf "%%s-%s-%%d" $xr $i }}`, metaName.structured.resource)
		}
		expr := metaName.structured.rawExpr
		if strings.Contains(expr, " ") && !strings.HasPrefix(expr, "(") {
			expr = "(" + expr + ")"
		}
		return fmt.Sprintf(`{{ printf "%%s-%%d" %s $i }}`, expr)
	}
	if metaName.structured.kind == rhsLiteral {
		return fmt.Sprintf(`{{ printf "%%s-%%d" %s $i }}`, strconv.Quote(metaName.structured.value))
	}
	if strings.Contains(metaName.rhs, "{{") {
		if goTemplateHasLoopIndex(metaName.rhs) {
			return metaName.rhs
		}
		return fmt.Sprintf("%s-{{ $i }}", metaName.rhs)
	}
	return fmt.Sprintf(`{{ printf "%%s-%%d" %s $i }}`, strconv.Quote(metaName.rhs))
}

// conventionFields merges spec.conventions into r's explicit fields: every
// TOP-LEVEL leaf of the resolved CRD's forProvider (no dots, no array
// indices — a convention names a field, not a subtree path) whose name ends
// with a convention's match, and which the blueprint does not set
// explicitly, gains a template field. The first matching convention in list
// order wins for each leaf; an explicit field of any form wins over every
// convention — that is the override mechanism, so it is a merge rule here
// rather than a special case anywhere else. The receiver's Fields map is
// never mutated. A native Kubernetes kind receives no merge at all: a
// convention matching any of its un-overridden fields is refused (below).
// Similarly, a convention matching an un-overridden nested leaf of a managed
// resource is refused: conventions apply to top-level forProvider fields only.
func conventionFields(r blueprint.Resource, b *blueprint.Blueprint, crd schema.CRD) (map[string]blueprint.Field, error) {
	if len(b.Spec.Conventions) == 0 {
		return r.Fields, nil
	}
	// Conventions cannot target native Kubernetes kinds (docs/dsl.md,
	// Conventions): a native object has no forProvider plan for them to fill,
	// and a template call's output re-indents to the fixed forProvider column,
	// which a native leaf at an arbitrary depth breaks. So a convention that
	// WOULD have applied — one matching an un-overridden settable field of the
	// object at any depth, spec.replicas on a Deployment as much as immutable
	// on a Secret — is a real error rather than a silent skip: the alternative
	// is a define block that is emitted and never called, and a field the
	// author declared that never reaches the cluster. Conventions that match
	// nothing on the object skip it, so a blueprint can freely compose native
	// kinds alongside convention-governed managed resources.
	if crd.Native {
		nodes, err := crd.FieldTree()
		if err != nil {
			return nil, fmt.Errorf("resource %q (kind %q): %w", r.Name, r.Kind, err)
		}
		for _, leaf := range schema.Leaves(nodes, "") {
			if explicitlySet(r.Fields, leaf.Path) {
				continue // explicit wins: that IS the override
			}
			for _, c := range b.Spec.Conventions {
				if strings.HasSuffix(leaf.Path, c.Match) {
					return nil, fmt.Errorf("resource %q: conventions cannot match native Kubernetes kind (match %q names %s field %q)",
						r.Name, c.Match, r.Kind, leaf.Path)
				}
			}
		}
		return r.Fields, nil
	}
	nodes, err := crd.ForProvider()
	if err != nil {
		return nil, fmt.Errorf("resource %q (kind %q): %w", r.Name, r.Kind, err)
	}
	merged := make(map[string]blueprint.Field, len(r.Fields)+len(nodes))
	for k, v := range r.Fields {
		merged[k] = v
	}
	topLevelMatches := make(map[string]bool, len(b.Spec.Conventions))
	for _, n := range nodes {
		if len(n.Children) > 0 {
			continue // a branch is a subtree, not a settable field
		}
		for _, c := range b.Spec.Conventions {
			if strings.HasSuffix(n.Name, c.Match) {
				topLevelMatches[c.Match] = true
				break
			}
		}
		hasExplicit := false
		for k := range merged {
			base, _, isMap := blueprint.ParseFieldPath(k)
			if k == n.Name || (isMap && base == n.Name) {
				hasExplicit = true
				break
			}
		}
		if hasExplicit {
			continue // explicit wins: that IS the override
		}
		for _, c := range b.Spec.Conventions {
			if strings.HasSuffix(n.Name, c.Match) {
				merged[n.Name] = blueprint.Field{Template: c.Template}
				break
			}
		}
	}

	// Conventions apply to top-level forProvider fields only. A convention that
	// matches an un-overridden nested leaf (and targets no top-level field on
	// this resource) is refused loudly rather than silently ignored.
	for _, leaf := range schema.Leaves(nodes, "") {
		if !strings.Contains(leaf.Path, ".") && !strings.Contains(leaf.Path, "[") {
			continue // top-level leaf was handled above
		}
		if explicitlySet(r.Fields, leaf.Path) {
			continue // explicit wins: that IS the override
		}
		for _, c := range b.Spec.Conventions {
			if topLevelMatches[c.Match] {
				continue // convention targets a top-level field on this resource
			}
			if strings.HasSuffix(leaf.Path, c.Match) {
				return nil, fmt.Errorf("resource %q: conventions apply to top-level forProvider fields only (match %q names %s field %q)",
					r.Name, c.Match, r.Kind, leaf.Path)
			}
		}
	}

	return merged, nil
}

// explicitlySet reports whether the blueprint's explicit fields cover the
// schema leaf at path: the leaf itself, a map entry under it
// (labels["app"] covers labels), or an ancestor assigned wholesale
// (spec.selector as raw YAML covers spec.selector.matchLabels). Array
// indices compare as written; schema leaves carry [0].
func explicitlySet(fields map[string]blueprint.Field, path string) bool {
	for k := range fields {
		if base, _, isMap := blueprint.ParseFieldPath(k); isMap {
			k = base
		}
		if k == path || strings.HasPrefix(path, k+".") || strings.HasPrefix(path, k+"[") {
			return true
		}
	}
	return false
}

// whenCondition compiles a validated when expression to the template
// condition it wraps the document in:
//
//	params.x            -> $spec.x
//	params.x == "lit"   -> eq $spec.x "lit"
//	params.x != "lit"   -> ne $spec.x "lit"
//
// The literal is %q-quoted, which for ParseWhen's character class (no '"',
// no '\\', no control runes past checkScalar) is exactly the literal wrapped
// in plain quotes — one written form, byte-deterministic.
func whenCondition(when string, b *blueprint.Blueprint) (string, error) {
	source, param, op, literal, err := blueprint.ParseWhen(when)
	if err != nil {
		return "", err
	}
	if source == "env" {
		if b != nil {
			if envDecl, ok := b.Spec.Environment[param]; ok && envDecl.Default != "" {
				expr := envDefaultExpr(param, envDecl)
				switch op {
				case "":
					return expr, nil
				case "==":
					return fmt.Sprintf("eq (%s) %q", expr, literal), nil
				default: // "!="
					return fmt.Sprintf("ne (%s) %q", expr, literal), nil
				}
			}
		}
		switch op {
		case "":
			return fmt.Sprintf("and (hasKey $env %q) $env.%s", param, param), nil
		case "==":
			return fmt.Sprintf("and (hasKey $env %q) (eq $env.%s %q)", param, param, literal), nil
		default: // "!="
			return fmt.Sprintf("or (not (hasKey $env %q)) (ne $env.%s %q)", param, param, literal), nil
		}
	}
	switch op {
	case "":
		return fmt.Sprintf("$spec.%s", param), nil
	case "==":
		return fmt.Sprintf("eq $spec.%s %q", param, literal), nil
	default: // "!=", ParseWhen admits nothing else
		return fmt.Sprintf("ne $spec.%s %q", param, literal), nil
	}
}

// statusScalarTypes are the schema node types a cross-resource status
// reference may resolve to. A reference renders as a bare template
// dereference, which Go's template engine formats with fmt — an object would
// render as "map[k:v]" and an array as "[a b c]", both valid YAML and both
// silently wrong (the same defect class blueprint.Validate closes for
// composite parameters behind from:). An untyped node ("") is refused too:
// with no declared type there is nothing to promise about what fmt will
// print.
var statusScalarTypes = map[string]bool{
	"string": true, "integer": true, "number": true, "boolean": true,
}

// checkStatusRefs resolves every cross-resource status reference on r
// against the referenced kind's own CRD status schema, erroring on any path
// the schema does not define as a scalar leaf.
//
// This is the CRD half of the check blueprint.Validate starts (grammar,
// the resource exists, it is not looped, not self) — the same split as field
// paths, where Validate owns the shape and checkFieldPaths owns the schema.
// It matters for the same reason: a status path the provider never writes is
// not an error anywhere downstream. The guard chain just stays false forever
// and the field silently never materialises — every gate green, a wire that
// never carries a value. The provider's declared status schema is the only
// thing that can catch the typo, and this is the layer that holds it.
func checkStatusRefs(r blueprint.Resource, b *blueprint.Blueprint, crds []schema.CRD, wantNamespaced bool) error {
	paths := make([]string, 0, len(r.Fields))
	for p := range r.Fields {
		paths = append(paths, p)
	}
	sort.Strings(paths) // deterministic: the same blueprint names the same field first

	for _, p := range paths {
		target, statusPath, ok := blueprint.StatusRef(r.Fields[p].From)
		if !ok {
			continue
		}
		targetRes := b.ResourceNamed(target)
		if targetRes == nil {
			// Validate already refuses this; Generate validates before
			// emitting. Kept as a real error, not a panic, because
			// Composition is exported and callable on its own.
			return fmt.Errorf("resource %q field %q: references unknown resource %q", r.Name, p, target)
		}
		// The TARGET resource resolves through the same path as its own
		// emission — provider-aware, so a native target (provider: k8s)
		// resolves to its vendored schema, whose status subtree
		// (Deployment.status and friends) is as checkable as a managed
		// kind's. A status wire into either family goes through here.
		crd, err := resolveKind(crds, *targetRes, wantNamespaced)
		if err != nil {
			return fmt.Errorf("resource %q field %q: %w", r.Name, p, err)
		}
		nodes, err := crd.Status()
		if err != nil {
			return fmt.Errorf("resource %q field %q: %w", r.Name, p, err)
		}
		if len(nodes) == 0 {
			return fmt.Errorf("resource %q field %q: kind %q declares no status schema in its CRD, "+
				"so resources.%s.status.%s can never carry a value", r.Name, p, crd.Kind, target, statusPath)
		}

		leaves := schema.Leaves(nodes, "")
		var leaf *schema.Leaf
		scalars := make([]string, 0, len(leaves))
		for i := range leaves {
			// Indexed paths (conditions[0].status) are excluded from the
			// suggestion pool: the reference grammar has no array indexing,
			// so suggesting one would suggest something unwritable.
			if statusScalarTypes[leaves[i].Node.Type] && !strings.Contains(leaves[i].Path, "[") {
				scalars = append(scalars, leaves[i].Path)
			}
			if leaves[i].Path == statusPath {
				leaf = &leaves[i]
			}
		}
		if leaf == nil {
			if s := closestPath(statusPath, scalars); s != "" {
				return fmt.Errorf("resource %q field %q: %q is not a scalar leaf in %s's status schema; "+
					"did you mean %q? (a status path the provider never writes would leave the guard "+
					"false forever and the field silently absent, so it must be caught here)",
					r.Name, p, statusPath, crd.Kind, s)
			}
			return fmt.Errorf("resource %q field %q: %q is not a scalar leaf in %s's status schema "+
				"(a status path the provider never writes would leave the guard false forever and "+
				"the field silently absent, so it must be caught here)", r.Name, p, statusPath, crd.Kind)
		}
		if !statusScalarTypes[leaf.Node.Type] {
			return fmt.Errorf("resource %q field %q: status path %q in %s has type %q, and a from: "+
				"reference can only carry a scalar (string, integer, number, boolean) -- Go's template "+
				"engine would format a composite with fmt, producing valid YAML that is silently wrong",
				r.Name, p, statusPath, crd.Kind, leaf.Node.Type)
		}
	}
	return nil
}

// ancestorPaths returns every proper dotted prefix of a leaf path, with any
// "[0]" array index both kept and stripped, so that "containers[0].image"
// admits both "containers[0]" and "containers".
func ancestorPaths(path string) []string {
	var out []string
	for i := 0; i < len(path); i++ {
		if path[i] == '.' {
			prefix := path[:i]
			out = append(out, prefix)
			if trimmed, found := strings.CutSuffix(prefix, "[0]"); found {
				out = append(out, trimmed)
			}
		}
	}
	return out
}

// closestPath returns the candidate nearest to path by edit distance, or ""
// when nothing is close enough to be worth suggesting. The threshold is
// deliberately tight: a wrong suggestion on a typo is worse than none,
// because it invites a second blind edit.
func closestPath(path string, candidates []string) string {
	return blueprint.ClosestPath(path, candidates)
}

// forProviderField is one blueprint field resolved to a template line,
// ready to write. guard, when non-empty, is the template condition the line
// must be gated on ({{- if <guard> }} ... {{- end }}) — a hasKey check for an
// optional parameter, or a hasKey/kindIs chain over $.observed.resources for a
// cross-resource status reference. An empty guard means the line always
// renders — see writeMapField.
type forProviderField struct {
	path       string
	rhs        string
	guard      string
	structured structuredRHS
	isMap      bool
	entries    []forProviderField
}

// planFields resolves r.Fields into a deterministic, path-sorted plan,
// erroring on any field that references an unknown parameter. It does not
// write anything: writeMapField needs the full plan up front to decide
// whether the parent key can ever render with zero children.
func planFields(r blueprint.Resource, b *blueprint.Blueprint, crds []schema.CRD, wantNamespaced bool) ([]forProviderField, error) {
	normalizedFields := make(map[string]blueprint.Field, len(r.Fields))
	for p, f := range r.Fields {
		basePath, mapKey, isMap := blueprint.ParseFieldPath(p)
		normPath := p
		if isMap {
			normPath = fmt.Sprintf("%s[%s]", basePath, mapKey)
		}
		if existing, exists := normalizedFields[normPath]; exists {
			if existing.From == "" && existing.Template == "" && (f.From != "" || f.Template != "") {
				normalizedFields[normPath] = f
				continue
			}
			if (existing.From != "" || existing.Template != "") && f.From == "" && f.Template == "" {
				continue
			}
		}
		normalizedFields[normPath] = f
	}
	r.Fields = normalizedFields

	paths := make([]string, 0, len(r.Fields))
	for p := range r.Fields {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	crd, err := resolveKind(crds, r, wantNamespaced)
	if err != nil {
		return nil, err
	}
	nodes, err := crd.FieldTree()
	if err != nil {
		return nil, fmt.Errorf("resource %q (kind %q): %w", r.Name, r.Kind, err)
	}
	knownNodes := make(map[string]*schema.Node)
	walkNodes(nodes, "", knownNodes)

	type leafItem struct {
		basePath   string
		key        string
		isMap      bool
		rhs        string
		guard      string
		structured structuredRHS
	}
	leaves := make([]leafItem, 0, len(paths))

	for _, p := range paths {
		f := r.Fields[p]
		basePath, mapKey, isMap := blueprint.ParseFieldPath(p)
		lookup := arrayIdxRE.ReplaceAllString(p, "[0]")
		if isMap {
			lookup = arrayIdxRE.ReplaceAllString(basePath, "[0]")
		}
		node := knownNodes[lookup]
		if !isMap && f.Raw != "" && (node == nil || node.Type == "object" || node.Type == "map") {
			if flowMap, ok := blueprint.ParseFlowStyleMap(f.Raw); ok {
				keys := make([]string, 0, len(flowMap))
				for k := range flowMap {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					v := flowMap[k]
					leaves = append(leaves, leafItem{
						basePath: basePath,
						key:      k,
						isMap:    true,
						rhs:      quoteYAML(v),
						guard:    "",
						structured: structuredRHS{
							kind:       rhsLiteral,
							value:      v,
							targetType: "string",
						},
					})
				}
				continue
			}
		}
		targetNode := knownNodes[lookup]
		sRHS, rhs, guard, err := resolveFieldRHS(p, f, r, b, crds, wantNamespaced, targetNode, isMap)
		if err != nil {
			return nil, err
		}
		leaves = append(leaves, leafItem{
			basePath:   basePath,
			key:        mapKey,
			isMap:      isMap,
			rhs:        rhs,
			guard:      guard,
			structured: sRHS,
		})
	}

	grouped := map[string][]forProviderField{}
	isMapField := map[string]bool{}
	seenBase := map[string]bool{}
	var distinctBase []string

	mapBaseStructured := map[string]structuredRHS{}
	for _, l := range leaves {
		if !seenBase[l.basePath] {
			seenBase[l.basePath] = true
			distinctBase = append(distinctBase, l.basePath)
		}
		if l.isMap {
			isMapField[l.basePath] = true
			grouped[l.basePath] = append(grouped[l.basePath], forProviderField{
				path:       l.key,
				rhs:        l.rhs,
				guard:      l.guard,
				structured: l.structured,
			})
		} else if l.structured.targetType == "object" && l.structured.kind == rhsParam {
			isMapField[l.basePath] = true
			hasProps := false
			chainSegs, chain, err := blueprint.ParamChain(b.Spec.XRD, "", l.structured.param)
			if err == nil && len(chain) > 0 {
				wireDecl := chain[len(chain)-1]
				if len(wireDecl.Properties) > 0 {
					hasProps = true
					var mNames []string
					for mName := range wireDecl.Properties {
						mNames = append(mNames, mName)
					}
					sort.Strings(mNames)
					for _, mName := range mNames {
						mDecl := wireDecl.Properties[mName]
						mRHS := fmt.Sprintf("{{ $spec.%s.%s }}", l.structured.param, mName)
						if mDecl.Type == "string" {
							mRHS = fmt.Sprintf("{{ $spec.%s.%s | quote }}", l.structured.param, mName)
						}
						mSegs := append(append([]string(nil), chainSegs...), mName)
						mChain := append(append([]blueprint.Parameter(nil), chain...), mDecl)
						mGuard := chainGuard(mSegs, mChain)
						grouped[l.basePath] = append(grouped[l.basePath], forProviderField{
							path:  mName,
							rhs:   mRHS,
							guard: mGuard,
							structured: structuredRHS{
								kind:       rhsParam,
								param:      l.structured.param + "." + mName,
								targetType: mDecl.Type,
								sourceType: mDecl.Type,
							},
						})
					}
				}
			}
			if !hasProps {
				mapBaseStructured[l.basePath] = l.structured
			}
		} else {
			grouped[l.basePath] = append(grouped[l.basePath], forProviderField{
				path:       l.basePath,
				rhs:        l.rhs,
				guard:      l.guard,
				structured: l.structured,
			})
		}
	}
	sort.Strings(distinctBase)

	plan := make([]forProviderField, 0, len(distinctBase))
	for _, base := range distinctBase {
		if isMapField[base] {
			rawEntries := grouped[base]
			// Deduplicate entries by path (explicit keys override object param members)
			seenKey := map[string]bool{}
			var entries []forProviderField
			for i := len(rawEntries) - 1; i >= 0; i-- {
				e := rawEntries[i]
				if !seenKey[e.path] {
					seenKey[e.path] = true
					entries = append(entries, e)
				}
			}
			sort.Slice(entries, func(i, j int) bool {
				return entries[i].path < entries[j].path
			})
			sObj := mapBaseStructured[base]
			plan = append(plan, forProviderField{
				path:       base,
				isMap:      true,
				entries:    entries,
				structured: sObj,
			})
		} else {
			plan = append(plan, grouped[base]...)
		}
	}
	return plan, nil
}

// chainGuard constructs the render-time condition for nested parameter wires
// (params.<param>.<member>...) to arbitrary depth: from the first
// non-required level onward every dereference is proven with hasKey (the
// same conservative rule the two-level guard applies — once an ancestor is
// optional, deeper required-ness is only meaningful when that ancestor is
// present, so the whole tail stays guarded). An all-required chain needs no
// guard at all. Two-level chains produce byte-identical guards to
// memberGuard, so existing goldens hold.
func chainGuard(segs []string, chain []blueprint.Parameter) string {
	first := -1
	for i, d := range chain {
		if !d.Required {
			first = i
			break
		}
	}
	if first == -1 {
		return ""
	}
	links := make([]string, 0, len(segs)-first)
	for i := first; i < len(segs); i++ {
		prefix := "$spec"
		if i > 0 {
			prefix = "$spec." + strings.Join(segs[:i], ".")
		}
		links = append(links, fmt.Sprintf("hasKey %s %q", prefix, segs[i]))
	}
	if len(links) == 1 {
		return links[0]
	}
	return "and (" + strings.Join(links, ") (") + ")"
}

// scalarStatusTypes are the status-leaf types a wire may carry. Object,
// array and map leaves are refused because a bare interpolation renders
// Go's fmt of the composite ("map[k:v]", "[a b c]") — valid YAML, silently
// wrong — the same rule blueprint.Validate applies to composite parameters
// behind from:. An untyped leaf ({} in the schema) is refused too: it
// cannot be proven scalar, and guessing is how fmt-of-a-map reaches a live
// resource.
var scalarStatusTypes = map[string]bool{
	"string": true, "integer": true, "number": true, "boolean": true,
}

// statusWire resolves one resources.<name>.status.<path> wire on resource r:
// it checks the path against the SOURCE resource's CRD status schema (the
// only layer that can — blueprint.Validate has no CRDs) and returns the
// render-time guard condition, the bare value EXPRESSION (no {{ }}), and the
// source leaf's declared type, so each caller wraps it for its own surface:
// string-typed fields and annotations quote or cast to string (so string
// values like "true" or numeric values do not change type under YAML/JSON
// unmarshaling), while non-string fields emit the bare scalar.
//
// The path must resolve to a scalar LEAF of the status tree. what names
// where the wire sits on r, preformatted (`field "queueUrl"`,
// `annotation "eks.amazonaws.com/role-arn"`), so one resolver serves both
// surfaces without the field messages changing a byte.
func resolveStatusWire(ref blueprint.FromRef, context string, b *blueprint.Blueprint, crds []schema.CRD, wantNamespaced bool) (guard, expr, leafType string, err error) {
	src := b.ResourceNamed(ref.Resource)
	if src == nil {
		// Validate refuses this before any emitter runs; kept as a defensive
		// error because planFields is reachable from in-memory blueprints.
		return "", "", "", fmt.Errorf("%s: references the status of unknown resource %q",
			context, ref.Resource)
	}
	crd, err := resolveKind(crds, *src, wantNamespaced)
	if err != nil {
		return "", "", "", fmt.Errorf("%s: %w", context, err)
	}
	nodes, err := crd.Status()
	if err != nil {
		return "", "", "", fmt.Errorf("%s: %w", context, err)
	}
	if len(nodes) == 0 {
		return "", "", "", fmt.Errorf("%s: kind %q declares no status schema in its CRD; "+
			"nothing can be wired from resource %q's status", context, src.Kind, ref.Resource)
	}

	path := strings.Join(ref.StatusPath, ".")
	leaves := schema.Leaves(nodes, "")
	var leaf *schema.Node
	for _, l := range leaves {
		if l.Path == path {
			leaf = l.Node
			break
		}
	}
	if leaf == nil {
		branches := make(map[string]bool, len(leaves))
		suggestions := make([]string, 0, len(leaves))
		for _, l := range leaves {
			suggestions = append(suggestions, l.Path)
			for _, ancestor := range ancestorPaths(l.Path) {
				branches[ancestor] = true
			}
		}
		if branches[path] {
			return "", "", "", fmt.Errorf("%s: status path %q on %s addresses an object "+
				"subtree, not a scalar leaf -- interpolating it would render Go's fmt of the map, "+
				"which is valid YAML and silently wrong", context, path, crd.Kind)
		}
		if s := closestPath(path, suggestions); s != "" {
			return "", "", "", fmt.Errorf("%s: status path %q is not in %s's status "+
				"schema; did you mean %q?", context, path, crd.Kind, s)
		}
		return "", "", "", fmt.Errorf("%s: status path %q is not in %s's status schema",
			context, path, crd.Kind)
	}
	if !scalarStatusTypes[leaf.Type] {
		typ := leaf.Type
		if typ == "" {
			typ = "untyped"
		}
		return "", "", "", fmt.Errorf("%s: status path %q on %s is %s, and a wire can "+
			"only carry a scalar (string, integer, number, boolean) -- a composite would render "+
			"Go's fmt of the value", context, path, crd.Kind, typ)
	}

	guard, expr = statusGuard(ref.Resource, ref.StatusPath)
	return guard, expr, leaf.Type, nil
}

func statusWire(ref blueprint.FromRef, r blueprint.Resource, what string, b *blueprint.Blueprint, crds []schema.CRD, wantNamespaced bool) (guard, expr, leafType string, err error) {
	return resolveStatusWire(ref, fmt.Sprintf("resource %q %s", r.Name, what), b, crds, wantNamespaced)
}

func planCompositeStatusFields(b *blueprint.Blueprint, crds []schema.CRD, wantNamespaced bool) ([]forProviderField, error) {
	if len(b.Spec.XRD.Status) == 0 {
		return nil, nil
	}
	var plan []forProviderField

	var collect func(prefix string, params map[string]blueprint.Parameter) error
	collect = func(prefix string, params map[string]blueprint.Parameter) error {
		names := make([]string, 0, len(params))
		for n := range params {
			names = append(names, n)
		}
		sort.Strings(names)

		for _, n := range names {
			p := params[n]
			fullPath := n
			if prefix != "" {
				fullPath = prefix + "." + n
			}

			if p.Type == "object" && len(p.Properties) > 0 {
				if err := collect(fullPath, p.Properties); err != nil {
					return err
				}
				continue
			}

			if p.From != "" {
				ref, err := blueprint.ParseFrom(p.From)
				if err != nil {
					return fmt.Errorf("spec.xrd.status.%s: %w", fullPath, err)
				}
				guard, expr, leafType, err := resolveStatusWire(ref, fmt.Sprintf("spec.xrd.status.%s", fullPath), b, crds, wantNamespaced)
				if err != nil {
					return err
				}
				if !isFieldTypeCompatible(p.Type, leafType, false) {
					return fmt.Errorf("spec.xrd.status.%s has type %q in the XRD schema, but status path %q has type %q — incompatible types",
						fullPath, p.Type, strings.Join(ref.StatusPath, "."), leafType)
				}

				rhs := "{{ " + expr + " }}"
				if p.Type == "string" {
					rhs = fmt.Sprintf("{{ %s | quote }}", expr)
				}
				plan = append(plan, forProviderField{
					path:  fullPath,
					rhs:   rhs,
					guard: guard,
					structured: structuredRHS{
						kind:       rhsStatus,
						resource:   ref.Resource,
						statusPath: strings.Join(ref.StatusPath, "."),
						optional:   true,
						guard:      guard,
						rawExpr:    expr,
						targetType: p.Type,
						sourceType: leafType,
					},
				})
			}
		}
		return nil
	}

	if err := collect("", b.Spec.XRD.Status); err != nil {
		return nil, err
	}
	return plan, nil
}

// buildCompositeStatusTree plans spec.xrd.status and builds the nested tree of
// composite status fields, returning nil when no wired status fields exist.
func buildCompositeStatusTree(b *blueprint.Blueprint, crds []schema.CRD, wantNamespaced bool) (*nativeNode, error) {
	if len(b.Spec.XRD.Status) == 0 {
		return nil, nil
	}
	plan, err := planCompositeStatusFields(b, crds, wantNamespaced)
	if err != nil {
		return nil, err
	}
	if len(plan) == 0 {
		return nil, nil
	}
	return buildNativeTree(b.Spec.XRD.Kind, plan)
}

func writeCompositeStatusTemplate(d *Doc, ti int, b *blueprint.Blueprint, crds []schema.CRD, wantNamespaced bool) error {
	root, err := buildCompositeStatusTree(b, crds, wantNamespaced)
	if err != nil || root == nil {
		return err
	}

	d.Line(ti, "---")
	d.Line(ti, "apiVersion: %s/%s", b.Spec.XRD.Group, b.Spec.XRD.Version)
	d.Line(ti, "kind: %s", b.Spec.XRD.Kind)
	d.Line(ti, "status:")

	unconditional, guards := root.analyze()
	if !unconditional && len(guards) > 0 {
		conds := make([]string, len(guards))
		for i, g := range guards {
			conds[i] = "(" + g + ")"
		}
		d.Line(ti+1, "{{- if or %s }}", strings.Join(conds, " "))
		writeNativeChildren(d, ti+1, root.children)
		d.Line(ti+1, "{{- else }}")
		d.Line(ti+1, "{}")
		d.Line(ti+1, "{{- end }}")
	} else {
		writeNativeChildren(d, ti+1, root.children)
	}
	return nil
}

// forEachCountTypes are the status-leaf types an observed loop bound
// (forEach: resources.<name>.status.<path>) may resolve to. A loop bound
// COUNTS something, so only integer and number qualify — number included
// because protojson delivers every numeric value as float64 anyway and upjet
// providers declare many genuinely-integral fields as number; the (int ...)
// cast in the range head handles both. A string is refused even though
// cast.ToInt could parse one: the count would then ride on string parsing of
// arbitrary provider output, silently looping zero times on anything
// non-numeric. Maps, arrays, untyped leaves and object branches have no
// defensible count at all.
var forEachCountTypes = map[string]bool{
	"integer": true, "number": true,
}

// forEachStatusBound resolves an observed loop bound for resource r: it
// checks ref's status path against the SOURCE resource's CRD status schema
// (the only layer that can — blueprint.Validate has no CRDs, same split as
// statusWire) and returns the render-time guard chain plus the bare count
// expression the range head dereferences. The guard is the same
// hasKey/kindIs chain a status wire uses, because the failure mode is the
// same: nothing on the $.observed.resources chain exists until the source is
// observed, and under missingkey=error every unguarded dereference of a
// missing key hard-fails the whole render. Behind the guard the semantic is
// deliberate and documented at the emit site: an unobserved source fans out
// to ZERO instances.
func forEachStatusBound(ref blueprint.FromRef, r blueprint.Resource, b *blueprint.Blueprint, crds []schema.CRD, wantNamespaced bool) (guard, expr string, err error) {
	src := b.ResourceNamed(ref.Resource)
	if src == nil {
		// Validate refuses this before any emitter runs; kept as a defensive
		// error because Composition is exported and callable on its own.
		return "", "", fmt.Errorf("resource %q: forEach references the status of unknown resource %q",
			r.Name, ref.Resource)
	}
	crd, err := resolveKind(crds, *src, wantNamespaced)
	if err != nil {
		return "", "", fmt.Errorf("resource %q: forEach: %w", r.Name, err)
	}
	nodes, err := crd.Status()
	if err != nil {
		return "", "", fmt.Errorf("resource %q: forEach: %w", r.Name, err)
	}
	if len(nodes) == 0 {
		return "", "", fmt.Errorf("resource %q: kind %q declares no status schema in its CRD, "+
			"so forEach: %s can never carry a count and the resource would silently never fan out",
			r.Name, src.Kind, r.ForEach)
	}

	path := strings.Join(ref.StatusPath, ".")
	leaves := schema.Leaves(nodes, "")
	suggestions := make([]string, 0, len(leaves))
	var leaf *schema.Node
	for _, l := range leaves {
		// Only countable leaves enter the suggestion pool: suggesting a
		// string (or an indexed conditions[0] path the grammar cannot even
		// write) would suggest something unusable as a loop bound.
		if forEachCountTypes[l.Node.Type] && !strings.Contains(l.Path, "[") {
			suggestions = append(suggestions, l.Path)
		}
		if l.Path == path {
			leaf = l.Node
		}
	}
	switch {
	case leaf == nil:
		if s := closestPath(path, suggestions); s != "" {
			return "", "", fmt.Errorf("resource %q: forEach status path %q is not an integer or number "+
				"leaf in %s's status schema; did you mean %q? (a status path the provider never writes "+
				"would leave the guard false forever — a fan-out that silently never happens — so it "+
				"must be caught here)", r.Name, path, crd.Kind, s)
		}
		return "", "", fmt.Errorf("resource %q: forEach status path %q is not an integer or number "+
			"leaf in %s's status schema (a status path the provider never writes would leave the "+
			"guard false forever — a fan-out that silently never happens — so it must be caught here)",
			r.Name, path, crd.Kind)
	case !forEachCountTypes[leaf.Type]:
		typ := leaf.Type
		if typ == "" {
			typ = "untyped"
		}
		return "", "", fmt.Errorf("resource %q: forEach status path %q on %s is %s, and a loop bound "+
			"must be an integer or number status leaf — it renders as until (int <observed value>), "+
			"a repetition count", r.Name, path, crd.Kind, typ)
	}

	guard, expr = statusGuard(ref.Resource, ref.StatusPath)
	return guard, expr, nil
}

// statusGuard builds the render-time guard for a status dereference, plus
// the BARE value expression it protects (callers wrap it: a status wire as
// an interpolation, an observed forEach bound inside its range head). The
// value lives at $.observed.resources.<name>.resource.status.<path> — but
// nothing on that chain is guaranteed to exist (the whole resources key is
// absent until something is observed, and each level below appears as the
// resource converges), and under missingkey=error every unguarded dereference
// of a missing key is a hard render failure.
//
// We guard the leaf using Sprig's dig and hasKey:
//
//	hasKey (dig "resources" "<resName>" "resource" "status" ... dict $.observed) "<leaf>"
//
// dig traverses through any missing, nil, or non-map intermediate and safely
// falls back to dict (empty map), where hasKey safely checks for the leaf key.
//
// The expression returned is:
//
//	(index $.observed.resources "<resName>").resource.status...
func statusGuard(resName string, segs []string) (guard, expr string) {
	digKeys := make([]string, 0, 3+len(segs))
	digKeys = append(digKeys, `"resources"`, strconv.Quote(resName), `"resource"`, `"status"`)
	for _, seg := range segs[:len(segs)-1] {
		digKeys = append(digKeys, strconv.Quote(seg))
	}
	leaf := segs[len(segs)-1]
	guard = fmt.Sprintf(`hasKey (dig %s dict $.observed) %s`, strings.Join(digKeys, " "), strconv.Quote(leaf))

	quotedRes := strconv.Quote(resName)
	totalLen := len(`(index $.observed.resources `) + len(quotedRes) + len(`).resource.status`)
	for _, seg := range segs {
		totalLen += 1 + len(seg)
	}
	var b strings.Builder
	b.Grow(totalLen)
	b.WriteString(`(index $.observed.resources `)
	b.WriteString(quotedRes)
	b.WriteString(`).resource.status`)
	for _, seg := range segs {
		b.WriteByte('.')
		b.WriteString(seg)
	}
	return guard, b.String()
}

// writeMapField emits "key:" (or "key: {}") at keyIndent, plus plan's fields
// as children at childIndent.
//
// A parent key whose every child is conditional needs care: if the fields
// were simply written one after another, each behind its own
// {{- if hasKey ... }} guard, an XR that sets none of them would render a
// bare "key:" with nothing under it. YAML parses that as null, not an empty
// mapping, and a structural schema with `type: object` and no
// `nullable: true` rejects an explicit null at apply time.
//
// If plan has no fields at all, the key is known empty at generation time,
// so it's written inline as "key: {}" — no template logic needed. If plan
// has at least one unconditional field (Value, Raw, or a required
// parameter — the XRD gate makes a required field's presence unconditional
// on any valid XR), that field's line always renders regardless of which
// optional fields the XR happens to set, so the key can never end up empty;
// children are written exactly as their individual guards dictate. Only
// when every field in the plan is optional does the whole block need a
// render-time fallback: wrapped in {{- if or (hasKey ...) ... -}} that falls
// back to an explicit {} when none of the optional keys are present.
func writeForProviderTree(d *Doc, keyIndent int, childIndent int, resourceName string, plan []forProviderField) error {
	if len(plan) == 0 {
		d.Line(keyIndent, "  forProvider: {}")
		return nil
	}

	hasNested := false
	for _, f := range plan {
		if !f.isMap && (strings.Contains(f.path, ".") || strings.Contains(f.path, "[")) {
			hasNested = true
			break
		}
	}
	if !hasNested {
		writeMapField(d, keyIndent, "forProvider", childIndent, plan)
		return nil
	}

	root, err := buildNativeTree(resourceName, plan)
	if err != nil {
		return err
	}

	d.Line(keyIndent, "  forProvider:")
	unconditional, guards := root.analyze()
	if !unconditional && len(guards) > 0 {
		conds := make([]string, len(guards))
		for i, g := range guards {
			conds[i] = "(" + g + ")"
		}
		d.Line(childIndent, "{{- if or %s }}", strings.Join(conds, " "))
		writeNativeChildren(d, childIndent, root.children)
		d.Line(childIndent, "{{- else }}")
		d.Line(childIndent, "{}")
		d.Line(childIndent, "{{- end }}")
	} else {
		writeNativeChildren(d, childIndent, root.children)
	}
	return nil
}

// writeMapField writes flat key-value pairs (retained for backward compatibility).
func writeMapField(d *Doc, keyIndent int, key string, childIndent int, plan []forProviderField) {
	if len(plan) == 0 {
		d.Line(keyIndent, "  %s: {}", key)
		return
	}

	anyGuaranteed := false
	for _, fld := range plan {
		if fld.isMap {
			for _, e := range fld.entries {
				if e.guard == "" {
					anyGuaranteed = true
					break
				}
			}
		} else if fld.guard == "" {
			anyGuaranteed = true
			break
		}
		if anyGuaranteed {
			break
		}
	}

	d.Line(keyIndent, "  %s:", key)

	if anyGuaranteed {
		for _, fld := range plan {
			writeField(d, childIndent, fld)
		}
		return
	}

	// Every field is optional: without this wrapper an XR that sets none of
	// them renders a bare key with nothing under it. See the function
	// comment above.
	var conds []string
	for _, fld := range plan {
		if fld.isMap {
			if fld.structured.targetType == "object" && fld.structured.param != "" {
				conds = append(conds, fmt.Sprintf("(hasKey $spec %q)", fld.structured.param))
			}
			for _, e := range fld.entries {
				if e.guard != "" {
					conds = append(conds, "("+e.guard+")")
				}
			}
		} else if fld.guard != "" {
			conds = append(conds, "("+fld.guard+")")
		}
	}
	if len(conds) > 0 {
		d.Line(childIndent, "{{- if or %s }}", strings.Join(conds, " "))
		for _, fld := range plan {
			writeField(d, childIndent, fld)
		}
		d.Line(childIndent, "{{- else }}")
		d.Line(childIndent, "{}")
		d.Line(childIndent, "{{- end }}")
	} else {
		for _, fld := range plan {
			writeField(d, childIndent, fld)
		}
	}
}

// writeField emits one resolved field, gated on its guard when non-empty.
func writeField(d *Doc, indent int, fld forProviderField) {
	if fld.isMap {
		hasObjectParam := fld.structured.targetType == "object" && fld.structured.param != ""
		if hasObjectParam && len(fld.entries) == 0 {
			paramName := fld.structured.param
			d.Line(indent, "{{- if hasKey $spec %q }}", paramName)
			d.Line(indent, "%s:", formatKey(fld.path))
			d.Line(indent+1, "{{- range $k, $v := $spec.%s }}", paramName)
			d.Line(indent+1, "{{ $k }}: {{ $v }}")
			d.Line(indent+1, "{{- end }}")
			d.Line(indent, "{{- end }}")
			return
		}
		anyChildGuaranteed := false
		for _, e := range fld.entries {
			if e.guard == "" {
				anyChildGuaranteed = true
				break
			}
		}
		if anyChildGuaranteed {
			d.Line(indent, "%s:", formatKey(fld.path))
			if hasObjectParam {
				d.Line(indent+1, "{{- if hasKey $spec %q }}", fld.structured.param)
				d.Line(indent+1, "{{- range $k, $v := $spec.%s }}", fld.structured.param)
				d.Line(indent+1, "{{ $k }}: {{ $v }}")
				d.Line(indent+1, "{{- end }}")
				d.Line(indent+1, "{{- end }}")
			}
			for _, e := range fld.entries {
				writeField(d, indent+1, e)
			}
		} else {
			var conds []string
			if hasObjectParam {
				conds = append(conds, fmt.Sprintf("(hasKey $spec %q)", fld.structured.param))
			}
			for _, e := range fld.entries {
				if e.guard != "" {
					conds = append(conds, "("+e.guard+")")
				}
			}
			if len(conds) > 0 {
				d.Line(indent, "{{- if or %s }}", strings.Join(conds, " "))
				d.Line(indent, "%s:", formatKey(fld.path))
				if hasObjectParam {
					d.Line(indent+1, "{{- if hasKey $spec %q }}", fld.structured.param)
					d.Line(indent+1, "{{- range $k, $v := $spec.%s }}", fld.structured.param)
					d.Line(indent+1, "{{ $k }}: {{ $v }}")
					d.Line(indent+1, "{{- end }}")
					d.Line(indent+1, "{{- end }}")
				}
				for _, e := range fld.entries {
					writeField(d, indent+1, e)
				}
				d.Line(indent, "{{- else }}")
				d.Line(indent, "%s: {}", formatKey(fld.path))
				d.Line(indent, "{{- end }}")
			} else {
				d.Line(indent, "%s: {}", formatKey(fld.path))
			}
		}
		return
	}
	if fld.guard != "" {
		d.Line(indent, "{{- if %s }}", fld.guard)
	}
	d.Line(indent, "%s: %s", formatKey(fld.path), fld.rhs)
	if fld.guard != "" {
		d.Line(indent, "{{- end }}")
	}
}

// resolveKind finds the CRD for r's kind, matching on (kind, provider): a
// resource whose provider is "k8s" resolves ONLY against the vendored native
// kinds, and every other resource resolves only against managed resources,
// preferring the scope the XRD needs. For a Namespaced XRD that is the ".m."
// group variant; the legacy cluster-scoped one has a different spec envelope
// and its fields get pruned.
//
// The native match is deliberately explicit-only. Kind names collide across
// the two families for real (provider-aws-ecs ships a managed "Service";
// Kubernetes has one too), and a resolution that quietly preferred one
// family for a bare kind name would emit a structurally different resource
// than the author meant — with no error anywhere. So a native kind is never
// selected without provider: k8s on the resource; a bare kind that matches
// only a native kind fails with the hint instead of being auto-upgraded.
// ResolveKind is resolveKind for callers outside emit that need the CRD a
// resource composes against (the manifest endpoints).
func ResolveKind(crds []schema.CRD, r blueprint.Resource, wantNamespaced bool) (schema.CRD, error) {
	return resolveKind(crds, r, wantNamespaced)
}

func resolveKind(crds []schema.CRD, r blueprint.Resource, wantNamespaced bool) (schema.CRD, error) {
	// Two providers name the strictly object-rooted family: "k8s" (vendored native
	// kinds) and a crds: source's file path (Validate pins those to a .yaml/.yml
	// suffix, which no OCI package ref can carry). All of their CRDs are
	// marked Native — the composed document IS the object.
	//
	// "cluster" (live-scan pseudo-provider, cluster.ProviderLabel) is NOT
	// purely object-rooted: a live cluster can serve both native Kubernetes CRDs
	// (c.Native == true) and Crossplane managed resources (c.IsManaged() == true).
	// It is resolved alongside managed candidates below.
	objectRooted := r.Provider == blueprint.NativeProvider ||
		strings.HasSuffix(r.Provider, ".yaml") || strings.HasSuffix(r.Provider, ".yml")
	if objectRooted {
		for _, c := range crds {
			if c.Native && c.Kind == r.Kind {
				return c, nil
			}
		}
		if r.Provider == blueprint.NativeProvider {
			return schema.CRD{}, fmt.Errorf("resource %q: kind %q is not one of the vendored native Kubernetes kinds (%s): "+
				"provider %q serves the subset pinned to Kubernetes %s", r.Name, r.Kind, strings.Join(k8s.KindNames(), ", "), blueprint.NativeProvider, k8s.Version)
		}
		return schema.CRD{}, fmt.Errorf("resource %q: kind %q not found in scanned source %q; "+
			"check the CRD manifest actually defines it", r.Name, r.Kind, r.Provider)
	}

	var fallback *schema.CRD
	var candidates []int
	var nativeCandidate *schema.CRD
	nativeExists := false

	for i := range crds {
		c := crds[i]
		if c.Kind != r.Kind {
			continue
		}
		if c.Native {
			nativeExists = true
			if r.Provider == "cluster" && nativeCandidate == nil {
				nativeCandidate = &crds[i]
			}
			continue
		}
		if !c.IsManaged() {
			continue
		}
		if c.Namespaced() == wantNamespaced {
			candidates = append(candidates, i)
		} else {
			fallback = &crds[i]
		}
	}

	if len(candidates) == 1 {
		if r.Provider != "" && !matchesProvider(crds[candidates[0]].Group, r.Provider) {
			return schema.CRD{}, fmt.Errorf("resource %q: kind %q not found in provider %q", r.Name, r.Kind, r.Provider)
		}
		return crds[candidates[0]], nil
	}
	if len(candidates) > 1 {
		// Disambiguate by provider name/group match
		for _, idx := range candidates {
			if r.Provider != "" && matchesProvider(crds[idx].Group, r.Provider) {
				return crds[idx], nil
			}
		}
		if r.Provider != "" {
			return schema.CRD{}, fmt.Errorf("resource %q: kind %q not found in provider %q", r.Name, r.Kind, r.Provider)
		}
		// Fallback to first candidate if no specific provider matched
		return crds[candidates[0]], nil
	}

	if r.Provider == "cluster" && nativeCandidate != nil {
		return *nativeCandidate, nil
	}

	scope := "cluster-scoped"
	if wantNamespaced {
		scope = "namespaced"
	}
	if fallback != nil {
		return schema.CRD{}, fmt.Errorf("kind %q: no %s variant found (only %s in %s); "+
			"a %s XRD needs the matching variant", r.Kind, scope, fallback.Scope, fallback.Group, scope)
	}
	if r.Provider == "cluster" {
		return schema.CRD{}, fmt.Errorf("resource %q: kind %q not found in scanned source %q; "+
			"check the CRD manifest actually defines it", r.Name, r.Kind, r.Provider)
	}
	if nativeExists {
		return schema.CRD{}, fmt.Errorf("kind %q not found in any cached provider, but a native Kubernetes "+
			"kind with that name exists; to compose the native %s, set provider: %s on the resource",
			r.Kind, r.Kind, blueprint.NativeProvider)
	}

	var allKindNames []string
	seen := make(map[string]bool)
	for _, c := range crds {
		if !seen[c.Kind] {
			seen[c.Kind] = true
			allKindNames = append(allKindNames, c.Kind)
		}
	}
	if s := closestPath(r.Kind, allKindNames); s != "" {
		return schema.CRD{}, fmt.Errorf("kind %q not found in any cached provider; did you mean %q?", r.Kind, s)
	}
	return schema.CRD{}, fmt.Errorf("kind %q not found in any cached provider; run cf provider add", r.Kind)
}

func matchesProvider(group, provider string) bool {
	if provider == "" || provider == blueprint.NativeProvider || provider == "cluster" {
		return true
	}
	p := provider
	if idx := strings.LastIndex(p, "/"); idx != -1 {
		p = p[idx+1:]
	}
	if idx := strings.Index(p, "@"); idx != -1 {
		p = p[:idx]
	}
	if idx := strings.Index(p, ":"); idx != -1 {
		p = p[:idx]
	}
	p = strings.TrimPrefix(p, "provider-")
	if p == "test" {
		return true
	}
	parts := strings.Split(p, "-")
	for _, part := range parts {
		if !strings.Contains(group, part) {
			return false
		}
	}
	return true
}
