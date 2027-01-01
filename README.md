# basecrawler

零浏览器依赖的 Go API 目标发现引擎。

资源依赖深度 `--resource-depth` 默认 **8**，独立于页面导航深度；
请求量、扫描时间和响应大小仍受各自预算约束，默认单响应上限为 2 MiB。
需要减少深层资源抓取时可显式设置较小值，例如 `--resource-depth 4`。

静态 URL 对象的查询值尚未确定时，发现结果可使用已有 `kind` 字段标记为
`unresolved-query`，保留参数名和模板线索；TestFill 会记录未解决原因并跳过发送，
不会为这类线索生成查询值。已证明的 URL 和查询值仍按正常请求处理。

默认 Goja 静态解析还可从活动 HTML 的直接 jQuery `.click(fn)` / `.on("click", fn)`
绑定恢复 GET 契约：选择器限简单标签、ID、class 及标签组合；参数只取该文档已有的
`attr(...)` 值与静态标量，支持一层命名函数转发。`event.target` 仅用于没有元素子节点
的匹配目标，`currentTarget` / `this` 保留绑定元素语义。结果来源为
`js-ast:goja:dom-event`，沿用 `conditional=true`、`confidence=clue`，不表示事件已执行；
请求仍由既有条件 GET 策略、默认最多 2 条探测以及常规范围和预算控制。
未知分支、缺失属性、值改写、复杂选择器、自定义传输和非 GET 不在此恢复路径内；
不执行目标脚本，不改变异步脚本顺序保护。`--no-js` 或纯正则模式不启用该能力。
单页最多分析 32 个绑定、每个选择器 64 个匹配元素、128 条候选，并限制内联源码、
DOM 和 AST 工作量；达到上限保留不完整分析诊断，临时关联缓存不跨页面保留。

使用 `--report` 时，请求执行记录可包含 `response_assessment`：当前仅当显式
`Accept: application/json` 的完整 200 HTML 响应与同源入口响应逐字节一致时，
标记 `suspected_spa_fallback`，附参照 URL 和依据。该标记表示疑似回退，
不证明接口不存在，不过滤结果，也不改变默认结果 JSON、JSONL 或文本格式。
判定不发送额外请求，只保存固定大小摘要；无明确预期、跨源、截断或非 200
响应不作此判断。纯正则未恢复请求头时可能无法标记。

面向授权安全测试：从一个入口 URL 出发，尽可能找出目标站点的 API / 接口目标——
HTML 标签属性、响应头、JS 文件里的接口路径、robots.txt、sitemap.xml、打包产物里的
懒加载 chunk 与前端路由，以及 OpenAPI spec 与表单 action。发现之后会**自动填充并
发送测试请求**（含表单提交、所有 HTTP 方法），用响应状态确认哪些是真实接口。

不启动无头浏览器、不渲染 DOM。默认会在 goja 进程内 VM 里执行**命中签名粗筛**的
bundle / 混淆解码器，用来恢复静态看不见的运行时路由与字符串
（`--no-route-exec` / `--no-deobf-exec` 可关）。进程内模拟环境，不是强隔离沙箱。

## 为什么不用现成的

调研过一圈，结论是生态里没有对口的包：

| 方案 | 问题 |
|---|---|
| `colly` | 通用爬虫框架，解决的是队列/去重/限速。资产提取要自己从零写，且不支持 JS 内容挖 endpoint |
| `katana`（作为库引入） | 实测只 import `pkg/engine/parser` 就拉进 **56 个依赖**、`-s -w` 后二进制 **20.2MB**（colly 对照：17 依赖 / 13.4MB）；依赖链 `parser → pkg/output → dsl → go-openai/jarm-go` 把 nuclei 的 DSL 引擎和 LLM 客户端都带进来了；且 `parser_generic.go` 带 `//go:build !(386 \|\| windows)`，**Windows 上 jsluice 的 JS 提取能力整体缺失** |
| `hakrawler` / `gospider` / `cariddi` / `URLFinder` | 都是 CLI，核心逻辑在 `main` 包里，无法作为库复用 |
| `projectdiscovery/urlfinder` | 纯被动（只查存档），完全不访问目标，不是爬虫 |

直接依赖（以 `go.mod` 为准）：`golang.org/x/net`（HTML）、
`dop251/goja`（JS VM / AST）、`alecthomas/kong`（CLI）、
`evanw/esbuild`（ESM / JSX 静态转换）。「零依赖」只指**零浏览器依赖**，
不是零第三方库。
二进制体积、代码行数、用例数这类可变量由 `python tools/metrics.py` 生成，
不在文档里写死。

## 包结构

模块根包是公开的爬虫门面：外部程序和 CLI 共用 Options、New 与 Crawler.Crawl。静态解析单独通过 parse 包调用。

```text
basecrawler/
    ├── crawlpolicy/    路由模板展开与候选降噪
├── crawler.go          根包门面：公开配置、构造器与爬虫 API
├── types.go            根包拥有的配置和结果结构
├── parse/              独立静态解析 API
├── base/               Request、ParamValue、限额统计等共享模型
├── fetcher/            独立 HTTP 抓取
├── frontier/           URL 规范化、范围判定和去重
├── testfill/           测试请求生成与产物渲染
├── safety/             危险请求保护工具
└── internal/
    ├── crawler/        爬虫执行与私有策略实现
    ├── csp/
    ├── deobfexec/
    ├── fuzzdict/       内置与自定义路径字典
    ├── jsext/
    └── routeexec/
```

根包负责外部配置与调用，internal/crawler 承担抓取编排。解析包不发起网络请求；其他 internal 包只供爬虫实现使用。

```text
外部程序 / cmd/basecrawler
        ├── basecrawler (根包门面) ──> internal/crawler
        └── parse (需要独立解析时)

internal/crawler ──> base / fetcher / frontier / parse
internal/crawler ──> internal/crawlpolicy / internal/fuzzdict
internal/crawler ──> internal/csp / internal/jsext / internal/routeexec / internal/deobfexec
parse ──> base
```

常用导入路径：

- 爬虫：github.com/winezer0/basecrawler
- 静态解析：github.com/winezer0/basecrawler/parse
- internal/ 下的包仅供模块内部实现使用，外部程序不应依赖。
base、fetcher、frontier、testfill 和 safety 保持为可复用公共包；browcrawler 直接使用 parse 与 safety。internal/ 下的包只供模块内部实现。

## 能力

**HTML 提取**（覆盖 20+ 标签 / 30+ 属性）
`a[href]` `area` `base` `link` `script[src]` `img[src|srcset|data-src]` `source`
`video[src|poster]` `audio` `iframe` `frame` `embed` `object[data|codebase]`
`applet[code|codebase|archive]` `form[action]` `input[src|formaction]`
`button[formaction]` `blockquote[q|del|ins][cite]` `body[background]`
`table/tr/td/th[background]` `html[manifest]` `svg use[href]`
`meta[http-equiv=refresh]`、htmx 的 `hx-get/post/put/delete/patch`、
内联 `style` 与 `<style>` 块里的 `url()`、以及 `<script>` 内联代码。

**HTML 注释里的路径**
SSI 的 `<!--#include virtual|file="x"-->`、Dreamweaver 的
`<!-- InstanceBegin template="/Templates/x.dwt.asp" -->`、以及注释中带扩展名的绝对路径。
这类路径浏览器不渲染，但在老 ASP/JSP 站点上常直接指向模板与 include 配置文件——
实测里正是靠这一条，才没漏掉 `testasp.vulnweb.com` 的模板页。

**JSON 响应体**
递归提取响应里以 `/` 或 `http(s)://` 开头的字符串。现代接口常用
`{"next":"/api/orders?page=2"}` 这种「下一跳」，它既不在 HTML 也不在 JS 源码里，
只出现在响应体中，静态提取看不到。单份响应体上限 200 条，避免大列表接口灌满队列。

**参数形状**
表单控件名（`input`/`select`/`textarea`，跳过 submit/button/reset/image/file 与 disabled）
与 JS 调用里的参数对象都作为 `params` 字段带出。

其中**值可静态确定**的那部分另走 `param_values`：

```json
{"name":"cat","values":["12"],"kind":"hidden"},
{"name":"sort","values":["price_asc","newest"],"kind":"select"}
```

来源只有三种：`hidden` 的默认值、`select` 的 option、`radio`/`checkbox` 的组值。
文本框、空值、浏览器默认值 `on`、提交按钮一律不收。

**只报告候选，不合成 URL**：hidden 值常带 csrf/session，拼出来的地址必然失败。
testfill 生成测试请求时默认把这些静态值替换为占位测试值，不原样发回目标站；
只有 `--testfill-use-hidden` 显式授权才使用原值。

**响应头提取**
`Location`、`Content-Location`、`Link`、`Refresh`，外加整条重定向链。

**JS / CSS 内容提取**
从脚本源码里捞绝对 URL、引号包裹的绝对路径、相对路径。
文件末尾的 `//# sourceMappingURL=` 声明会作为 `source` 单独输出并抓取
（本身是 `.map` 时，其中的 `sources` 也一并提取）。
CSS URL（包括带查询参数的 `.css` 路径）会进入 discovery 记录，但请求调度和最终结果都按后缀过滤；因此外部 CSS 正文中的 `url(...)`、`@import` 与 CSS source map 不会被递归提取。HTML 内联样式仍由专用解析器提取 `url(...)` 引用。JS source map 声明仍可触发解析，`.map` 文件也独立识别。

**静态资源后缀过滤**
爬虫在统一入队边界复用 `base.IsStaticAsset` 后缀表，过滤发现的图片、字体、音视频、压缩包和文档等低价值资源，避免它们占用抓取与 `MaxSeen` 配额；结果出口也有统一过滤。JS/JSON 字符串提取器沿用同一判定。
公开的 `parse.ParseHTML` 和 `parse.ParseCSS` 保持完整引用提取语义；CSS 请求后缀过滤属于爬虫调度策略。`.map`、`.js` 和 `.json` 不在静态资源表中。
`--no-noise-filter` 仍只关闭 JS AST 来源的路径噪音规则，不会关闭静态资源后缀过滤。

**ESM 部署形态（`<script type="importmap">`）**
浏览器加载模块时按 importmap 解析裸模块名，表里的右值就是真实资源地址，
而标签属性与 JS 字面量里都看不到它们。`imports` 与 `scopes` 两层都解析，
右值支持字符串、数组（fallback）与嵌套对象；裸模块名（`react`）不是地址，不收。
来源标记为 `importmap`。**顺序不保证**（来自 JSON 对象），需要稳定序请自行排序。

**打包产物里的 chunk 与前端路由（`parse` 包）**

