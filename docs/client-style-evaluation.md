# 客户端形态评估：class、factory 与函数式

> 状态：评估完成，最终决策已实施。
> 范围：proto service 生成的 TypeScript 客户端形态，面向 React 和 React Query 前端项目。Vue、Angular、NestJS 本轮不纳入评估。
> 结论：采用 `class` 作为唯一客户端形态，通过构造函数注入 `HttpRequest`。`factory` 和 `functions` 形态已移除，`client_style` 参数已删除。

## 1. 结论

最终采用 `class` 形态：每个有生成方法的 service 导出一个 `export class XxxService`，构造函数接收 `HttpRequest`（含 streaming 方法时接收 `StreamingHttpRequest`）。

`factory` 和 `functions` 形态已从生成器移除，`client_style` 参数也已删除。`client_style=factory`、`client_style=functions`、`client_style=none` 不再被接受。

React 应用可以通过应用侧 Provider 统一提供 `HttpRequest`，再用 hook 创建并缓存 `new XxxService(send)`。生成文件本身仍然不依赖 React，也不保存全局状态。

在 React Query 项目里，`queryFn`、`mutationFn`、query options 工厂、路由 loader 和测试都消费同一个 service 实例。class 的方法名按 service 隔离，调用点保持 `users.GetUser(...)` 的简洁写法；传输层测试直接注入 fake `HttpRequest`，service 层测试可以通过子类覆写或 `new XxxService(fakeSend)` 完成。

## 2. 背景与约束

当前生成器有这些固定约束：

- proto 是唯一契约，一个 proto 生成一份自包含的 `.pb.gw.ts`。
- 传输由应用注入，生成代码只依赖 `HttpRequest` 或 `StreamingHttpRequest`。
- 生成代码不包含 fetch、axios、SSE 或 WebSocket 运行时。
- 输出必须通过严格 TypeScript 配置，包括 `strict`、`exactOptionalPropertyTypes` 和 `verbatimModuleSyntax`。
- 服务可以包含 unary、server streaming 和 bidi streaming 方法。
- 文件内所有导出名必须避免与消息、枚举、helper 和 TypeScript 全局名冲突。
- 生成代码保持框架无关，不能直接依赖 React。React 集成放在应用侧或可选适配层。

这些约束下，三种形态都能工作。差异在调用体验、类型语义、命名空间和打包结果。

## 3. 三种候选形态

### 3.1 factory（已移除）

```ts
export interface UserService {
  GetUser(request: GetUserRequest, options?: HttpCallOptions): Promise<User>;
}

export function createUserService(send: HttpRequest): UserService {
  return {
    async GetUser(request, options) {
      return send<User>({ ...options, url: `/v1/users/${request.id}`, method: "GET" });
    },
  };
}
```

应用侧写法：

```ts
const users = createUserService(send);
await users.GetUser({ id: "42" });
```

### 3.2 class（当前唯一形态）

```ts
export class UserService {
  private readonly send: HttpRequest;

  constructor(send: HttpRequest) {
    this.send = send;
  }

  async GetUser(request: GetUserRequest, options?: HttpCallOptions): Promise<User> {
    return this.send<User>({ ...options, url: `/v1/users/${request.id}`, method: "GET" });
  }
}
```

应用侧写法：

```ts
const users = new UserService(send);
await users.GetUser({ id: "42" });
```

### 3.3 functions（已移除）

```ts
export async function GetUser(
  send: HttpRequest,
  request: GetUserRequest,
  options?: HttpCallOptions,
): Promise<User> {
  return send<User>({ ...options, url: `/v1/users/${request.id}`, method: "GET" });
}
```

应用侧写法：

```ts
await GetUser(send, { id: "42" });
```

### 3.4 React Provider 统一注入 HttpRequest

functions 生成函数的签名仍然保留 `send` 参数。原因有两点：

- `.pb.gw.ts` 不依赖 React，不能读取 React context。
- 生成代码不保存全局状态，避免 SSR 请求之间串用传输、测试之间互相影响，以及多个后端共存时的冲突。

React 应用可以在应用侧增加 Provider 和 hook，把 `send` 绑定到调用上，组件里不必每次传 `send`。

