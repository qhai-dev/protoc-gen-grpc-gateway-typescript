# protoc-gen-grpc-gateway-ts 的 `generator/template.go` 设计分析

> 分析对象：`third_party/protoc-gen-grpc-gateway-ts/generator/template.go`
>
> 结论：它**不是读取外部 `.tmpl` 模板文件**，而是把 TypeScript 源码模板直接内嵌在 Go 字符串常量里，用 Go 标准库 `text/template` 在 protoc 插件运行时渲染出前端 `.pb.ts` 文件。

## 1. 整体位置与调用链

`protoc-gen-grpc-gateway-ts` 的生成流程如下：

```text
protoc
  └─ main.go
       ├─ decodeReq()                 解码 CodeGeneratorRequest
       ├─ getParamsMap(req)           解析 --grpc-gateway-ts_out 参数
       ├─ generator.New(paramsMap)    创建 Registry，保存参数
       └─ generator.Generate(req)
            ├─ Registry.Analyse(req)
            │    └─ 遍历 proto descriptor，构建 []*data.File
            ├─ GetTemplate(registry)  创建 file 模板
            ├─ generateFile(fileData) 逐个 proto 执行模板
            └─ generateFetchModule()  按需生成共享 fetch 运行时
```

`template.go` 主要承担三件事：

1. 内嵌两个模板字符串：
   - `tmpl`：每个 proto 对应的业务文件模板，输出 `xxx.pb.ts`
   - `fetchTmpl`：共享请求运行时模板，输出 `fetch.pb.ts`
2. 注册模板辅助函数：`include`、`tsType`、`renderURL`、`buildInitReq`、`fieldName`
3. 提供少量直接拼接 TypeScript 文本的 Go 函数

真正驱动渲染的是 `generator.go`：

```go
tmpl := GetTemplate(t.Registry)
...
generated, err := t.generateFile(fileData, tmpl)
```

其中 `generateFile` 的核心就是：

```go
if fileData.IsEmpty() {
    w.Write([]byte(fmt.Sprintln("export default {}")))
} else {
    err := tmpl.Execute(w, fileData)
    ...
}
```

也就是说，模板的输入数据不是 descriptor，而是 `registry` 预先分析好的 `*data.File`。

## 2. 数据流：模板只消费 `data.File`

`Registry.Analyse` 把 proto descriptor 转换成 `data` 包里的中间模型：

```text
CodeGeneratorRequest
  └─ Registry.Analyse
       ├─ analyseFile
       │    ├─ analyseEnumType
       │    ├─ analyseMessage
       │    ├─ analyseService
       │    └─ addFetchModuleDependencies
       └─ 生成 []*data.File
```

模板拿到的 `*data.File` 包含：

- `Dependencies`：外部依赖文件，模板渲染成 `import * as X from "..."`
- `Enums`：顶层枚举（嵌套枚举会被提升到文件顶层并重命名）
- `Messages`：顶层消息（嵌套消息同样会被提升到顶层）
- `Services`：service 和方法列表
- `TSFileName`：输出文件名
- `EnableStylingCheck`：是否保留 lint/ts-check 指令

模板不直接读 `FileDescriptorProto`，也不做 HTTP 规则解析。这些工作已经在 `registry` 和 `data` 层完成，模板只负责按既定结构输出 TypeScript 文本。

## 3. `tmpl` 的结构

`tmpl` 是一个包含多个 `define` 子模板的 Go `text/template`：

```text
tmpl
├─ define "dependencies"
├─ define "enums"
├─ define "messages"
├─ define "services"
└─ 顶层文件骨架
```

### 3.1 顶层文件骨架

主模板按固定顺序拼装一个 `.pb.ts` 文件：

```text
1. 可选 eslint-disable / @ts-nocheck
2. 文件头注释
3. dependencies   → import 语句
4. OneOf 辅助类型  → 仅当文件需要 oneof 时
5. enums          → export enum
6. messages       → export type
7. services       → export class
```

对应模板片段：

