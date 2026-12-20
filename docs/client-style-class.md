# 客户端形态设计：Class + 构造函数依赖注入

> 状态：已实施。class 是唯一客户端形态，factory 和 functions 形态以及 `client_style` 参数已移除。
> 范围：proto service 生成的 TypeScript 客户端形态，通过构造函数注入应用提供的 `HttpRequest`。

## 1. 目标与约束

- proto 是唯一契约：一个 proto 生成一份自包含的 `.pb.gw.ts`，包含消息、枚举、
  固定的 `HttpRequest` 契约和客户端。
- **传输必须由应用注入**：生成代码不生成 `fetch` / axios / SSE / WebSocket 运行时。
- 类型安全、调用直观、便于依赖注入和测试。
- 输出确定、可被严格 TypeScript 配置编译（`strict`、`exactOptionalPropertyTypes`、
  `verbatimModuleSyntax`）。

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

export class UserService {
  private readonly send: HttpRequest;

  constructor(send: HttpRequest) {
    this.send = send;
  }

  async GetUser(
    request: GetUserRequest,
    options?: HttpCallOptions,
  ): Promise<User> {
    if (request.id == null) {
      throw new Error("missing required path parameter: id");
    }

    return this.send<User>({
      ...options,
      url: `/v1/users/${encodeURIComponent(String(request.id))}`,
      method: "GET",
    });
  }

  async ListUsers(
    request: ListUsersRequest,
    options?: HttpCallOptions,
  ): Promise<ListUsersResponse> {
    const query = new URLSearchParams();
    if (request.pageSize != null) {
      query.append("pageSize", String(request.pageSize));
    }
    // ...
    return this.send<ListUsersResponse>({
      ...options,
      url: `/v1/users`.concat(query.toString() === "" ? "" : `?${query.toString()}`),
      method: "GET",
    });
  }

  // 其余 binding 同理
}
```

### 应用侧注入

```ts
const send: HttpRequest = async <T>(options: HttpRequestOptions): Promise<T> => {
  // 应用自己的 fetch / axios / mock / 鉴权 / 重试实现
};

const users = new UserService(send);
const user = await users.GetUser({ id: "42" });
```

需要鉴权或日志时，在注入前包装 `HttpRequest` 即可：

```ts
const authedSend = withBearer(send, token);
const users = new UserService(authedSend);
```

### 测试

```ts
const calls: HttpRequestOptions[] = [];
const fakeSend: HttpRequest = async <T>(options: HttpRequestOptions): Promise<T> => {
  calls.push(options);
  return { id: "42", displayName: "Ada" } as T;
};

const users = new UserService(fakeSend);
await users.GetUser({ id: "42" });

