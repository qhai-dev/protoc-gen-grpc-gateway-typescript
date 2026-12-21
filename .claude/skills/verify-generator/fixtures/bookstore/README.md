# Bookstore example

A complete proto API and its generated TypeScript, covering the HTTP rule
shapes the generator supports. The `.pb.gw.ts` files are real generator output
and are checked in next to their protos so they can be read without running
protoc.

```
proto/
  common/v1/money.proto          cross-package type
  common/v1/money.pb.gw.ts       generated
  bookstore/v1/types.proto       messages, enum, oneof, optional, map, WKT
  bookstore/v1/types.pb.gw.ts    generated
  bookstore/v1/bookstore.proto   public service, most HTTP rule shapes
  bookstore/v1/bookstore.pb.gw.ts generated
  bookstore/v1/admin.proto       second service in its own file
  bookstore/v1/admin.pb.gw.ts    generated
transport.ts                     hand-written HttpRequest implementation
usage.ts                         hand-written call sites
```

Regenerate after changing the plugin:

```sh
bash .claude/skills/verify-generator/fixtures/bookstore/generate.sh
```

Typecheck the generated output, `transport.ts` and `usage.ts`:

```sh
cd .claude/skills/verify-generator/fixtures/bookstore
npm install
npm run typecheck
```

## What each scenario shows

| Proto construct | Where to look |
| --- | --- |
| Single path variable | `GetShelf` → `/v1/shelves/${encodeURIComponent(String(request.shelf))}` |
| Nested path variable | `UpdateBook` → checks `request.book?.name`, encodes it |
| Multi-segment variable | `UpdateBook`, `MoveBook` → `encodePathSegments(...)`, so `shelves/1/books/42` keeps its slashes |
| Fixed sub-template | `GetLegacyShelf` → URL is always `/v1/legacy/shelf`; the request is unused, so the body has `void request;` |
| Custom verb | `MoveBook` → `/v1/${...}:move` |
| Query: scalar, enum, bool, int64 | `ListBooks` → `pageSize`, `filter.genre`, `includeOutOfStock`, `minUnits` |
| Query: nested message | `ListBooks` → `filter.author.name`, `filter.author.bio` |
| Query: repeated | `ListBooks` → `orderBy` repeated once per value |
| Query: map | `ListBooks` → `labels[floor]`, `filter.attributes[lang]` |
| Query: Timestamp | `ListBooks` → `filter.publishedAfter`, `updatedAfter` as RFC3339 strings |
| `body: "*"` | `admin.CreateShelf` → `body: request` |
| `body: "field"` | `CreateBook` → `body: request.book`; `MoveBook` → `body: request.destination` |
| `response_body` | `GetBook` returns `Book`, not `GetBookResponse` |
| `additional_bindings` | ignored; only the primary `GetBook` binding is generated |
| Cross-file, same package | `bookstore.pb.gw.ts` imports `./types.pb.gw.js` |
| Cross-package | `types.pb.gw.ts` imports `../../common/v1/money.pb.gw.js` |
| `google.protobuf.Struct` | `GetShelfStats` returns `Record<string, JsonValue>`; the file declares `JsonValue` |
| `google.protobuf.Empty` | `admin.DeleteShelf` returns `Record<string, never>` |
| `google.protobuf.Timestamp` | `Book.publishedAt`, `Shelf.createdAt` are `string` |
| `google.protobuf.Duration` | `Book.loanPeriod` is a string such as `"336h"` |
| `google.protobuf.Any` | `Book.extra` is `{ "@type": string; [key: string]: unknown }` |
| oneof | `Book.availability` is a union with an all-unset arm |
| `optional` | `Book.rating`, `Shelf.description` stay plain optional properties |
| map field | `Shelf.labels`, `Book.attributes` |
| enum | `Genre` is a TypeScript `enum` with string values (`Genre.GENRE_TECHNICAL`) |
| Server streaming | `WatchBooks` is generated as `ServerStream<Event>` |
| Client streaming | `ImportBooks` skipped with a comment |
| No HTTP annotation | `Ping` skipped with a comment |

## The generated surface

Every proto file gets one module, named like protoc-gen-grpc-gateway's
`.pb.gw.go`. It holds the messages and enums, then the fixed transport contract,
then the service client:

```ts
// bookstore/v1/bookstore.pb.gw.ts
export type GetShelfRequest = {
  shelf?: string;
};
// ... other messages ...

export interface HttpRequestOptions {
  url: string;
  method: string;
  body?: unknown;
  headers?: HeadersInit;
  signal?: AbortSignal;
}
export type HttpCallOptions = Omit<HttpRequestOptions, "url" | "method" | "body">;
export type HttpRequest = <T>(options: HttpRequestOptions) => Promise<T>;

export class BookstoreService {
  private readonly send: HttpRequest;

  constructor(send: HttpRequest) {
    this.send = send;
  }

  async GetShelf(request: GetShelfRequest, options?: HttpCallOptions): Promise<types.Shelf> {
    if (request.shelf == null) {
      throw new Error("missing required path parameter: shelf");
    }
    return this.send<types.Shelf>({
      ...options,
      url: `/v1/shelves/${encodeURIComponent(String(request.shelf))}`,
      method: "GET",
    });
  }

  // ...
}
```

A type from the same proto is named directly (`GetShelfRequest`); a type from
another proto keeps its namespace import (`types.Shelf`).

`HttpRequest` is just a function type. `transport.ts` implements it with
`fetch`:

```ts
const send = createFetchClient({ baseUrl: "https://api.example.com" });
const bookstore = new BookstoreService(send);

const book = await bookstore.GetBook({ shelf: "shelves/1", bookId: "42" });
```

The same `HttpRequest` can be wrapped with auth, retries, logging or a test
double without regenerating anything; `usage.ts` wraps it with a bearer token.
The generated file declares the three fixed types itself, so there is no shared
runtime module and no import to keep in sync.

## Notes

- Query keys use the emitted field names (lowerCamelCase derived from proto
  field names by default, proto names with `use_proto_names=true`). Nested
  fields use dots, repeated fields repeat the key, and maps use the bracket form
  the gateway parses.
- Only `null`/`undefined` are omitted from the query string, so `0`, `false`
  and `""` still reach the server.
- `int64` maps to `number` (`minUnits`, `Money.units`). Keep 64-bit values within JavaScript's safe integer range.
- Server and bidirectional streaming methods are generated through the injected
  stream transport. Client-streaming-only and unannotated RPCs are skipped with
  a comment so the omission stays visible.