```tsx
const HttpRequestContext = createContext<HttpRequest | null>(null);

export function HttpRequestProvider({
  send,
  children,
}: {
  send: HttpRequest;
  children: ReactNode;
}) {
  return <HttpRequestContext.Provider value={send}>{children}</HttpRequestContext.Provider>;
}

export function useHttpRequest(): HttpRequest {
  const send = useContext(HttpRequestContext);
  if (send == null) {
    throw new Error("missing HttpRequestProvider");
  }
  return send;
}
```

配合 class 使用时，Provider 可以缓存 service 实例：

```tsx
export function useUserService(): UserService {
  const send = useHttpRequest();
  return useMemo(() => new UserService(send), [send]);
}
```

组件调用点：

```tsx
const users = useUserService();
await users.GetUser({ id: "42" });
```

配合 functions 使用时，hook 需要把每个函数绑定到 `send`，或者组件里先取 `send` 再传给函数：

```tsx
export function useUserApi() {
  const send = useHttpRequest();
  return useMemo(
    () => ({
      GetUser: (request: GetUserRequest, options?: HttpCallOptions) =>
        GetUser(send, request, options),
    }),
    [send],
  );
}
```

Provider 的适用范围有边界：

- Provider 只覆盖 React 组件和 hook。React Query 的独立 queryFn、路由 loader、Server Component、Web Worker 和单元测试仍然需要显式传入 `send`，或使用模块级客户端实例。
- `send` 应该只创建一次，或者在 Provider 外层用 `useMemo` 保持稳定，避免每次渲染生成新值导致依赖它的 hook 重新计算。
- 多个 Provider 可以嵌套，分别提供不同后端的 `HttpRequest`。
- 如果让生成器直接输出 React hook，需要单独的 `react` 适配输出或额外运行时包，不能放进当前自包含的 `.pb.gw.ts`。当前不建议为默认生成文件引入 React 依赖。

在这个方案下，class 和 factory 的组件调用体验接近：Provider 里直接缓存 service 实例即可。functions 需要额外写逐函数绑定的 hook，或者继续在调用点传 `send`。最终选择 class，是为了保留 service 级类型和构造函数注入，同时只维护一种生成形态。

### 3.5 React Query 集成

React Query 不要求特定的客户端形态，但会放大 service 对象的优势。`queryFn` 和 `mutationFn` 通常写在自定义 hook、query options 工厂或路由 loader 中，这些位置需要一个稳定的客户端对象。

使用 class 时，自定义 hook 直接消费 service 实例：

```tsx
export function useUser(id: string) {
  const users = useUserService();
  return useQuery({
    queryKey: ["user", id],
    queryFn: ({ signal }) => users.GetUser({ id }, { signal }),
  });
}
```

mutation 也直接调用 service 方法：

```tsx
export function useUpdateUser() {
  const users = useUserService();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (request: UpdateUserRequest) => users.UpdateUser(request),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["user"] }),
  });
}
```

query options 工厂可以定义在组件外，把 service 作为参数传入：

```ts
export const userQueryOptions = (users: UserService, id: string) =>
  queryOptions({
    queryKey: ["user", id],
    queryFn: ({ signal }) => users.GetUser({ id }, { signal }),
  });
```

这个形态适合路由 loader 预取和单元测试。测试直接传入结构相同的 service mock 即可。

使用 functions 时也可以配合 React Query：

```tsx
export function useUser(id: string) {
  const send = useHttpRequest();
  return useQuery({
    queryKey: ["user", id],
    queryFn: ({ signal }) => GetUser(send, { id }, { signal }),
  });
}
```

这种写法可以工作，但每个自定义 hook 都要重复取 `send`，或者再写一个 `useUserApi` 把函数绑定到 `send`。query options 工厂定义在组件外时，需要额外传入 `send` 或绑定后的函数。组件测试也无法直接 mock 一个 service 对象，只能传假 `send` 或 mock 单个函数。

两种形态都能把 React Query 提供的 `signal` 传给生成的 `HttpCallOptions`，取消请求的能力不受影响。生成客户端本身不保存请求状态，缓存、失效和重试都由 React Query 管理。

在 Server Component 或 SSR 预取场景，React context 不可用。class 可以按请求创建实例：

```ts
const users = new UserService(requestScopedSend);
await queryClient.prefetchQuery(userQueryOptions(users, id));
```