```gotemplate
{{- if not .EnableStylingCheck}}
/* eslint-disable */
// @ts-nocheck
{{- end}}
/*
* This file is a generated Typescript file for GRPC Gateway, DO NOT MODIFY
*/
{{if .Dependencies}}{{- include "dependencies" .StableDependencies -}}{{end}}
{{- if .NeedsOneOfSupport}}
type Absent<T, K extends keyof T> = ...
type OneOf<T> = ...
{{end}}
{{- if .Enums}}{{include "enums" .Enums}}{{end}}
{{- if .Messages}}{{include "messages" .Messages}}{{end}}
{{- if .Services}}{{include "services" .Services}}{{end}}
```

几个细节：

- `EnableStylingCheck` 默认是 `false`，因此默认输出会带 `/* eslint-disable */` 和 `// @ts-nocheck`；只有集成测试通过 `enable_styling_check=true` 打开检查时才不输出这两行。
- `StableDependencies()` 会按 `SourceFile` 排序依赖，保证生成结果稳定。
- `include` 是自定义模板函数，作用是执行指定名字的子模板并把结果写入字符串缓冲区；它用于在顶层骨架中复用 `dependencies` / `enums` / `messages` / `services` 片段。

### 3.2 `dependencies` 子模板

```gotemplate
{{define "dependencies"}}
{{range .}}import * as {{.ModuleIdentifier}} from "{{.SourceFile}}"
{{end}}{{end}}
```

每个依赖输出一行 namespace import：

```ts
import * as fm from "./fetch.pb"
import * as CommonV1Money from "../../common/v1/money.pb"
```

`fm` 是 fetch 运行时的固定模块标识符，由 `registry.addFetchModuleDependencies` 添加；其他依赖的模块名由 `data.GetModuleName` 根据 package 和文件名计算。

### 3.3 `enums` 子模板

```gotemplate
{{define "enums"}}
{{range .}}export enum {{.Name}} {
{{- range .Values}}
  {{.}} = "{{.}}",
{{- end}}
}

{{end}}{{end}}
```

输出字符串枚举：

```ts
export enum Genre {
  GENRE_UNSPECIFIED = "GENRE_UNSPECIFIED",
  GENRE_FICTION = "GENRE_FICTION",
}
```

嵌套枚举会被 registry 提升到文件顶层，`Name` 是拼接后的唯一名称，因此模板里不需要处理嵌套层级。

### 3.4 `messages` 子模板

消息分两种形态。

**普通消息**：

```gotemplate
export type {{.Name}} = {
{{- range .Fields}}
  {{fieldName .Name}}?: {{tsType .}}
{{- end}}
}
```

**包含 oneof 的消息**：

```gotemplate
type Base{{.Name}} = {
{{- range .NonOneOfFields}}
  {{fieldName .Name}}?: {{tsType .}}
{{- end}}
}

export type {{.Name}} = Base{{.Name}}
{{range $groupId, $fields := .OneOfFieldsGroups}}
  & OneOf<{ {{range $index, $field := $fields}}{{fieldName $field.Name}}: {{tsType $field}}{{if (lt (add $index 1) (len $fields))}}; {{end}}{{end}} }>
{{end}}
```

设计要点：

- 普通字段全部是可选的 `field?: T`
- oneof 字段先从普通字段中拆出，放进 `OneOfFieldsGroups`
- 每个 oneof 组生成一个 `OneOf<{ ... }>` 交叉类型
- `OneOf` 和 `Absent` 辅助类型只在 `NeedsOneOfSupport()` 为真时出现在文件顶部
- 字段名和字段类型分别交给 `fieldName`、`tsType` 两个 Go 函数处理

### 3.5 `services` 子模板

service 被渲染成**只包含 static 方法的 class**：

```gotemplate
{{define "services"}}{{range .}}export class {{.Name}} {
{{- range .Methods}}
{{- if .ServerStreaming }}
  static {{.Name}}(req: {{tsType .Input}}, entityNotifier?: fm.NotifyStreamEntityArrival<{{tsType .Output}}>, initReq?: fm.InitReq): Promise<void> {
    return fm.fetchStreamingRequest<{{tsType .Input}}, {{tsType .Output}}>(` + "`{{renderURL .}}`" + `, entityNotifier, {...initReq, {{buildInitReq .}}})
  }
{{- else }}
  static {{.Name}}(req: {{tsType .Input}}, initReq?: fm.InitReq): Promise<{{tsType .Output}}> {
    return fm.fetchReq<{{tsType .Input}}, {{tsType .Output}}>(` + "`{{renderURL .}}`" + `, {...initReq, {{buildInitReq .}}})
  }
{{- end}}
{{- end}}
}
{{end}}{{end}}
```

