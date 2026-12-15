package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

const wireLockRelPath = "internal/protocol/v1_wire.lock"

// WireEndpointSpec captures the external /api/v1 wire contract of one Endpoint.
type WireEndpointSpec struct {
	Module string `json:"module"`
	Input  string `json:"input,omitempty"`
	Result string `json:"result,omitempty"`
}

// WireFieldSpec captures the JSON wire shape of one struct field.
type WireFieldSpec struct {
	Type     string `json:"type"`
	Optional bool   `json:"optional,omitempty"`
}

// WireSchemaSnapshot is the canonical /api/v1 wire contract stored in internal/protocol/v1_wire.lock.
type WireSchemaSnapshot struct {
	Version   int                            `json:"version"`
	Endpoints map[string]WireEndpointSpec    `json:"endpoints"`
	Slices    map[string]string              `json:"slices"`
	Structs   map[string]map[string]WireFieldSpec `json:"structs"`
	Enums     map[string][]string            `json:"enums,omitempty"`
}

var stateFeedSliceRoots = [][2]string{
	{"board", "BoardSlice"},
	{"sessions", "SessionsSlice"},
	{"collab", "CollabSlice"},
	{"inbox", "InboxSlice"},
	{"ops", "OpsSlice"},
	{"farm", "FarmFrame"},
}

// ExtractProtocolWireSchema extracts the /api/v1 endpoint, StateFeed slice, struct JSON field,
// and enum wire contract from a loaded package graph containing internal/protocol.
func ExtractProtocolWireSchema(pkgs []*packages.Package, modPrefix string) (*WireSchemaSnapshot, bool, error) {
	var protoPkg *packages.Package
	for _, p := range pkgs {
		if modPrefix != "" && relPkg(p.PkgPath, modPrefix) == "internal/protocol" {
			protoPkg = p
			break
		}
	}
	if protoPkg == nil || protoPkg.Types == nil {
		return nil, false, nil
	}

	snap := &WireSchemaSnapshot{
		Version:   1,
		Endpoints: extractEndpointSpecsAST(protoPkg),
		Slices:    make(map[string]string, len(stateFeedSliceRoots)),
		Structs:   make(map[string]map[string]WireFieldSpec),
		Enums:     make(map[string][]string),
	}

	enumConsts := collectStringEnumConstants(pkgs, modPrefix)
	queue := make([]*types.Named, 0, 128)
	visited := make(map[string]bool, 256)

	enqueueNamed := func(named *types.Named) {
		if named == nil || named.Obj() == nil || named.Obj().Pkg() == nil {
			return
		}
		if _, isStruct := named.Underlying().(*types.Struct); !isStruct {
			return
		}
		key := canonicalNamedKey(named, modPrefix)
		if key == "" || key == "time.Time" || visited[key] {
			return
		}
		visited[key] = true
		queue = append(queue, named)
	}

	resolveProtoRoot := func(spec string) (string, *types.Named) {
		trimmed := strings.TrimSpace(spec)
		if trimmed == "" {
			return "", nil
		}
		isVec := false
		if inner, ok := strings.CutPrefix(trimmed, "Vec<"); ok && strings.HasSuffix(inner, ">") {
			isVec = true
			trimmed = strings.TrimSpace(strings.TrimSuffix(inner, ">"))
		}
		switch trimmed {
		case "String", "string":
			if isVec {
				return "[]string", nil
			}
			return "string", nil
		case "bool", "Bool":
			if isVec {
				return "[]bool", nil
			}
			return "bool", nil
		}
		obj := protoPkg.Types.Scope().Lookup(trimmed)
		if obj == nil {
			if isVec {
				return "[]unknown:" + trimmed, nil
			}
			return "unknown:" + trimmed, nil
		}
		sig, named := wireTypeSignature(obj.Type(), modPrefix, enumConsts, snap.Enums, enqueueNamed)
		if isVec {
			return "[]" + sig, named
		}
		return sig, named
	}

	// Seed endpoints and normalize Input/Result to canonical wire signatures.
	for op, ep := range snap.Endpoints {
		if ep.Input != "" {
			sig, named := resolveProtoRoot(ep.Input)
			ep.Input = sig
			enqueueNamed(named)
		}
		if ep.Result != "" {
			sig, named := resolveProtoRoot(ep.Result)
			ep.Result = sig
			enqueueNamed(named)
		}
		snap.Endpoints[op] = ep
	}

	// Seed all 6 StateFeed slices.
	for _, pair := range stateFeedSliceRoots {
		sig, named := resolveProtoRoot(pair[1])
		if sig != "" {
			snap.Slices[pair[0]] = sig
		}
		enqueueNamed(named)
	}

	// BFS over all reachable wire structs.
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		key := canonicalNamedKey(cur, modPrefix)
		st, ok := cur.Underlying().(*types.Struct)
		if !ok {
			continue
		}
		fields := make(map[string]WireFieldSpec)
		collectStructWireFields(st, modPrefix, enumConsts, snap.Enums, enqueueNamed, fields)
		snap.Structs[key] = fields
	}

	return snap, true, nil
}

