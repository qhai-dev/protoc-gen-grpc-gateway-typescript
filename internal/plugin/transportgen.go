package plugin

import "github.com/qhai-dev/protoc-gen-grpc-gateway-typescript/internal/codegen"

// writeJSONValue emits the recursive JsonValue alias used by Struct, Value and
// ListValue.
func writeJSONValue(f *codegen.File) {
	f.P("type JsonValue =")
	f.Indent(func() {
		f.P("| null")
		f.P("| boolean")
		f.P("| number")
		f.P("| string")
		f.P("| JsonValue[]")
		f.P("| { [key: string]: JsonValue };")
	})
}

// writeTransportTypes emits the application-injected unary HttpRequest
// contract and its request option types.
func writeTransportTypes(f *codegen.File) {
	writeRequestOptionTypes(f)
	f.P("")
	f.P("/** The transport the generated clients call. */")
	f.P("export type HttpRequest = <T>(options: HttpRequestOptions) => Promise<T>;")
}

// writeStreamTransportTypes emits the streaming transport contract for a file
// with streaming methods.
func writeStreamTransportTypes(f *codegen.File) {
	f.P("/** One server-streaming call: subscribe to events, errors, and close. */")
	f.P("export interface ServerStream<T> {")
	f.Indent(func() {
		f.P("onEvent(listener: (data: T) => void): () => void;")
		f.P("onError(handler: (error: Error) => void): void;")
		f.P("close(): void;")
	})
	f.P("}")
	f.P("")
	f.P("/** One bidirectional call; extends ServerStream with sending messages. */")
	f.P("export interface DuplexStream<TIn, TOut> extends ServerStream<TOut> {")
	f.Indent(func() {
		f.P("send(data: TIn): void;")
	})
	f.P("}")
	f.P("")
	f.P("/** The transport the generated streaming clients call. */")
	f.P("export interface StreamingHttpRequest extends HttpRequest {")
	f.Indent(func() {
		f.P("serverStream<T>(options: HttpRequestOptions): ServerStream<T>;")
		f.P("duplexStream<TIn, TOut>(options: HttpRequestOptions): DuplexStream<TIn, TOut>;")
	})
	f.P("}")
}

func writeRequestOptionTypes(f *codegen.File) {
	f.P("/** One HTTP request as the generated clients hand it to the transport. */")
	f.P("export interface HttpRequestOptions {")
	f.Indent(func() {
		f.P("/** Path and query string, relative to the transport's base URL. */")
		f.P("url: string;")
		f.P("/** HTTP method, upper case. */")
		f.P("method: string;")
		f.P("/** Request body as a plain object using protojson field names. */")
		f.P("body?: unknown;")
		f.P("headers?: HeadersInit;")
		f.P("signal?: AbortSignal;")
	})
	f.P("}")
	f.P("")
	f.P("/** Per-call options; url, method and body are filled in by the generated client. */")
	f.P(`export type HttpCallOptions = Omit<HttpRequestOptions, "url" | "method" | "body">;`)
}
