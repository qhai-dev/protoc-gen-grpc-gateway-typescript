# Request bodies and additional bindings

The generated client maps `body`, `response_body` and `additional_bindings` from `google.api.http` onto method parameters and bodies: `body: "*"` sends the whole request, `body: "field"` sends only that field, `response_body` changes the resolved return type, and additional bindings become extra `<Method>Binding<N>` methods.

## Sub-features

- `body-field` sends only the named field as the request body (`CreateBook` → `request.book`, `MoveBook` → `request.destination`).
- `body-star` sends the whole request object as the body (`CreateShelf`).
- `response-body` returns the selected field type instead of the wrapper message (`GetBook` returns `Book`).
- `additional-binding` emits `<Method>Binding2` for the second rule with its own URL and required path field (`GetBookBinding2` uses `isbn`).
- `fixed-segment` emits a constant URL and does not read the request (`GetLegacyShelf`).
- `empty-response` types `google.protobuf.Empty` as `Record<string, never>` (`DeleteShelf`).
- `bound-excluded` omits fields bound to path or body from the query string.

## How to get to it (user POV)

- Declare `body`, `response_body` and `additional_bindings` in a `google.api.http` rule, run protoc, then call the generated service method.
- Inspect the generated `HttpRequest` payload (`method`, `url`, `body`) through a custom transport.

## Driving it with verify.sh

Preconditions:

- `verify.sh doctor` exits 0.
- A fresh `RUN` directory exists: `RUN=$(mktemp -d)` and `mkdir -p "$RUN/proto"`, then `cp -r .claude/skills/verify-generator/fixtures/bookstore/proto/. "$RUN/proto/"`.

- **Generate both services.** Run `bash .claude/skills/verify-generator/scripts/verify.sh gen "$RUN" "$RUN/proto" "$RUN/proto" "import_extension=.js" common/v1/money.proto bookstore/v1/types.proto bookstore/v1/bookstore.proto bookstore/v1/admin.proto`. `gen.log` records protoc exit 0; `generated-files.txt` lists all four `.pb.gw.ts` files.
- **Write the driver.** Create `$RUN/driver.ts`:

```ts
import { BookstoreService } from "./proto/bookstore/v1/bookstore.pb.gw.js";
import { ShelfAdminService } from "./proto/bookstore/v1/admin.pb.gw.js";
import type { HttpRequest, HttpRequestOptions } from "./proto/bookstore/v1/bookstore.pb.gw.js";

const calls: Array<Pick<HttpRequestOptions, "method" | "url" | "body">> = [];
const send: HttpRequest = async <T>(options: HttpRequestOptions): Promise<T> => {
  calls.push({ method: options.method, url: options.url, body: options.body });
  return {} as T;
};
const bookstore = new BookstoreService(send);
const admin = new ShelfAdminService(send);

await bookstore.GetLegacyShelf({});
await bookstore.CreateBook({ shelf: "shelves/1", book: { title: "New" } });
await bookstore.UpdateBook({ book: { name: "shelves/1/books/42" }, updateMask: "title,price" });
await bookstore.MoveBook({ name: "shelves/1/books/42", destination: { name: "shelves/2/books/42" } });
await bookstore.GetBook({ shelf: "shelves/1", bookId: "42" });
await bookstore.GetBookBinding2({ isbn: "978-0-00-000000-0" });
await admin.CreateShelf({ name: "shelves/3", theme: "history" });
await admin.DeleteShelf({ shelf: "shelves/3" });
console.log(JSON.stringify(calls, null, 2));
```

- **Typecheck.** Run `bash .claude/skills/verify-generator/scripts/verify.sh typecheck "$RUN"`. `typecheck.log` records tsc exit 0 (this also proves `GetBook`/`GetBookBinding2` resolve to `Book`, not `GetBookResponse`).
- **Execute.** Run `bash .claude/skills/verify-generator/scripts/verify.sh execute "$RUN" driver.ts`. `execute.log` shows eight calls:
  - `GET /v1/legacy/shelf`, no body (`GetLegacyShelf` ignores the request).
  - `POST /v1/shelves/shelves%2F1/books`, body `{"title":"New"}` (`body: "book"`).
  - `PATCH /v1/shelves/1/books/42?updateMask=title%2Cprice`, body `{"name":"shelves/1/books/42"}` (multi-segment path, field body, remaining field as query).
  - `POST /v1/shelves/1/books/42:move`, body `{"name":"shelves/2/books/42"}` (custom verb, `body: "destination"`).
  - `GET /v1/shelves/shelves%2F1/books/42`, no body (`GetBook`, primary binding).
  - `GET /v1/isbn/978-0-00-000000-0`, no body (`GetBookBinding2`, additional binding).
  - `POST /v1/shelves`, body `{"name":"shelves/3","theme":"history"}` (`body: "*"`).
  - `DELETE /v1/shelves/shelves%2F3`, no body (`DeleteShelf`).
- **Proof.** Copy `$RUN/evidence/gen.log`, `typecheck.log` and `execute.log` to `bin/verify-artifacts/http-bodies-and-bindings/<run-id>/`.

## Gotchas

- `response_body` changes only the TypeScript return type; the runtime `send<T>` call carries no response wrapper. Prove it through tsc, not the recorded call.
- `GetBookBinding2` requires `isbn`, while `GetBook` requires `shelf` and `bookId`; the shared request message has all three optional fields, so missing-path errors happen at runtime.
- `body` fields are not also emitted as query parameters, and `updateMask` is the only query field on `UpdateBook`.
- Fields sent in a body still appear in the recorded `body` object; do not expect the request object to be stripped of path fields.
- Generating both protos in one protoc run is required because `admin.proto` imports `bookstore/v1/types.proto`.
