# protoc-gen-grpc-gateway-typescript

Generates TypeScript types **and** HTTP client classes from protobuf, using
`google.api.http` annotations directly. No OpenAPI document sits in between: the
proto is the contract, and the generated code is a thin, typed wrapper around
whatever transport the application injects.

The output name mirrors protoc-gen-grpc-gateway's `.pb.gw.go`, and a proto maps
to one file:

| Proto | Generated |
| --- | --- |
| `user/v1/user.proto` | `user/v1/user.pb.gw.ts` (messages, enums and HTTP client) |

One file per proto means a service signature can name a sibling message
directly, and the file is self-contained: it declares the fixed transport
contract (`HttpRequest`, `HttpRequestOptions`, `HttpCallOptions`, and for
streaming files `StreamingHttpRequest`) itself, so there is no shared runtime
module to generate or import.

Well-known types and `google.api.HttpBody` are inlined as TypeScript types.
Their proto files, and the `google.api` annotation descriptors (`annotations`,
`http`, `httpbody`), are never generated even when Buf runs with
`include_imports`. Other protos, including other `google/protobuf` or
`google/api` files, can be generated normally or mapped to an external module
with `M<proto>=<module>`.

## Repository layout

```
main.go                  protocol entry point: request in, response out
internal/config          every protoc parameter in one Options value
internal/plugin          request preparation and the protoc protocol boundary
internal/naming          output paths, type/field names and import specifiers
internal/wkt             well-known type classification
internal/httprule        google.api.http templates, bodies and query leaves
internal/model           resolved proto model: canonical field identity, bindings, access chains
internal/plan            per-file rendering plan: declarations, imports, helpers, reserved names, method names, query encoding
internal/generator       pure TypeScript renderers consuming the model and plan
internal/codegen         TypeScript syntax, fixed helpers, transport contract, output writer
examples/                pnpm workspace: proto package plus two Vite React apps
examples/apis            @examples/apis: proto sources and generated client, built with tsc
examples/axios           Vite + React app wiring the generated client to an axios transport
examples/ky              Vite + React app wiring the generated client to a ky transport
third_party/             vendored reference generators
```

## Build

```sh
go build -o bin/protoc-gen-grpc-gateway-typescript .
```

## Use with protoc

```sh
protoc \
  --plugin=protoc-gen-ts=bin/protoc-gen-grpc-gateway-typescript \
  -I proto -I path/to/google/api \
  --ts_out=import_extension=.js:gen \
  user/v1/user.proto
```

Protos do not need `option go_package`; the plugin synthesizes an internal
mapping, so it works in projects that have no Go code.

## Generated client

For this service:

```proto
service UserService {
  rpc GetUser(GetUserRequest) returns (GetUserResponse) {
    option (google.api.http) = {
      get: "/v1/users/{id}"
      response_body: "user"
    };
  }

  rpc UpdateUser(UpdateUserRequest) returns (UpdateUserResponse) {
    option (google.api.http) = {
      patch: "/v1/users/{user.id}"
      body: "user"
    };
  }
}
```

the plugin emits the messages, then the fixed transport contract, then the
client in the same file:

```ts
export type GetUserRequest = {
  id?: string;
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

export class UserService {
  private readonly send: HttpRequest;

  constructor(send: HttpRequest) {
    this.send = send;
  }

  async GetUser(request: GetUserRequest, options?: HttpCallOptions): Promise<User> {
    if (request.id == null) {
      throw new Error("missing required path parameter: id");
    }
    return this.send<User>({
      ...options,
      url: `/v1/users/${encodeURIComponent(String(request.id))}`,
      method: "GET",
    });
  }

  // ...
}
```

Call sites stay plain TypeScript. Implement `HttpRequest` once, anywhere in the
application:

```ts
const send: HttpRequest = async <T>(options: HttpRequestOptions): Promise<T> => {
  const response = await fetch(options.url, {
    method: options.method,
    headers: options.headers,
    signal: options.signal,
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
  });
  if (!response.ok) throw new Error(`HTTP ${response.status}`);
  return (await response.json()) as T;
};

const users = new UserService(send);
const user = await users.GetUser({ id: "42" });
```

For files with only unary methods, the transport is a plain function type, so
auth, retries, logging, a different HTTP library or a test double are just
another implementation. A file that generates streaming methods declares
`HttpRequest` as that same function type and `StreamingHttpRequest` as an
interface extending it with `serverStream` and `duplexStream`; unary methods keep
taking `HttpRequest`, while a service class with streaming methods takes
`StreamingHttpRequest` in its constructor. The transport is still injected and application code
supplies it. No shared runtime module is generated or imported; the identical
type declarations in each generated file are structural and interchangeable. If
application code wants to name them, it can import `HttpRequest` /
`StreamingHttpRequest` / `HttpRequestOptions` from any generated file or declare
the same shape locally.

