# URL 发现增强验证（2026-11-16）

本轮完成交互拆分验证、细分指标、真实框架夹具和多来源保留。
范围仅限 URL 发现。对照 jsowl 提交 `b83f8f2a3cd4b236bc9701e55f34a0f56e8f60a9`。
修改前 basecrawler 已建立检查点 `12a8c15`；browcrawler 起点 `6a42fa7` 工作区干净。

## 结果

最新版原始产物：[run-__7pj1br](samples/url-expanded-final/run-__7pj1br/summary.json)，
配置与二进制 SHA256 见同目录 manifest.json。8 组样本 × 4 种模式共 32 次采集，
进程与输出校验均通过，无 failed_tools。

下表为保留 query 值与 hash 的已知 URL 命中数。basecrawler 合并请求输出与来源侧车；
browcrawler 合并 discovered 与 traffic；jsowl 合并 endpoints 与 resources。

| 样本 | basecrawler | browcrawler | jsowl direct | jsowl browser |
|---|---:|---:|---:|---:|
| 普通页面 | 2/2 | 2/2 | 2/2 | 2/2 |
| SPA/chunk | 4/5 | 5/5 | 4/5 | 5/5 |
| 按钮与表单混合 | 2/3 | 3/3 | 2/3 | 2/3 |
| 仅按钮 | 1/2 | 2/2 | 1/2 | 2/2 |
| 仅表单 | 2/2 | 2/2 | 2/2 | 2/2 |
| hash 路由 | 1/2 | 2/2 | 1/2 | 2/2 |
| Vue Router 嵌套懒加载 | 5/5 | 5/5 | 5/5 | 5/5 |
| React Router 嵌套懒加载 | 5/5 | 5/5 | 5/5 | 5/5 |

这些是固定预期集合的命中数，不是全站覆盖率，也不是准确率；预期集合外的 extra
包括共享运行库和静态候选，尚未逐条裁定，不能全部当成误报。

## 交互漏项定位

jsowl browser 单按钮页能请求 `/api/click?source=button`，单表单页能 POST
`/submit?source=form`；混合页只请求页面和 POST `/submit`，没有 GET `/api/click`。
工具输出和独立服务端请求日志一致，排除了“发出请求但报告漏记”这一解释。

jsowl 的 `internal/collect/browser/formfill.go:interactOnce` 先 fillAndSubmitForms，
再 clickInteractiveElements；本样本表单提交会导航离开原页。结合源码与日志，
可判断该样本漏项与先提交表单、再在当前页面寻找按钮的顺序有关。
这说明存在交互组合缺口，不能据此说 jsowl 不支持按钮。
browcrawler 混合页三项目标请求均由服务端记录确认。

仅表单样本中 basecrawler 能识别 POST action，但服务端未观察到该 POST，
符合本轮关闭主动填充的配置。jsowl report.json 的这些记录未提供方法，
严格方法指标保留未知，不能把它们补为 GET：其 browser 的实际 POST 由服务端日志证明。
因此“发现 POST 目标”“报告中携带 POST 方法”和“实际发送 POST”必须分别解读。

## 指标与框架夹具

`url_metrics.py` 同时提供 path、保留 query/hash 的 url、method+url、
method+path+query 参数名、预期 page/resource/api/route 分组；区分所有发现与请求证据。
完整 URL 会区分 query 值，参数名维度仅用于比较参数结构，不代表值相同。
未知方法不填默认值；类别不明的候选保留 unknown/api_candidate。
服务端日志独立记录真实方法与 query，不依赖工具的来源标签。

Vue 3.5.45 + Vue Router 5.5.1，React/ReactDOM 19.3.1 + React Router DOM 7.18.5，
使用真实 createRouter/createBrowserRouter、嵌套路由、动态 import 和视图挂载 fetch。
依赖锁文件 SHA256 为 `46db458b93e9b2584db10707d5c121c175382a9774eb7ccc5197d8e1be723998`。
构建和复跑方式见 [夹具说明](../testdata/url-frameworks/README.md)。
这些模式中暂未发现需要新增解析规则的漏项。
静态工具同样可能直接提取并请求接口，五项命中不证明浏览器实际渲染了视图；
hash 也不会作为 HTTP fragment 发送到服务器。

## 来源保留与修复

- basecrawler 新增可选 `--discoveries` / `Options.OnDiscovery`，入队去重前记录来源边；
  不同父页面/脚本、来源、方法分开保存，重复边合并。主请求输出保持兼容。
  证据受现有 scope/过滤和独立 MaxSeen 上限约束，超过上限明确报告不完整。
- browcrawler discovered 保留不同父来源、方法与机制；移除已知路由的静态证据抑制，
  不同框架探针对同一路由分别保留证据。导航仍按原 URL 规则去重。
- 修复运行时路由入队即标为已访问、导致出队时跳过真实导航的问题。
- 修复表单提取覆盖交互后链接的问题，并把这些链接纳入发现输出。