func collectStructWireFields(
	st *types.Struct,
	modPrefix string,
	enumConsts map[string][]string,
	usedEnums map[string][]string,
	enqueue func(*types.Named),
	dst map[string]WireFieldSpec,
) {
	for i := range st.NumFields() {
		f := st.Field(i)
		if !f.Exported() {
			continue
		}
		rawTag := reflect.StructTag(st.Tag(i)).Get("json")
		if rawTag == "-" {
			continue
		}
		tagName, tagOpts, _ := strings.Cut(rawTag, ",")
		if f.Embedded() && tagName == "" {
			emb := f.Type()
			if ptr, isPtr := emb.(*types.Pointer); isPtr {
				emb = ptr.Elem()
			}
			if embStruct, isStruct := emb.Underlying().(*types.Struct); isStruct {
				collectStructWireFields(embStruct, modPrefix, enumConsts, usedEnums, enqueue, dst)
				continue
			}
		}
		jsonName := tagName
		if jsonName == "" {
			jsonName = f.Name()
		}
		optional := hasJSONOpt(tagOpts, "omitempty") || hasJSONOpt(tagOpts, "omitzero")
		if _, isPtr := types.Unalias(f.Type()).(*types.Pointer); isPtr {
			optional = true
		}
		sig, named := wireTypeSignature(f.Type(), modPrefix, enumConsts, usedEnums, enqueue)
		enqueue(named)
		dst[jsonName] = WireFieldSpec{
			Type:     sig,
			Optional: optional,
		}
	}
}

func hasJSONOpt(opts, target string) bool {
	for part := range strings.SplitSeq(opts, ",") {
		if strings.TrimSpace(part) == target {
			return true
		}
	}
	return false
}

func wireTypeSignature(
	t types.Type,
	modPrefix string,
	enumConsts map[string][]string,
	usedEnums map[string][]string,
	enqueue func(*types.Named),
) (string, *types.Named) {
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		return wireTypeSignature(ptr.Elem(), modPrefix, enumConsts, usedEnums, enqueue)
	}
	if named, ok := t.(*types.Named); ok {
		key := canonicalNamedKey(named, modPrefix)
		switch key {
		case "encoding/json.RawMessage":
			return "json", nil
		case "time.Time":
			return "string", nil
		}
		if _, isStruct := named.Underlying().(*types.Struct); isStruct {
			// Generic wrapper types such as FiniteFloat / Secret / Optional unwrap or keep struct signature.
			if implsCustomJSONNumberOrString(named) != "" {
				return implsCustomJSONNumberOrString(named), nil
			}
			enqueue(named)
			return "struct:" + key, named
		}
		if vals, hasEnum := enumConsts[key]; hasEnum && len(vals) > 0 {
			usedEnums[key] = vals
			return "enum:" + key, nil
		}
		return wireTypeSignature(named.Underlying(), modPrefix, enumConsts, usedEnums, enqueue)
	}
	switch u := t.(type) {
	case *types.Basic:
		info := u.Info()
		switch {
		case info&types.IsBoolean != 0:
			return "bool", nil
		case info&types.IsString != 0:
			return "string", nil
		case info&(types.IsInteger|types.IsFloat) != 0:
			return "number", nil
		default:
			return u.Name(), nil
		}
	case *types.Slice:
		if basic, ok := types.Unalias(u.Elem()).(*types.Basic); ok && basic.Kind() == types.Byte {
			return "bytes", nil
		}
		elemSig, named := wireTypeSignature(u.Elem(), modPrefix, enumConsts, usedEnums, enqueue)
		enqueue(named)
		return "[]" + elemSig, nil
	case *types.Array:
		elemSig, named := wireTypeSignature(u.Elem(), modPrefix, enumConsts, usedEnums, enqueue)
		enqueue(named)
		return fmt.Sprintf("[%d]%s", u.Len(), elemSig), nil
	case *types.Map:
		kSig, _ := wireTypeSignature(u.Key(), modPrefix, enumConsts, usedEnums, enqueue)
		vSig, named := wireTypeSignature(u.Elem(), modPrefix, enumConsts, usedEnums, enqueue)
		enqueue(named)
		return fmt.Sprintf("map[%s]%s", kSig, vSig), nil
	case *types.Interface:
		return "any", nil
	case *types.Struct:
		return "inline_struct", nil
	default:
		return t.String(), nil
	}
}

