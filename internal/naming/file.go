package naming

import (
	"fmt"
	"path"
	"strings"

	"github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/config"
)

// FileBase returns the proto path with the .proto suffix removed. This is the
// single anchor for every output path and import path in the naming.
//
//	user/v1/user.proto -> user/v1/user
func FileBase(protoPath string) string {
	return strings.TrimSuffix(protoPath, ".proto")
}

// OutputSuffix is the fixed suffix of every generated file. It mirrors
// protoc-gen-grpc-gateway's .pb.gw.go: a proto maps to user/v1/user.pb.gw.ts,
// which holds the messages and the HTTP client for the grpc-gateway routes
// declared in that proto.
const OutputSuffix = ".pb.gw.ts"

// OutputFile returns the generated file path for a proto path.
func OutputFile(protoPath string) string {
	return FileBase(protoPath) + OutputSuffix
}

// ImportPath returns the module specifier and namespace alias used to import
// the generated file for targetProto from the file at sourceProto.
//
// It returns ok=false for proto files that must never be generated or imported:
// well-known types are inlined as TypeScript primitives, and the google.api
// descriptors exist only to carry annotations.
func ImportPath(o *config.Options, sourceProto, targetProto string) (spec, alias string, ok bool) {
	alias = ImportAlias(targetProto)
	if module, mapped := o.ModuleMap[targetProto]; mapped {
		// An explicit mapping overrides the default skip list, so a non-inlined
		// google API or protobuf type can live in an external module.
		// Package specifiers never get the relative import extension.
		return module, alias, true
	}
	if SkipProto(targetProto) {
		return "", "", false
	}
	return relativeImport(o, sourceProto, OutputFile(targetProto)), alias, true
}

// relativeImport builds a relative module specifier.
//
// import_extension exists for NodeNext, where the TypeScript source file
// `address.pb.gw.ts` is imported as `./address.pb.gw.js`: the emitted specifier
// must name the runtime file, not the source file. So only the `.ts` extension
// is replaced, never the whole configured suffix: `user.client.ts` with
// import_extension=.js becomes `user.client.js`, and a naive whole-suffix trim
// would have produced `user.js`.
//
// With an empty import_extension the specifier is extensionless, which is what
// bundler-style resolution (`moduleResolution: bundler`) expects.
func relativeImport(o *config.Options, sourceProto, targetFile string) string {
	target := strings.TrimSuffix(targetFile, ".ts") + o.ImportExtension
	return relativePath(path.Dir(FileBase(sourceProto)+".ts"), target)
}

// relativePath builds a `./`-prefixed relative module specifier from one
// directory to another file.
func relativePath(fromFileDir, target string) string {
	from := splitDir(fromFileDir)
	to := splitDir(path.Dir(target))

	common := 0
	for common < len(from) && common < len(to) && from[common] == to[common] {
		common++
	}

	parts := make([]string, 0, len(from)-common+len(to)-common+1)
	for i := common; i < len(from); i++ {
		parts = append(parts, "..")
	}
	parts = append(parts, to[common:]...)
	parts = append(parts, path.Base(target))

	joined := path.Join(parts...)
	// path.Join keeps leading "..", so only prefix "./" for sibling or deeper
	// paths. A specifier like "./../x" is valid but noise.
	if strings.HasPrefix(joined, "..") {
		return joined
	}
	return "./" + joined
}

func splitDir(dir string) []string {
	if dir == "." || dir == "" {
		return nil
	}
	return strings.Split(dir, "/")
}

// ImportAlias derives the namespace import alias from the target proto's base
// name: user/v1/address.proto -> address. Files sharing a base name are
// disambiguated by the plan's import table (codegen.ImportSet) when they are
// both imported into the same output file.
func ImportAlias(protoPath string) string {
	base := strings.TrimSuffix(path.Base(protoPath), ".proto")

	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	alias := b.String()
	if alias == "" || (alias[0] >= '0' && alias[0] <= '9') {
		alias = "_" + alias
	}
	if reservedAliases[alias] {
		alias += "_"
	}
	return alias
}