// 直接断言 calls[0].url / method / body / headers
```

## 3. 依赖注入设计

### 3.1 构造函数注入

- `UserService` 的唯一构造参数是 `send: HttpRequest`。
- 依赖是显式的，不依赖模块单例、全局变量或隐式上下文。
- 应用负责组装：`new UserService(http)`；不需要容器、token 或装饰器。
- 可以在同一进程创建多个实例，分别注入不同 transport（例如公网 API 与内部 mock）。

### 3.2 `send` 的可见性

| 写法 | 说明 |
| --- | --- |
| `private readonly send: HttpRequest; constructor(send: HttpRequest) { this.send = send; }` | 生成器采用的写法：显式字段赋值，不依赖 TypeScript parameter property，兼容 `erasableSyntaxOnly`。 |
| `constructor(private readonly send: HttpRequest) {}` | parameter property 写法更短，但在 `erasableSyntaxOnly` 下会报 TS1294，生成器不使用。 |
| `constructor(protected readonly send: HttpRequest) {}` | 允许子类访问，便于继承扩展或测试覆写；生成器不使用。 |

生成代码固定使用显式字段赋值，以兼容只做类型擦除的工具链。

### 3.3 类型与 mock

- 类本身可以作为类型：`let users: UserService`。
- 测试不需要构造假的 `UserService` 子类，直接传入假的 `HttpRequest` 即可。
- 因为类含 `private` 成员，TypeScript 的 nominal 规则会让结构相同的其他类/对象
  不能直接赋值给 `UserService`。如果确实需要面向接口 mock，可以：
  - 继续用 `new UserService(fakeSend)`（最常用）；
  - 或额外生成一个 `UserServiceClient` interface 供外部实现（会增加一份声明，
    当前设计默认不生成）。
- `instanceof UserService` 可用；是否使用取决于业务代码，不构成生成契约的一部分。

### 3.4 方法调用与 `this`

- 类方法使用 `this.send`，因此必须通过实例调用：
  ```ts
  await users.GetUser({ id: "42" });       // 正确
  ```
- 不能直接解构后调用：
  ```ts
  const { GetUser } = users;
  await GetUser({ id: "42" });             // this 丢失，运行时错误
  ```
- 若需要把方法作为回调传递，应绑定或包一层：
  ```ts
  const getUser = users.GetUser.bind(users);
  ```
- 不推荐把方法生成为箭头函数类字段来规避 `this`：那会让每个实例都分配一组闭包，
  也仍然不能按方法 tree-shake，且生成的实例字段形态不如原型方法常规。

## 4. 与当前架构的映射

当前 B+ 流水线是 `model → plan → generator → codegen`。class 形态的实现分布如下：

| 层 | 变化 |
| --- | --- |
| `internal/config` | 删除 `client_style` 参数及相关模式常量；传入该参数会作为未知参数报错。 |
| `internal/naming` | 删除 `FactoryName`。 |
| `internal/model` | 删除 `Service.FactoryName`；service 名称同时进入类型和值命名空间参与冲突保留，防止 message/enum/helper 与 class 同名。 |
| `internal/plan` | 删除 `ServicePlan.FactoryName`；method 名称作用域按 service 隔离；`declaredNames` 和 `emittedNamespaces` 把 service class 名同时计入类型和值命名空间。 |
| `internal/generator/client.go` | 删除 factory 和 functions 渲染，统一由 `writeClassService` 生成 class；传输调用改为 `this.send`，构造函数接收 `HttpRequest` 或 `StreamingHttpRequest`。 |
| `internal/codegen/helpers.go` | `HttpRequest` 契约文本不变，注释改为引用生成的 service class。 |
| 测试/示例/文档 | 已更新 bookstore、quickstart、README、架构文档和输出断言。 |

### 生成文件结构

1. header
2. 枚举 / 消息类型
3. 按需出现的 `JsonValue`
4. 固定的 `HttpRequestOptions` / `HttpCallOptions` / `HttpRequest`
5. 按需出现的 `encodePathSegments`
6. 每个有生成方法的 service 一个 `export class XxxService`

没有生成方法的 service 仍然只留下注释和跳过原因，不生成空 class。

## 5. Tree-shaking 分析

### 5.1 模块级

- 生成文件没有模块级副作用：只有类型声明、函数/类声明和按需出现的 `const` helper。
- 如果应用完全不用某个生成文件，在 ESM + `sideEffects: false` 或 bundler 正常静态分析下，
  整个模块可以摇掉。
- 仅 `import type` 引入类型时，编译后完全擦除，不产生运行时体积。

### 5.2 方法级

**不支持按方法 tree-shaking。**

- `export class UserService` 一旦被 import，class 声明及其全部原型方法都会被保留。
- 现代 bundler（Rollup/Vite、esbuild、webpack）不会安全地删除 class 上未被调用的方法，
  因为类可能被实例化、继承、反射或整体传递。
- 因此 class 形态的摇树粒度是“整个 service/文件”，不是“单个 RPC 方法”。
- 当前只保留 class 形态；如果未来按方法摇树成为硬要求，需要重新评估生成形态。

## 6. 优点

- **DI 语义清晰**：构造函数直接声明依赖，符合常规 OOP / DI 习惯。
- **调用简洁**：`users.GetUser(...)`，不需要每个调用都传 `send`。
- **测试方便**：`new UserService(fakeSend)` 即可替换传输。
- **类型名复用**：原来的 `UserService` 接口可以直接变成 `UserService` 类。
- **实例封装**：`send` 私有、只读，外部难以绕过封装直接替换。
- **便于扩展**：需要子类化或覆写方法时，`protected send` + 继承即可（如果选择 protected）。

## 7. 代价与风险

- **没有方法级 tree-shaking**：无法解决“只用 GetUser 却打包整个 service”的问题。
- **`this` 绑定陷阱**：解构方法或把方法直接当回调会丢失 `this`。
- **子类/接口 mock 受限**：`private` 字段让结构 mock 变难；通常通过注入 fake `HttpRequest`
  解决。
- **类名占用**：service 名变成运行时 class 声明；与同名 message/enum 的冲突仍需生成阶段报错
  （现有名称保留机制可覆盖）。
- **转译器要求**：parameter property 是 TypeScript 语法；使用显式字段赋值可规避工具链差异。

## 8. 适用场景

适合：

- 团队偏好 OOP / class 风格的 API；
- 依赖注入和 mock 主要通过构造函数替换 transport；
- 以 service 为单位组织代码，不追求按 RPC 方法裁剪 bundle；
- 希望调用侧写 `users.GetUser(...)`，不想每次传 `send`。

不适合：

- 库/SDK 对包体积敏感，要求只打包实际调用的 RPC；
- 需要把生成的方法作为无状态函数自由传递、解构；
- 使用函数式风格组织业务代码。