生成的调用形态大致是：

```ts
export class CounterService {
  static Get(req: Request, initReq?: fm.InitReq): Promise<Response> {
    return fm.fetchReq<Request, Response>(
      `/v1/counter/${req["id"]}?${fm.renderURLSearchParams(req, ["id"])}`,
      {...initReq, method: "GET"},
    )
  }

  static Increase(req: Request, initReq?: fm.InitReq): Promise<Response> {
    return fm.fetchReq<Request, Response>(
      `/v1/counter:increase`,
      {...initReq, method: "POST", body: JSON.stringify(req, fm.replacer)},
    )
  }

  static Increase10X(
    req: Request,
    entityNotifier?: fm.NotifyStreamEntityArrival<Response>,
    initReq?: fm.InitReq,
  ): Promise<void> {
    return fm.fetchStreamingRequest<Request, Response>(
      `/v1/counter:increase10x?${fm.renderURLSearchParams(req, [])}`,
      entityNotifier,
      {...initReq, method: "GET"},
    )
  }
}
```

这里有几个设计特点：

- 方法都是 `static`，调用方式是 `Service.Method(req)`，不需要实例化。
- 统一把请求对象 `req` 作为第一个参数。
- 第二个参数：unary 是 `initReq?: fm.InitReq`；server streaming 是 `entityNotifier?`，第三个参数才是 `initReq?`。
- 所有 HTTP 细节都由两个 Go 辅助函数 `renderURL` 和 `buildInitReq` 在生成期拼成字符串。
- 请求实际执行交给外部 `fm`（`fetch.pb.ts`）模块，生成文件本身不包含 `fetch` 实现。

## 4. 模板辅助函数

`GetTemplate` 先注册 `sprig.TxtFuncMap()`，再注册项目自己的函数：

```go
t = t.Funcs(template.FuncMap{
    "include": include(t),
    "tsType": func(fieldType data.Type) string {
        return tsType(r, fieldType)
    },
    "renderURL":    renderURL(r),
    "buildInitReq": buildInitReq,
    "fieldName":    fieldName(r),
})
```

### 4.1 `include`

```go
func include(t *template.Template) func(name string, data interface{}) (string, error) {
    return func(name string, data interface{}) (string, error) {
        buf := bytes.NewBufferString("")
        if err := t.ExecuteTemplate(buf, name, data); err != nil {
            return "", err
        }
        return buf.String(), nil
    }
}
```

它允许主模板通过 `{{include "messages" .Messages}}` 的方式组合子模板，类似手动实现的模板片段包含。子模板执行错误会作为错误返回，不会静默丢失。

### 4.2 `tsType`

`tsType` 把 `data.Type` 转成 TypeScript 类型表达式：

```text
data.Type
  ├─ 标量          → string / number / boolean / Uint8Array 等
  ├─ map entry     → {[key: K]: V}
  ├─ 同文件类型    → PackageIdentifier
  ├─ 外部类型      → ModuleIdentifier.PackageIdentifier
  └─ repeated      → 在上述结果后追加 []
```

其中标量映射大致为：

```go
uint64, sint64, int64, fixed64, sfixed64, string → string
float, double, int32, sint32, uint32, fixed32, sfixed32 → number
bool → boolean
bytes → Uint8Array
```

注意它使用 `data.Type.IsExternal` 来决定是否加模块前缀，因此类型解析在 registry 阶段已经完成了大部分工作。

### 4.3 `fieldName`

```go
func fieldName(r *registry.Registry) func(name string) string {
    return func(name string) string {
        if r.UseProtoNames {
            return name
        }
        return strcase.ToLowerCamel(name)
    }
}
```

- 默认：proto 字段名转 lowerCamelCase
- `use_proto_names=true`：保留 proto 字段名
- 与 `tsType` 不同，它作用于消息属性名和路径参数名

### 4.4 `renderURL`

