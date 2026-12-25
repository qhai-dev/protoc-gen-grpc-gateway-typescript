package plugin

import (
	"fmt"
	"path"
	"strings"

	"github.com/iancoleman/strcase"
)

const (
	pluginName      = "protoc-gen-grpc-gateway-typescript"
	contractVersion = "v2"
)

// fieldName returns the property name emitted for a proto field: lowerCamelCase
// derived from the proto field name, not the descriptor's json_name.
func fieldName(protoName string) string {
	return strcase.ToLowerCamel(protoName)
}

// fileBase returns the proto path with the .proto suffix removed.
func fileBase(protoPath string) string {
	return strings.TrimSuffix(protoPath, ".proto")
}

// outputFile returns the generated file path for a proto path.
func outputFile(protoPath string) string {
	return fileBase(protoPath) + ".pb.gw.ts"
}

// importPath returns the module specifier and namespace alias used to import
// the generated file for targetProto from the file at sourceProto.
func importPath(sourceProto, targetProto string) (spec, alias string, ok bool) {
	alias = importAlias(targetProto)
	if skipProto(targetProto) {
		return "", "", false
	}
	return relativeImport(fileBase(sourceProto)+".ts", outputFile(targetProto)), alias, true
}

func relativeImport(sourceFile, targetFile string) string {
	return relativePath(path.Dir(sourceFile), targetFile)
}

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

// importAlias derives the namespace import alias from the target proto's base
// name: user/v1/address.proto -> address.
func importAlias(protoPath string) string {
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

// isReservedIdentifier reports whether name is a TypeScript keyword that cannot
// be declared at module scope, in either the type or the value namespace.
func isReservedIdentifier(name string) bool {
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

// isReservedTypeName reports whether name is a keyword or a TypeScript
// primitive type name that cannot be declared as a type alias.
func isReservedTypeName(name string) bool {
	return reservedDeclarations[name] || reservedTypeAliases[name]
}

var reservedTypeAliases = map[string]bool{
	"any": true, "bigint": true, "boolean": true, "never": true,
	"number": true, "object": true, "string": true, "symbol": true,
	"undefined": true, "unknown": true,
}

// skipProto reports whether a proto file is deliberately outside the generated
// set: the well-known type files the generator inlines and the google.api
// annotation descriptors.
func skipProto(protoPath string) bool {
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

// header renders the stable file banner.
func header(protoPath string) string {
	return fmt.Sprintf(
		"// Code generated by %s. DO NOT EDIT.\n// @grpc-gateway-typescript-contract: %s\n// source: %s\n",
		pluginName, contractVersion, protoPath,
	)
}
