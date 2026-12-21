# HTTP paths and query parameters

The generated client turns `google.api.http` path templates into concrete URLs: path variables are interpolated and percent-encoded, fixed segments and custom verbs stay literal, and every request field not bound to the path or body becomes a query parameter with dotted nested names, repeated keys and bracketed map keys.

## Sub-features

- `path-single` interpolates a single-segment path variable with `encodeURIComponent`, so `/` and spaces are encoded.
- `path-multi-segment` keeps literal slashes in a `{name=shelves/*/books/*}` variable.
- `path-fixed` keeps a fixed sub-template (`{shelf=legacy}`) literal and does not require or read the field.
- `path-verb` appends a custom verb (`:move`, `:search`) after the path.
- `path-required` throws `missing required path parameter: <name>` when a required path field is absent.
- `query-scalar` appends scalar, enum, bool, int32 and int64 fields, including `0`, `false` and `""`.
- `query-nested` flattens nested message fields with dotted keys (`filter.author.name`).
- `query-repeated` appends repeated fields once per value under the same key.
- `query-map` appends map entries in bracket form (`labels[floor]`).
- `query-omit` omits only `null`/`undefined` fields.
- `query-skipped` leaves a comment for query fields the gateway cannot parse (repeated message fields, message-valued maps, recursive message fields, and `Any`/`ListValue`/`Empty`/`HttpBody`).
- `path-type-check` rejects path variables that are repeated, maps, ordinary messages, `Any`, `Struct`, `Value`, `ListValue`, `Empty` or `HttpBody`; scalar, enum and `Timestamp`/`Duration`/`FieldMask`/wrapper path variables are accepted.

## How to get to it (user POV)

- Run `protoc` with the plugin and a proto containing `google.api.http` GET/PATCH/POST rules, then call the generated service method with a request object.
- Call a generated method without a required path field and observe the thrown `Error`.

## Driving it with verify.sh

Preconditions:

- `verify.sh doctor` exits 0.
- A fresh `RUN` directory exists: `RUN=$(mktemp -d)` and `mkdir -p "$RUN/proto"`, then `cp -r .claude/skills/verify-generator/fixtures/bookstore/proto/. "$RUN/proto/"`.

- **Generate the client.** Run `bash .claude/skills/verify-generator/scripts/verify.sh gen "$RUN" "$RUN/proto" "$RUN/proto" "import_extension=.js" common/v1/money.proto bookstore/v1/types.proto bookstore/v1/bookstore.proto`. `gen.log` records protoc exit 0; `evidence/generated-files.txt` lists `./bookstore/v1/bookstore.pb.gw.ts` and the dependencies it imports.
- **Write the driver.** Create `$RUN/driver.ts`:

```ts
import { BookstoreService } from "./proto/bookstore/v1/bookstore.pb.gw.js";
import { Genre } from "./proto/bookstore/v1/types.pb.gw.js";
import type { HttpRequest, HttpRequestOptions } from "./proto/bookstore/v1/bookstore.pb.gw.js";

const calls: Array<Pick<HttpRequestOptions, "method" | "url" | "body">> = [];
const send: HttpRequest = async <T>(options: HttpRequestOptions): Promise<T> => {
  calls.push({ method: options.method, url: options.url, body: options.body });
  return {} as T;
};
const bookstore = new BookstoreService(send);

await bookstore.GetShelf({ shelf: "shelves/a b" });
await bookstore.UpdateBook({ book: { name: "shelves/1/books/42" } });
await bookstore.ListBooks({
  shelf: "shelves/1",
  pageSize: 0,
  filter: {
    genre: Genre.GENRE_TECHNICAL,
    author: { name: "Ada" },
    tags: ["a", "b"],
    attributes: { lang: "en" },
    inStockOnly: false,
  },
  orderBy: ["title", "publishedAt"],
  labels: { floor: "2" },
  includeOutOfStock: false,
  minUnits: 3,
  updatedAfter: "2024-06-01T00:00:00Z",
});
try {
  await bookstore.GetShelf({});
} catch (err) {
  console.log("error:", (err as Error).message);
}
console.log(JSON.stringify(calls, null, 2));
```

- **Typecheck.** Run `bash .claude/skills/verify-generator/scripts/verify.sh typecheck "$RUN"`. `typecheck.log` records tsc exit 0.
- **Execute.** Run `bash .claude/skills/verify-generator/scripts/verify.sh execute "$RUN" driver.ts`. `execute.log` shows `error: missing required path parameter: shelf`, then three calls:
  - `GET /v1/shelves/shelves%2Fa%20b` (single-segment encoding of `/` and space).
  - `PATCH /v1/shelves/1/books/42` with body `{"name":"shelves/1/books/42"}` (multi-segment slashes kept).
  - `GET /v1/shelves/shelves%2F1/books?pageSize=0&filter.genre=GENRE_TECHNICAL&filter.author.name=Ada&filter.tags=a&filter.tags=b&filter.attributes%5Blang%5D=en&filter.inStockOnly=false&orderBy=title&orderBy=publishedAt&labels%5Bfloor%5D=2&includeOutOfStock=false&minUnits=3&updatedAfter=2024-06-01T00%3A00%3A00Z`.
- **Proof.** Copy `$RUN/evidence/gen.log`, `typecheck.log` and `execute.log` to `bin/verify-artifacts/http-paths-and-query/<run-id>/`. The logs show the generated URL/method for every binding shape.

## Gotchas

- Query strings go through `URLSearchParams`, so map brackets and commas are percent-encoded in the emitted URL (`labels%5Bfloor%5D`, `title%2Cprice`). Compare against the emitted form, not the unencoded key.
- A single-segment path variable encodes `/` as `%2F`; only a multi-segment template (`shelves/*/books/*`) keeps slashes literal.
- `0`, `false` and `""` are still emitted; only `null`/`undefined` are omitted.
- Without `import_extension=.js` the driver's NodeNext imports of generated files do not resolve.
- `GetShelf({})` is accepted by the TypeScript types (fields are optional); the missing-path error is a runtime throw, so it must be caught to keep the driver's stdout valid.
