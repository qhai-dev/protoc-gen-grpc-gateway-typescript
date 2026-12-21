---
name: verify-generator
description: Drive the protoc-gen-grpc-gateway-typescript protoc plugin end to end — build the plugin, run protoc on a proto with google.api.http rules, typecheck the generated .pb.gw.ts with tsc, and execute the generated client against a recording HttpRequest — and capture evidence. Use when you need to prove a generator change works for a real proto user, not only in Go unit tests.
---

# Verify protoc-gen-grpc-gateway-typescript

The user-facing surface is the protoc plugin binary: a proto author runs `protoc --plugin=protoc-gen-ts=<bin> --ts_out=<params>:<out> ...` and gets one `.pb.gw.ts` per proto, then compiles it with TypeScript and calls the generated client. There is no server and no UI. `go test ./...` exercises internals; this skill exercises the real path: protoc → generated file → tsc → a real call through a recording `HttpRequest`.

All paths below are relative to the repo root. The helper resolves the repo root from its own location, so it works from any cwd.

## Launch

Prerequisites: Go, `protoc` (29.x here), Node 24, and TypeScript (`examples/axios/node_modules/typescript`; run `cd examples && pnpm install` once if missing). `google/api/annotations.proto` comes from `third_party/protoc-gen-grpc-gateway-ts/integration_tests`; protobuf well-known types come from the protoc install (override with `PROTOC_INCLUDE=/path/to/include`).

There is no long-running process. Each drive is a fresh, disposable run directory that holds its own proto copy, generated output, driver and evidence:

```sh
RUN=$(mktemp -d)
mkdir -p "$RUN/proto"
cp -r .claude/skills/verify-generator/fixtures/bookstore/proto/. "$RUN/proto/"
```

`verify.sh gen` builds the plugin from the current source into `bin/protoc-gen-grpc-gateway-typescript` on every call (the binary is gitignored). No step mutates the checked-in example: generation always writes into `$RUN`.

## Doctor

Run this first whenever anything looks off. It is read-only and exits non-zero when a prerequisite is missing.

```sh
bash .claude/skills/verify-generator/scripts/verify.sh doctor
```

Expected output names the repo path, the git revision (with `(dirty)` while you are mid-change — record it), `go`, `protoc`, both include directories, `node`, the `tsc` version, and whether the plugin binary exists. A missing `tsc` means run `cd examples && pnpm install`.

## Drive

The helper wraps protoc path conversion on Windows (MSYS paths must be passed to protoc as Windows paths, as `.claude/skills/verify-generator/fixtures/bookstore/generate.sh` does), logs the exact command, stdout/stderr and exit code, and lists generated files.

```sh
bash .claude/skills/verify-generator/scripts/verify.sh gen \
  "$RUN" "$RUN/proto" "$RUN/proto" "import_extension=.js" \
  bookstore/v1/bookstore.proto
```

Arguments: `<run-dir> <proto-root> <out-dir> <param> <proto>...`. `<proto>` names are relative to `<proto-root>`. Use `import_extension=.js` whenever a TypeScript driver will import the generated files under `module: NodeNext`. An empty parameter string (`""`) uses defaults.

Then typecheck every `.ts` in the run directory (uses `examples/axios/node_modules/typescript`, strict + `exactOptionalPropertyTypes` + `verbatimModuleSyntax`):

```sh
bash .claude/skills/verify-generator/scripts/verify.sh typecheck "$RUN"
```

Then execute a driver against a recording transport — no network, no server:

```ts
// $RUN/driver.ts
import { BookstoreService } from "./proto/bookstore/v1/bookstore.pb.gw.js";
import { Genre } from "./proto/bookstore/v1/types.pb.gw.js";
import type { HttpRequest, HttpRequestOptions } from "./proto/bookstore/v1/bookstore.pb.gw.js";

const calls: Array<Pick<HttpRequestOptions, "method" | "url" | "body">> = [];
const send: HttpRequest = async <T>(options: HttpRequestOptions): Promise<T> => {
  calls.push({ method: options.method, url: options.url, body: options.body });
  return {} as T;
};
const bookstore = new BookstoreService(send);

await bookstore.GetShelf({ shelf: "shelves/1" });
await bookstore.ListBooks({ shelf: "shelves/1", pageSize: 0, filter: { genre: Genre.GENRE_TECHNICAL } });
try {
  await bookstore.GetShelf({});
} catch (err) {
  console.log("error:", (err as Error).message);
}
console.log(JSON.stringify(calls, null, 2));
```

```sh
bash .claude/skills/verify-generator/scripts/verify.sh execute "$RUN" driver.ts
```

`execute` compiles the run directory to `$RUN/dist` and runs `node $RUN/dist/driver.js`; its log holds the tsc and node exit codes and the driver's stdout.

Error paths are driven the same way: an invalid parameter or annotation makes protoc exit 1 with `--ts_out: <message>` in `gen.log` (the plugin itself exits 0 and reports the error in `CodeGeneratorResponse.error`, which is what protoc and Buf expect). Example: `<param>` = `use_proto_names=maybe`.

See `features/README.md` for the feature map and one file per user-facing feature.

## Evidence

A proof is the command plus its observable result:

- `$RUN/evidence/gen.log` — exact protoc command, protoc output, exit code. Exit 0 on success; exit 1 with `--ts_out:` on a user error.
- `$RUN/evidence/generated-files.txt` — every `.pb.gw.ts` produced.
- `$RUN/evidence/typecheck.log` — tsc exit code and diagnostics.
- `$RUN/evidence/execute.log` — compiled and executed driver; the driver's stdout shows the actual URL, method and body each generated call sends.
- For the bookstore example, `diff -ru .claude/skills/verify-generator/fixtures/bookstore/proto "$RUN/proto"` proves the checked-in output matches the current generator.

Copy the evidence you are keeping to `bin/verify-artifacts/<feature>/<run-id>/` before cleanup (`bin/` is gitignored, so artifacts stay out of `git status` and survive teardown). Exercise the real user path: do not hand-edit generated files, do not replace protoc with a Go test, and assert the emitted URL/method/body, not only that a file exists. State the git revision and dirty state alongside the proof.

## Cleanup

Remove only the run directory this run created:

```sh
rm -rf "$RUN"
```

Never kill by process name (no process outlives a run). Never delete `bin/verify-artifacts/` — proof artifacts must outlive cleanup. Confirm the artifacts still exist after `rm -rf "$RUN"`.

## Helpers

`scripts/verify.sh` ships with this skill:

| Command | Purpose |
| --- | --- |
| `doctor` | Read-only prerequisite and revision check; non-zero when something is missing. |
| `build` | Build the plugin into `bin/protoc-gen-grpc-gateway-typescript`. |
| `gen <run-dir> <proto-root> <out-dir> <param> <proto>...` | Build plugin, run protoc, log command and output to `<run-dir>/evidence/gen.log`. |
| `typecheck <run-dir>` | Run tsc over `<run-dir>` (`tsconfig.json` if present, else a strict generated one); log to `evidence/typecheck.log`. |
| `execute <run-dir> <entry.ts>` | Emit to `<run-dir>/dist` and run `node dist/<entry>.js`; log to `evidence/execute.log`. |