func implsCustomJSONNumberOrString(named *types.Named) string {
	if named.Obj() == nil {
		return ""
	}
	switch named.Obj().Name() {
	case "FiniteFloat", "FiniteF64", "FiniteF32":
		return "number"
	}
	return ""
}

func canonicalNamedKey(named *types.Named, modPrefix string) string {
	if named == nil || named.Obj() == nil {
		return ""
	}
	pkg := named.Obj().Pkg()
	if pkg == nil {
		return named.Obj().Name()
	}
	rp := relPkg(pkg.Path(), modPrefix)
	if rp == "internal/protocol" {
		return named.Obj().Name()
	}
	if rp != "" {
		return rp + "." + named.Obj().Name()
	}
	return pkg.Path() + "." + named.Obj().Name()
}

func collectStringEnumConstants(pkgs []*packages.Package, modPrefix string) map[string][]string {
	raw := make(map[string]map[string]bool)
	for _, p := range pkgs {
		if p.Types == nil {
			continue
		}
		rp := relPkg(p.PkgPath, modPrefix)
		if rp != "internal/protocol" && !strings.HasPrefix(rp, "pkg/") {
			continue
		}
		scope := p.Types.Scope()
		for _, name := range scope.Names() {
			c, ok := scope.Lookup(name).(*types.Const)
			if !ok || !c.Exported() || c.Val().Kind() != constant.String {
				continue
			}
			named, ok := types.Unalias(c.Type()).(*types.Named)
			if !ok {
				continue
			}
			key := canonicalNamedKey(named, modPrefix)
			if raw[key] == nil {
				raw[key] = make(map[string]bool)
			}
			raw[key][constant.StringVal(c.Val())] = true
		}
	}
	out := make(map[string][]string, len(raw))
	for k, set := range raw {
		vals := slices.Sorted(maps.Keys(set))
		out[k] = vals
	}
	return out
}

func isEndpointCompositeLit(protoPkg *packages.Package, cl *ast.CompositeLit) bool {
	if ident, ok := cl.Type.(*ast.Ident); ok && ident.Name == "Endpoint" {
		return true
	}
	if protoPkg.TypesInfo != nil {
		if tv, ok := protoPkg.TypesInfo.Types[cl]; ok && tv.Type != nil {
			if named, isNamed := types.Unalias(tv.Type).(*types.Named); isNamed && named.Obj() != nil && named.Obj().Name() == "Endpoint" {
				return true
			}
		}
	}
	return false
}

func extractEndpointSpecsAST(protoPkg *packages.Package) map[string]WireEndpointSpec {
	endpoints := make(map[string]WireEndpointSpec)
	for _, file := range protoPkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			cl, ok := n.(*ast.CompositeLit)
			if !ok || !isEndpointCompositeLit(protoPkg, cl) {
				return true
			}
			var op string
			var spec WireEndpointSpec
			for _, elt := range cl.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				kIdent, ok := kv.Key.(*ast.Ident)
				if !ok {
					continue
				}
				lit, ok := kv.Value.(*ast.BasicLit)
				if !ok {
					continue
				}
				val, err := strconv.Unquote(lit.Value)
				if err != nil {
					continue
				}
				switch kIdent.Name {
				case "Op":
					op = strings.TrimSpace(val)
				case "Module":
					spec.Module = strings.TrimSpace(val)
				case "Input":
					spec.Input = strings.TrimSpace(val)
				case "Result":
					spec.Result = strings.TrimSpace(val)
				}
			}
			if op != "" {
				endpoints[op] = spec
			}
			return true
		})
	}
	return endpoints
}