Because the helpers share the file with the proto declarations, a message or enum
named `HttpRequest`, `StreamingHttpRequest`, `HttpRequestOptions`,
`HttpCallOptions`, `ServerStream`, `DuplexStream`, `JsonValue` or
`encodePathSegments` is a generation error rather than a duplicate declaration
that fails later in `tsc`. The same check rejects TypeScript keywords, type
keywords such as `string`, and declarations that would shadow a global the file
uses (`Record`, `Promise`, `String`, `Object`, `JSON`, `URLSearchParams`,
`Error`, `encodeURIComponent`).

### HTTP rule semantics

- **Path variables** are interpolated with `encodeURIComponent`. A multi-segment
  variable (`{name=shippers/*}`) is encoded segment by segment so its slashes
  stay literal. A path variable must be a scalar, an enum other than
  `google.protobuf.NullValue`, or an inlinable `Timestamp`, `Duration`,
  `FieldMask` or wrapper type. Repeated fields, maps, ordinary messages, `Any`,
  `Struct`, `Value`, `ListValue`, `Empty` and `HttpBody` are rejected at
  generation time instead of producing a URL the gateway cannot parse.
- **Query parameters** are appended explicitly to a `URLSearchParams`. Nested
  fields use dotted names (`filter.status`), repeated fields repeat the key
  (`ids=1&ids=2`), and maps use the bracket form the gateway parses
  (`labels[key]=value`). Only `null`/`undefined` are omitted, so `0`, `false`
  and `""` still reach the server. `Timestamp`, `Duration`, `FieldMask`, `Struct`,
  `Value` and wrapper fields are sent as query leaves. Request fields the gateway
  cannot parse from a query parameter (repeated message fields, maps with
  message values, recursive message fields, and `Any`, `ListValue`, `Empty` or
  `HttpBody` fields) are not sent, and the generated method carries a comment
  naming the dropped field and the reason.
- **`body: "*"`** sends the whole request; **`body: "field"`** sends that field.
  A field bound to the path or the body is not also emitted as a query
  parameter. When the request type itself is an inlined well-known type, only
  `body: "*"` or a route binding no fields is representable; path, query and
  body-field bindings are generation errors.
- **`response_body`** changes the resolved type: the HTTP body is the field, not
  the wrapper message.
- **`additional_bindings`** become extra methods named `<method>Binding2`,
  `<method>Binding3`, and so on.

Every method carries its proto leading comment as JSDoc.

### Streaming

Server-streaming and bidirectional streaming RPCs with a `google.api.http`
annotation are generated by default, following the shape used by
`protoc-gen-typescript-http`:

```ts
export interface ServerStream<T> {
  onEvent(listener: (data: T) => void): () => void;
  onError(handler: (error: Error) => void): void;
  close(): void;
}

export interface DuplexStream<TIn, TOut> extends ServerStream<TOut> {
  send(data: TIn): void;
}

export type HttpRequest = <T>(options: HttpRequestOptions) => Promise<T>;

export interface StreamingHttpRequest extends HttpRequest {
  serverStream<T>(options: HttpRequestOptions): ServerStream<T>;
  duplexStream<TIn, TOut>(options: HttpRequestOptions): DuplexStream<TIn, TOut>;
}

export class ChatService {
  private readonly send: StreamingHttpRequest;

  constructor(send: StreamingHttpRequest) {
    this.send = send;
  }

  Watch(request: WatchRequest, options?: HttpCallOptions): ServerStream<Event> {
    // ...
  }

  Chat(request: ChatRequest, options?: HttpCallOptions): DuplexStream<ChatMessage, ChatResponse> {
    // ...
  }
}
```

A streaming method returns its stream handle synchronously and calls
`send.serverStream` or `send.duplexStream` with the same URL, query and body
options as a unary method. A bidirectional method whose route has no path
variable, query field or body omits the `request` parameter, because all messages
are sent with `stream.send(...)`. `response_body` applies to streamed messages
the same way it applies to unary responses.

The generator does not emit an SSE or WebSocket runtime: the transport
implementation decides how to deliver events and send messages. Client-streaming
only RPCs have no grpc-gateway HTTP route and are always skipped with a comment.
`streaming=skip` skips every streaming RPC with a comment; `streaming=error`
makes any streaming RPC a generation error.

### Emitted declarations

When a client is generated, a proto file that declares services emits only the
messages and enums reachable from generated HTTP methods: each method's request
message, its response type (`response_body` selects a field, otherwise the
output message), and their transitive field types. Unannotated, skipped and
client-streaming-only RPCs contribute no roots, so their request/response
messages are omitted unless a generated method still references them.

