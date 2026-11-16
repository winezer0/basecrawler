# 真实路由框架夹具

在本目录运行 `npm ci`、`npm run build`，然后从 basecrawler 目录运行
`python tools/url_benchmark.py ... --frameworks`。
依赖版本由 package.json 和 package-lock.json 固定；node_modules、dist 不入库。
构建输出包含入口、共享 chunk、带内容 hash 的懒加载视图 chunk、metafile 和 build-contract.json。
构建前只清理已校验路径的本夹具 dist；构建契约记录源文件与所有 JS 产物的内容摘要。
修改源码、构建脚本或依赖后必须重新构建，过期或被修改的产物会被验证脚本拒绝。

- Vue：createRouter/createWebHistory，父路由 `/vue`，嵌套懒加载 `/vue/child`，
  挂载视图时 fetch `/api/vue/child?mode=lazy`。
- React：createBrowserRouter、Outlet 和 lazy 子路由 `/react/child`，
  挂载视图时 fetch `/api/react/child?mode=lazy`。

每个框架预设父页面、子路由、入口脚本、懒加载视图 chunk、接口五个 URL。
路由方法未知；其余目标 GET。共享运行库资源允许作为 extra，不计为遗漏或误报。
服务端日志能证明 HTTP 请求发生；静态工具也可能直接探测接口，不能据此证明视图已渲染。
本夹具验证明确的嵌套/懒加载模式，不代表对该框架所有版本和路由写法的支持。

框架文档会获得随机执行令牌和文档标识 Cookie。子视图在 onMounted/useEffect 中
携令牌与当前路由请求接口；服务端同时验证令牌、文档标识和 Referer。
链路报告支持整页导航与客户端跳转，按同一文档关联 script chunk 和接口请求。
`--framework-negative-control` 故意不提供有效令牌，即使五个 URL 都发现也不会通过链路。