// reservedAliases cannot be used as an import namespace identifier in both
// value and type positions. The list includes TypeScript keywords and type
// operators such as readonly, keyof, infer and unique.
var reservedAliases = map[string]bool{
	"abstract": true, "accessor": true, "any": true, "as": true,
	"asserts": true, "async": true, "await": true, "bigint": true,
	"boolean": true, "break": true, "case": true, "catch": true,
	"class": true, "const": true, "constructor": true, "continue": true,
	"debugger": true, "declare": true, "default": true, "delete": true,
	"do": true, "else": true, "enum": true, "export": true, "extends": true,
	"false": true, "finally": true, "for": true, "from": true,
	"function": true, "get": true, "global": true, "if": true,
	"implements": true, "import": true, "in": true, "infer": true,
	"instanceof": true, "interface": true, "is": true, "keyof": true,
	"let": true, "module": true, "namespace": true, "never": true,
	"new": true, "null": true, "number": true, "object": true, "of": true,
	"out": true, "override": true, "package": true, "private": true,
	"protected": true, "public": true, "readonly": true, "require": true,
	"return": true, "satisfies": true, "set": true, "static": true,
	"string": true, "super": true, "switch": true, "symbol": true,
	"this": true, "throw": true, "true": true, "try": true, "type": true,
	"typeof": true, "undefined": true, "unique": true, "unknown": true,
	"using": true, "var": true, "void": true, "while": true, "with": true,
	"yield": true,
}

// IsReservedIdentifier reports whether name is a TypeScript keyword that cannot
// be declared at module scope, in either the type or the value namespace.
// Contextual words such as get, set, from or type are valid declaration names
// and are not included.
func IsReservedIdentifier(name string) bool {
	return reservedDeclarations[name]
}

var reservedDeclarations = map[string]bool{
	"await": true, "break": true, "case": true, "catch": true,
	"class": true, "const": true, "continue": true, "debugger": true,
	"default": true, "delete": true, "do": true, "else": true,
	"enum": true, "export": true, "extends": true, "false": true,
	"finally": true, "for": true, "function": true, "if": true,
	"implements": true, "import": true, "in": true, "instanceof": true,
	"interface": true, "let": true, "new": true, "null": true,
	"package": true, "private": true, "protected": true, "public": true,
	"return": true, "static": true, "super": true, "switch": true,
	"this": true, "throw": true, "true": true, "try": true,
	"typeof": true, "var": true, "void": true, "while": true,
	"with": true, "yield": true,
}

// IsReservedTypeName reports whether name is a keyword or a TypeScript
// primitive type name that cannot be declared as a type alias.
func IsReservedTypeName(name string) bool {
	return reservedDeclarations[name] || reservedTypeAliases[name]
}

var reservedTypeAliases = map[string]bool{
	"any": true, "bigint": true, "boolean": true, "never": true,
	"number": true, "object": true, "string": true, "symbol": true,
	"undefined": true, "unknown": true,
}

// SkipProto reports whether a proto file is deliberately outside the generated
// set. The listed files are the well-known type files the generator inlines and
// the google.api annotation descriptors. Other google/api and google/protobuf
// protos are ordinary files: they can be generated, or mapped to an external
// module with M<proto>=<module>.
func SkipProto(protoPath string) bool {
	return skippedProtos[protoPath]
}

var skippedProtos = map[string]bool{
	"google/protobuf/any.proto":        true,
	"google/protobuf/duration.proto":   true,
	"google/protobuf/empty.proto":      true,
	"google/protobuf/field_mask.proto": true,
	"google/protobuf/struct.proto":     true,
	"google/protobuf/timestamp.proto":  true,
	"google/protobuf/wrappers.proto":   true,
	"google/api/annotations.proto":     true,
	"google/api/http.proto":            true,
	"google/api/httpbody.proto":        true,
}

// Header renders the stable file banner. No timestamps, no absolute paths: two
// runs over the same input must produce byte-identical files.
func Header(pluginName, protoPath string) string {
	return fmt.Sprintf(
		"// Code generated by %s. DO NOT EDIT.\n// @grpc-gateway-typescript-contract: %s\n// source: %s\n",
		pluginName, ContractVersion, protoPath,
	)
}