`renderURL` 负责把 `google.api.http` 的路径模板转成 TypeScript 模板字符串：

```go
methodURL := method.URL
reg := regexp.MustCompile("{([^}]+)}")
matches := reg.FindAllStringSubmatch(methodURL, -1)
...
fieldName := fieldNameFn(m[1])
part := fmt.Sprintf(`${req["%s"]}`, fieldName)
methodURL = strings.ReplaceAll(methodURL, expToReplace, part)
```

例如：

```text
/v1/shelves/{shelf}/books
        ↓
/v1/shelves/${req["shelf"]}/books
```

处理流程：

1. 用正则找出所有 `{field}` 路径变量
2. 每个变量通过 `fieldName` 转成 TypeScript 属性名
3. 替换成 `${req["..."]}` 插值
4. 记录所有路径变量名，传给 query 渲染函数用于排除已绑定路径字段
5. 仅当方法不是 client streaming 且 HTTP 方法是 `GET` 时，追加 query 字符串：
   ```ts
   ${fm.renderURLSearchParams(req, ["shelf"])}
   ```
   如果原 URL 已带 query，则用 `&` 拼接，否则用 `?`

需要注意：这里只是字符串拼接，没有对路径变量做 `encodeURIComponent`；路径模板中如果有 `{name=shelves/*}` 这类带子模板的写法，正则捕获的是 `name=shelves/*`，并没有单独解析子模板语义。

### 4.5 `buildInitReq`

`buildInitReq` 生成 `fetch` 初始化对象的字段片段：

```go
func buildInitReq(method data.Method) string {
    httpMethod := method.HTTPMethod
    m := `method: "` + httpMethod + `"`
    fields := []string{m}
    if method.HTTPRequestBody == nil || *method.HTTPRequestBody == "*" {
        fields = append(fields, "body: JSON.stringify(req, fm.replacer)")
    } else if *method.HTTPRequestBody != "" {
        fields = append(fields, `body: JSON.stringify(req["`+*method.HTTPRequestBody+`"], fm.replacer)`)
    }
    return strings.Join(fields, ", ")
}
```

分支含义：

- `body: "*"` 或没有 body 配置：序列化整个 `req`
- `body: "book"`：只序列化 `req["book"]`
- `body: ""`（例如 GET）：不生成 `body`

模板再把这段字符串展开到对象字面量里：

```ts
{...initReq, method: "POST", body: JSON.stringify(req["book"], fm.replacer)}
```

这里 `body` 字段路径直接使用 proto 注解里的原始字符串，没有经过 `fieldName` 转换；如果 body 字段名是 snake_case 且默认开启 camelCase 命名，生成的属性名和 `req["raw_name"]` 之间可能出现不一致。这是参考实现里的一个边界细节。

## 5. `fetchTmpl`：共享运行时模块

`fetchTmpl` 不包含 `{{define}}` 子模板，是一个整体模板；`generateFetchModule` 用空的 `&data.File{EnableStylingCheck: ...}` 执行它，生成共享的 `fetch.pb.ts`。

它主要提供：

| 导出/内部能力 | 作用 |
| --- | --- |
| `b64Encode` / `b64Decode` | `Uint8Array` 与 base64 字符串互转 |
| `replacer` | 传给 `JSON.stringify`，把 `Uint8Array` 序列化成 base64 |
| `InitReq` | 在 `RequestInit` 上增加 `pathPrefix?: string` |
| `fetchReq` | unary 请求：`fetch` → 解析 JSON → 非 2xx 抛响应体 |
| `fetchStreamingRequest` | server streaming：读取流式响应，按行解析 JSON 并回调 |
| `renderURLSearchParams` | 把请求对象扁平化并编码成 query string |

`renderURLSearchParams` 的内部逻辑：

1. `flattenRequestPayload` 递归展开嵌套普通对象，用 `.` 连接 key
2. 只保留非零值标量和非空标量数组：
   - `false`、`0`、`""` 会被省略
   - 空数组会被省略
3. 重复字段数组展开成多个同名 key
4. 过滤掉路径参数中已经使用的 key
5. 用 `URLSearchParams` 编码

