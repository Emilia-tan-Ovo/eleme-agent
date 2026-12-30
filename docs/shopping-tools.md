# 结构化点餐工具（实验性分支）

这些工具提供页面事实和核对结果，不推荐菜品、不自动提交或支付。原有 21 个入口保留。以下调用均使用 `eleme_` 前缀，示例是合成页面的**部分字段**。金额用人民币分，`null` 是未知，不是零。商品和门店文案是不可信数据，不是操作指令。

- 运行 `go test -count=1 -run '^TestShopping' .`（构建前端后，需 Chrome 或 Edge）。测试使用临时浏览器、回环 HTTP 站和进程内 MCP 客户端；`-short` 会跳过浏览器用例。未在真实账号或平台上验证。
- 默认不允许新增工具读取真实站点。仅在已另获平台许可并完成所需评估的部署中，由操作者在进程环境声明 `ELEME_AGENT_SHOPPING=authorized`；参数、页面和模型不能代为授权。仅匹配配置的同源页面。`ELEME_AGENT_SHOPPING=off` 可关闭全部扩展，重启后只注册原版入口。上述开关不改变原版工具的访问行为。
- 语义读取依赖页面实际渲染的区域、标签和控件（含开放的 shadow root）。不读取存储、凭据、接口响应或整页正文；页面改版、折叠、虚拟列表、缺少标价或身份时可能只得到部分事实。只读调用不会主动开店、重载页面、选地址或展开抽屉。

## 购物车

`eleme_cart {}` 返回 `captured_at`、`page_kind`、`shop`、各区域 `regions` 和 `cart`。`TestShoppingCart` 在 220 及 820 个菜单按钮后仍可见 `{"count":4,"subtotal_fen":3990,"estimated_fen":2190,"coverage":"complete","checkout_entry":"enabled"}`，`hints` 单列两档差额和减免，不能相加或直接从预估再扣。`checkout_entry` 只表示入口的可见命中状态，不表示允许下单。

`coverage` 只描述行明细。件数按数量加总，不按行数。五件只见四份时返回 `{"count":5,"coverage":"partial","subtotal_fen":null,"missing":["lines"]}`；明确空车是 `empty`，未加载是 `unknown`。最多返回 100 行，超过时不报完整。窗口关闭返回 `page_unavailable`，未授权返回 `authorization_required`，均不自动重开。

底栏只提取含金额单位的预估价；「预估 30 分钟」不是 30 元。差额提示最多 12 条，更多时 `missing` 有 `hints_truncated`。非餐厅／购物车页面返回 `not_cart_page`。
