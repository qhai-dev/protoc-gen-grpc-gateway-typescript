# Generator verification map

This directory is the maintained source for verifying the user-facing behavior of protoc-gen-grpc-gateway-typescript. Read the index before driving the plugin, then use the matching feature file as the recipe.

## Baseline preconditions

- Run from the repo root; every path is relative to it.
- `bash .claude/skills/verify-generator/scripts/verify.sh doctor` exits 0. A `(dirty)` revision is expected while verifying a change; record the revision with the proof.
- Each run uses its own disposable run directory (`RUN=$(mktemp -d)`) holding a copy of `.claude/skills/verify-generator/fixtures/bookstore/proto/` and any driver. Never generate into the fixture proto directory during verification.
- `examples/axios/node_modules/typescript` exists (`cd examples && pnpm install` once if missing).
- The helper builds the plugin from current source on every `gen`, so the run always reflects the working tree.

## Driving conventions

- Start every recipe from the baseline state unless its preconditions say otherwise.
- Generate with parameter `import_extension=.js` whenever a driver imports the output under `module: NodeNext`.
- Call generated methods with a recording `HttpRequest` (`send`) that pushes `{method, url, body}` and returns `{} as T`; no network is used.
- Treat every command as literal. Keep quoted strings unchanged.
- Capture evidence from `$RUN/evidence/`: `gen.log`, `generated-files.txt`, `typecheck.log`, `execute.log`.
- Copy evidence to `bin/verify-artifacts/<feature>/<run-id>/` before cleanup; never delete that directory.

## Proof and skip reporting

- Capture the user action (the protoc invocation and driver call) and the resulting state (generated file, tsc exit, emitted URL/method/body), not only that a file appeared.
- For error paths, proof is protoc exit 1 with `--ts_out: <message>` in `gen.log`.
- Record the feature ID and entry point used with every artifact.
- Report an unreachable path with the attempted command and the unmet precondition.
- Do not report a skipped entry point as verified through a different path.

## Feature entry contract

Each feature file starts with an H1 title and one paragraph describing the user-visible behavior. It then uses exactly four H2 sections in this order.

1. `Sub-features` lists short IDs with one line for each behavior.
2. `How to get to it (user POV)` lists every user entry point.
3. `Driving it with verify.sh` starts with `Preconditions:` and uses labeled bullets that pair each user action with an exact command and observable result.
4. `Gotchas` lists traps that can waste or invalidate a verification run.

## Features

- [HTTP paths and query parameters](./http-paths-and-query.md) covers path variable interpolation, encoding, multi-segment and fixed segments, custom verbs, required-path errors, and every query binding shape.
- [Request bodies and additional bindings](./http-bodies-and-bindings.md) covers `body: "*"`, field bodies, `response_body`, `additional_bindings`, fixed-segment methods and `google.protobuf.Empty` responses.
- [TypeScript types](./typescript-types.md) covers messages, enums, oneofs, `optional`, maps, well-known types, cross-file imports, JSDoc and skipped RPC comments.
- [Generator options and errors](./generator-options.md) covers the protoc parameters that change output and user-error reporting.
- [Bookstore example](./bookstore-example.md) covers regenerating the full example in isolation, typechecking it with `usage.ts`, and proving checked-in output matches the generator.