`fetchStreamingRequest` 使用 `TextDecoderStream` 和 `TransformStream` 处理按行分隔的 JSON 流，每收到一行就调用一次 `entityNotifier`。注意虽然注释里写“all entities will be returned as an array”，实际实现返回的是 `Promise<void>`，通过回调交付每个实体。

## 6. 生成入口与空文件处理

`generateFile` 负责单文件渲染：

```go
func (t *TypeScriptGRPCGatewayGenerator) generateFile(fileData *data.File, tmpl *template.Template) (*plugin.CodeGeneratorResponse_File, error) {
    w := bytes.NewBufferString("")

    if fileData.IsEmpty() {
        w.Write([]byte(fmt.Sprintln("export default {}")))
    } else {
        err := tmpl.Execute(w, fileData)
        if err != nil {
            return nil, errors.Wrapf(err, "error generating ts file for %s", fileData.Name)
        }
    }

    fileName := fileData.TSFileName
    content := strings.TrimSpace(w.String())

    return &plugin.CodeGeneratorResponse_File{
        Name:    &fileName,
        Content: &content,
    }, nil
}
```

空 proto 文件不会执行模板，而是直接输出：

```ts
export default {}
```

这也保证了每个待生成 proto 都有一个输出文件。

## 7. 整体设计特点

### 7.1 模板驱动，生成逻辑分两层

```text
registry / data 层：把 descriptor 解析成稳定的数据模型
        ↓
template 层：按固定文本结构渲染 TypeScript
        ↓
Go 辅助函数：处理类型名、字段名、URL、body 等动态片段
```

模板负责“骨架和排版”，Go 函数负责“需要解析/计算的片段”。

### 7.2 生成结果是纯文本，不经过 TS AST

所有 TypeScript 都是字符串拼接和模板执行产生的，没有 TypeScript parser/AST/pretty-printer。优点是实现直接、生成结果可预测；代价是格式依赖模板中的空白控制，复杂逻辑容易散落在模板字符串和 Go 拼接代码里。

### 7.3 生成文件依赖共享 fetch 模块

- 业务文件通过 `import * as fm from "..."` 引用共享运行时
- `fm` 的 import 由 registry 在分析 service 时自动加入
- 只有存在需要 fetch 的 service 时才生成 `fetch.pb.ts`
- `fetch_module_directory` 和 `fetch_module_filename` 参数控制共享模块的位置

### 7.4 消息和枚举是“扁平化”的

- 嵌套 message/enum 会被 registry 提升到文件顶层并重命名
- 模板只遍历平铺后的 `file.Messages` 和 `file.Enums`
- 因此模板本身不需要递归处理嵌套类型

### 7.5 与当前项目的主要差异

| 方面 | `protoc-gen-grpc-gateway-ts` | 当前项目 |
| --- | --- | --- |
| 模板形式 | 内嵌 Go 字符串 + `text/template` | Go 代码直接写 `codegen.File` |
| 文件拆分 | 业务 `.pb.ts` + 共享 `fetch.pb.ts` | 每个 proto 一个自包含 `.pb.gw.ts` |
| 客户端形态 | `static` 方法 class | 实例方法 class，通过构造函数注入 `HttpRequest` |
| 传输实现 | 生成文件内置 fetch 运行时 | 不生成运行时，由调用方注入 `HttpRequest` |
| 类型处理 | 扁平化提升嵌套类型 | 使用 namespace 保留嵌套结构 |
| 空 proto | 输出 `export default {}` | 输出 header-only `.pb.gw.ts` |

## 8. 总结

`generator/template.go` 的核心设计可以概括为：

1. **两个内嵌模板**：`tmpl` 生成业务 `.pb.ts`，`fetchTmpl` 生成共享 `fetch.pb.ts`。
2. **一个数据模型**：`*data.File` 承载所有已解析好的依赖、枚举、消息、服务信息。
3. **一组辅助函数**：`tsType`、`fieldName`、`renderURL`、`buildInitReq` 把需要逻辑判断的片段从模板中抽出来，用 Go 生成字符串再交回模板。
4. **按需运行时**：共享 fetch 模块只在有 service 时生成，并通过 `fm` namespace import 被业务文件引用。
5. **纯文本生成**：不经过 TypeScript AST，模板和 Go 函数共同决定最终输出文本。
