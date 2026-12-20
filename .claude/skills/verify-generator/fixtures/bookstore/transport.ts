// A hand-written transport for the generated clients. The generator inlines the
// same HttpRequest/HttpRequestOptions shapes in every .pb.gw.ts, so this file only
// needs to be structurally compatible; it does not import anything from the
// generated files.
export interface HttpRequestOptions {
  url: string;
  method: string;
  body?: unknown;
  headers?: HeadersInit;
  signal?: AbortSignal;
}

export type HttpRequest = <T>(options: HttpRequestOptions) => Promise<T>;

export interface FetchClientOptions {
  baseUrl?: string;
  headers?: HeadersInit;
}

export class HttpError extends Error {
  readonly status: number;
  readonly detail: string;

  constructor(status: number, detail: string) {
    super(`HTTP ${status}${detail === "" ? "" : `: ${detail}`}`);
    this.name = "HttpError";
    this.status = status;
    this.detail = detail;
  }
}

/** A minimal fetch-based transport. Replace or wrap it freely. */
export function createFetchClient(options: FetchClientOptions = {}): HttpRequest {
  return async <T>(request: HttpRequestOptions): Promise<T> => {
    const url = options.baseUrl === undefined ? request.url : new URL(request.url, options.baseUrl).toString();
    const headers = new Headers(options.headers);
    new Headers(request.headers).forEach((value, name) => headers.set(name, value));

    const init: RequestInit = { method: request.method, headers };
    if (request.signal !== undefined) init.signal = request.signal;
    if (request.body !== undefined) {
      headers.set("Content-Type", "application/json");
      init.body = JSON.stringify(request.body);
    }

    const response = await fetch(url, init);
    if (!response.ok) {
      throw new HttpError(response.status, await response.text());
    }
    if (response.status === 204) return undefined as unknown as T;
    return (await response.json()) as T;
  };
}
