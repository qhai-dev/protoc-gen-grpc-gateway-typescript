---
name: verify-http-binding-partition
description: "Formally verify the HTTP binding partition property of protoc-gen-grpc-gateway-typescript: no request field bound to the URL path or request body is also emitted as a query parameter. Use when a change touches internal/httprule (template parsing, rule validation, query leaf collection), internal/model (binding and access resolution), or the client renderer's URL and query emission, or when asked to prove the generator never duplicates path/body fields in the query string."
---

# Verify the HTTP binding partition

**Property (P):** For every generated HTTP binding, no request field emitted as a query parameter is the same field as, or a descendant or ancestor of, a field bound to the URL path or sent as the request body.

**Harm if broken:** The generated client sends the field's value twice — in the URL path or JSON body and again in the query string. The gateway reads the query copy too, so a request can be overridden, rejected, or routed with stale values; a server-side filter can see a query parameter the caller never meant to send.

Field identity is the resolved TypeScript access chain the client renderer emits (`model.Access.Hops`), so the property is about fields, not spellings: `book_id`, `bookId` and `use_proto_names=true` all name the same field.

## Run the check

```sh
go test -count=1 ./internal/verify
```

Deterministic, about 1 second. It runs the clean seed corpus of `FuzzQueryExcludesPathAndBody` and `TestJSONNameSpellingFindings` (the current findings, see below).

Extended exploration over generated inputs:

```sh
go test -count=1 ./internal/verify -run '^$' -fuzz FuzzQueryExcludesPathAndBody -fuzztime 20s
```

Reproducible with Go 1.27.3 (the module requires Go 1.23; dependencies are pinned in `go.sum`). A 20-second run performs roughly 100k executions. Fuzzing is bounded by `-fuzztime`: it explores generated inputs, it is not an exhaustive proof of all possible descriptors.

## What the check exercises

`internal/verify/partition_fuzz_test.go` builds a fixed synthetic proto — `Req` with top-level scalars, snake_case fields with camelCase JSON names (`book_id`/`bookId`, `user.display_name`/`user.displayName`), nested messages, repeated, map, enum and `google.protobuf.Timestamp` — and a service method whose `google.api.http` path and body strings come from the fuzzer (plus `use_proto_names`). Each input runs through:

1. `plugin.Handle` (`internal/plugin/run.go`) — parameter parsing, `prepareRequest`, `protogen.Options.New`, response assembly.
2. `model.NewBuilder(cfg).Build(p)` — the exact call `generator.GenerateAll` makes (`internal/generator/pipeline.go`), with `cfg := config.Default()` parsed by `plugin.Handle`; it runs `httprule.Rules` → canonicalization (`resolveFields` / `canonicalTemplate` / `canonicalFieldPath`) → `QueryLeaves` / `ResolveAccess` and fills `Binding.Segments`, `Binding.PathVariables`, `BodyAccess` and `QueryFields`. `plan.Build` and the renderer consume this resolved model without re-resolving fields.
3. `checkPartition` — compares every `QueryField.Access.Hops` against every `PathVariable.Access.Hops` and `BodyAccess.Hops`; a prefix relation in either direction is a violation.

A rule the real validator rejects (invalid template, unknown field, invalid body path) counts as a pass: rejection is the documented behavior, not a partition violation. The check stops at the resolved model, the input the client renderer consumes; it does not parse the rendered TypeScript.

## Current status

The three JSON-spelling cases below were findings in the product code; they are now fixed in the model. `httprule.validatePath` and `model.ResolveAccess` accept a JSON field name, and `model.buildMethod` canonicalizes every rule path, body and response_body to proto field names before calling `httprule.QueryLeaves` (and stores resolved `BindingSegment` values), so the raw annotation spelling can no longer leak into query exclusion.

`TestJSONNameSpellingFindings` keeps the three cases as regression guards and passes today:

- `path="/v1/things/{bookId}"`, `body=""`.
- `path="/v1/users/{user.displayName}"`, `body=""`.
- `path="/v1/things/{id}"`, `body="bookId"`.

End-to-end check with protoc: a proto with `string book_id = 1;` and rule `get: "/v1/books/{bookId}"` generates the path check and URL for `request.bookId`, and no duplicate `query.append("bookId", ...)`.

If a new spelling bug appears, do not weaken `checkPartition` or drop the cases to make the check pass; fix canonicalization in `internal/model` (or the rule layer) and re-run the check.

## Coverage record

- Covered code: `internal/httprule/template.go` (`ParseTemplate`, `splitSegments`, `splitVerb`, `parseVariable`, `Template.validate`, `Variables`, `BoundPaths` in `paths.go`); `internal/httprule/binding.go` (`Rules`, `parseRule`, `patternOf`, `buildRule`); `internal/httprule/query.go` (`QueryLeaves`, `collect`, `excluded`, WKT query-leaf check via `internal/wkt`); `internal/model/build.go` (`Build`, `resolveServices`, `buildMethod`, `resolveFields`, `canonicalFieldPath`, `canonicalTemplate`, `buildQueryField`); `internal/model/access.go` (`ResolveAccess`); `internal/plugin/run.go` (`Handle`); `internal/plugin/request.go` (`prepareRequest`); `internal/config/options.go` (`Default`, `Set`, `Validate`).
- Harness: `internal/verify/partition_fuzz_test.go` (`runPartitionCheck`, `checkPartition`, `overlap`, `FuzzQueryExcludesPathAndBody`, `TestJSONNameSpellingFindings`).
- Sync commit: `9ada3ad` (refactor: simplify generator naming, packages and example layout). Re-confirm the check still describes these functions after a change; move the sync commit forward only after confirming the property and descriptor model still match the code.

## Out of scope and assumptions

- One fixed request/response message shape and one GET method per request; `additional_bindings`, `response_body`, `streaming` and `strict_http` are not fuzzed.
- The synthetic descriptor has no recursive message cycles; `collect`'s cycle protection is not exercised.
- Only query-vs-path/body partition is verified. Path-vs-body overlap is legitimate (`UpdateBook`: path `{book.name=...}`, body `book`) and is not a violation. Query key uniqueness and TypeScript rendering correctness are separate properties.
- Fuzzing is time-bounded and input-driven; it does not prove the property for all descriptor graphs.

## Updating the verification

- If field identity or naming rules change, update `checkPartition` (and keep `overlap` prefix-based).
- If new message shapes matter (maps of messages, WKT leaves, recursive messages), extend `partitionFile` and add a clean seed to `FuzzQueryExcludesPathAndBody`.
- If the generator is intentionally changed to reject JSON-spelled bindings instead of excluding them, `TestJSONNameSpellingFindings` still passes because rejection is a pass; record that decision here.
- For keeping the verification in step after unverified changes, use `/pstack:maintain-formal-verification-skill`.
