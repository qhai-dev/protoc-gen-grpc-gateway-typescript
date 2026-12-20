import { UserService } from "@examples/apis";
import { createAxiosTransport } from "./transport";

// Point VITE_API_BASE_URL at a real gateway; when unset, requests go to the
// same origin (the mock API middleware in vite.config.ts during dev/preview).
export const users = new UserService(
  createAxiosTransport({
    baseURL: import.meta.env.VITE_API_BASE_URL ?? "",
    defaults: { headers: { "X-Client": "vite-axios-example" } },
  }),
);
