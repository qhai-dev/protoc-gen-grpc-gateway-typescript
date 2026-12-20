# 客户端形态设计：函数式（顶层函数 + 显式注入 send）

> 状态：已废弃，仅保留为历史设计记录。`client_style=functions` 和 `client_style` 参数已从生成器移除，当前唯一客户端形态是 class（见 `docs/client-style-class.md`）。
> 范围：曾评估过的顶层函数形态，以及它与依赖注入、tree-shaking 的关系。

## 1. 目标与约束

- proto 是唯一契约：一个 proto 生成一份自包含的 `.pb.gw.ts`。
- **传输必须由应用注入**：生成代码不生成 `fetch` / axios / SSE / WebSocket 运行时。
- 类型安全、无隐藏状态、可被现代 bundler 按方法 tree-shake。
- 输出确定、可被严格 TypeScript 配置编译。

## 2. 生成形态

以 `quickstart/v1/user.proto` 为例：

```ts
export interface HttpRequestOptions {
  url: string;
  method: string;
  body?: unknown;
  headers?: HeadersInit;
  signal?: AbortSignal;
}

export type HttpCallOptions = Omit<HttpRequestOptions, "url" | "method" | "body">;
export type HttpRequest = <T>(options: HttpRequestOptions) => Promise<T>;

export async function GetUser(
  send: HttpRequest,
  request: GetUserRequest,
  options?: HttpCallOptions,
): Promise<User> {
  if (request.id == null) {
    throw new Error("missing required path parameter: id");
  }

  return send<User>({
    ...options,
    url: `/v1/users/${encodeURIComponent(String(request.id))}`,
    method: "GET",
  });
}

export async function ListUsers(
  send: HttpRequest,
  request: ListUsersRequest,
  options?: HttpCallOptions,
): Promise<ListUsersResponse> {
  const query = new URLSearchParams();
  if (request.pageSize != null) {
    query.append("pageSize", String(request.pageSize));
  }
  // ...
  const queryString = query.toString();

  return send<ListUsersResponse>({
    ...options,
    url: `/v1/users`.concat(queryString === "" ? "" : `?${queryString}`),
    method: "GET",
  });
}

// 其余 binding 同理
```

每个 HTTP binding 生成一个顶层 `export async function`：

- 参数顺序固定：`send: HttpRequest`、`request: XxxRequest`、`options?: HttpCallOptions`。
- 方法名沿用 binding 的 `ClientName`：`GetUser`、`GetUserBinding2` 等。
- 同一 proto 文件里的多个 service 共享顶层命名空间；model 已保证方法名在文件内唯一。
- 返回值、路径、query、body、`response_body` 的生成逻辑与 class 形态完全一致。

### 应用侧注入与调用

```ts
import { GetUser, ListUsers } from "./proto/quickstart/v1/user.pb.gw.js";
import type { HttpRequest, HttpRequestOptions } from "./proto/quickstart/v1/user.pb.gw.js";

const send: HttpRequest = async <T>(options: HttpRequestOptions): Promise<T> => {
  // 应用自己的 fetch / axios / mock / 鉴权 / 重试实现
};

const user = await GetUser(send, { id: "42" });
const page = await ListUsers(send, { pageSize: 20, query: "ada" });
```

需要鉴权时，在注入前包装 `send`，只包装一次：

```ts
const authedSend = withBearer(send, token);
const user = await GetUser(authedSend, { id: "42" });
```

### 测试

```ts
const calls: HttpRequestOptions[] = [];
const fakeSend: HttpRequest = async <T>(options: HttpRequestOptions): Promise<T> => {
  calls.push(options);
  return { id: "42", displayName: "Ada" } as T;
};

await GetUser(fakeSend, { id: "42" });
// 直接断言 calls[0]
```

## 3. 依赖注入设计

### 3.1 显式参数注入

- 每个方法把 `send` 作为第一个参数，依赖在调用点显式传入。unary 方法接收 `HttpRequest`，streaming 方法接收继承它的 `StreamingHttpRequest`。
- 没有构造函数、没有实例状态、没有隐式单例；函数是纯的（除了调用 `send`）。
- 应用可以：
  - 直接传同一个 `send`；
  - 传包装后的 `send`（鉴权、重试、日志、超时、mock）；
  - 用本地闭包固定 `send`，得到局部函数：
    ```ts
    const getUser = (request: GetUserRequest, options?: HttpCallOptions) =>
      GetUser(send, request, options);
    ```
    这个包装是应用侧代码，不进入生成文件，也不影响未使用方法被摇掉。
- 不需要 DI 容器；如果框架使用容器，可把 `send` 作为依赖注入到应用自己的包装函数中。

### 3.2 无 `this` 问题

- 函数没有 `this`，可以直接解构、传递、作为回调：
  ```ts
  const getUser = GetUser.bind(null, send);
  const user = await getUser({ id: "42" });
  ```
- 不需要担心实例方法丢失绑定。

### 3.3 分组调用（可选，应用侧）

生成器不生成 `createXxxService` 对象，因为对象字面量会破坏按方法 tree-shaking。
如果业务代码希望有分组对象，可在应用侧按需组合：

