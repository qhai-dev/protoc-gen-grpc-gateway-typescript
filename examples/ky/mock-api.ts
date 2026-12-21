import type { IncomingMessage, ServerResponse } from "node:http";
import type { Plugin } from "vite";
import { UserRole } from "@examples/apis";
import type { User } from "@examples/apis";

// An in-memory mock of the HTTP endpoints declared in user.proto. It runs as
// Vite dev/preview middleware so the example works without a backend.
const users: User[] = [
  {
    id: "u-1",
    displayName: "Ada Lovelace",
    email: "ada@example.com",
    role: UserRole.USER_ROLE_ADMIN,
    active: true,
    createdAt: "2024-01-01T00:00:00Z",
    labels: { team: "platform" },
  },
  {
    id: "u-2",
    displayName: "Alan Turing",
    email: "alan@example.com",
    role: UserRole.USER_ROLE_MEMBER,
    active: true,
    createdAt: "2024-02-01T00:00:00Z",
    labels: { team: "research" },
  },
];

let nextId = 3;

function sendJson(res: ServerResponse, status: number, body: unknown): void {
  res.statusCode = status;
  res.setHeader("Content-Type", "application/json");
  res.end(JSON.stringify(body));
}

async function readJson(req: IncomingMessage): Promise<unknown> {
  const chunks: Buffer[] = [];
  for await (const chunk of req) {
    chunks.push(typeof chunk === "string" ? Buffer.from(chunk) : (chunk as Buffer));
  }
  const text = Buffer.concat(chunks).toString("utf8");
  return text === "" ? {} : (JSON.parse(text) as unknown);
}

async function handle(req: IncomingMessage, res: ServerResponse): Promise<boolean> {
  const url = new URL(req.url ?? "/", "http://localhost");
  const method = req.method ?? "GET";

  if (url.pathname === "/v1/users") {
    if (method === "GET") {
      const query = url.searchParams.get("query")?.toLowerCase();
      const activeOnly = url.searchParams.get("activeOnly") === "true";
      const pageSize = Number(url.searchParams.get("pageSize") ?? "0");

      let result = users;
      if (query !== undefined && query !== "") {
        result = result.filter(
          (user) =>
            (user.displayName ?? "").toLowerCase().includes(query) ||
            (user.email ?? "").toLowerCase().includes(query),
        );
      }
      if (activeOnly) result = result.filter((user) => user.active === true);
      if (pageSize > 0) result = result.slice(0, pageSize);

      sendJson(res, 200, { users: result, nextPageToken: "" });
      return true;
    }

    if (method === "POST") {
      const user = (await readJson(req)) as User;
      const created: User = {
        ...user,
        id: user.id !== undefined && user.id !== "" ? user.id : `u-${nextId++}`,
        createdAt: user.createdAt ?? new Date().toISOString(),
      };
      users.push(created);
      sendJson(res, 200, created);
      return true;
    }
  }

  const match = /^\/v1\/users\/([^/]+)$/.exec(url.pathname);
  if (match !== null) {
    const id = decodeURIComponent(match[1] ?? "");
    const index = users.findIndex((user) => user.id === id);

    if (method === "GET") {
      const found = index === -1 ? undefined : users[index];
      if (found === undefined) {
        sendJson(res, 404, { error: `user ${id} not found` });
      } else {
        sendJson(res, 200, found);
      }
      return true;
    }

    if (method === "PATCH") {
      if (index === -1) {
        sendJson(res, 404, { error: `user ${id} not found` });
        return true;
      }
      const patch = (await readJson(req)) as User;
      const updated: User = { ...users[index], ...patch, id };
      users[index] = updated;
      sendJson(res, 200, updated);
      return true;
    }
  }

  return false;
}

export function mockApiPlugin(): Plugin {
  const middleware = (
    req: IncomingMessage,
    res: ServerResponse,
    next: (err?: unknown) => void,
  ): void => {
    void handle(req, res)
      .then((handled) => {
        if (!handled) next();
      })
      .catch((err: unknown) => next(err));
  };

  return {
    name: "mock-api",
    configureServer(server) {
      server.middlewares.use(middleware);
    },
    configurePreviewServer(server) {
      server.middlewares.use(middleware);
    },
  };
}