functions 同样可以传请求级 `send`，但每个调用点都要显式携带它。

React Query 自身的实现也说明了状态对象的边界。在 `@tanstack/react-query` 和 `@tanstack/query-core` 5.108.9 中，`QueryClient`、`QueryCache`、`MutationCache`、`Query`、`QueryObserver` 和 `MutationObserver` 都是 class。React 层的 `useQuery`、`useMutation`、`useQueryClient` 和 `queryOptions` 是函数。包内没有 `createQueryClient` 工厂，文档和示例统一使用 `new QueryClient()`。

这些 class 持有缓存、观察者、订阅关系和 `mount`/`unmount` 生命周期，需要私有字段保护内部状态。生成的服务客户端只持有应用注入的 `HttpRequest`，没有自己的缓存或生命周期。React Query 选择 class 的理由不能直接套用到生成客户端上。

### 3.6 Mock 能力对比

Mock 需要分三层看，三种形态的结论不同。

第一层是 mock 传输层 `HttpRequest`。三种形态一样简单。

```ts
const fakeSend: HttpRequest = async <T>(options: HttpRequestOptions): Promise<T> => {
  calls.push(options);
  return fixture as T;
};

const users = new UserService(fakeSend);
```

这层测试验证 URL、query 和 body 的组装，也是当前生成器测试的主要方式。

第二层是 mock 整个 service 对象，让方法直接返回测试数据。

factory 返回接口，可以直接用对象字面量 mock：

```ts
const users: UserService = {
  GetUser: vi.fn().mockResolvedValue(userFixture),
  ListUsers: vi.fn(),
  CreateUser: vi.fn(),
  UpdateUser: vi.fn(),
};
```

class 带有 `private readonly send`，实例类型包含私有成员，普通对象不能直接赋给 `UserService`。TypeScript 5.9.3 实测会报 TS2741。可行的做法有三种：

```ts
class FakeUserService extends UserService {
  constructor() {
    super(async () => {
      throw new Error("unused transport");
    });
  }

  override async GetUser() {
    return userFixture;
  }
}
```

- 继承 class 并覆写方法。可以工作，但需要给父类构造传一个不会使用的 `send`，每个要覆写的方法都要写签名。
- 用 Vitest 或 Jest 的模块 mock 替换整个导出。可以工作，但类型检查覆盖不到，mock 范围和真实模块不一致。
- 额外生成一个 `UserServiceClient` 接口，让 class 实现它。这样对象字面量可以赋给接口类型，但需要多一份声明，而且调用方必须使用接口类型而不是 class 类型。

functions 没有 service 对象。测试要么传 fake `send`，要么用模块 mock 替换单个函数。在 React Query 自定义 hook 测试里，每个被使用的函数都需要单独 mock。

第三层是 React Query 和组件测试。Provider 的 context 类型如果是 factory 返回的 `UserService` 接口，测试可以直接注入对象字面量 mock。如果 context 类型是 class，普通对象 mock 会遇到同样的私有字段限制，需要 `new UserService(fakeSend)`、子类或额外的接口类型。

所以 class 是否“最好 mock”取决于 mock 的对象。mock 传输层时三种形态一样。mock service 方法返回值和替换整个 service 时，factory 的接口最直接。class 的优势在 DI 容器按 class token 注册和子类覆写。最终决定使用 class，并且不额外生成 `UserServiceClient` 接口；service 层测试使用子类覆写或直接注入 fake `HttpRequest`。

## 4. 对比结果

