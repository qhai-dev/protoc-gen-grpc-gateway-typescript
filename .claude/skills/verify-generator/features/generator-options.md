# Generator options and errors

Protoc parameters after `--ts_out=` shape the generated output (`use_proto_names`, `long_type`, `enum_style`, `oneof_style`, `additional_bindings`, `emit_comments`, `streaming`, `strict_http`, `M<proto>=<module>`). Invalid parameters and annotations are reported as protoc generation errors, not plugin crashes: protoc exits 1 and prints `--ts_out: <message>`.

## Sub-features

- `opt-proto-names` `use_proto_names=true` emits proto field names in types and query keys.
- `opt-long-type` `long_type=number` emits 64-bit integers as `number` instead of `string`.
- `opt-enum-style` `enum_style=const` emits a const object instead of a string union.
- `opt-oneof-style` `oneof_style=flat` emits plain optional members instead of a union.
- `opt-bindings` `additional_bindings=ignore` keeps only the primary binding.
- `opt-comments` `emit_comments=false` drops proto leading comments from generated JSDoc.
- `opt-streaming` `streaming=generate` (default) emits server and bidi streaming methods; `skip` leaves a comment; `error` turns streaming RPCs into generation errors.
- `opt-strict-http` `strict_http=true` turns RPCs without `google.api.http` into generation errors.
- `opt-error` unknown or invalid parameters produce `--ts_out: <message>` with protoc exit 1.

## How to get to it (user POV)

- Pass comma-separated options in the `--ts_out=<param>:<out>` flag (or `ts_out` in `buf.gen.yaml`).
- Read the protoc error output when generation fails.

## Driving it with verify.sh

Preconditions:

- `verify.sh doctor` exits 0.
- A fresh `RUN` directory exists: `RUN=$(mktemp -d)` and `mkdir -p "$RUN/proto"`, then `cp -r .claude/skills/verify-generator/fixtures/bookstore/proto/. "$RUN/proto/"`.

- **Proto field names.** Run `bash .claude/skills/verify-generator/scripts/verify.sh gen "$RUN" "$RUN/proto" "$RUN/proto" "import_extension=.js,use_proto_names=true" common/v1/money.proto bookstore/v1/types.proto bookstore/v1/bookstore.proto`. `grep -n 'query.append("page_size"\|min_units' "$RUN/proto/bookstore/v1/bookstore.pb.gw.ts"` shows `query.append("page_size", String(request.page_size));` and `min_units?: string;`.
- **Other shape options.** Generate `common/v1/money.proto bookstore/v1/types.proto bookstore/v1/bookstore.proto` into separate output dirs with `enum_style=const`, `oneof_style=flat`, `additional_bindings=ignore`, `emit_comments=false`, `long_type=number`. Observable results: `types.pb.gw.ts` starts `export const Genre = {`; `Book` becomes a plain object with optional fields instead of a union; `grep -c "GetBookBinding2"` prints `0`; `emit_comments=false` leaves no JSDoc comment blocks (only the generated header and declarations); `bookstore.pb.gw.ts` contains `minUnits?: number;`.
- **Streaming error.** Run `bash .claude/skills/verify-generator/scripts/verify.sh gen "$RUN" "$RUN/proto" "$RUN/err" "streaming=error" bookstore/v1/bookstore.proto`. Helper exits 1; `evidence/gen.log` contains `--ts_out: bookstore.v1.BookstoreService.WatchBooks: streaming RPCs are disabled (streaming=error)` and `exit: 1`.
- **Strict HTTP error.** Run `bash .claude/skills/verify-generator/scripts/verify.sh gen "$RUN" "$RUN/proto" "$RUN/strict" "strict_http=true" bookstore/v1/bookstore.proto`. Helper exits 1; `evidence/gen.log` contains `--ts_out: bookstore.v1.BookstoreService.Ping: missing google.api.http annotation (strict_http=true)`.
- **Invalid parameter.** Run `bash .claude/skills/verify-generator/scripts/verify.sh gen "$RUN" "$RUN/proto" "$RUN/bad" "long_type=bigint" bookstore/v1/bookstore.proto` and with `no_such_param=1`. Each exits 1; `gen.log` contains `--ts_out: long_type must be string or number, got "bigint"` or `--ts_out: unknown parameter "no_such_param"`.
- **Proof.** Copy the `gen.log` files and the option-specific generated snippets to `bin/verify-artifacts/generator-options/<run-id>/`.

## Gotchas

- `verify.sh gen` overwrites `$RUN/evidence/gen.log` on every call; copy a log aside before running the next option if you need to keep it.
- The plugin exits 0 on user errors and reports them through `CodeGeneratorResponse.error`; protoc then exits 1. Assert on protoc exit code and the `--ts_out:` message, not on a plugin crash.
- `streaming=error` and `strict_http=true` fail on the bookstore fixture by design (it contains `WatchBooks`, `ImportBooks` and `Ping`); a clean exit 0 there would be a regression. With the default `streaming=generate`, unannotated `WatchBooks` is skipped for its missing rule and client-only `ImportBooks` is skipped as client-streaming.
- Parameter values are case-sensitive and unknown names are rejected; do not invent aliases.
- `client_style` is no longer an option and is rejected as an unknown parameter.