来源证据与请求是独立集合；basecrawler 侧车只覆盖进入任务转换链的候选，
种子、重定向等仍需合并主输出。使用方式见 [工具说明](README.md#url-来源与-jsowl-对照验证)。

## 验证

- Python：test_compare_tools 的 12 项、test_url_metrics 的 4 项针对性测试通过。
- basecrawler：frontier、internal/crawler、cmd/basecrawler、公共入口包测试通过；
  多来源/不重复抓取回归在 race 模式下通过。
- browcrawler：internal/crawl、internal/routeruntime 测试通过，覆盖多父来源、方法、
  跨框架证据与路由入队不提前标记已访问。
- 两个 CLI 构建通过；32 次受控采集通过；git diff --check 通过。
- 工具目录测试额外暴露既有基线文件缺失：
  `tools/baseline/vite.dev-2026-11-06/urls-basecrawler.txt`，导致 test_baseline_sites 一项失败；
  本轮未生成或改写历史基线，不影响上述针对性测试结论。

## 下一阶段：回归门禁与运行时链路（已实施）

对应后续建议中的第 1、2 项，新增 `url_gate.py`、`url-baseline.json` 与 runtime 专用夹具。
原有八组样本加 runtime 共九组，基线保留四种模式的已知命中与漏项，
比较具体 URL/方法/query/hash、来源父边和服务端请求证据，新增命中不能抵消原有命中消失。
工具异常、产物损坏与能力退化分别报告。选定用例检查必须显式指定子集，
更新基线必须显式使用 `--record`，不会自动接受退化。

运行时入口从编码配置生成路由，路由视图加载外部脚本，脚本携带当轮随机令牌请求接口。
验证入口的运行时来源、真实 document 导航、script 请求、有效令牌接口请求和三者顺序。
该夹具中 basecrawler/jsowl direct 仅命中入口 1/4；browcrawler/jsowl browser 均命中 4/4，
五项链路检查全部通过。

验证产物：

- [冻结基线的完整采集](samples/url-gate-baseline/run-98zltomu/summary.json)：36 次采集正常完成。
- [独立复跑门禁](samples/url-gate-check/run-n_ydyrba/gate.json)：36 次采集通过，
  status=passed，执行错误、配置错误和退化均为零；离线重读原始产物检查也通过。
- [关闭运行时捕获的负向对照](samples/url-gate-negative/run-pxz82nwi/gate.json)：
  四个工具进程均正常退出，browcrawler 只命中 1/4，链路五项均未通过；
  门禁准确报告 regressed 并返回 1，execution_errors 为空。
  尝试将该失败链路冻结为基线时，脚本明确拒绝且返回 1。
- Python 针对性测试：门禁/链路 14 项、对照脚本 12 项、细分指标 4 项，共 30 项通过。
  本阶段未改动 Go 爬虫代码；git diff --check 通过。

操作命令见 [固定基线与回归门禁](README.md#固定基线与回归门禁)。
修改前检查点：basecrawler `6a70ed6`、browcrawler `b79c557`。
本阶段只实施建议的第 1、2 项，噪声抽样治理及断点/上限等来源可靠性扩展留待后续。

## 门禁审查问题修复与框架链路补齐（已实施）

本阶段完成审查提出的四项任务，修改前检查点为 `23d0f82`。

1. 基线完整性与输入校验：强制四个工具分组、八个指标维度、正确命中/缺失计数、
   来源覆盖及链路阶段；缺项返回 invalid_configuration，不再跳过。
   method/source/状态码/请求头等字段以及 manifest 类型错误统一识别为执行失败。
2. 来源语义：相同 URL、机制、父来源的未知方法补全记入 enhancements；
   已知方法丢失或变更、父来源消失仍报告退化。
3. 测试条件固定：manifest schema 4、基线 schema 2，记录夹具内容、
   所有框架源码/构建脚本/锁文件与 JS 产物摘要，以及普通扫描的参数和配置摘要。
   build-contract.json 检测源码与 dist 不一致；基线以同目录临时文件刷新后原子替换，
   替换失败测试确认原基线保持完整。负向对照产物不能冻结为普通基线。
4. Vue/React 链路：支持整页与 SPA 客户端跳转，关联同一文档的懒加载 chunk、
   当前子路由和携随机令牌的视图接口请求，避免仅凭静态 URL 命中判断渲染成功。

验证结果：

- [新基线采集](samples/url-gate-hardened-baseline/run-8jouj0tc/summary.json)：
  36 次采集正常结束，browcrawler 的 runtime/Vue/React 五项链路均通过。
- [独立复跑](samples/url-gate-hardened-check/run-tk0bph8h/gate.json)：
  36 次采集通过，门禁 passed，执行错误、配置错误、退化均为零；离线重读也通过。
- [Vue/React 负向对照](samples/framework-chain-negative-v2/run-7murd_ku/gate.json)：
  8 个进程均正常结束，browcrawler 两组 URL 均命中 5/5，视图执行链路均未通过；
  门禁返回 regressed 与退出码 1，执行错误和配置错误均为空。
- Python 针对性测试：门禁/契约/链路 26 项、对照脚本 12 项、细分指标 4 项，
  共 42 项通过；git diff --check 通过。本阶段未修改 Go 爬虫代码。

本轮 jsowl browser 的 Vue 链路通过，React 的 URL 命中 5/5，但未满足本夹具的
完整视图执行链路；该结果只针对当前版本、配置和样本，不能推断其所有 React 扫描能力。
基线允许保留竞品已知缺项，同时会检测其已通过阶段是否退化。