Reachability is computed across all files in the request, so a type in another
generated proto that an HTTP method references stays in that file. Proto files
with no services are treated as shared type modules and keep every declaration,
and the types those declarations reference in service files stay there too.

A referenced proto that is neither generated in the same request nor mapped with
`M<proto>=<module>` is a generation error, so the output never imports a file
that does not exist.

## Types

```proto
message GetUserRequest {
  string id = 1;
}
```

```ts
export type GetUserRequest = {
  id?: string;
};
```

Every singular field is optional: in the JSON form this SDK speaks, an unset
scalar and a zero scalar are both absent. That is what lets a caller build a
partial request, and it makes `0`, `false` and `""` distinguishable from "not
set".

64-bit integer fields map to `number`. The proto API should keep them within
JavaScript's safe integer range (`Number.MAX_SAFE_INTEGER`).

Nested proto types keep their nesting in TypeScript through namespace merging:
`Outer.Inner` is emitted as `export type Outer = ...` plus
`export namespace Outer { export type Inner = ... }`, and references are
written `Outer.Inner`.

## Options

| Option | Default | Meaning |
| --- | --- | --- |
| `additional_bindings` | `methods` | `methods` emits one method per binding; `ignore` keeps only the primary |
| `strict_http` | `false` | error on an RPC without a `google.api.http` rule, checked before streaming and client-streaming skips |
| `streaming` | `generate` | `generate` emits server and bidi streaming; `skip` leaves a comment; `error` fails generation |
| `import_extension` | (empty) | extension appended to relative imports |
| `use_proto_names` | `false` | emit proto field names instead of `json_name` |
| `enum_style` | `union` | `union`, `const` or `enum` |
| `oneof_style` | `union` | `union` or `flat` |
| `emit_comments` | `true` | render proto leading comments as JSDoc |
| `M<proto>=<module>` | none | map an external proto to a module specifier; overrides the skip list |

`empty_files=skip` omits protos that declare no messages, enums or services; the
default `emit` keeps a header-only file so Bazel can declare outputs ahead of
time.

For `M<proto>=<module>`, the external module must export each mapped type under
the same TypeScript name this plugin would give it (`Outer.Inner` for nested
types): imports are namespace-qualified (`x.TypeName`), and the mapping only
replaces the module specifier, not the type names. Mappings are read from the
raw request parameter before protogen sees (and consumes) them, and an explicit
mapping overrides the default skip list for that proto.

### Oneof

The default form makes exclusivity a compile-time property:

```ts
export type Payment =
  | { card: Card; bank?: never; cash?: never }
  | { bank: Bank; card?: never; cash?: never }
  | { cash: Cash; card?: never; bank?: never };
```

`request.payment = { card, bank }` is a type error.

A message with several oneofs does not use a cartesian product. Each group is a
union with its own all-unset arm, and the groups are intersected, so a member of
one group may be set while another stays unset and `{}` is valid:

```ts
export type Multi =
  | { a1: string; a2?: never }
  | { a2: string; a1?: never }
  | { a1?: never; a2?: never };
// two groups: (A | unset) & (B | unset)
```

Output grows with the number of members, not their product. `oneof_style=flat`
emits plain optional members instead.

A single-member oneof is a plain optional property, with no union.

`proto3 optional` creates a synthetic oneof that is *not* a business oneof, so an
`optional string nickname = 1` stays `nickname?: string` and never becomes a
union.

## Protocol

The response declares `FEATURE_PROTO3_OPTIONAL` and
`FEATURE_SUPPORTS_EDITIONS`, with a supported edition range of proto2 through
edition 2024. Edition files are generated directly: presence features are already
resolved by `protoreflect`.

User errors — unknown or invalid parameters, malformed descriptors, missing
required annotations — are returned in `CodeGeneratorResponse.error` and the
process exits 0, which is the protocol Buf and protoc expect for input errors.
Only request/response plumbing failures (stdin unreadable, response
unwritable) exit non-zero.

`google.api.http` rules are parsed and validated: an invalid path template, an
unknown body field or an unresolvable path variable is a generation error, not a
broken URL at runtime.

## Tests

```sh
go test ./...
```

The generated TypeScript is built and compiled by the pnpm workspace under
`examples/`: `@examples/apis` builds the generated file with `tsc`, and the
axios and ky Vite React apps consume the package with `exactOptionalPropertyTypes`
and `verbatimModuleSyntax` enabled:

```sh
cd examples
pnpm install
pnpm build
```

Regenerate the proto package output first with `pnpm generate` (or
`bash examples/apis/generate.sh`) when the generator changes.