支持从 `history.pushState` / `history.replaceState` 的第三个参数提取字面量 URL，
包括 `window.history` 和 `globalThis.history` 写法；结果标记为 `kind=route`，
来源为 `route:history.pushState` / `route:history.replaceState`。
复用 chunk/路由恢复流程，`--no-chunk-graph` 同时关闭；不求值变量、字符串拼接或带转义的 URL。

懒加载 chunk 和 SPA 路由都不挂在任何静态链接上，普通爬虫看不到。从 bundle 的
运行时清单里静态恢复两类目标：

- **chunk 文件名**：webpack 4/5 的 `__webpack_require__.u`（含 hash 查找表）、
  `__vite__mapDeps`、动态 `import()` 说明符。
  `o.u = e => "chunk-" + e + "." + {101:"a1b2c3"}[e] + ".js"` 这类写法里，
  文件名里的 `e` 与查表下标的 `e` 是同一个变量，必须按**同一个 key** 对齐，
  否则会拼出 `chunk-101.d4e5f6.js` 这种不存在的组合。
  没有查找表的 `r.u=id=>"chunks/"+id+".js"`，可用同一完整脚本、同一词法绑定下
  `r.e("catalog")` / `r.e(7)` 的明确 ID 补齐；要求唯一的字面 publicPath、纯文件名函数，
  以及加载器中 publicPath 与文件名函数的明确关系。支持压缩产物和 webpack 的 e→f
  委托加载，不执行代码、不枚举未知 ID，不跨脚本拼接运行时。未知值、遮蔽、别名、
  改写及无法确认的加载契约跳过。新恢复来源为 `chunk:webpack.literal-id`，结果字段不变。
  此路径限 2 MiB 源码、100000 个 AST 节点、每源 256 个资源；触限沿用
  `bundle_scan_limit` 报告不完整。经过预处理/eval 解包而改变的源码不使用此关联，
  以免解包丢失绑定边界；原 hash 表恢复保持原行为。分离 runtime 的 Next.js 等场景
  仍需独立的运行时关联证据，本能力不解决异步顺序或截断。
  对同页仅含外部经典 `defer` 脚本的页面，可进一步关联分离 runtime：要求唯一且
  匹配的注册全局、模块表安装与调用关系，以及注册工厂参数中明确的加载 ID。
  不按变量名或文件名配对；未分析脚本、注册冲突、跨页缓存、async、inline、eval、
  截断或缺失响应不参与关联。复用已下载模块缓存，每页只分析一次；AST 不常驻。
  单源 2 MiB/100000 节点，每页最多 32 个脚本、合计 8 MiB，每源最多 32 个 runtime、
  32 个注册关系及 256 个资源；触限报告 `webpack_deferred_limit`。新来源为
  `chunk:webpack.deferred-id`，沿用现有范围、后缀、深度和请求预算，结果字段不变。
  默认响应上限仍是 2 MiB；Next.js async/eval 运行时仍不属于此能力的验收范围。
- **前端路由表**：括号栈先收集对象帧与 `children` 父子关系，扫完后递归算路径，
  不依赖 AST，对压缩与 ESM 产物一致有效。兄弟键覆盖 vue-router
  （component/children/redirect/alias/meta/name）、react-router（element/loader）、
  Angular Router（loadChildren/canActivate）。**嵌套子路由拼接**：children 的相对
  path（`users/:id`）与父 path（`/admin`）拼成真实可达地址 `/admin/users/:id`；
  两阶段解析因此不受键顺序影响（`children` 写在 `path` 之前也一样）、支持三层以上
  相对嵌套；无 path 的布局包装跳过继承祖父前缀，空 `path` 的默认子路由继承父地址；
  子 path 以 `/` 或 `*` 开头视为绝对路径不拼。`alias`（字符串或数组）也产出可抓地址，
  标记为 `Source=route-alias`。

结果带 `kind` 字段：`chunk` 是真实文件（会抓取），`route` 是前端路由
（也抓取，但调用方可据此过滤——SPA 的 `/admin/users` 在服务端往往只是同一个 index.html）。

```bash
basecrawler -u https://target/ --jsonl                # 默认开启
basecrawler -u https://target/ --no-chunk-graph       # 关掉
```

**bundle 执行兜底（默认开启，`--no-route-exec` 关闭）**

对于已观察到 Turbopack 启动入口的页面，执行链按文档顺序保留 classic 内联脚本，包括流式 HTML 的 DOM 补丁和初始化代码；排除外部脚本正文、JSON、module、template 与 noscript 中的代码。外部模块继续由原依赖加载流程处理。requestAnimationFrame 使用有界任务队列调度，不代表浏览器渲染。reportError 通知保留在最终诊断中，但不再提前取消其他已排定任务；实际抛出的异常、未处理拒绝和执行限额仍明确失败。


路由表如果由运行时 `map` 生成（`sections.map(s => ({path:"/"+s}))`），静态解析拿不到，
就把 bundle 在 goja 里跑一遍。这条能力**默认编在二进制里，且默认开启**：

```bash
basecrawler -u https://target/                  # 默认执行
basecrawler -u https://target/ --no-route-exec  # 显式关闭
```

代价是链接 goja 的完整 VM 与 esbuild 转译器：二进制体积增加（当前值由
`python tools/metrics.py` 生成，不在文档里写死）。
没有做成可选编译，因为「同一个程序有两种能力」会让基线和结论失去可比性。

**签名粗筛**：只有先通过 `parse.LooksLikeBundle`（打包/路由产物标记），
再命中 `routeexec.LooksExecutable`（webpack/vite 运行时、`createRouter`、`children`、
`export` / `import(` 等）的脚本才进 VM，普通 JS 不跑。执行结果与静态结果
**合并去重**，静态已发现路由时仍会补跑运行时生成的那部分。

- webpack 自注册 chunk（`self.webpackChunkX.push(...)`）与 **ESM/Vite 产物**都支持：
  goja 拒绝解析时经 esbuild 转译为 CJS 再执行，动态 `import()` 由词法器改写为桩。
- 执行路径递归 `children`、展开 `alias`，并把动态 import 的模块 id 转成相对/绝对
  chunk 候选路径；webpack 数字 ID 由静态 `u` 函数表按 ID 对齐文件名。
- 依赖模块只给桩、不递归加载，仍是单模块执行；`import.meta` 与顶层 await 不完整。
- **2MB 体积上限 + 2 秒端到端预算**：解析、esbuild 转译、VM 运行、结果提取
  共用一个 deadline，外层 wall-clock 兜底。这是进程内 VM，不是强隔离沙箱。

**string-array 沙箱（默认开启，`--no-deobf-exec` 关闭）**

javascript-obfuscator 家族（`_0x` 数组 + 解码函数）静态反解无能为力，
默认会在 goja 沙箱里真跑解码器，把 `_0x1a2b(0x1f)` 形态的调用点替换为真实字符串。
**专属签名粗筛**：必须同时出现 `_0x` 数组声明、解码函数定义、解码调用点；
普通 JS、packer / eval 类混淆都不进 VM。2 秒端到端预算（含正则扫描与 goja 解析）、
源码 2MB 上限、解码器名上限 32、替换上限 5000、展开长度上限 2MB。

**混淆 bundle 反解（默认开启）**

打包站点常把 URL 藏在 Dean Edwards packer、`_0x` 十六进制标识符、字符串数组、
eval 字符串字面量里，正则与 AST 都提不到。整条链默认开启，顺序是
**先签名判断，再解混淆**：命中签名走常规多轮解包；签名漏报（自研混淆器）
也强制解包一次，Recover 对未混淆代码是 no-op，正常 JS 结果不变。
解包包含 packer 还原、eval 字符串展开、`\xNN`/`\uNNNN` 解码，最多 3 轮。
`--no-deobf` 关闭整条链。packer 的 `count` 钳到字典长度并有
4096 次循环 / 1MB 展开上限，eval 展开也有个数与总长上限，避免目标站用
一个畸形数字拖垮 CPU。string-array 家族由上面的沙箱路径处理。

**路径 fuzz（默认开启，`--no-fuzz` 关闭）与相似 URL 过滤（`--fsu`）**

```bash
basecrawler -u https://target/                          # 默认探内置 48 条 API 高价值路径
basecrawler -u https://target/ --no-fuzz                # 显式关闭
basecrawler -u https://target/ --fuzz-dict fuzzdict.txt # 追加还原完整 154 条（自动去重）
basecrawler -u https://target/ --fuzz-dict my.txt       # 追加自定义路径
basecrawler -u https://target/ --fsu                    # 同路径查询值归并，保留不同路径与请求契约
```

内置字典是面向 API 发现的高价值子集（48 条，`fuzzdict-core.txt`），已包含
`/.git/config`、`/actuator/env` 等固定路径，并去掉尾斜杠变体与重复项。
完整 154 条在 `fuzzdict.txt`。`--fuzz-dict` 是**追加**语义：
最终字典 = 内置 48 条 + 文件里的路径，补前导斜杠、保序去重；`--no-fuzz` 优先关闭。
fuzz 命中页面纳入正常爬取；探测类来源（fuzz / openapi-probe）404 即 miss，
不产出不提取，不污染输出。命中但返回非白名单状态码的，还会被下面的**状态码
输出过滤**挡在结果文件之外。`--fsu` 仅合并同路径、同查询参数结构且结果证据相同的查询值变体，
不再根据路径段数量泛化 `/users/123` 与 `/users/456`。方法、状态码、来源、父页、
请求体或 header 不同的结果分别保留；header 名按大小写不敏感比较，未知方法与 GET
也分别保留。比较不改写输出 URL；非法 URL、查询参数或歧义 header 放行。
因此启用 `--fsu` 后结果可能比旧版本更多，但不改变请求预算或调度。
`-v` 会记录被过滤 URL、保留 URL 和原因；默认仅输出汇总计数。

**总时长控制（`--ct`）与输出格式（`-O`）**

```bash
basecrawler -u https://target/ --ct 30m              # 精确收敛，超时提示 [limit] time budget reached
basecrawler -u https://target/ -O txt -o out/urls   # 去重纯 URL 列表
basecrawler -u https://target/ -O csv -o out/results.csv
```

`--ct` 接受裸秒数或 Go duration 语法；0/省略不限。超时走与 Ctrl+C 相同的收敛路径，
结果文件不含截断记录。`-o` 父目录不存在会自动创建；未指定 `-o` 时按
种子 host+路径自动命名（特殊字符转下划线 + 时间戳后缀）。
`-O csv` 按固定列导出全部 `Result` 字段：`url, method, source, attribute, tag, depth, status, content_type, referer, confidence, kind, params, param_values, raw`。
`params` 与 `param_values` 单元格使用 JSON 编码；相同 URL 的不同来源或方法记录会分别保留。未指定 `-o` 时，自动生成的文件使用 `.csv` 扩展名。