| 维度 | class | factory | functions |
| --- | --- | --- | --- |
| 调用写法 | `users.GetUser(...)` | `users.GetUser(...)` | `GetUser(send, ...)` |
| 传输注入 | 构造函数 | 闭包 | 每次调用显式传参 |
| 方法名作用域 | 每个 service 内 | 每个 service 内 | 整个 proto 文件 |
| 同名方法冲突 | 不会 | 不会 | 会变成 `Get` 和 `Get2` |
| 按方法 tree-shaking | 不支持 | 不支持 | 支持 |
| 模块级 tree-shaking | 支持 | 支持 | 支持 |
| 结构类型和对象 mock | 受 private 字段限制，需子类、模块 mock 或额外接口 | 接口可直接用对象字面量 mock | 没有 service 对象，只能 mock 单个函数或传 fake `send` |
| 传输层 mock | 一样，传 fake `HttpRequest` | 一样，传 fake `HttpRequest` | 一样，传 fake `HttpRequest` |
| `this` 绑定风险 | 有 | 无 | 无 |
| service 级类型 | class 本身 | 接口 | 无 |
| 生成源码重复度 | 方法声明一次 | 接口和实现各声明一次，JSDoc 也重复 | 每个 binding 一个函数 |
| streaming 传输类型 | 整个 service 取较宽的 `StreamingHttpRequest` | 整个 service 取较宽的 `StreamingHttpRequest` | 按方法分别取 `HttpRequest` 或 `StreamingHttpRequest` |
| `erasableSyntaxOnly` 兼容 | 显式字段赋值可以，parameter property 不行 | 可以 | 可以 |
| React Provider 集成 | 可以配合，但没有必要 | hook 返回缓存后的 service 实例 | hook 需要逐函数绑定 `send`，或调用点继续传 `send` |
| React Query 集成 | 可以配合，但私有字段不利于 mock | 最直接。service 实例可传给 queryFn、mutationFn、query options 和 loader | 可用，但每个 hook 需重复传 `send` 或写绑定 hook，query options 工厂也要传 `send` |
| 主要适用场景 | 当前唯一形态，配合 React Provider 和 React Query 使用 | 已移除 | 已移除 |

## 5. 实测 tree-shaking

### 5.1 方法

在临时目录构造三种形态的 `UserService`，每个 service 有 3 个方法，分别是 `GetUser`、`ListUsers` 和 `DeleteUser`。

入口文件只 import 并调用 `GetUser`。

使用仓库 `examples` 工作区已安装的 `rolldown 1.5.1` 打包成 ESM 并压缩。

这不是完整生成器的输出，只用于比较三种形态的裁剪行为。三种形态使用相同的方法体和相同的入口逻辑。

### 5.2 结果

| 形态 | 压缩后大小 | 输出中保留的方法 |
| --- | --- | --- |
| class | 712 B | `GetUser`、`ListUsers`、`DeleteUser` |
| factory | 668 B | `GetUser`、`ListUsers`、`DeleteUser` |
| functions | 231 B | 只有 `GetUser` |

结论有三点：

- functions 可以按方法裁剪，只保留被 import 的函数。
- factory 返回的对象字面量会保留全部方法。
- class 也会保留全部方法，而且比 factory 稍大，因为需要保存 `send` 字段和构造函数。

### 5.3 类型检查验证

使用 `examples/axios` 中的 TypeScript 5.9.3 验证了以下行为：

- 显式字段赋值的 class 可以通过 `strict`、`exactOptionalPropertyTypes`、`verbatimModuleSyntax` 和 `erasableSyntaxOnly`。
- 使用 parameter property 的 class 在 `erasableSyntaxOnly` 下报 TS1294。
- 带 `private readonly send` 的 class 不能接受结构相同的普通对象作为 mock，报 TS2741。
- factory 返回的接口类型可以接受结构相同的普通对象作为 mock。

## 6. 逐项分析

### 6.1 class 的优点

- 调用点简洁，不需要每次传 `send`。
- 构造函数注入依赖，符合 OOP 和 DI 容器的使用习惯。
- 方法名按 service 隔离，两个 service 可以有同名 RPC。
- 生成源码只需要写一次方法签名和方法体。factory 以前在接口和实现里各写一次，JSDoc 也输出两次。

### 6.2 class 的代价

- 引入 `this`。把方法解构出来或直接作为回调传递时会丢失绑定。
- `private readonly send` 让 class 类型带私有成员，结构相同的对象不能直接赋给 `UserService`。测试仍可注入假的 `HttpRequest`，但组件测试里直接 mock service 对象会更麻烦。
- 不能按方法 tree-shaking，压缩后体积略大于已移除的 factory。
- service 名字进入值命名空间，必须检查与消息、枚举的同名冲突。
- 对 React、Vue 这类函数式前端项目，class 没有明显收益。

### 6.3 functions 的优点

- 按方法 tree-shaking 最好。实测只保留一个方法时是 231 B。
- 没有 `this`，函数可以直接解构、传递和组合。
- 依赖显式，测试直接传假 `send`。
- unary 和 streaming 方法可以使用各自的传输类型。
- 完全兼容 `erasableSyntaxOnly`。

