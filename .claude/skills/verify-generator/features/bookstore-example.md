# Bookstore example

The checked-in bookstore example is real generator output: four protos, their generated `.pb.gw.ts` files, a hand-written `transport.ts` and `usage.ts` that exercise every documented call shape, and a strict `tsconfig.json`. Regenerating it in an isolated copy and typechecking the whole directory proves the current generator still produces the checked-in output and that the documented call sites still compile.

## Sub-features

- `example-regenerate` runs protoc over all four protos with `import_extension=.js` and produces the same four `.pb.gw.ts` files.
- `example-match` proves checked-in output equals current generator output (`diff -ru` is clean).
- `example-typecheck` compiles generated files, `transport.ts` and `usage.ts` under strict + `exactOptionalPropertyTypes` + `verbatimModuleSyntax`.
- `example-isolated` runs entirely in a scratch copy, leaving `.claude/skills/verify-generator/fixtures/bookstore/proto` untouched.

## How to get to it (user POV)

- Run `bash .claude/skills/verify-generator/fixtures/bookstore/generate.sh` from the repo root to regenerate next to the protos.
- Run `cd .claude/skills/verify-generator/fixtures/bookstore && npm run typecheck` to compile the example.

## Driving it with verify.sh

Preconditions:

- `verify.sh doctor` exits 0.
- A fresh `RUN` directory exists: `RUN=$(mktemp -d)`.

- **Copy the example.** Run `cp -r .claude/skills/verify-generator/fixtures/bookstore/proto .claude/skills/verify-generator/fixtures/bookstore/transport.ts .claude/skills/verify-generator/fixtures/bookstore/usage.ts .claude/skills/verify-generator/fixtures/bookstore/tsconfig.json .claude/skills/verify-generator/fixtures/bookstore/package.json "$RUN/"`. The run directory now has `proto/`, the hand-written TypeScript and the example's `tsconfig.json` and `package.json`.
- **Generate in place in the copy.** Run `bash .claude/skills/verify-generator/scripts/verify.sh gen "$RUN" "$RUN/proto" "$RUN/proto" "import_extension=.js" common/v1/money.proto bookstore/v1/types.proto bookstore/v1/bookstore.proto bookstore/v1/admin.proto`. `gen.log` records protoc exit 0; `generated-files.txt` lists all four `.pb.gw.ts` files.
- **Typecheck the example.** Run `bash .claude/skills/verify-generator/scripts/verify.sh typecheck "$RUN"`. It uses the copied `tsconfig.json`; `typecheck.log` records tsc exit 0.
- **Compare with checked-in output.** Run `diff -ru .claude/skills/verify-generator/fixtures/bookstore/proto "$RUN/proto"`. Exit 0 with no output means the checked-in `.pb.gw.ts` files match the current generator byte for byte. If it differs, the diff is the finding: either the generator changed and the example needs regenerating, or the generator regressed.
- **Proof.** Copy `$RUN/evidence/gen.log`, `typecheck.log`, `generated-files.txt` and the `diff` output to `bin/verify-artifacts/bookstore-example/<run-id>/`.

## Gotchas

- `.claude/skills/verify-generator/fixtures/bookstore/generate.sh` writes into the checked-in `.claude/skills/verify-generator/fixtures/bookstore/proto`; this recipe deliberately regenerates in `$RUN` so concurrent runs and `git status` stay clean. If you do run `generate.sh`, expect modified checked-in files and restore them before finishing.
- Copy `package.json` as well as `tsconfig.json`: `module: NodeNext` needs `"type": "module"` or `usage.ts` fails with `TS1286`.
- `usage.ts` calls `https://api.example.com` at runtime; do not execute it. `typecheck` is the proof for the example, while `execute` is for recording-transport drivers.
- The example's `tsconfig.json` includes `**/*.ts`; keep `driver.ts` out of this run directory or it will be typechecked against the example config too (it is harmless only if it compiles there).
- `diff -ru` compares the copied `.proto` files too; they are unchanged copies, so any diff is in `.pb.gw.ts` output.
