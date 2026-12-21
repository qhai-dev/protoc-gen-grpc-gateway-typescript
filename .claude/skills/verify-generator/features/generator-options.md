# Generator options and errors

Protoc parameters after `--ts_out=` shape the generated output (`use_proto_names`). Invalid parameters and annotations are reported as protoc generation errors, not plugin crashes: protoc exits 1 and prints `--ts_out: <message>`.

## Sub-features

- `opt-proto-names` `use_proto_names=true` emits proto field names in types and query keys; the default is lowerCamelCase derived from the proto field name (matching `protoc-gen-grpc-gateway-ts`).
- `opt-error` unknown or invalid parameters produce `--ts_out: <message>` with protoc exit 1.

## How to get to it (user POV)

- Pass comma-separated options in the `--ts_out=<param>:<out>` flag (or `ts_out` in `buf.gen.yaml`).
- Read the protoc error output when generation fails.

## Driving it with verify.sh

Preconditions:

- `verify.sh doctor` exits 0.
- A fresh `RUN` directory exists: `RUN=$(mktemp -d)` and `mkdir -p "$RUN/proto"`, then `cp -r .claude/skills/verify-generator/fixtures/bookstore/proto/. "$RUN/proto/"`.

- **Proto field names.** Run `bash .claude/skills/verify-generator/scripts/verify.sh gen "$RUN" "$RUN/proto" "$RUN/proto" "import_extension=.js,use_proto_names=true" common/v1/money.proto bookstore/v1/types.proto bookstore/v1/bookstore.proto`. `grep -n 'query.append("page_size"\|min_units' "$RUN/proto/bookstore/v1/bookstore.pb.gw.ts"` shows `query.append("page_size", String(request.page_size));` and `min_units?: number;`.
- **Invalid parameter.** Run `bash .claude/skills/verify-generator/scripts/verify.sh gen "$RUN" "$RUN/proto" "$RUN/bad" "use_proto_names=maybe" bookstore/v1/bookstore.proto` and with `no_such_param=1`. Each exits 1; `gen.log` contains `--ts_out: use_proto_names: expected true or false, got "maybe"` or `--ts_out: unknown parameter "no_such_param"`.
- **Proof.** Copy the `gen.log` files and the option-specific generated snippets to `bin/verify-artifacts/generator-options/<run-id>/`.

## Gotchas

- `verify.sh gen` overwrites `$RUN/evidence/gen.log` on every call; copy a log aside before running the next option if you need to keep it.
- The plugin exits 0 on user errors and reports them through `CodeGeneratorResponse.error`; protoc then exits 1. Assert on protoc exit code and the `--ts_out:` message, not on a plugin crash.
- RPCs without `google.api.http` (such as `Ping` in the bookstore fixture) are skipped with a comment; streaming methods are generated per method and client-only `ImportBooks` is skipped as client-streaming.
- Parameter values are case-sensitive and unknown names are rejected; do not invent aliases.
- `client_style`, `long_type`, `streaming`, `strict_http`, `emit_comments`, `additional_bindings`, `enum_style`, `empty_files`, `oneof_style`, `nested_name_separator` and `M<proto>=<module>` are no longer options and are rejected as unknown parameters.