**状态码输出过滤（`-s` 白名单 / `-S` 黑名单，对齐 ffuf `-mc` / `-fc`）**

txt 与 JSONL 走同一套过滤，判定顺序固定：**先黑名单命中则丢弃，再看白名单**。

| 参数 | 作用 | 默认 |
|---|---|---|
| `-s, --status` | 白名单（包含） | `200,204,301,302,307,401,403,405,500`（ffuf 默认码表） |
| `-S, --filter-status` | 黑名单（排除） | 空 |

值支持逗号分隔的精确码、范围（`200-299`）、`all`（全放行）、以及 `0`
（`StatusCode == 0` 的未访问线索：robots Disallow、CSP 上报端点、curl 代码块、
`:param` 模板、POST 接口形状）。**0 只是普通状态码，没有例外规则**。

```bash
basecrawler -u https://target/ -s 200                  # 只 200
basecrawler -u https://target/ -s 404                  # 只看死链
basecrawler -u https://target/ -s 0                    # 只看线索
basecrawler -u https://target/ -s 200-399,401,403      # 严格「确实有效」口径
basecrawler -u https://target/ -s all                  # 全量，替代旧的 --include-invalid
basecrawler -u https://target/ -s all -S 404,500-599   # 全量除 404/5xx
```

默认码表沿用 ffuf，因此 **405、500 会出现在默认输出里**；要严格只给下游
可请求的 URL，显式写 `-s 200-399,401,403`。`StatusCode == 0` 的线索默认不输出，
`-s 0` 或 `-s ...,0` 才可见。库层 `Crawl` 返回值不受影响，外部导入者仍拿到全量
结果，`--testdata` 也仍从全量结果生成请求脚本。

**testfill 确认结果也写进结果文件（默认，`--no-testfill` 关闭）**

自动发送的测试请求，凡是真正发出且拿到响应状态的，都会作为一条
`Source=testfill` 的结果追加到同一个 txt / JSONL 文件，走的是与 Crawl 结果
**完全相同**的 `scope / -s / -S / 去重 / fsu` 过滤链：

- JSONL 里带 `method`（实际发送方法，可能是 POST/PUT/PATCH/DELETE）、
  `status`（测试请求的响应状态）、`url`（含填充后的 query）与 `source=testfill`；
  这里的 `status` 是「发送响应」而非「发现时状态」，靠 `source` 区分。
- txt 是纯 URL 列表，只追加没出现过的 URL；同址重复会被去重。
- 404 / 5xx 等确认结果同样受 `-s` 约束；`-s all` 可看全量。
- `[done]` 计数包含确认结果，等于结果文件的实际行数。

只有 CLI 输出文件包含确认结果；库层 `Crawl` 返回值不含，外部导入者行为不变。
`--testdata` 产物的行内确认注释仍独立保留。

**发送安全链（默认开启）**：`safety/` 公共工具包按关键字拦截登出、改密、删除类动作，
命中只记 `SkipReason`、不真发请求（发现结果不受影响）；`--no-safety` 关闭
（关闭后危险动作会真实触发，慎用），`--safety-url-skip` / `--safety-form-skip` /
`--safety-action-skip` 分别给三类词表追加正则（动作词表只在非幂等方法上生效）。
`--max-cases-per-interface` 控制每个接口的不同测试用例数量，默认 3，必须为正整数。
接口按站点、HTTP 方法和路径模板归组；同一路径的查询值变化共用额度，不同方法分别计数。
各接口先发送第一条用例，再发送第二、第三条。没有可变化参数时仅生成一条，
并在测试数据和报告中注明 `insufficient_distinct_inputs`，不会重复请求凑数。
`--max-testfill` 仅作为可选的全局发送预算，默认 0（不限）。`--no-unsafe-send` 退回只发
GET/HEAD/OPTIONS；`--follow-form-actions` 让非 GET 表单 action 额外按 GET 抓一次。
被拦截、超限或未发送的条目不会产生 `source=testfill` 记录。
CLI 的 `-h` 把这些开关统一收在 `Active actions` 分组下。

**前端框架支持**

| 层 | 已适配 | 靠通用提取兜住 |
|---|---|---|
| 构建产物 | webpack 4/5（`u` 函数、`publicPath`、自注册 chunk）、Vite/Rollup（ESM、`mapDeps`、动态 `import()`、静态模板；`./x.js` 按当前模块锚定） | Turbopack、Angular CLI、esbuild、Parcel |
| 文件路由 / hydration | Next.js App Router RSC 流、Next.js Pages Router `__NEXT_DATA__`、Nuxt `__NUXT_DATA__`、Vue SSR `__INITIAL_STATE__` | SvelteKit 靠 HTML `link` 与 sitemap（实测资产已覆盖） |
| 前端路由 | 显式路由表（`{path, component/name/lazy/children/alias}`），覆盖 vue-router（含 `vue-router` 纯 chunk 标记兜底）、react-router 配置式、Angular Router（`forRoot`/`loadChildren`）；两阶段父子树解析支持任意层嵌套、键顺序无关，alias 也产出地址。运行时 map 生成的路由由默认开启的执行兜底补上（webpack + ESM/Vite，含 children 递归） | 纯文件路由框架仍靠 sitemap 与 HTML 链接 |

### Next.js 无浏览器实现矩阵（2026-11-24）

| 能力 | Basecrawler 当前状态 | 边界与补充方案 |
|---|---|---|
| HTML 链接、sitemap、JS/Source Map 接口与显式路由 | 已支持 | 发现、发送与有效响应分别计数；不是所有候选都自动发送 |
| Pages Router 构建数据与清单 | 部分支持 | 依赖实际 build ID、路由和构建标记，不保证所有部署或业务响应 |
| App Router 已下载 Flight/RSC 正文解析 | 部分支持 | 只采用实际输入证据；不枚举路由与 RSC 哈希的组合 |
| Turbopack bootstrap、实际依赖、资源导出 q | 有界支持 | q 导出实际资源值及部署后缀，不自动请求资源；不代表完整 Next.js 水合 |
| 简单 DOM、事件、固定像素定位和响应驱动 JS 请求 | 有界支持 | 保留明确定位盒与 IntersectionObserver；普通流/Flex/Grid、字体测量、ResizeObserver 已移除 |
| 依赖完整布局、水合及复杂交互的 RSC 预取链 | **无浏览器模式难以完整实现，当前未通过验收** | **建议使用 Browcrawler 浏览器方案补充**；本轮停止追加字体、文字整形及布局兼容扩展 |

冻结 Next Docs 的 18 个 RSC 目标：Katana 无浏览器 0/18，Katana 浏览器 18/18（记录 HTTP 200）；两种模式均发现对应的 17 个普通页面链接。Basecrawler 的 q 修复没有增加有效 URL，不能标记完整框架覆盖。冻结记录与保存页面的部署不同且缺少响应正文，历史 18 项精确哈希仍不标记通过。修正生产采集代理后，Obscura 公网单页已记录 39 个不同 RSC URL。2026-11-26 同构建本地对照中，Browcrawler 覆盖 Katana headless 的全部 4 个 RSC 请求变体，保留 Rsc 请求头和 text/x-component 正文；Basecrawler 尚缺这 4 项。

实验收缩保留已独立验证的通用执行、DOM、样式、观察器和响应输入能力；移除源码探针注入、旧内联脚本选择对照和未使用的转译导出。Basecrawler 公共 CLI/API 与 testfill 行为不变。离线重放工具移除 --probe-manifest、--include-inline-scripts/--no-include-inline-scripts，始终与生产入口一样保留实际 classic 内联脚本；历史带探针报告仅供追溯。

几个实测结论：

- 现代框架普遍用 `<link rel="modulepreload">` 把懒加载 chunk 列在 HTML 里，
  比从 runtime 反推更可靠——所以我们从 `u` 函数恢复的能力，主要对**老 webpack 站点**有价值。
- Next.js（App Router）的 RSC 流把导航结构序列化进 `self.__next_f.push`，
  已由 `parse` 专门解析，实测单页能多拿 60 条；命中 `__next_f`
  但没有 payload 的初始化脚本会回退到通用 JS 提取，不会整段归零。
- Nuxt 3 的 `__NUXT_DATA__` 把斜杠写成 `\u002F`，必须按 JSON 解码后再取
  字符串值（`parse`）；单份 payload 上限 200 条，并与原有
  AST 提取合并以免丢掉旧召回。实测 nuxt.com 首页 payload 约 200 KB、
  含 460 条站内路径。
- Nuxt 入口的 `__vite__mapDeps` 元素写成 `./x.js`，早期统一补 `/` 会得到
  `/./x.js` → `/x.js`，整批 211 个 chunk 落空；现在保留相对形态交给
  frontier 按当前 JS 的 URL 解析。SvelteKit 实测没有额外增量，故不加专属规则。
- 配额很小时（如 `--max-urls 120`），sitemap 页面会先占满队列：
  angular.dev 实测 sitemap 91 条、main.js 解析出的 240 个 chunk 只进了 12 个。
  这是「页面优先」的取舍，不是缺陷；要接口就把配额开大（300 以上）。

**CSP 响应头（输出线索，不入队）**

`internal/csp` 内部解析 `Content-Security-Policy` / `CSP-Report-Only` / `Report-To` /
`Reporting-Endpoints`，给出「页面 HTML 与 JS 里未必出现」的基础设施线索：

调用方通过根包配置控制 CSP 线索：

```go
opts := basecrawler.DefaultOptions()
opts.CSPHints = false
```

`internal/csp` 提供纯函数，但**采集流程默认会调用它**（`internal/crawler` →
`emitCSPHints`，`--no-csp` 可关）：把允许的来源主机与上报端点以
`csp:<directive>` 为 source 输出，**只报告不入队**（这些线索 `StatusCode=0`，
默认状态码白名单不含 0 所以不写进结果文件，`-s 0` 才能看到）。理由：

- 来源主机多为域名根，抓取实测 5 个样本只有 1 个 200，抓它只是拿配额换 404；
- 上报端点常带一次性 token（`report-uri` / `report-to` / `reporting-endpoints`），
  抓取等于向目标注入伪造上报，但作为资产线索很有价值，例如 Cloudflare 的
  `https://a.nel.cloudflare.com/report/v4?...`，这类接口在 HTML 与 JS 里都看不到。

排除三类：`frame-ancestors`（入站语义，列的是外部父页面）、通配主机（无法定位）、
同 host 来源（只是重复当前页面）。