### 6.4 functions 的代价

- 每次调用都要传 `send`。调用方通常还会写一层闭包包装，包装后就接近 factory。
- 同一文件内多个 service 的 RPC 共享顶层命名空间。两个 service 都有 `Get` 时，生成的导出名会变成 `Get` 和 `Get2`。现有测试 `TestClassMethodNamesAreScopedPerService` 在 `internal/generator/defects_test.go` 覆盖了 class 形态下按 service 隔离方法名的行为。
- 没有 service 级类型，不能把整个 service 作为一个依赖类型传递。
- service 注释没有独立承载位置，分组主要靠注释和函数名。

### 6.5 factory 的优点

- 调用点简洁，不需要 `this`。
- 方法名按 service 隔离，不会出现 `Get2`。
- 返回接口，结构类型友好，测试可以直接构造对象 mock。
- 传输通过闭包注入，调用点不用重复传参。
- 过去已实现并作为默认形态，示例项目也曾使用。

### 6.6 factory 的代价

- 接口和对象字面量重复声明方法签名，JSDoc 也重复输出。
- 不能按方法 tree-shaking。
- 每个 service 导出两个符号，接口和 factory 函数。
- service 内有 streaming 方法时，factory 的 `send` 参数统一要求 `StreamingHttpRequest`。

## 7. 最终决策

### 7.1 采用 class 作为唯一形态

最终决定使用 class：`export class XxxService`，构造函数注入 `HttpRequest`，方法通过 `this.send` 调用传输层。

选择 class 的原因：

- 调用点保持 `users.GetUser(...)`，不需要每次传 `send`。
- 方法名按 service 隔离，不会出现同名 RPC 被改成 `Get2`。
- 生成源码只声明一次方法签名，不需要接口和实现各写一遍。
- service 名称同时占用类型和值命名空间，生成阶段统一做冲突检查。
- 应用侧 Provider 可以直接缓存 `new XxxService(send)`，React Query 的 `queryFn`、`mutationFn`、query options 和路由 loader 都可以复用同一个实例。

已知代价：不支持按方法 tree-shaking、方法解构会丢失 `this`、`private readonly send` 让普通对象不能直接作为 `UserService` mock。这些代价已接受；测试以注入 fake `HttpRequest` 为主，需要替换 service 方法时使用子类覆写。

### 7.2 移除 factory 和 functions

`factory` 和 `functions` 形态已从生成器删除，`client_style` 参数已删除。保留多个形态会让命名、冲突检查、测试和文档都维护多套分支，而实际目标场景只需要一种稳定的 service 对象形态。

### 7.3 实现约束

- 使用显式字段声明和赋值，不使用 parameter property，保持 `erasableSyntaxOnly` 兼容。
- 在 model 和 plan 阶段把 service 名同时保留到类型命名空间和值命名空间，并检查与消息、枚举、helper 和全局名的冲突。
- 文档说明 `this` 绑定限制，方法作为回调时需要 bind 或箭头函数包装。
- `docs/client-style-class.md` 已更新为实现说明；`docs/client-style-functions.md` 标记为已被移除的历史设计。

## 8. 决策摘要

| 问题 | 决策 |
| --- | --- |
| 默认生成 class 还是函数式 | class。每个 service 导出 `export class XxxService` |
| 是否需要 factory 形态 | 否，已移除 |
| 是否需要顶层函数形态 | 否，已移除 |
| 是否保留 `client_style` 参数 | 否，参数已删除，传入会作为未知参数报错 |
| React 中如何统一 HttpRequest | 应用侧 Provider 提供 `send`，hook 用 `useMemo` 缓存 `new XxxService(send)` |
| React Query 下如何调用 | service 实例传给 `queryFn`、`mutationFn`、query options 和路由 loader |
| 哪种形态最容易 mock | 传输层直接注入 fake `HttpRequest`；service 层使用子类覆写或 `new XxxService(fakeSend)` |
| 是否生成 React Query hook | 不在核心生成器里生成。应用侧写薄 hook；需要时再考虑单独适配包 |
| 是否支持按方法 tree-shaking | 否，摇树粒度为整个 service 或文件 |