```ts
const users = {
  GetUser: (request: GetUserRequest, options?: HttpCallOptions) =>
    GetUser(send, request, options),
  ListUsers: (request: ListUsersRequest, options?: HttpCallOptions) =>
    ListUsers(send, request, options),
};
```

只有被写进这个对象的函数会被引用；其他方法仍可被 tree-shake。

## 4. 与当前架构的映射

当前 B+ 流水线是 `model → plan → generator → codegen`。函数式形态曾实现为 `client_style=functions`，现已随 `client_style` 参数一起移除；以下映射表仅用于记录历史设计：

| 层 | 变化 |
| --- | --- |
| `internal/config` | `client_style` 支持 `functions`；若最终只保留 class/functions，默认值在 class 文档中决定。 |
| `internal/naming` | 若移除 factory，可删除 `FactoryName`；函数形态不需要 factory 名。 |
| `internal/model` | `Service.FactoryName` 可删除；binding 的 `ClientName` 仍用于函数名，model 已保证文件内唯一。 |
| `internal/plan` | `ServicePlan` 仍按 service 分组描述方法；是否需要保留 service 分组只影响注释/跳过原因的组织，不影响函数输出。 |
| `internal/generator/client.go` | `writeFunctionService` 生成顶层函数；`writeStatements` / `writeRequest` 接收 `send` 参数名。 |
| `internal/generator/pipeline.go` | `checkReservedNames` 在 `functions` 模式下把每个 binding 的 `ClientName` 加入保留名检查（现有逻辑已支持）。 |
| 测试/示例/文档 | 为 quickstart 增加 functions 用法示例或说明；补充 tree-shaking 验证。 |

### 生成文件结构

1. header
2. 枚举 / 消息类型
3. 按需出现的 `JsonValue`
4. 固定的 `HttpRequestOptions` / `HttpCallOptions` / `HttpRequest`
5. 按需出现的 `encodePathSegments`
6. 每个有生成方法的 service：先输出 service 注释（及跳过注释），然后为每个 binding
   输出一个顶层 `export async function`

没有生成方法的 service 只留下注释和跳过原因，不生成函数。

## 5. Tree-shaking 分析

### 5.1 模块级

- 生成文件没有模块级副作用；未使用的生成文件可整文件摇掉。
- 仅 `import type` 引入类型时，编译后完全擦除。

### 5.2 方法级

**支持按方法 tree-shaking（这是函数式形态的核心优势）。**

- 每个 RPC binding 是一个独立的顶层 `export async function`。
- 现代 bundler（Rollup/Vite、esbuild、webpack）可以静态判断未使用的顶层导出函数并删除。
- 如果只 import `GetUser`，未使用的 `ListUsers`、`CreateUser`、`UpdateUser` 会被删除；
  只被这些未使用函数引用的 `encodePathSegments` 常量也会随之删除。
- 注意：
  - 需要 ESM 静态导入；如果应用用动态属性访问或整体 `import * as api` 后再动态调用，
    bundler 无法裁剪。
  - 发布为包时建议在 `package.json` 标记 `"sideEffects": false`，确保跨包 re-export
    场景也能被 webpack 等正确裁剪。
  - `HttpRequest` / `HttpCallOptions` 等是纯类型，运行时无体积。
  - `JsonValue` 是类型别名，运行时无体积；`encodePathSegments` 是唯一可能出现的运行时 helper。

## 6. 优点

- **按方法 tree-shaking**：只打包实际调用的 RPC。
- **无状态、无 `this`**：函数可自由传递、解构、组合。
- **DI 透明**：`send` 是显式参数，测试时直接传 fake；没有实例生命周期。
- **无额外运行时对象**：不需要构造实例或 factory 对象。
- **与函数式代码风格一致**：便于封装成应用自己的局部 API 或 hooks。
- **生成代码更直接**：每个方法一个函数声明，没有 class/interface/对象字面量包装。

## 7. 代价与风险

- **调用点重复传 `send`**：每次调用都写 `GetUser(send, request)`；可以通过应用侧
  闭包/包装缓解，但生成器本身不提供分组对象。
- **没有 service 实例**：不能在运行时用 `instanceof`、继承或覆写方法；依赖注入表现为
  参数注入而不是对象装配。
- **顶层命名空间**：同一文件多个 service 的方法都在顶层导出，依赖 model 的唯一命名；
  方法名冲突会被自动编号（如 `Binding2`）或需要 proto 侧注意。
- **服务级文档/分组弱**：service 只体现为注释和函数集合；IDE 里不像 class 那样聚合。
- **仍然需要保留类型契约**：`HttpRequest` 等固定类型仍内联在每个文件，不生成共享 runtime。

## 8. 适用场景

适合：

- 前端应用或 SDK 对 bundle 体积敏感，希望只打包实际使用的 RPC；
- 团队偏好函数式风格，或使用 React/Vue hooks 等方式组织调用；
- 测试以注入 fake `send` 为主；
- 调用方愿意每次传 `send`，或愿意写应用侧的轻量包装。

不适合：

- 希望 `users.GetUser(...)` 这种面向对象调用风格；
- 希望用类/接口做 DI 装配、继承或 `instanceof` 判断；
- 团队不希望调用点重复出现 `send` 参数且不愿写包装层。