早期「48 个主机仅 3 个同站 ⇒ 不接入」的判据**是错的**：非同站主机在默认
`scope=subdomain` 下本来就会被 frontier 挡掉，不会入队，不该算进噪音。
改按「接入后结果里多出什么」重测，vuejs.org +1、stripe.com +23，
于是改为线索接入。完整复盘见 `STATUS.md` / `ISSUES.md`。

**JS 引擎策略（`--js-engine`，默认 `auto`）**

| 取值 | 行为 |
|---|---|
| `auto` / `goja` | Goja AST；ESM / JSX 先经 esbuild 转换，再静态提取 |
| `regex` | 仅正则提取，不推断 AST 请求契约 |

普通脚本直接使用 Goja。ESM、JSX 和顶层 await 使用有输出大小限制的静态转换，
这条提取链不执行 JavaScript。损坏源码可按完整语句有限恢复，并显式报告分析不完整；
歧义或截断输入保留字面量线索，不虚构请求方法或 body。
事件回调、未选中的模块工厂仍保留条件执行标记。

`--js-engine` 只控制静态提取。运行时执行仍是独立链路，由 `--no-route-exec` 控制。
历史 ESM 与 esbuild 分析文档描述的是旧解析器实现，不能作为当前引擎行为说明。

**入口补充**
`robots.txt`（Sitemap 声明）、`sitemap.xml`（递归处理 sitemap index、支持 gzip）、
内置路径字典 fuzz（48 条 API 高价值子集，默认开启，`--fuzz-dict` 可追加）、OpenAPI spec 探测（默认开启）、robots Disallow 入队抓取（默认开启）。

**调度**
分层 BFS（深度边界清晰）、URL 归一化去重（入队登记 + 每层派发前二次去重，
同一页面被多个父页同时发现时只抓一次）、scope 五档
（fqdn / rdn / dn / regex / all）、全局并发 + 单 host 并发 + QPS 限速、
手动跟随重定向、body 截断、gzip/deflate 透明解压、5xx 重试退避。

## 用法

```go
package main

import (
	"context"
	"fmt"

	"github.com/winezer0/basecrawler"
)

func main() {
	opts := basecrawler.DefaultOptions()
	opts.MaxDepth = 3
	opts.Concurrency = 10
	opts.Scope = basecrawler.ScopeSubdomain
	opts.OnResult = func(r basecrawler.Result) {
		// 库内部已串行化回调，直接写文件不需要额外加锁
		fmt.Printf("%-60s %s %d\n", r.URL, r.Source, r.StatusCode)
	}

	c, _ := basecrawler.New(opts)
	defer c.Close()

	results, _ := c.Crawl(context.Background(), "https://example.com")
	fmt.Println(len(results))
}
```

库的引入与契约：

```bash
go get github.com/winezer0/basecrawler
```

- **一实例一采集**：`Crawl` 结束后结果集与已见集合不重置，同一实例
  第二次 `Crawl` 会显式报错——再采一次就再 `New` 一个实例；
- `Close` 之后 `Crawl` 返回 closed 错误；
- `OnResult` / `OnError` 由库内部串行化调用，回调里不需要加锁；
- 只需要静态解析（`parse`）、URL 边界（`frontier`）或 HTTP 抓取（`fetcher`）时，
  可以单独 import 对应包；bundle 与反混淆执行能力分别在 `internal/routeexec` 和 `internal/deobfexec`。

## 作为库使用的常用包

本包的爬取与提取能力都是一等公民，别的爬虫可以直接嵌入其中任意一层，
主要入口提供 godoc 可运行示例（`Example*`，随 `go test` 验证）：

| 场景 | 包 | 入口 | 示例 |
|---|---|---|---|
| 完整采集编排 | 根包 | `New` / `Crawl` / `OnResult` | `ExampleCrawler` |
| 只要静态解析 | `parse` | `ParseHTML` / `ParseJS` / `ParseJSON` / `ParseHeaders` / `ParseSourceMap` | `ExampleParseHTML`、`ExampleParseJS` |
| 共享模型与限额统计 | `base` | `Request` / `ParamValue` / `LimitReport` | — |
| 只要 HTTP 抓取 | `fetcher` | `New` / `Get`（连接复用、限速、重定向链） | `fetcher.ExampleFetcher`、`ExampleFetcher_redirects` |
| 只要 URL 边界 | `frontier` | `Normalize` / `New` / `Push`（规范化、范围、去重） | `frontier.ExampleFrontier`、`ExampleNormalize` |
| bundle 执行兜底 | `internal/routeexec` | `LooksExecutable` / `ExtractByExec` | — |
| 解码器沙箱 | `internal/deobfexec` | `SandboxRecover` | — |

组合模式：`parse` 只吐原始字符串 → `frontier` 决定收不收 →
`fetcher` 负责抓 → 根包 `Crawler` 把三者编排成完整采集。
每一层都可单独替换（比如换成自己的 HTTP 客户端或自己的去重集合）。

只想要 HTML 中的候选地址（不牵扯网络）：

```go
import (
    "fmt"
    "strings"

    "golang.org/x/net/html"
    "github.com/winezer0/basecrawler/parse"
)

doc, _ := html.Parse(strings.NewReader(pageHTML))
for _, r := range parse.ParseHTMLNode(doc, parse.DefaultOptions()) {
    fmt.Println(r.Raw, r.Source, r.Method) // Raw 可能是相对路径，由你决定怎么解析
}
```

版本查询（早于一切初始化，不发请求）：

```bash
basecrawler --version   # dev (commit <vcs.time>)；发布构建显示注入的版本号
```

发布版本号由构建时注入（`-ldflags "-X main.version=<tag>"`），
打 `v*` tag 时 `.github/workflows/release.yml` 自动构建双平台产物
（含 SHA256SUMS）并创建 Release。