// LoadWireLock loads internal/protocol/v1_wire.lock when present.
func LoadWireLock(root string) (*WireSchemaSnapshot, bool, error) {
	path := filepath.Join(root, filepath.FromSlash(wireLockRelPath))
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	var snap WireSchemaSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, false, fmt.Errorf("parse %s: %w", wireLockRelPath, err)
	}
	return &snap, true, nil
}

// WriteWireLock writes internal/protocol/v1_wire.lock atomically with deterministic sorted keys.
func WriteWireLock(root string, snap *WireSchemaSnapshot) error {
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dst := filepath.Join(root, filepath.FromSlash(wireLockRelPath))
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// CheckWireCompat verifies that current preserves backwards-compatibility with baseline on /api/v1.
// Additive endpoints, additive fields, and additive enum values are allowed; removals and wire-type
// mutations emit [v1-wire-compat] violations.
func CheckWireCompat(baseline, current *WireSchemaSnapshot) []Violation {
	if baseline == nil || current == nil {
		return nil
	}
	var out []Violation
	const fixMsg = "Keep external HTTP /api/v1 backwards-compatible (add new optional fields/endpoints instead of removing or mutating existing ones); run `ward wire --write-lock` only for intentional additive updates."

	for _, op := range slices.Sorted(maps.Keys(baseline.Endpoints)) {
		baseEp := baseline.Endpoints[op]
		curEp, ok := current.Endpoints[op]
		if !ok {
			out = append(out, Violation{
				Rule:    "v1-wire-compat",
				File:    wireLockRelPath,
				Message: fmt.Sprintf("/api/v1 endpoint %q was removed", op),
				Fix:     fixMsg,
			})
			continue
		}
		if baseEp.Input != curEp.Input {
			out = append(out, Violation{
				Rule:    "v1-wire-compat",
				File:    wireLockRelPath,
				Message: fmt.Sprintf("/api/v1 endpoint %q changed Input wire type from %q to %q", op, baseEp.Input, curEp.Input),
				Fix:     fixMsg,
			})
		}
		if baseEp.Result != curEp.Result {
			out = append(out, Violation{
				Rule:    "v1-wire-compat",
				File:    wireLockRelPath,
				Message: fmt.Sprintf("/api/v1 endpoint %q changed Result wire type from %q to %q", op, baseEp.Result, curEp.Result),
				Fix:     fixMsg,
			})
		}
	}

	for _, sliceName := range slices.Sorted(maps.Keys(baseline.Slices)) {
		baseType := baseline.Slices[sliceName]
		curType, ok := current.Slices[sliceName]
		if !ok || curType != baseType {
			out = append(out, Violation{
				Rule:    "v1-wire-compat",
				File:    wireLockRelPath,
				Message: fmt.Sprintf("StateFeed slice %q changed root wire type from %q to %q", sliceName, baseType, curType),
				Fix:     fixMsg,
			})
		}
	}

	for _, stName := range slices.Sorted(maps.Keys(baseline.Structs)) {
		baseFields := baseline.Structs[stName]
		curFields, ok := current.Structs[stName]
		if !ok {
			// Only flag missing struct if it is still reachable or was deleted without alias; if unreachable because unused, endpoint check already caught root changes.
			continue
		}
		for _, fieldName := range slices.Sorted(maps.Keys(baseFields)) {
			bf := baseFields[fieldName]
			cf, hasField := curFields[fieldName]
			if !hasField {
				out = append(out, Violation{
					Rule:    "v1-wire-compat",
					File:    wireLockRelPath,
					Message: fmt.Sprintf("wire struct %s removed or renamed JSON field %q (was %s)", stName, fieldName, bf.Type),
					Fix:     fixMsg,
				})
				continue
			}
			if !compatibleFieldWireType(bf.Type, cf.Type) {
				out = append(out, Violation{
					Rule:    "v1-wire-compat",
					File:    wireLockRelPath,
					Message: fmt.Sprintf("wire struct %s.%s changed wire type from %q to %q", stName, fieldName, bf.Type, cf.Type),
					Fix:     fixMsg,
				})
			}
		}
	}

	for _, enumName := range slices.Sorted(maps.Keys(baseline.Enums)) {
		baseVals := baseline.Enums[enumName]
		curVals, ok := current.Enums[enumName]
		if !ok {
			continue
		}
		for _, v := range baseVals {
			if !slices.Contains(curVals, v) {
				out = append(out, Violation{
					Rule:    "v1-wire-compat",
					File:    wireLockRelPath,
					Message: fmt.Sprintf("wire enum %s removed constant %q", enumName, v),
					Fix:     fixMsg,
				})
			}
		}
	}

	return out
}

func compatibleFieldWireType(oldSig, newSig string) bool {
	if oldSig == newSig {
		return true
	}
	// Promoting a plain string to a string-backed enum (or vice versa) preserves wire JSON string compatibility.
	if (oldSig == "string" && strings.HasPrefix(newSig, "enum:")) ||
		(strings.HasPrefix(oldSig, "enum:") && newSig == "string") {
		return true
	}
	return false
}

func checkProtocolWireLock(absRoot string, pkgs []*packages.Package, modPrefix string, report *GuardReport) {
	baseline, hasLock, err := LoadWireLock(absRoot)
	if err != nil {
		report.Violations = append(report.Violations, Violation{
			Rule:    "v1-wire-compat",
			File:    wireLockRelPath,
			Message: err.Error(),
		})
		return
	}
	if !hasLock {
		return
	}
	current, hasProto, err := ExtractProtocolWireSchema(pkgs, modPrefix)
	if err != nil {
		report.Violations = append(report.Violations, Violation{
			Rule:    "v1-wire-compat",
			File:    wireLockRelPath,
			Message: err.Error(),
		})
		return
	}
	if !hasProto {
		return
	}
	report.Violations = append(report.Violations, CheckWireCompat(baseline, current)...)
}

func runWireCommand(root string, patterns []string, cfg GuardConfig, asJSON, writeLock bool) int {
	if len(patterns) == 0 {
		patterns = []string{"./internal/protocol/..."}
	}
	absRoot, _, pkgs, err := LoadWardPackages(root, patterns)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward wire load error: %v\n", err)
		return 2
	}
	modPrefix := cfg.ModulePrefix
	for _, p := range pkgs {
		if p.Module != nil && p.Module.Path != "" {
			modPrefix = p.Module.Path
			break
		}
	}
	current, ok, err := ExtractProtocolWireSchema(pkgs, modPrefix)
	if err != nil || !ok {
		fmt.Fprintf(os.Stderr, "ward wire: internal/protocol not found in loaded packages\n")
		return 2
	}
	if writeLock {
		if err := WriteWireLock(absRoot, current); err != nil {
			fmt.Fprintf(os.Stderr, "ward wire --write-lock error: %v\n", err)
			return 2
		}
		fmt.Printf("ward wire: wrote %s (%d endpoints, %d slices, %d structs, %d enums)\n",
			wireLockRelPath, len(current.Endpoints), len(current.Slices), len(current.Structs), len(current.Enums))
		return 0
	}
	baseline, hasLock, err := LoadWireLock(absRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward wire error: %v\n", err)
		return 2
	}
	var violations []Violation
	if hasLock {
		violations = CheckWireCompat(baseline, current)
	}
	if asJSON {
		writeJSONStdout(struct {
			Endpoints  int         `json:"endpoints"`
			Slices     int         `json:"slices"`
			Structs    int         `json:"structs"`
			Enums      int         `json:"enums"`
			Violations []Violation `json:"violations"`
		}{
			Endpoints:  len(current.Endpoints),
			Slices:     len(current.Slices),
			Structs:    len(current.Structs),
			Enums:      len(current.Enums),
			Violations: violations,
		})
	} else {
		for _, v := range violations {
			fmt.Fprintln(os.Stderr, v.String())
		}
		fmt.Printf("ward wire: %d endpoints, %d slices, %d structs, %d enums, %d compat violations\n",
			len(current.Endpoints), len(current.Slices), len(current.Structs), len(current.Enums), len(violations))
	}
	if len(violations) > 0 {
		return 1
	}
	return 0
}
