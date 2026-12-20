# Vite + React + ky example

A Vite React app that uses the generated `UserService` client with a **ky**
transport. The proto and generated client live in the workspace package
`@examples/apis` (`../apis`):

```
../apis/proto/quickstart/v1/user.proto
../apis/src/quickstart/v1/user.pb.gw.ts   generated messages + client
../apis/src/index.ts                      package entry re-exporting the generated file
src/transport.ts                           createKyTransport: HttpRequest via ky
src/client.ts                              creates the generated service from @examples/apis
src/App.tsx                                buttons calling the generated methods
mock-api.ts                                in-memory mock of the proto's HTTP routes
```

## Run

From the workspace root (`examples/`):

```sh
cd examples
pnpm install
pnpm dev:ky
```

Or from this directory (the `dev` script builds `@examples/apis` first):

```sh
pnpm dev
```

`mock-api.ts` is registered as Vite dev/preview middleware, so the app works
without a backend. To call a real gateway instead, set `VITE_API_BASE_URL`:

```sh
VITE_API_BASE_URL=https://api.example.com pnpm dev
```

## How the transport is wired

The generated client only depends on `HttpRequest`, a plain function type.
`createKyTransport` adapts ky to that shape:

```ts
import { UserService } from "@examples/apis";

const users = new UserService(
  createKyTransport({
    baseURL: import.meta.env.VITE_API_BASE_URL ?? "",
    defaults: { headers: { "X-Client": "vite-ky-example" } },
  }),
);

await users.ListUsers({ pageSize: 20, query: "ada", activeOnly: true });
```

Generated URLs are absolute paths (`/v1/users/...`), and ky v2's `baseUrl`
follows standard URL resolution, so setting `baseURL` to the gateway origin
resolves them to `https://api.example.com/v1/users/...`. Without `baseURL` the
browser resolves them against the current page's origin.

You can also pass an existing ky instance with hooks or retry settings:

```ts
const instance = ky.create({
  timeout: 5_000,
  hooks: {
    beforeRequest: [(request) => {
      request.headers.set("Authorization", "Bearer token");
    }],
  },
});
const users = new UserService(createKyTransport({ instance }));
```

## Scripts

- `pnpm dev` — build `@examples/apis`, then start Vite with the mock API middleware.
- `pnpm build` — build `@examples/apis`, typecheck and build to `dist/`.
- `pnpm typecheck` — `tsc --noEmit`.