CLI（`cmd/basecrawler`，解析引擎为 [kong](https://github.com/alecthomas/kong)；
**GNU 风格 flag**：多字符参数双横线 `--max-urls`，单字符保留短名 `-u`/`-d`/`-O`）：
```bash
# 只要 URL 列表
basecrawler -u https://example.com -d 3 -o urls.txt

# JSONL，带来源与状态码
basecrawler -u https://example.com --jsonl -o result.jsonl

# 收敛范围、加认证头、走代理
basecrawler -u https://example.com --scope same-host -H "Cookie: sid=xxx" --proxy http://127.0.0.1:8080

# 自定义路径探测：追加到内置字典（重复条目自动去重）
printf '/.well-known/internal.json\n/ops/panel\n' > mydict.txt
basecrawler -u https://example.com --fuzz-dict mydict.txt

# 完全静态抓取：关掉默认开启的探测与执行链
basecrawler -u https://example.com --no-fuzz --no-probe-openapi \
    --no-route-expand --no-deobf --no-route-exec --no-deobf-exec

# 测试数据填充：把采集结果（含文档 curl 代码块）渲染成可跑的请求脚本
basecrawler -u https://platform.openai.com/docs/api-reference -d 3 \
    --testdata curl --testdata-auth 'Authorization: Bearer ${TOKEN}' -o test.sh

# 其他产物格式：postman / python / http / json（jsonl）
basecrawler -u https://target/ --testdata postman --testdata-out collection.json

# 默认：自动填充并发送测试请求（含 POST 表单提交、所有 HTTP 方法），
# 响应状态同时写入主结果文件（Source=testfill）与产物行内注释
# input type 决定值形态，POST 参数进 body；hidden 静态值替换为占位测试值
# safety 默认拦截危险动作，每个接口默认最多生成 3 条不同测试用例
basecrawler -u https://target/ --testdata curl -o test.sh

# 自定义每个接口的用例数量；全局发送数量默认不限
basecrawler -u https://target/ --max-cases-per-interface 5 --testdata json

# 只生成脚本不发送
basecrawler -u https://target/ --testdata curl --no-testfill -o test.sh
```

常用参数（GNU 风格：多字符一律 `--xx`，单字符短名保留 `-u/-d/-c/-o/-O/-s/-v/-k/-i/-H`）：
深度限制只限制后续导航。已抓取的最大深度页面仍解析链接，并通过
`--discoveries discoveries.jsonl` 流式保留进入调度层的请求候选及来源，包括被静态资源后缀过滤、导航去重或深度预算挡下的候选；这些记录没有 HTTP 状态码，不会因边界解析而自动发送 testfill。JSONL 每行是独立的结构化发现事件，包含 URL、方法、参数、请求头和来源证据。CLI 逐行写盘，不累积完整记录；爬虫只为去重保留固定长度摘要，数量受 `--max-seen` 限制（默认 200000，设为 0 时不限制）。完成报告以 `depth_boundary` 标记深度限制。

库调用可用 `Options.OnDiscoveryEvent` 接收同一结构化事件；旧的 `OnDiscovery(Result)` 暂时保留兼容。`OnResult` 仍表示爬取结果，响应字段只在请求实际完成后出现。

请求证据审计：`request-call` 表示 AST 识别到请求 sink，不代表 JS 已执行；
`js-exec:request / executed-request-call` 才表示执行中实际到达调用。
同一 URL 的所有发现来源保存在 discoveries 中，即使主响应来源仍是先入队的 AST/JSON。
完成报告的 `authored_headers` 保留每请求显式输入（为空时为 null），
并按这些输入区分请求记录；它不是全部传输头。旧报告缺失该字段时应视为未知。
仓库工具 `python tools/crawler_evidence_audit.py --scan-dir <目录> --output <新文件>`
可离线关联发现、调度来源和响应，不新增目标请求。


`-d` 深度、`-c` 并发、`-O json|csv|txt` 输出格式、
`-s` 状态码白名单（默认 ffuf 码表，支持 `200-399` / `all` / `0`）、
`-S` 状态码黑名单（如 `404,500-599`）、
`--phc` 单 host 并发、`--rl` QPS（默认 0 = 不限速）、`--max-urls` 页面上限、
`--max-body` body 截断、`--max-seen` 已见集合上限（默认 20 万）、
`--mdp` 单域名页面数上限（防爬虫陷阱）、`--ct` 总时长（如 `30m`）、
`--no-js`、`--no-robots`、`--no-sitemap`、`--no-csp`、`--no-noise-filter`、
`--no-curl-blocks`、`--no-route-exec`、`--no-deobf-exec`、
`--stable-host-order`、`-k` 跳过 TLS 校验、`--dr` 不跟随重定向
（跳转目标仍作为资产报告）、`-i` 只爬种子路径之下
（严格路径内配 `--scope fqdn -i`）、
`--scope` 五档：`rdn`（默认，根域+所有子域）/ `fqdn`（仅种子主机）/
`dn`（域名含种子根域关键字）/ `regex`（配 `--scope-regex` 给自定义正则，
如 `'(company-staging.io|company.com)'`）/ `all`（不限，旧值
`same-host`/`subdomain`/`any` 仍兼容）。作用域双层生效：既约束
爬取导航入队，也约束输出显示（范围外结果一律不打印）；种子
始终作为起点抓取，不受范围判定拦截。
`--include` / `--exclude` 正则过滤、`-v` 打印错误、
`--js-engine`（auto|regex|goja）、`--fsu` 相似 URL 过滤。
以下能力**默认开启**，各有对应的 `--no-*` 关闭开关（`-h` 的 `Active actions` 分组）：
`--no-fuzz`（字典探测）、`--no-probe-openapi`（spec 探测）、
`--no-route-expand`（路由占位值展开）、`--no-deobf`（混淆探测链）、
`--no-route-exec` / `--no-deobf-exec`（两条 JS 执行链）、
`--no-robots-disallow`（Disallow 入队抓取）、`--no-testfill`（测试请求填充与自动发送）、
`--no-safety`（危险动作拦截）、`--no-unsafe-send`（只发幂等方法）；
`--fuzz-dict` 追加自定义路径（去重），`--route-expand-max` 限制展开条数（默认 50），
`--max-cases-per-interface` 限制每接口不同用例数（默认 3），
`--max-testfill` 可显式限制全局实际发送条数（默认 0，不限），`--safety-url-skip` /
`--safety-form-skip` / `--safety-action-skip` 追加拦截正则，
`--testfill-use-hidden` 显式使用 hidden 原值，
`--follow-form-actions` 额外抓取表单 action。
输出状态码过滤见上文「状态码输出过滤」一节。

### OpenAPI spec 探测（默认开启，`--no-probe-openapi` 关闭）

标准 spec 路径命中时能一次拿到整套接口契约（路径 + 方法 + 参数名），精确度
远高于从 HTML/JS 猜路径。代价是每个 origin 多 14 个请求，主流站暴露率低
（实测 2.4%，主流站 0%）；不需要就用 `--no-probe-openapi` 关掉。

```bash
basecrawler -u https://petstore.swagger.io
# Source=openapi、Confidence=template 的条目就是 spec 里的接口形状，
# 路径模板是 /pet/:petId 形式（不是 {petId}，那会被 URL 编码成 %7BpetId%7D）
```

`--no-noise-filter` 关掉 js-ast 高噪音候选过滤（默认开）。过滤只作用于
js-ast 来源的三类路径：`node_modules/`、`.pnpm` 虚拟包路径、`.ts/.tsx`
等源码扩展、`/:param` 路由模板——依据实测，这三类占 remix.run 404 的
114/118；HTML 链接来源不受影响。

`--stable-host-order` 开启同层任务的确定性排序（按 host 任务数优先、组内按
URL 排序），用于让 `--max-urls` 饱和时的结果可复现。**默认关闭**：实测它把
vuejs.org 的连跑差集从 22 增 / 20 失压到 0 / 0，但净少约 15 条站内 URL、
多 5 条 404。因此只建议做基线回归时显式开启，且基线必须用同一开关重采。

**下列能力全部默认开启**，每次采集都会向目标发请求或在本地执行目标站代码：
字典 fuzz（48 条）、OpenAPI spec 探测、`:param` 路由展开、混淆探测链、两条 JS 执行链、
robots Disallow 入队抓取、testfill 自动填充与发送（所有方法，含表单提交）、
`safety` 危险动作拦截。请求量上限：每 origin 48 + 14 + 最多 50 次探测，
测试请求默认每接口最多 3 条不同用例；全局发送预算默认不限，可显式使用 `--max-testfill` 设置。
要完全静态运行就一次性全关：

```bash
basecrawler -u https://target/ --no-fuzz --no-probe-openapi \
    --no-route-expand --no-deobf --no-route-exec --no-deobf-exec \
    --no-robots-disallow --no-testfill
```

路由展开条数用 `--route-expand-max` 限流（默认 50）。

## 结果模型

HTML 中声明的 `<link rel="icon">` 会作为图标资源抓取。Basecrawler 不合成浏览器自动请求的 `/favicon.ico`；该请求属于无页面声明的浏览器默认行为。

```go
type Result struct {
	URL         string
	Method      string // 发现时推断的方法（form/hx-post 会是 POST）
	Source      string // seed | a | img | script | js | js-ast:<engine> | redirect | header:link | robots | robots:allow | robots-disallow | sitemap | fuzz | form-action | testfill | sourcemap | openapi | openapi-probe
	Attribute   string // 该 URL 来自哪个属性
	Tag         string
	Depth       int
	StatusCode  int    // 0 表示未实际访问（如 robots 线索、含 EXPR 的模板）
	ContentType string
	Referer     string
	Confidence  string // 空 | template（含占位符）| interface（非 GET 接口形状）| clue（只报告的情报线索）
	Kind        string // 空 | chunk（打包分片）| route（前端路由）| icon（图标资源）
	Params      []string  // 推断出的参数名（表单控件、JS 调用参数对象、OpenAPI spec）
	ParamValues []ParamValue // 控件的静态候选值（hidden/select/radio/checkbox）与 input type
}
```

`Source` 值得保留：排查误报、评估某类提取是否有效，全靠它。
注意这是**库层 Result 模型**：`StatusCode == 0` 的线索仍在 `Crawl` 返回值里，
只是 CLI 默认状态码白名单不含 0 所以不输出（`-s 0` 可看）。
`source=testfill` 是 CLI 在爬取结束后追加的发送确认记录，不出现在 `Crawl`
返回值里（详见上文「状态码输出过滤」一节）。`Confidence=clue` 标记只报告的
情报线索（CSP 允许域、robots Disallow/Allow），testfill 按语义字段判定，
不再靠 `source` 字符串前缀，新增来源默认按接口形状放行。

## 几个刻意的设计取舍

**robots.txt 的 Disallow 默认入队抓取**（`--no-robots-disallow` 关闭）。
命中 200/401/403 即为真实接口；404 归为探测 miss 不产出（`isProbeSource`）。
关闭时退回旧行为：`Source=robots`、`StatusCode=0` 的线索只输出，
用 `-s 0` 才在结果文件里可见。`Allow` 路径始终输出为 `Source=robots:allow`
线索（不入队）；含 `*$` 的通配路径与范围外路径的跳过量进 `LimitReport`，
在 `[limit] robots-wildcards` 一栏可见，不再静默吞掉。

**JS 提取默认走 AST，正则只是兜底。**
`parse` 不发起网络请求，也不执行目标代码；AST 能力由
`parse.Options.JSExtract` 注入，实现在 `internal/jsext/goja`。ESM/JSX 使用 esbuild 做静态转换，
再由 Goja 提取；保留导入来源、作用域、方法、参数和条件标记，不执行转换后的代码。
string-array 沙箱在 `internal/deobfexec`，bundle 执行兜底在
`internal/routeexec`，静态解析包不引入这些执行依赖。
默认引擎 `auto` 使用 Goja；不能完成语义解析时保留已下载原文中的线索并报告分析不完整，
没有可用结果时回退正则。关掉用 `--no-js`，强制正则用 `--js-engine regex`。
引 AST 的代价是依赖变重，收益是能还原 `"/api/" + id` 这类拼接、不做无谓的
碎片召回——A/B 实测同一站点 AST 档 169 条 vs 正则档 58 条。

**URL 归一化偏保守。**
只做 scheme/host 小写、去默认端口、去 fragment、折叠 `../`。不排序 query、
不折叠路径大小写、不去尾斜杠——这些在真实站点上可能代表不同资源，过度归一化会漏资产。

**回调串行化。**
抓取是并发的，但 `OnResult` / `OnError` 在库内串行派发，调用方不用自己加锁。

## 不做什么（范围边界）

本包只解决「把一个站点上能静态发现的 URL 尽量收全」这一件事。以下明确不做，
需要时请配合专用工具，不要往里加：

| 不做 | 理由 / 替代 |
|---|---|
| 敏感信息提取（身份证、手机、邮箱、密钥、API key） | 属内容分析而非 URL 采集，规则演进快，交给 URLFinder 这类工具 |
| 递归目录组合 fuzz（笛卡尔积猜路径） | 请求量随目录层级立方增长；内置的有限字典探测性质不同，且默认开启 |
| 漏洞检测、指纹识别 | 不同的问题域 |
| 渲染 DOM / 启动无头浏览器 | 与零浏览器依赖目标冲突。注意：在 goja VM 里执行目标 JS 默认开启，但签名门控、可关闭，且不等于渲染 |
| 自动漏洞利用 / payload 投递 | 不同的问题域；`safety` 只挡危险动作，不做漏洞判定 |
| HTML / XLSX 报告导出 | CLI 提供 JSONL、CSV、TXT；其他格式由调用方基于 `Result` 序列化 |

## 已知局限

**能力缺陷（有意不做或暂缓，均为明确边界而非 bug）：**

- 不渲染 DOM、不启动浏览器。纯前端渲染（内容完全靠 XHR 拉取、DOM 里没有
  链接）的页面挖不到。运行时生成的路由由**默认开启**的执行兜底覆盖
  （webpack 自注册 chunk 与 ESM/Vite 均已支持），但它是「单模块 + 依赖桩」：
  入口 bundle 把模块表关在 IIFE 闭包里、`import.meta` / 顶层 await 这类语法
  仍拿不到。这类目标配合浏览器方案（VueCrack 这类运行时接管插件）或业务层
  直接打接口更稳。
- 执行与沙箱都是**进程内 goja VM**，不是强隔离：不注入网络/文件 API，但目标
  代码仍可能消耗 CPU/内存，靠 2MB 源码上限 + 2 秒端到端预算收敛。要完全静态
  运行，用 `--no-route-exec --no-deobf-exec`。
- 不提供断点续爬（`--resume`）：`--ct`/Ctrl+C 中断后需要从头再爬。这是明确的范围边界，不列入后续待办。
- 登录态需手动传：`-H "Cookie: sid=xxx"` 单头注入，无 cookie 文件批量加载。
- `--fsu` 的结果指纹不持久化，跨次运行不共享；索引不额外保存请求体。
- 前端路由的 `:param` 展开默认开启（`--no-route-expand` 可关），占位值
  不代表真实取值；SPA 上可能只是重复抓首页。
  该开关只控制占位值探测；已观察页面或请求提供的唯一值仍参与接口模板解析，
  不生成未知参数值。`--no-testfill`、`--no-fuzz` 不会连带关闭路由探测，
  只比较有公开证据的发现结果时需另加 `--no-route-expand`。生成探测的
  `source=route-expand` 与响应状态应保留，不能把探测 404 算作有效实体。
- 条件 GET 探测默认开启，仅探测完整、有 request-call 依据的条件 GET；
  `--no-probe-conditional-get` 可关闭并仅保留线索，`--probe-conditional-get`
  仍可显式开启。CLI 与 Go 库 `DefaultOptions()` 使用相同默认策略；
  库调用方可将 `ProbeConditionalGET` 设为 `false` 关闭。
  `--conditional-get-max` 限制每次采集准入的独立探测 URL 数（默认 2，必须为正），
  仍共用全局请求、深度、时间
  及响应大小预算。该上限不是重定向/重试或后续响应链接的独立 wire 请求上限。
  未知或缺失参数值、模板、POST/body、越界目标及明显风险路径不准入；沿探测
  响应继续发现的请求和重定向仍检查范围与风险词表。词表不能证明任意 GET
  没有副作用；需要避免条件探测时应显式关闭，不受 TestFill 是否开启影响。
  原条件线索保留；探测响应使用 `source/evidence=conditional-get-probe`，
  仍带 `conditional=true`，不升级成浏览器调用或原始 body 证据。
- 完整的 JSON URL 引用在请求深度边界仍可报告为 `status=0`、
  `confidence=clue`；这表示已发现，既不表示已请求，也不绕过深度限制。
- webpack 执行产出的数字 chunk ID 仍需静态文件名证据才能入队；同一完整脚本的
  明确 ID 或符合上述严格关联条件的同页 defer 脚本可补齐 mapless 文件名。
  无法证明归属的跨脚本编号继续保留边界。
- `safety` 是关键字词表，不是语义理解：改了名字的删除接口、非幂等 GET、
  crawler 的正常 GET 导航（如 `/logout` 链接）都不在拦截范围内。它只作用于
  testfill 发送，不阻止爬取导航。hidden 值默认占位符化，每接口默认最多 3 条不同用例，全局发送预算默认不限。

**结构性取舍：**

- JS 提取默认走 Goja AST，正则只是最终兜底；AST 能还原
  `"/api/" + id` 拼接，但动态拼接出的地址仍是候选而非确认可达。
- 分层 BFS 每层之间有屏障，同一层的慢请求会拖住整层。追求极限吞吐时应改用连续 worker pool。
- 已见集合常驻内存（`--max-seen` 默认 20 万封顶），超大站点上它是唯一无上限增长点。
- HTML 注释、模板字符串等载体可能带入失效路径（历史存档、废弃接口），靠
  `kind`/`source` 字段人工甄别。

## 合规

仅用于**已获得书面授权**的目标。默认会自动发送 GET/POST/PUT/PATCH/DELETE 测试请求
（含表单提交），可能创建、修改或删除目标数据；已有 `safety` 关键字拦截、
hidden 值占位符化与每接口用例数量限制，但都不是强保证。
生产环境请先 `--no-testfill`（或 `--no-unsafe-send`），并用 `--rl` 限速。
默认限制并发（全局 10 / 单 host 4），**QPS 默认不限速**（`--rl 0`）。
请勿把 `--rl 0`、`--max-urls 0` 同时用在别人的生产环境上。

## 测试

### 现代站点发现与调度

- `--strategy breadth-first` 为默认分层遍历；`--strategy depth-first` 为串行深度优先遍历，均遵守深度、范围和请求预算。导航入口和分页链保留优先级。
- Next.js Pages Router 根据明确的 `__NEXT_DATA__` 构建 ID、SSG/SSR 标记、当前路由和已观察链接恢复数据请求；这些仍是候选，不保证业务成功。当前不推导带 locale 的数据地址。
- Source Map 中实际代码引用 `VITE_API_BASE_URL` 时，会在同一访问预算内读取配套 `.js`，从唯一明确的客户端 `create({baseURL: ...})` 配置恢复 `/api/` 地址。配置不明确、超出 scope 或未取得编译脚本时保留线索。多客户端分别绑定、其他环境变量命名尚未支持。
- JSONL/CSV 保留 `api_base_url`、`api_base_evidence`、`original_url`。`URLSearchParams` 只恢复可静态确定的参数名。
- 相似过滤继续工作；同 URL 的不同 HTTP 方法、查询字段或 JSON 请求体字段属于不同接口契约，不应互相过滤。来源发现记录保留过滤前证据。
- Webpack 文件名按同一分块 ID 对齐名称映射和 hash 映射，支持显式的 `nameMap[id] || id` 回退；未知函数、未知索引或缺失的必要映射不生成猜测文件名。显式请求调用的 URL 清理首尾 C0/空格字符，保留内部空格和 `%20` 等编码；无调用依据的字符串规则不因此放宽。
- 显式导航调用中的条件线索，只有完整、同源、无查询参数的 GET 页面路径才可进入普通抓取队列，继续受作用域、深度和请求预算限制。线索与响应均保留 `conditional`，表示未证明该交互分支实际执行；这不影响依据返回 HTML 继续发现子应用资源。未知参数、跨源目标和非 GET 仍只记录线索。
- CSS 继续按后缀排除请求与结果。普通样式链接不主动阻塞独立 JS；自动交互遇到被排除的样式依赖时跳过状态未知的点击，独立任务仍可执行。业务样式/布局读取及 CSS 模块导入不提供默认值、空导出或加载成功事件，保留 `execution_stylesheet_unverified` 完成原因；真正缺失的 JS 依赖仍单独追踪。这不表示页面样式环境或交互已完整验证。
- 显式 API GET 与页面、脚本采用有限批次轮转，避免 API 候选整体占满预算；空闲的页面或资源机会可供另一类使用。直接脚本仍按已有来源和深度排序，所有请求共用原有总量上限，未请求的接口契约继续输出。
- HTML 明示的同主机直接脚本尚未获取完时，为启动依赖保留较多机会；这些脚本完成后收紧推导资源的配额，为 API 留出更多请求机会。资源与页面的轮转进度跨批次保留，避免每次重新排序后一直选中同一类。
- `document.cookie` 使用当前 VM 独立的已观察页面快照，支持已知空状态、可见 Cookie、JS 写入/删除、域/路径/Secure 校验及虚拟时间过期；不会新增真实 HTTP Cookie jar。HttpOnly 不暴露，JS 写入不自动进入网络，执行捕获中的浏览器禁用 `Cookie` 请求头会被移除，CLI 配置的 Cookie 头仍保持原有网络行为。
- 请求携带缺少属性元数据的 Cookie 头、重定向/截断、后续响应改变 Cookie、分区状态不明或容量超限时，保留 `execution_cookie_unverified`，不以空字符串替代未知状态。HttpOnly 同名写入采取保守限制。单个 Cookie 限 4 KiB，初始快照至多 128 项、每 VM 至多 128 次写入、累计输入至多 64 KiB；不宣称完整浏览器 Cookie 兼容。未知读取后的执行回退分支不升级为已验证请求，静态 URL 线索仍可保留。
- Classic script 在 Goja 编译阶段遇到明确的未支持语法时，复用现有 esbuild 目标版本降级，保持 classic 全局绑定，不套 CommonJS 包装；输入与转换后代码均受原有源码体积上限约束，转换、编译和执行仍计入端到端超时。语法错误和实际运行异常不会作为成功重试。
- 同一爬虫实例可复用 classic script 的不可变编译程序，按源码、文件名和源码上限区分，最多 64 项、累计源输入与名称 4 MiB；此数值不是实际堆内存估算。不会复用 VM、DOM、Cookie、模块导出或执行结果。临近爬取截止时间不足一次默认 VM 时间预算时，保留静态发现并记录 `execution_deadline_deferred`，不以省略执行宣称完整成功。
- 单次采集结束（含取消或失败）后释放编译缓存，`Close()` 再次兜底清理；结果和完成状态证据仍可查询。
- 静态分析已迁移到 Goja，实际来源为 `js-ast:goja`。转换输出受大小限制；语法损坏时只恢复原文中健康语句或已闭合字面量，不补造代码。损坏上下文、变更过的 options 和未知输入不能被当成确定请求；通过既有报告记录 `js_parser_source_limit` 或 `js_parser_incomplete`，状态为 `limited`、`complete=false`。不承诺整个进程的堆或 RSS 硬上限。
- 虚拟执行器的 `crypto.getRandomValues` 使用 Go 安全随机源，校验整数 TypedArray 的实际类型、偏移与长度，单次上限 65536 字节；不提供固定随机值。SVG 的 `setAttributeNS/getAttributeNS/hasAttributeNS/removeAttributeNS` 支持常见 ASCII 限定名称及命名空间绑定检查，按 namespace/localName 保存独立属性，保留更新、删除和属性变更通知；这不表示完整 XML DOM 兼容。
- 导航调用支持单目录尾斜杠路径，并区分 `window.open(url, target)` 与 `xhr.open(method, url)`。Goja 静态分析可保留零参数简单函数返回值及当前地址拼接中的导航路径；这些仍标为条件线索，不假定环境分支、当前端口或交互已经执行，不自动访问其他环境域名。
- 有明确链接、脚本引用、请求调用或具体前端路由依据的候选，在请求入队前就会作为 `status=0`、`confidence=clue` 的结果报告；JSON 可能省略值为 0 的 `status`。后续响应单独报告实际状态，不把发现当作访问成功。未请求原因继续见完成报告的 `unvisited`，包括 `url_limit`、`depth_limit` 等；增加报告不会增加请求预算或自动提交表单。
- `-s all` 或显式包含状态码 `0` 时可输出未请求候选；`-s 200` 仍只输出 HTTP 200 响应，默认状态码范围不变。JSONL/CSV 和 `OnResult` 是证据记录流，同 URL 可以有多条发现、响应或不同来源记录；TXT 按 URL 去重。统计 URL 或请求次数时不能直接使用结果行数。
- 候选到结果的转换完整保留方法、参数、headers、body 和父页，并独立于可选的 `--discoveries` 文件。未响应结果的去重仅保存受 `--max-seen` 约束的指纹；达到上限报告 `candidate_result_limit`，已有响应和失败结果继续保留。响应正文不为此额外缓存，但 `Crawl` 返回的结果集合本身仍占用内存。

```bash
go test ./...              # 10 个包的全量单测（用例数见 tools/metrics.py）
go test -race ./...        # 已验证无竞态
python -m unittest discover -s tools -p 'test_*.py' -v   # 基线工具纯函数单测
```

非 `--silent` 模式结束时还会打印各提取上限的截断统计，避免「结果看起来完整、
其实被静默截断」：

```text
[limit] inline-json  候选 638 / 产出 200 / 截断 438
```

四处上限（内联 hydration JSON、RSC flight、sourcemap、表单值）统一走
`base.LimitReport`，解析器仍是纯函数，状态只存在于编排层。

测试按层分布：`frontier` 测归一化与范围、`parse` 测各类载体的提取、internal/crawler 测完整链路与配额。

## Next.js discovery and execution

无浏览器 JS 执行默认使用固定虚拟媒体环境：1280×720、DPR 1、screen、明亮配色、不减少动画、精细指针并支持悬停，无需真实屏幕。新增可选参数 `--media-environment`，接受 JSON 对象并覆盖指定字段，例如 `{"width":390,"height":844,"color_scheme":"dark"}`；未指定字段保留默认值。Go 调用方可用 `DefaultMediaEnvironment()` 创建独立配置，修改后赋给 `Options.MediaEnvironment`。不增加报告标记。不支持的媒体查询仍显式报错，不统一返回 false；这些参数不代表 CSS 布局或完整浏览器能力。

对于已有真实 HTML 快照的执行入口，`getComputedStyle` 可读取内联样式和已下载的 CSS，支持有限的选择器、嵌套规则、层级、`!important`、媒体条件、未注册变量继承及动画简写。样式属性修改与 `style` 特性保持同步；读取时重新核对相关规则。CSS 与 JS 分开使用，但共享资源缓存上限；缺失样式依赖进入普通调度队列，VM 不自行联网。容器查询、注册变量、未支持的条件、布局和矩阵计算等仍明确报出缺口，不能视为完整 CSSOM 或浏览器渲染。

离线重放工具 `tools/crawler_runtime_replay.py` 可在显式 `--download` 时保存 HTML 中同源 stylesheet 链接，之后校验哈希并复用缓存；仅预加载链接或正文中的文件名不会触发下载。可选 `--frozen-effective <effective.json>` 会逐条对照既有缺失 GET 目标，生成 `frozen-missing-audit.json`，区分精确 URL 调用与同路径的不同 RSC 变体。离线调用不代表已发送或响应成功，不修改冻结基线。

Ordinary links are not expanded into speculative `_rsc` prefetch tasks. Inline Flight transport chunks are joined in source order and model records are parsed structurally. Unresolved dynamic routes remain clues. A URL object's `pathname` is bound only to its own `query`; no cross-record parameter combinations are generated.

Bounded execution captures reached fetch calls, XHR sends, history navigation, location assign/replace and navigation through explicit `next/navigation` or `next/router` imports. Captured RSC requests retain their headers and use the normal crawler queue. Execution evidence is not browser observation or HTTP confirmation. `BundleResult.Requests` is additive; `Empty()` now includes captured requests. CLI arguments are unchanged.

Full React rendering, full DOM interaction, request-body replay and full Headers/Request/Response compatibility remain outside this execution subset. Response-driven execution currently resumes complete GET responses through the normal crawler scheduler.

## Crawl completion report

The JSON report field completion.complete indicates whether actionable queue work was exhausted, while completion.status and completion.reasons preserve warnings. Non-2xx responses are completed request attempts; http_status_error alone does not mark traversal incomplete once no queued work remains. Queued or not-dispatched requests, timeouts, cancellations, and traversal or extraction limits keep completion.complete false.


无浏览器 DOM 执行支持 IntersectionObserver、实际 DOM 变更驱动的 MutationObserver、AbortController/AbortSignal，以及确定尺寸的块布局、部分 Flex/Grid、容器查询和滚动裁剪。文本度量、内在尺寸及复杂布局无法确定时保留待处理，不将所有链接模拟为可见；不代表具备完整浏览器布局能力。虚拟滚动按已观察目标位置执行，最多 32 步，仍沿用正常请求去重。真实 DOM 模式的 fetch 等待真实响应，取消后的调用不进入后续请求调度，响应依赖路径不会用占位内容继续执行。

离线审计可通过 `--reference-entry` 区分同入口与不同页面的诊断。`tools/crawler_runtime_verify.py` 只核验实际捕获的同源 GET，默认生成计划，`--send` 才发送；用 `--previous` 复用已有上下文结果。普通链接、RSC 变体及响应证据分别记录，HTTP 200 不直接等同于有效 RSC 或冻结目标覆盖。
离线诊断脚本可使用 `--exec-timeout 30` 调整 VM 超时；生产默认执行超时不变。

已下载的完整 GET 响应可回填到真实 DOM 执行中的 fetch 等待链，支持状态、响应头、text/json/arrayBuffer 和有限的字节流读取。响应按页面上下文、方法、URL 和请求头隔离；仅缺失的输入到达后恢复对应入口。响应缓存最多 512 条、32 MiB；取消、截断正文及未取得的响应不会用成功占位内容继续执行。VM 本身不联网，仍沿用 scope、调度与请求去重；目前不支持请求体响应回放。


默认噪音过滤下，JS 普通变量或数组中的路径（`data-literal`）以及只有字符串 loader 的配置路径（`configuration-path`）保留为 `clue`，不自动请求；明确请求调用、导航和路由证据仍可调度同一 URL，模块依赖表仍可下载。关闭噪音过滤会扩大普通数据路径的请求范围，已识别的配置线索仍保留其线索语义。静态分析仅裁剪能够证明不可达的分支；未知组件参数及交互分支仍保留，不能将路径出现等同于当前页面实际发送。


页面扫描中，静态请求的 URL 是否确定与执行分支是否已确定分别记录；新增可选 JSON 字段 `conditional`。默认启用噪音过滤和 JS 执行时，未知分支或事件处理器中的目标保留为 clue，实际执行获得页面、模块和组件参数后才能提升为请求，不提前占用 URL 去重集合。直接扫描 JS/Source Map 的接口枚举及 testfill 行为保持原有口径。

具备完整页面快照时，JS 执行现会重放真实 DOM 中基本交互元素的点击，支持捕获和冒泡，并继续处理点击后的异步任务。禁用、hidden 和 aria-disabled 元素跳过；动态新增或启用的按钮也可进入队列。请求仍通过现有范围、限流、去重和发送策略；`--no-route-exec` 可关闭这条执行链。该能力不等同于完整浏览器交互，不覆盖复杂手势、可信用户事件或原生表单默认动作。


HTML 中实际引用的外部 `script type=module` 现有按页面保存的执行入口。两页共用同一脚本时保留各自 DOM、document URL/base 与响应分区，资源正文仍按 URL 缓存并沿用请求去重；模板、noscript、数据脚本及范围外脚本不会成为这条新增执行入口。入口代码和文档快照共同受模块缓存上限约束；该机制不代表普通 classic 或内联 module 的通用执行已经完备。


交互重放现检查祖先 inert、disabled fieldset、CSS display/visibility/pointer-events，并保留首个 legend 和子节点样式覆盖的例外；hidden/inert 属性赋值会刷新 DOM 状态。初始不可交互的节点在实际解锁后重新检查，已点击节点仍每次 VM 最多执行一次。缺少真实样式时等待依赖恢复，不按空样式提前点击；目前尚无完整遮挡命中测试、键盘或原生表单默认行为。


无浏览器执行补充：保存真实 DOM 时支持有界异步 ResizeObserver，按已有布局结果提供 content/border box 尺寸并响应 DOM 变化；无法确定的布局保留 pending，不以伪造零尺寸触发回调。inline/SVG、滚动条分配及未支持布局仍有边界，不代表完整浏览器布局兼容。


删除布局模拟后的冻结重放（2026-11-24）：27 个 JS 模块，VM 3.989 秒，总计 8.108 秒，离线发网 0；仍捕获 2 个 HTTP 调用、1 个导航，18 个冻结 RSC 目标无新增闭环。页面存在 React #419、ResizeObserver 未定义和容器布局不支持，不能视为完整水合验收通过或速度优化成果。


### 保留能力与浏览器补充首轮复验（2026-11-24）

完整方法与 URL（含查询参数）的本地金集：Nuxt 9 项、React 8 项、Next 8 项。Basecrawler 成功响应分别为 7/9、8/8、8/8；Browcrawler 关闭内置 Basecrawler 后分别为 8/9、8/8、8/8；合并 25/25。Nuxt 的两个缺项是 `/api/nuxt-click?source=button` 和 `/api/nuxt-page?page=2`，不能用无参数同路径请求抵扣。样例开启 Source Map，结果不外推为生产站点完整水合能力。

Next 独立矩阵 7/7、上下文矩阵 5/5 通过；835 个 Nuxt 冻结非请求字符串及其他显式负控没有被发送。全部额外候选不能据此认定无误报：仍有 Nuxt `/_nuxt/builds/meta/undefined.json` 的实际执行 404，需独立追查缺失构建上下文，不能按字符串黑名单过滤。Basecrawler 三站扫描报告还包含 partial_failure/limited，目标覆盖与遍历完成分别验收。

冻结 Next Docs 的 18 项 RSC：27 份 JS 经哈希校验，18 项均有普通页面链接来源（17 个去重页面），完整 RSC URL 在 HTML/JS 中均未见字面量。没有证据支持继续用路由与哈希组合补缺。公网 Obscura 实测为另一部署，41 条 HTTP 记录，0 条 RSC；单页范围耗时 78.763 秒，不能宣布浏览器已补齐冻结目标。

报告：`artifacts/crawler-comparison/retained-crawler-acceptance-20261124-release/`。入口 `tools/crawler_retained_acceptance.py` 只复用冻结 Katana，逐项保留发现/尝试/成功响应、负控与耗时；Nuxt/React 基线指纹匹配，Next 冻结版本不匹配仅作历史对照。完整 Katana 覆盖仍未通过。

### Nuxt 启动上下文修复后复验（2026-11-24）

实际页面的延后执行模块，在模块求值前按文档顺序恢复已观察的 classic 内联初始化脚本；跳过 template/noscript、JSON、importmap、外部脚本正文及 nomodule。没有关联模块入口的任意依赖不重放页面脚本。真实页面不再使用合成 Nuxt 默认配置，buildId、部署前缀等取自页面本身，不推测或按 undefined 黑名单过滤。

模块解析使用页面实际 import map 的精确映射、包前缀及作用域；动态导入从声明模块 URL 解析并执行已下载的同源模块。VM 不联网，未下载依赖仍交给原调度器。基本交互在虚拟时间前进前可获得执行机会，避免后台轮询饿死已绑定按钮；先探索操作控件再处理导航链接，DOM 变化后重新核对，既有执行上限与错误继续保留。

最终本地扫描：Basecrawler 无浏览器模式 Nuxt **9/9**（8.528 秒）、React **8/8**（1.959 秒）、Next **8/8**（1.910 秒）。Nuxt 两个完整查询 URL 均具有 `js-exec:request` / `executed-request-call` 的直接 HTTP 200 记录，独立于 testfill 成功；真实 buildId 的元信息请求返回 200，未再发现或发送 `undefined.json`。显式负控未请求。产物：`artifacts/crawler-comparison/nuxt-bootstrap-repair-20261124/live-final/`。

这些是同一既有样例的目标覆盖验收；Nuxt 仍因后台轮询、执行依赖和重放上限保留 `partial_failure`，不能称遍历完成。未重扫 Katana/Browcrawler，未声明整体 Katana 等价或真实 Nuxt 站点完整水合已经通过；本轮耗时变化不单独解释为提速或退化。

### Nuxt 响应恢复与周期调度修正（2026-11-24）

重放按实际输入版本恢复，同一页面保持稳定时钟起点。周期回调不再因“同函数、同参数”而停止：闭包分页和有限 interval 继续执行，仅在真实 fetch 读取等待输入时暂停重复任务。未读取的 fetch 保留调用证据，但不成为读取依赖；取消调用的旧等待也会清理。上轮 40 请求结果采用过度延后策略，不作为正确性等价的速度基线。

普通导航保持 URL 去重。实际执行、仍缺输入的 GET 可按页面/URL/显式请求头各恢复一次响应，仍受 scope、深度、请求上限和限流约束。只有明确 public、处于 max-age/s-maxage 有效期内且通过 Date/Age、请求头、Set-Cookie、Vary 等检查的响应才允许跨页复用；私有、过期、禁止缓存及带显式请求头的响应不跨页借用。报告新增可选 document_url，区分输入恢复上下文。

导航循环按已发生导航的控件动作识别，结合目标、属性及处理器，而非仅按 href 跳过控件。同 href 的独立操作仍分别执行，prefetch 不算已导航。补充 DOMException 和取消清理兼容；未恢复字体、Flex/Grid、ResizeObserver 模拟。

最终本地复验：Nuxt 9/9（16.154 秒、133 次请求）、React 8/8（1.397 秒、17 次）、Next 8/8（0.964 秒、30 次）。两个 Nuxt 完整查询接口直接 HTTP 200，三站显式负控发送 0、已入队未访问请求 0。React complete；Nuxt 仍因构建轮询达到既有 16 轮重放上限，6 个入口输入已下载但未继续消费，保留 limited。周期延后 95 是事件累计数，不是 URL 数。Next 仍有两处布局待输入，三站滚动接口仍缺直接执行调用证据，完整水合和整体 Katana 对标未通过。

针对性验证：go test ./internal/routeexec ./internal/crawler，511 项通过。未执行 workspace 全量，未重扫 Katana/Browcrawler。最终证据：artifacts/crawler-comparison/nuxt-response-recovery-20261124/completion-check/verification.json。


### 2026-11-24 最后一轮响应消费修复

修复 HTTP 重放边界：既有 16 轮网络调度完成后，再消费最后一批已下载输入，不增加网络轮次；新发现目标保留为待访问并标明 execution_replay_limit。有限链恰好结束时不再误报轮次耗尽。新增有限 16 响应链、末响应产生新目标、无限响应链三组回归，针对性两包共 516 项通过。

最终本地单轮：Nuxt 9/9、18.283 秒、133 次请求；React 8/8、1.074 秒、17 次；Next 8/8、0.855 秒、30 次。Nuxt 已下载未重放入口从 6 降为 0，仍有 6 个入口等待下一次构建轮询响应，保持 limited；这是调度边界修复，不是覆盖或速度提升。周期事件累计 101 不代表 URL 数。长周期轮询随虚拟时间推进生成新时间戳，不能凭重复回调或相同响应裁断为无效；本轮未按框架路径屏蔽、未提高预算。Next 两处布局边界保持，未恢复已删除布局模拟，未重扫参考工具。原始证据及精确待访问数见 artifacts/crawler-comparison/response-replay-boundary-20261124/verified/verification.json。

补充修复普通任务与响应恢复任务的重复待访问身份：最终 Nuxt 剩余 5 个唯一构建检查请求，涉及 6 个等待入口；React/Next 均无已入队未访问项。不同页面上下文及不同请求头保持区分，合并不伪造实际请求。


### 2026-11-24 有界虚拟时间与生产采集对齐（四阶段完成）

- 阶段一：补充窗口边界、长延迟、有限闭包/interval 分页、真实响应派生定时器、重复轮询公平性和跨 HTTP 输入不重置窗口的回归。已有请求来源与线索隔离逻辑继续复用；未将任意字符串升级为可发送请求。
- 阶段二：新增 --route-exec-window（默认 30s）、--route-exec-max-window（默认 0s，表示初始窗口四倍）。窗口按同一虚拟时间轴计，不实际等待 30 秒，依赖重放不累计重置。不同于 CPU 超时。默认最大推进到 120 秒；可显式调大。
- 阶段三：新请求或首次读取真实响应为进展，允许后续定时任务有界延长。重复回调可能是有限分页，不直接删除；无进展重复任务让独立任务先执行。虚拟时钟单调推进。时间戳变体不合并缓存，不使用框架路径黑名单；即便持续生成不同请求，也不能超出最大虚拟窗口。超出的任务报告 execution_virtual_window_deferred，保留数量与下次截止时间；未执行回调不虚构 URL。
- 阶段四：最终 Basecrawler 本地 Nuxt 9/9、5.981 秒、60 次请求；React 8/8、2.370 秒、17 次；Next 8/8、1.912 秒、30 次。覆盖 25/25，三站显式负控发送 0，已入队未访问均 0。Nuxt 构建轮询 76→0，请求尝试 133→60（减少约 55%）；两个完整查询接口继续具有直接执行调用与 HTTP 200 证据。新代码比中间 57 次多 3 次真实页面上下文的构建元信息读取，未为降低数字跳过它们。
- Browcrawler 差异定位：旧比较脚本强制 --upstream none，而独立成功实验使用本机代理。修复工具参数透传：默认保留配置，可用 --browser-upstream 显式选择代理或 none。未修改浏览器核心来掩盖网络差异。相同本机代理下，2 秒与 25 秒 settle 均录到 39 个不同 RSC URL、41 条 HTTP 200 响应；延长等待本例没有增加覆盖。修正脚本的生产扫描耗时 29.824 秒，41 条均为 text/x-component 且保存正文，关闭 Basecrawler 引导。不同部署的历史 18 项精确哈希验收仍不据此关闭。
- 验证：Basecrawler 相关三包 578 项、Browcrawler 相关三包 52 项、Python 两模块 16 项通过；未执行 workspace 全量，未重扫 Katana。完整证据：artifacts/crawler-comparison/bounded-execution-production-20261124/verification.json。单轮耗时含测试并发影响，不当作稳定性能倍率。
- 保留边界：Nuxt 的 6 项布局待输入及未来定时任务、Next 的 2 项布局待输入仍如实报告 limited；金集覆盖通过，完整水合与跨站全面覆盖不等同于通过。布局、字体和 ResizeObserver 模拟未恢复。


### 普通页面脚本与执行请求体（2026-11-26）

无模块签名的普通页面脚本也可以作为有界执行入口：只执行当前 HTML 中实际出现的同步/defer classic 脚本，沿用真实 DOM、正常作用域下载和响应重放。脚本共享全局环境，defer 保持相对顺序；缺少外部输入时先暂停，不伪造初始化。模块和已有 Turbopack 入口保持原有路径，不复制文档快照。async classic 脚本的完整调度不在本轮支持范围。

结果新增可选 request_body 字段，保留实际 fetch/Request/clone 或 XHR.send 产生的文本请求体及显式请求头，最多 64 KiB。空串与未知分别记录；超限有诊断。testfill 对 executed-request-call 的已知请求体按原值发送，不用示例值替换响应 token；静态参数填充和每接口默认最多 3 个不同用例保持。二进制、Blob 和流式请求体未声明支持。

结果和发现事件另有可选 `static_request_body` 字段：普通 fetch 的直接字面 options 中，JSON 文本或内置 `JSON.stringify` 的完整字面 JSON 可保留为静态契约。对象以规范化 JSON 输出，键顺序和转义不保证与运行时序列化逐字节相同；该字段不表示分支已经执行，不会自动授权 POST，也不会作为已观察 body 重放。动态字段、对象别名、自定义 stringify/replacer、getter、spread 和有副作用的 options 不生成该字段，原方法、参数名及 URL 线索仍保留。单体上限 64 KiB，每次 JS 提取累计 256 KiB，深度最多 12、单体最多 1024 个字面值节点；超出时只省略静态 body，不补值。

普通静态请求入队与条件 GET 探测共用目标完整性检查。路径中的 `{id}` 及编码变体保留为 template 证据，不直接发送；具体 URL 中合法的编码 JSON query 保留。条件 GET 探测默认开启、每次采集最多准入 2 个独立探测 URL，可用 `--no-probe-conditional-get` 关闭；响应体默认仍为 2 MiB，没有新增本地文件 CLI。

URL 构造器的 fetch 内联形式与局部变量形式共用解析规则，支持明确的 `location.origin`、`window/globalThis/self/document.location.origin`。变量沿用单块、单次使用及有界 searchParams.set/append 检查；对象逃逸、别名或不支持的修改不使用旧地址。页面中的同源目标按实际页面 origin 绑定，独立于 CDN 脚本地址与 HTML base；单独以 HTTP 脚本为入口时以该入口作为逻辑来源，不声称观测到浏览器页面。未知基址只保留 clue，标记 `kind: unresolved-origin`，不进入条件探测或主动填充。相对地址缺少基址、无效基址及不支持的 WHATWG 归一化不会被补成可请求地址。

纯运行时双路径样例中，Basecrawler 两组均从 0/7 提升到 5/7，点击、二级菜单、分页、响应链和延迟调用已通过服务端 token/header/body 校验；两项滚动仍缺失。Browcrawler 与 Katana headless 均为 7/7，Katana hybrid 为 2/7，Katana standard 为 0/7。完全未知的匿名路径已跳过发送；每组错误 POST 为 0，仍有 3 次已知端点的无效查询枚举（400），与 URL 误解析分别记录。未恢复字体、Flex/Grid、ResizeObserver。

证据：artifacts/crawler-comparison/runtime-proof-accepted-20261126/；框架复验 artifacts/crawler-comparison/katana-base-final-20261126/ 仍为 Nuxt 9/9、React 8/8、Next 8/8。覆盖通过不代表完整水合和全部 Katana 能力通过。

匿名 EXPR 整段路径没有固定路由锚点时保留未解析并跳过发送；带固定前缀和具名根路由参数仍可填充。
