# TypeScript types

Each proto becomes one self-contained `.pb.gw.ts` module holding its messages and enums, the fixed transport contract, and its client. Message types mirror the proto JSON form (singular fields optional), oneofs are compile-time exclusive unions, well-known types map to plain TypeScript primitives, cross-file references become namespace imports, and unsupported RPCs are visibly commented out.

## Sub-features

- `types-message` emits every message as an optional-property object type with JSDoc from proto leading comments.
- `types-enum` emits a TypeScript `enum` with string values (`Genre.GENRE_TECHNICAL`).
- `types-oneof` emits a union with `never` on the other arms plus an all-unset arm; a single-member oneof stays a plain optional property.
- `types-optional` keeps `proto3 optional` fields as plain optional properties, not unions.
- `types-map` emits `Record<string, T>`.
- `types-wkt` inlines well-known types: `Timestamp`/`Duration` as `string`, `Struct` as `Record<string, JsonValue>` (declaring `JsonValue`), `Empty` as `Record<string, never>`, `Any` as `{ "@type": string; [key: string]: unknown }`.
- `types-cross-file` imports same-package and cross-package types with namespace imports and `.js` extensions when `import_extension=.js`.
- `types-skipped-rpc` leaves `// <Method> not generated: <reason>` comments for skipped client-streaming and unannotated RPCs.
- `types-contract` declares `HttpRequest`, `HttpRequestOptions`, `HttpCallOptions` in every file that has a client method; files with streaming methods also declare `ServerStream`, `DuplexStream` and a `StreamingHttpRequest` interface extending `HttpRequest` with `serverStream`/`duplexStream`.

## How to get to it (user POV)

- Run protoc over a proto with messages, enums, oneofs, maps, well-known types and cross-file imports; read or compile the generated `.pb.gw.ts`.
- Import the generated types in TypeScript and typecheck call sites.

## Driving it with verify.sh

Preconditions:

- `verify.sh doctor` exits 0.
- A fresh `RUN` directory exists: `RUN=$(mktemp -d)` and `mkdir -p "$RUN/proto"`, then `cp -r .claude/skills/verify-generator/fixtures/bookstore/proto/. "$RUN/proto/"`.

- **Generate all bookstore protos.** Run `bash .claude/skills/verify-generator/scripts/verify.sh gen "$RUN" "$RUN/proto" "$RUN/proto" "import_extension=.js" common/v1/money.proto bookstore/v1/types.proto bookstore/v1/bookstore.proto bookstore/v1/admin.proto`. `gen.log` records protoc exit 0; `generated-files.txt` lists all four `.pb.gw.ts` files.
- **Write the driver.** Create `$RUN/driver.ts` exercising the type surface:

```ts
import { Genre } from "./proto/bookstore/v1/types.pb.gw.js";
import type { Book, Shelf } from "./proto/bookstore/v1/types.pb.gw.js";
import type { Money } from "./proto/common/v1/money.pb.gw.js";

const genre: Genre = Genre.GENRE_TECHNICAL;
const price: Money = { currencyCode: "USD", units: 12 };
const book: Book = {
  title: "Typed",
  genre,
  price,
  publishedAt: "2024-01-01T00:00:00Z",
  loanPeriod: "336h",
  extra: { "@type": "type.googleapis.com/bookstore.v1.Book" },
  attributes: { lang: "en" },
  inStock: true,
};
const shelf: Shelf = { name: "shelves/1", labels: { floor: "2" } };
// @ts-expect-error a oneof cannot set two arms
const invalid: Book = { inStock: true, dueBack: "2024-01-02T00:00:00Z" };
console.log(JSON.stringify({ book, shelf, invalid }));
```

- **Typecheck and execute.** Run `bash .claude/skills/verify-generator/scripts/verify.sh typecheck "$RUN"` and then `bash .claude/skills/verify-generator/scripts/verify.sh execute "$RUN" driver.ts`. `typecheck.log` records tsc exit 0 (the `@ts-expect-error` fails compilation if the oneof union stops rejecting two arms); `execute.log` records node exit 0.
- **Inspect declarations.** Run `grep -n "export enum Genre\|export type Book\|labels?\|publishedAt?\|extra?\|import type \* as money" "$RUN/proto/bookstore/v1/types.pb.gw.ts"`. The file shows the `Genre` enum, `Book` union, `labels?: Record<string, string>`, `publishedAt?: string`, `extra?: { "@type": string; [key: string]: unknown }`, and `import type * as money from "../../common/v1/money.pb.gw.js";`.
- **Inspect skipped RPCs.** Run `grep -n "not generated" "$RUN/proto/bookstore/v1/bookstore.pb.gw.ts" "$RUN/proto/bookstore/v1/admin.pb.gw.ts"`. Output contains `// ImportBooks not generated: client-streaming RPC: not supported` and `// Ping not generated: no google.api.http annotation`; `WatchBooks` is generated as a `ServerStream` method.
- **Proof.** Copy the logs plus a copy of `types.pb.gw.ts` to `bin/verify-artifacts/typescript-types/<run-id>/`.

## Gotchas

- `Book` has a oneof (`inStock`/`dueBack`), so it is a union type; object literals must pick one arm.
- Enum values are string-valued TypeScript `enum` members: use `Genre.GENRE_TECHNICAL`, not the raw string `"GENRE_TECHNICAL"`.
- `int64` maps to `number` (`Money.units`), not `string`; keep 64-bit values within JavaScript's safe integer range.
- `Record<string, never>` for `google.protobuf.Empty` is a compile-time type only; the runtime value comes from the transport.
- A referenced proto that is not generated in the same protoc run is a generation error; pass dependencies such as `common/v1/money.proto` and `bookstore/v1/types.proto` alongside the service proto.
- `@ts-expect-error` is the proof for oneof exclusivity; if the generator regresses to permissive optional fields, tsc reports an unused `@ts-expect-error` and typecheck fails.
- Keep generated output out of the checked-in example; always generate into `$RUN`.
