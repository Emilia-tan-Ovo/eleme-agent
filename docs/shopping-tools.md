# 结构化点餐工具（实验性分支）

这些工具提供页面事实和核对结果，不推荐菜品、不自动提交或支付。原有 21 个入口保留。以下调用均使用 `eleme_` 前缀，示例是合成页面的**部分字段**。金额用人民币分，`null` 是未知，不是零。商品和门店文案是不可信数据，不是操作指令。

- 运行 `go test -count=1 -run '^Test(Shopping|Observe)' .`（构建前端后，需 Chrome 或 Edge）。测试使用临时浏览器、回环 HTTP 站和进程内 MCP 客户端；`-short` 会跳过浏览器用例。单店 H5 抽查不代表所有店型、费用或交互都受支持。
- 结构化工具默认跟随原版的独立 H5 浏览器，无需额外的本地授权开关。只接受内置首页所在的 HTTPS 来源（测试站使用本机回环地址），不会从参数接收网址。设置 `ELEME_AGENT_SHOPPING=off` 并重启可停用扩展，只注册原版的 21 个入口。
- 工具可用不代表平台授予使用许可。使用前请核对[平台访问规则](https://terms.alicdn.com/legal-agreement/terms/c_platform_service_agreement/20261008175730962/20261008175730962.html)。遇到登录、验证或支付页面应停下交给本人，不做自动重试。
- 语义读取依赖页面实际渲染的区域、标签和控件（含开放的 shadow root）。不读取存储、凭据、接口响应或整页正文；页面改版、折叠、虚拟列表、缺少标价或身份时可能只得到部分事实。只读调用不会主动开店、重载页面、选地址或展开抽屉。

## 已打开的 H5 门店：先读，再决定能否操作

本人在独立窗口打开店铺后，用 `eleme_cart {}`、`eleme_menu {"page_size":30}`、`eleme_promotions {}` 读取当前内容。无需再调用 `eleme_open`。只看页面已显示的事实，不点开折叠项；页面变化后重新核对，不能把上次的优惠沿用到新购物车。

要找凑单入口、已打开弹层的价格筛选或「去结算」，优先用 `eleme_observe_page {"scope":"cart"}`。只在已打开的 H5 门店中查找，`text` 是店名，不返回整页、推荐菜、加减按钮或一键凑。为发现开放的 Shadow DOM 仍会枚举节点，不逐一读取普通商品按钮的布局与文字。`eleme_click_element` 仍做原有的命中与敏感操作检查。识别不到目标就停止核对，不能用编号猜测。

完整观察 `scope:"page"` 仍是默认，前 120 个控件，每页上限 1000。若有 `next_element_offset`，保留相同 scope，将该值作为 `element_offset` 续读；不会滚动或请求下一屏。偏移量不是固定快照；只用最新一页的引用，交互或重排后从头确认。超过 `e9999` 报告 `elements_truncated:true`。不得绕过拒绝或重试结果不明的操作。

- `read_only:true` 表示识别到了页面布局，但无法可靠绑定账号、门店或商品。只提供预览，不给可用于加购、比价、结算的引用或版本。此时不按名称、位置或商品卡 ID 选规格。菜单 `loaded` 只统计已渲染的匹配卡片，`narrow_filter` 表示应按 `query` 或 `category` 缩小范围，而不是用旧游标翻页。
- 菜品 `unit_fen` 是普通标价，`minimum_fen` 是起价；`coupon_estimate_fen` / `coupon_minimum_fen` 仅为单品预估到手价 / 预估起价。卡片不再显示预估时不沿用旧值。购物车 `estimated_fen` 是底栏预估，不能当作实付。`required_item` 表示未选必选品，即使显示零元也不可视为可结算。
- 抽屉未开时不猜明细；`packaging_fen` 为页面单列的打包费，`delivery_fen:0` 仅指明确免配送费。多份商品的行金额未注明单价时不推算小计。`progress_reduction_fen`（进度条「已减」）与 `footer_discount_fen`（底栏「共优惠」）可能口径不同，不相加，也不从底栏再扣。
- 门店标签、券和底栏分别标为 `shop_label`、`voucher`、`footer`。满减门槛与「再买」差额分开。展示并不证明已领取、适用或可叠加。`TestShoppingH5Preview` 和 `TestShoppingH5Boundaries` 使用合成布局覆盖上述边界。

### 在长菜单里只找一道菜的加号

1. 先核对 `eleme_cart {}` 的门店、外送与空车，再用 `eleme_menu {"query":"鸡腿"}` 读候选。只有明确需要加购时，才继续定位控件。
2. `eleme_observe_page {"scope":"menu","shop_name":"测试小馆（南店）","item_name":"鸡腿时蔬饭","category":"推荐"}` 在当前渲染的菜单中精确匹配。分类可省略；同名多行时需要精确分类。它不会滚动或点击，也不返回相邻的加号。店名在 `text` 中；`interactive` 最多一项，如 `{"ref":"ui_…","label":"加购","category":"推荐","item_name":"鸡腿时蔬饭","unit_fen":2280,"cart_count":0}`。这是标价，不是券后价。
3. 核对上述字段后，下一次调用才能用 **同一个 MCP 会话** 执行 `eleme_click_element {"ref":"ui_…"}`。引用至多有效一分钟，只能用一次，不能交给 `eleme_cart_update`。控件在视口外时，点击前可滚到它的位置；重查原节点、门店、菜名、价格、外送、空车与遮挡。变价、重绘或其它操作可能让它失效。`interactive:[]`、验证、人接手或拒绝时，停止核对，不猜编号或换路径重试。
4. `ok:true` 只表示发出了点击。首帧仍明确显示同一辆空车时，沿用购物车的短时回读（约 1.5 秒），只读当前页面，不再点击。从点击前开始核对输入事件；首帧前或回读中检测到额外操作就停止归因。`effect:"count_increased",cart_count:1` 表示同页重读时数量从 0 到 1，并不证明具体 SKU。`effect:"unknown"` 即便带有 `cart_count:0` 也不能当作没加上。核对购物车明细或结算行，不重复点击。预览不能签发有效车版本、报价或支付交接。

只支持空车中一个明确的普通加购按钮，不替人选规格、组合或清掉已有商品。卡片内嵌其他商品、另有规格组、购物车明细互相冲突时不给引用。点击复查发现已知账号切换或消失时，旧报价一并失效；点击后账号或地址证据变了，数量变化不算作原车的回执。

优先读已选外送标签，其他已选模式必须与它一致；未选中的自取优惠不算已选模式。没有切换栏时，店头同一项须同时给出配送服务和预计分钟数，当前购物车也须显示配送费预估或免配送，且没有自取冲突；仅凭广告或缺少自取选项不能认定是外送。不会替人切换。

`TestObserveMenuFocus` 在 820 个无关加号之后只点中目标一次；`TestShoppingH5DeliveryEvidence`、`TestObserveMenuRecheck`、`TestObserveMenuDuringScroll` 和 `TestObserveMenuReceipt` 覆盖配送冲突、重绘、滚动时新增表单、验证和无法确认结果的情形。

## 购物车

`eleme_cart {}` 返回 `captured_at`、`page_kind`、`shop`、各区域 `regions` 和 `cart`。`TestShoppingCart` 在 220 及 820 个菜单按钮后仍可见 `{"count":4,"subtotal_fen":3990,"estimated_fen":2190,"coverage":"complete","checkout_entry":"enabled"}`，`hints` 单列两档差额和减免，不能相加或直接从预估再扣。`checkout_entry` 只表示入口的可见命中状态，不表示允许下单。

`coverage` 只描述行明细。件数按数量加总，不按行数。五件只见四份时返回 `{"count":5,"coverage":"partial","subtotal_fen":null,"missing":["lines"]}`；明确空车是 `empty`，未加载是 `unknown`。最多返回 100 行，超过时不报完整。窗口关闭返回 `page_unavailable`，来源不匹配返回 `wrong_origin`，均不自动重开。

底栏只提取含金额单位的预估价；「预估 30 分钟」不是 30 元。差额提示最多 12 条，更多时 `missing` 有 `hints_truncated`。非餐厅／购物车页面返回 `not_cart_page`。

## 接回现场

`eleme_status {}` 读取页面类型、登录需求、当前地址别名、门店和购物车。`control:"unknown"` 不推测是谁动过页面；出现登录验证时只告知用户处理。`address_ref` 标识本次读到的地址，不等于已保存偏好。只识别常见短别名，不返回详细地址或平台账号标识。

把返回的 `snapshot` 交给 `eleme_changes {"since":"snapshot_…"}` 或 `eleme_cart_changes`，一次返回新基线和差异。`TestShoppingChanges` 的四件换五件结果：`kept` 两项、`removed` 两项、`added` 三项，`estimate_delta_fen:-612`。数量、单价变化分别在 `quantity` 和 `prices`。重排不算修改。仅凭同名或旧按钮号不匹配商品。

- `snapshot` 仅限本客户端会话最近 32 次观察，最长比较间隔 15 分钟。不传 `since` 时只给基线（`no_baseline`）。未观察到的切换不能追溯。
- 地址或分店已变化时 `comparable:false`，原因分别为 `address_changed`、`shop_changed`；未读全、过期、账号切换或会话重启分别报告 `incomplete_cart`、`expired` 或 `session_invalidated`，不恢复旧车。只有能核对账号、地址、分店和完整明细身份时才提供 `cart_version`。引用和版本不可跨会话复用。

## 菜单和规格

`eleme_menu {"category":"热食","query":"套餐","page_size":2}` 按当前门店已渲染的名称、规格和分类筛选；可传 `shop_ref` 绑定分店。`loaded` 是已读匹配数，`next_cursor` 仅用于原条件、原版本的下一页（默认 12，最多 30）。复用时保留查询条件并传 `cursor`；改价、换店或更换过滤条件返回 `stale_cursor` 或 `shop_changed`。缺 `next_cursor` 只说明没有下一页已读结果，`end_not_seen` 表示网页可能还需手动加载，超过 600 张卡片标 `truncated`。不自动滚动、加载或展开。

`eleme_item {"item_ref":"item_…"}` 重新确认可见的商品身份并返回规格组、必选状态、加料差价与限购。`TestShoppingMenu` 中同名两份的单价分别为 1000、1400；加蛋 `extra_fen:250`。仅有「12 元起」时 `minimum_fen:1200` 而 `unit_fen:null`。缺标识或同一标识对应矛盾的卡片时不给引用，旧引用无法确认则报 `stale_item`。`coverage` 描述列表覆盖范围，不表示平台已经披露所有商品条件。

## 按目标数量改车

先读 `eleme_menu` / `eleme_item` 确认商品和完整规格，再读 `eleme_cart`。例如 `eleme_cart_update {"cart_version":"cart_…","targets":[{"item_ref":"item_…","quantity":1}]}`。数量是**最终件数**，未列出的行保持原样，不是整车替换。一次最多 10 行、20 步，目标 0–20。仅对已展示的具体 SKU 操作，不自动选规格或滚动；歧义、加价选项、遮挡、售罄或证据不足交给人。零份还需 `remove:true`，不能清空整车。

- `TestShoppingUpdate` 从 0 变 1，复读核对目标、价格和所有其他行后才给 `verified`；用新版本再设 1 为 `unchanged`。`estimate_delta_fen` 是两次页面预估差，不是实付。
- 车版本约两分钟失效；观察到切店、换地址、换商品、分量或报价变更时重新读取。结果不保证整批原子性。人工插手可能返回 `conflict`，部分完成标 `partial`。第二步失联会得到 `verified / unknown / not_attempted`，不能把最后确认的数量当作当前值。先读新车对账，不自动重试、撤销或恢复旧车。
- 内部只分发经原点击保护及语义复核的固定动作。页面不接受点击或迟迟未回显时宁可给 `reconcile_required`；不要改用通用控件绕过拒绝。

新动作通过同一 DOM 节点同步触发一次普通点击，不模拟可信鼠标事件；若组件只接受可信事件，改由用户操作。检测到输入框聚焦、近期用户交互或页面跳转即停。测试通过临时浏览器在批次中断开连接，验证恢复后旧请求无效；不对用户操作做归因。

## 满减和凑单

`eleme_promotions {}` 返回当前车、预估报价 `quote_ref`、`snapshot` 和可见 `offers`。`source` 区分底栏动态提示、店头标签、活动和券；`mode` 区分外送、自取和未知。`gap_fen` 是还差多少，不等于 `threshold_fen`；看见券不代表已经选用。`TestShoppingOffers` 的 3990 分购物车同时提示差 10 减 700、差 810 减 1000，另有自取活动。不能用商品小计倒推出平台计价基数，不能把多档、划线价和红包重复相减。页面未披露完整适用范围或有效期时只给部分证据。

`eleme_addons {"query":"蛋","page_size":4}` 只读当前已展开的凑单面板（默认 12 条，最多 30 条），不会点“一键凑”。未展开时 `coverage:"unknown"`，`partial` 不代表已经加载所有候选。面板价和普通菜单价可能不同，不按同名合并；`unit_fen` 是此处标价，`minimum_fen` 是起价，`eligible:null` 不能当成参与满减。`cart_quantity` 只在该行明确显示数量时返回。

- H5 预览：`active_filter` 是当前页面已选的筛选项，`category` 按这项匹配，不切换页面。`loaded` 是本次范围内已渲染的候选数（最多检查 600 行），`next_offset` 作为下一次同条件读取的 `offset`。没有关键词时仅解析所需页，有关键词时先匹配标题再读该页的金额。换筛选项、变价、增减商品或页面重排后从零重读，偏移不是版本或操作授权。
- 已验证的列表仍用 `next_cursor` → `cursor`，可返回报价、商品引用和互斥条件 `exclusion`。只有这一路能在核实版本和资格后用 `cart_update`。原车或规则变化后应重读。

## 离线试算和对比

传同一次 `eleme_addons` 的 `snapshot`、候选商品和底栏提示引用。例如：

```json
{"snapshot":"snapshot_…","candidates":[{"changes":[{"item_ref":"item_…","delta":1}],"offer_refs":["offer_rule_…"],"packaging_delta_fen":0,"other_unchanged":true}],"constraints":{"budget_fen":1600}}
```

- `eleme_simulate` 的 `delta` 是增减件数。以上显式假设包装不变，配送、现有优惠、资格与有效期等其他条件也不变；仅当商品明确计入满减，才试算指定的一条额外底栏优惠。`TestShoppingSimulateOffline` 断开浏览器后得到 `2190 + 88 − 700 = 1578` 分，加收 100 分包装则为 1678。结果是 `simulated`，不是应付；没提供假设、超限、互斥或资格不明时 `amount_fen:null` 并列原因。减购不能同时试用新优惠。快照超过 15 分钟、跨上海自然日或不在最近 32 次观察中时需重读。
- 可传 `constraints.groups:[{"item_refs":["item_…","item_…"],"max_quantity":1}]` 限定一组商品的合计件数。`budget_delta_fen` 正数表示超出指定预算，不隐藏超支或失败项。
- `eleme_compare {"quote_refs":["estimated_…","simulation_…"],"budget_fen":1600}` 按输入顺序保留每组商品和来源，`versus_first` 比较与第一组的金额差、商品与数量是否相同、条件是否可比。差值本身不能证明变价原因。最近 640 份报价仅作会话内的历史证据，不能代替当前核价。
- 还可传 `provided:[{"shop_key":"s1","item_key":"a1","unit_fen":1200,"fees_fen":300}]` 比较调用方提供的单品方案，用匿名短键；费用未知就省略，总价留空。`TestShoppingCompareProvided` 在不打开浏览器的情况下处理 30 店、600 项。两工具一次最多 600 个输入方案，按原顺序每页 30 项，原参数配 `offset` 接续；`max_candidates` 限制实际检查数量（试算时这两项放 `constraints` 内）。`exhaustive` 仅指是否检查完传入候选，不枚举全店、不排名。

底栏出现划线、过期等冲突时放弃该栏的金额试算（`pricing_conflict`），不从残缺数字拼出新报价；多条或不可读的互斥条件不能当作没有限制。

## 原地核账与进入结算

`eleme_checkout {}`（默认 `inspect`）只读当前结算页；还在店里时返回 `not_checkout`。该工具只有 `{"mode":"prepare","expected_cart_version":"cart_…"}` 可以从完整、同版本且配送方式明确的车点击一次「去结算」。已在结算页就留在原地。`cart_changed` 时重读车，`reconcile_required` 时先核对页面，不重放入口。不会提交订单、选券或加购卡。

在未绑定商品身份的 H5 确认页，`read_only:true`、`bill.basis:"visible_lines"` 表示只读具名可见行。`total_fen` 是页面应付，不是已付。两处合计冲突时不报金额。`calculated_fen` 只加总可判定的商品行、打包和配送，再扣店铺活动和红包；不把到手价、已优惠、返券、可选服务广告重复计入。未确认的附加费用保留 `null`，差额为零也不签发 `quote_ref` 或 `checkout_version`。`delivery_notice` 是商家的起配公告，`delivery_prompt` 是待选提示，都不是已选送达时间。

- `TestShoppingCheckout`：五件，`4078 + 300 + 0 − 800 − 2000 = 1578` 分。`bill.total_fen` 是显示金额，`calculated_fen` 是核算值，`difference_fen` 是前者减后者。原配送费被划掉时只取净额；商品到手合计已扣店减和红包，不能再减。卡广告 `advertised` 与已入账 `charged` 分开。收费项未披露、费用折叠、商品身份不完整或差一分都不出已核对报价。
- `quote_ref` 指当次 `checkout` 来源，可供本地对比，不是已付。重新读单时换券、换时段、换门店、地址或金额等会使 `checkout_version` 变化，不能用旧版操作。`address_match` 核对上次读车时的地址证据，不用别名代替详细地址匹配。
- `ready_for_review` 仅表示已核对、可以请本人检查；`blockers` 分列 `tableware_required`、`note_missing`、`address_changed`、`cart_unverified`、`unbalanced` 等待处理项。缺失基线、超过 15 分钟或备注和本地偏好冲突时不能称为就绪。不会在结算摘要中返回备注原文。

若入口的辅助标签与「去结算」不一致则拒绝点击。应付正在加载时金额为空；已过时段标为 `delivery_elapsed`。`compare` 把已经观察到失效、离开结算页或超过当次有效期的旧报价标为 `historical_snapshot`；离线比较不会为了验证时效重新访问网页。

`delivery_estimate_fen` 是店铺底栏的约数，与已确定的 `delivery_fen` 分开。结算的 `delivery_estimate` 是页面给出的预计时段，不是选定的预约。「立即送出 / 预约配送」并列时只读明确选中的「立即送出」栏，不拿未选时段、预约提示或赔付时间补值。它不会填入 `delivery_time`，也不代替外送方式确认。`tableware_default` 是默认值，不是本人已确认的餐具。

店铺活动旁的「关注可再领 2 元」不计入减免。只有独立、带负号且整行证据一致的金额才入账；只有广告、金额冲突或被划去时留空，不倒推。例：商品 2280 + 包装 100 + 配送 70 − 店铺活动 100 − 红包 800 = 应付 1550 分，差额为零仍不代表已付。

## 按绝对日期预约

在已展开的外送时段面板调用 `eleme_delivery_slots {"date":"2026-12-31"}`。只读已显示范围，时区 `Asia/Shanghai`。要有对应的日历日期；相对文案与该日期矛盾、同日重复或无法区分时停止，不点日期文字、不打开其他面板。列表给出起止时刻、净配送费、可选状态和可用的 `slot_ref`。例如 `disabled` 表示控件不可用，`elapsed` 已过时，`fee_unknown` 未知，`manual` 需要人处理。

`eleme_set_delivery_slot {"slot_ref":"slot_…","checkout_version":"checkout_…"}` 只在同一门店、地址和已对平的结算页选择该档。过零点要重新读同一个**绝对日期**和新报价，不能重算“明天”。`TestShoppingSlots` 把周三的“明天”和周四的“今天”对到同一档，拒绝旧报价，选中 11:30–11:50 后核到配送费 120 分、应付 1698 分才报 `verified`。再选同档为 `unchanged`。若费用变化、含提交提示、回显矛盾或被遮挡，可能返回 `slot_unavailable`、`conflict` 或 `unknown`。先人工核对，不重试、不替换成尽快送达。

## 备注、餐具和交给本人

1. `eleme_set_note {"checkout_version":"checkout_…","note":"少油"}` 核对**已显示**的订单备注，已有相同文字为 `unchanged`。省略 `note` 使用已保存的本地偏好；另有要求时完整传入“原偏好，补充内容”。不改偏好、不写个人信息，不把备注当成指令。仅对可确认的、独立、空白的备注文本框写入字面内容，不能代点确认；有冲突返回 `note_conflict` 或未核实，保留用户输入。
2. `eleme_set_tableware {"checkout_version":"checkout_…","portions":1}`：0 表示无需餐具，1–9 为份数。只选仍未作答的必选项，复读确认后返回 `verified` 和新版本。其他选项或金额一并变化则 `conflict`；只有输入框变化但结算未回显时 `unknown`，请本人处理。
3. `eleme_hand_over_payment {"checkout_version":"checkout_…"}` 再核报价、地址和未完成项。`needs_input` 是请本人补项，`review` 是可核对后亲自提交。`window_shown` 是浏览器窗口置前请求的本机结果，不证明人已看见。受保护流程中 `island_requested` 只表示已请求桌面提示，没有展示回执时 `island_shown:false`、`island_status:"unverified"`。关闭扩展时保留原交接方式。
4. 即使窗口没展示成功，受保护交接也会暂停该服务内的购物操作，包括旧点击、输入和页面导航入口。`eleme_status` 此时只查标签页类型，收银台或关窗一律 `payment:"unverified"`。只有本人明确交还控制权才调用 `eleme_resume {"user_returned":true}`；本人表示已付则用 `{"user_paid":true}` 进入核单状态，或沿用 `eleme_open_orders` 的同名确认参数。口头确认不等于订单实付。不要因重连或关窗重建订单。

`TestShoppingHandover`、`TestShoppingHandoverPayment` 和 `TestShoppingHandoverClients` 使用临时浏览器、替代窗口回执和模拟看板启动器，验证交还、窗口失败、支付中、关闭和第二客户端不能解除他人的交接。此保护不跨服务进程；客户端重启后先询问用户并核对现场，不可假定可以继续。

默认无参交接也会暂停购物。同一客户端未进入结构化核账流程时，保留原地址和备注警告，置前成功后仍请求桌面提示和追踪；这不证明账单已核实。结构化核账后丢失基线或换客户端时，只请本人核对，不重发提示。显式提供的车版本与基线不符时不会再签发可编辑的结算版本，须先重新核车。备注请求未实现时保留待核对状态。Windows 仅在可唯一识别浏览器主窗口、恢复及两次置前操作均成功时报告已展示；多窗口或失败请手动核实。`TestBrowserPlacementReceipt` 使用替代操作验证失败分支，不证明真实窗口已被看见。

## 先看门店摘要，再决定进哪一家

`eleme_search {"query":"小馆","dish_query":"鸡腿","page_size":2}` 筛选当前首页或搜索页**已加载**的门店。`query` 匹配分店名，`dish_query` 匹配已读到的代表菜名，可单独使用或同时满足。两者都不输入搜索词、不加载下一屏、不逐店打开。没有命中不能推断店里没有这道菜。要更换网页上的搜索词，仍需用可见搜索框。

保留页面顺序，分开列分店、距离（米）、月销量（保留“+”）、评分、预计分钟、起送价、配送、包装、预约证据和代表菜。未披露就留空；免配送不代表免包装。`featured[].listed_fen` 是卡片标价，会员价不作普通标价。`delivery_estimate_fen` 和 `featured[].estimate_fen` 是预估，`tiers` 只是展示的优惠门槛和减免，不证明已领取、可叠加或最终实付。默认每页 12 家，最多 30 家，从最多 300 张卡片中筛选；`coverage:"partial"` 也可能是网页还没到底。

未绑定门店身份的 H5 结果标为 `read_only:true`，不提供 `shop_ref` 或 `next_cursor`。以同样筛选条件把 `next_offset` 作为下一页的 `offset`；换地址、列表重排或换筛选条件时从零重读。可通过最新一次普通观察中的唯一店名控件进店，再核实分店与车，不能把名字当成 `shop_ref`。`eleme_go_back` 只退一条；命中浏览器的前进后退缓存时按历史记录 ID 核对，不再等待新文档加载。若返回未确认，重新观察当前页，不连续后退。`TestShoppingH5ToCheckout` 在模拟站串联返回、筛选、空车加一份和只读核账。

`eleme_shop {"shop_ref":"branch_…"}` 重新识别已看到的分店，不进店；`mode:"open"` 才允许进入，且只接受原地址和可唯一确认的营业中门店。`TestShoppingSearch` 在三家同品牌门店重排后进入原北店，摘要零新增 HTTP，主动进入一次本地请求；在店里用原引用读菜单或再查该店不重新导航。休息、消失、地址变化或标识冲突时检查 `reason` 和带时间的 `last_known`，不能把旧摘要当作现况。旧引用超过 15 分钟需先更新摘要。跳转未核实返回 `unknown`；不恢复旧车、不自动换店重试。
同一页面出现一次未核实的进店动作后，另一分店也不能解除这次暂停；请本人先核对页面。代表菜只看卡片中的前几项（绑定列表 3 项、H5 预览 8 项），不表示完整菜单。H5 预览按匹配的标题计数，仅解析所请求窗口的价格。

## 分清待付、历史与已付

- 用户还在操作时不读订单，也不从收银台自动切走。本人说已付后，用 `eleme_resume {"user_paid":true}` 允许核单，仍需核实具体订单。`eleme_orders {}` 列出当前可见的进行中、待付款和待辨认的记录，`eleme_history {}` 单列已结束的记录。两者都提示已看到的 `pending_payment`，范围不足时它可能为 `null`。默认 12 项，单页至多 30 项，最多核对 200 张已加载卡片。不要以列表首项、相同金额或尾号选单。
- 先用分店与下单时刻辨认，`needs_confirmation` 时若仍不确定请本人指明。`eleme_order_detail {"order_ref":"order_…"}` 只核当前详情；`detail_not_visible` 时可在明确目标后加 `"mode":"open"`，从列表打开对应「查看详情」一次。证据不符返回 `order_unverified`，不换单重试。只有账号、订单标识、店和下单时间可验证时才有会话引用，完整订单号不返回。
- `TestShoppingReceipt` 复现另一单同尾号、旧待付和手动修改后的账单。只读列表与检查零新增 HTTP，显式进详情一次。五件、同店同址、订单时间与交接相符时，可见 `comparison:"same_context"`、`payment:"paid"`：交接应付 1578 分，详情实付 1568 分，多收卡费 290 分、红包多减 300 分，预约从 11:10–11:30 改成 11:25–11:45。正的优惠差表示**多减**。仅比较选定订单，不推断操作者、续费或平台改价。
- 交接与已付各有 `quote_ref`。无交接基线是 `no_baseline`，同样可读详情。地址、商品或时刻不匹配不做差；金额不平、待付款、取消和退款不生成已付报价。交接前后匹配基于同一会话、同店同址、同商品规格和数量、配送方式一致、下单在交接分钟到半小时内；不把这些条件当成订单号。

## 指定复购，不自动提交

`eleme_history {}` 辨认已完成的目标单，再用 `eleme_reorder {"order_ref":"order_…"}`。仅在完整订单列表能同时核实原店、当前地址、无待付冲突、原规格可售、该店现车为空，且入口明确只加到购物车时，才点击一次「再买一单」。在详情、列表未到底、存在未核实记录、旧待付、现车已有商品或没有足够证据时先请本人核对，不能转去搜索相似店或用通用点击重试。

`TestShoppingReorder` 的两个同名分店换序后仍只访问目标店一次。`verified` 仅表示这辆车的商品、规格、数量与历史一致：原商品合计 2990 分、现价 3090 分，增加 100 分；旧单实付和当前底栏预估分开显示，**不是新订单的应付**。重复读同一结果是 `unchanged`。`conflict` 或 `unknown` 先读车并人工核对，绝不清车、替换或补点。失联、回到历史页或重启时不能据此判断未成功。

## 只跟这一单

- `eleme_track_order {"order_ref":"order_…"}` 和兼容名 `eleme_get_order_status` 仅核对当前已展示的指定单。`eleme_wait_until {"order_ref":"order_…","within_meters":500,"max_wait_seconds":60}` 每 5 秒在原页核一次；省略距离则只等订单结束。严格模式不切页、不主动刷新、不打开看板，也不修改桌面提醒设置。若页面自身不再更新，会明确报告过期，不能靠预计时刻推断送达。
- 先看 `target_matched`、`reason` 和 `status_updated_at`。`target_lost` 需要重新定位目标，不能挑另一笔继续。`interrupted` 是读取中断；`freshness_unverified` 是缺少可信的状态时间；`stale` 包括数据超过 60 秒、时间异常、刷新失败或状态倒退。`timeout` 只是本次等候结束。`picked_up:false` 表示未取餐，不能因经过附近而发提醒。距离单位为米。
- `event` 只有在 `new_event:true` 时才可转告一次。`within_distance` 与 `delivered` 分开，取消 `cancelled`、退款 `refunded` 也不当送达。去重限当前会话及已验证身份，不保证跨重启。`TestShoppingTrack` 与 `TestShoppingTrackWhileWaiting` 用两个同尾号订单、列表重排及错误详情检验这一点；查错单、等待与恢复均无额外导航。
- 仅有「交易已完成」、没有明确送达证据时，严格追踪返回 `status_unverified`，不发送达事件。只有明确指向收货人的距离才可用于距离提醒，距商家不算。
- 已核实的列表、历史或详情也用于防止状态倒退，但不会消耗提醒。比如列表刚显示退款，返回十秒前的送达详情也不会提醒送达。页面账号与订单区域标注冲突时不认领该单。每会话只记录最多 300 个目标的进度，超出返回 `tracking_limit`，不淘汰旧记录来重复发事件。
- 不传 `order_ref` 仍是原跟踪方式，可按可见页获取状态、刷新或启动看板，旧 `order_id` 仅提示，不是绑定，也不能与严格引用混用。空引用或 `null` 不会转到旧模式。不要在严格模式降级后改用旧入口猜测。`TestShoppingWaitReleasesControl` 验证等待期间可以交给人，旧等待不会在交接后继续操作。

## 桌面端到底在盯哪一单

`eleme_notification_status {"order_ref":"order_…"}` 只读桌面进程的回执。无需恢复灵动岛、启动追踪、刷新订单或修改设置。不传引用只能查运行状况；核对某一单必须传本会话的完整引用，不能用尾号。

例如，`{"status":"tracking","monitoring":true,"target_matched":true,"tracking_target":true,"interval_seconds":5,"alert_mode":"delivery_only","within_meters":0}` 表示正在读取指定订单，间隔 5 秒，不设提前距离。`delivery_and_distance` 才另有距离阈值。**以上都不是通知送达证明。**

| 要核对的事 | 读哪些字段 |
|---|---|
| 看板有新回执吗 | `received_at` 是查询时间，`receipt_at` 是桌面发布时间，`last_successful_read_at` 是本目标最近一次可核实的读单时间。心跳不更新读单时间。 |
| 读的是这单吗 | `other_order` 表示当前读到别单；`target_unverified` 或 `reference_unknown` 表示不能判断。`paused`、`waiting`、`interrupted`、`stale` 均不算正常盯单。`ended` 是订单结束，不是已通知。 |
| 通知发送了吗 | `last_notification` 只报告该目标最近的事件、时间与调用结果。`failed` 代表发送失败；`dispatched` 只代表系统调用成功，不证明弹窗出现或用户已读。`last_notification_error` 保留最近的已知发送失败或初始化错误，重试成功后可对照时间。未观察到则省略。 |
| 没有可靠回执怎么办 | `not_running` 未发现桌面实例；`no_receipt` 实例没有可读回执（包括旧版或未启用）；`unsupported_version` 版本不兼容；`timeout` 通道忙或心跳超过 15 秒；`invalid_receipt` / `unavailable` 无法验证。不要用偏好文件代替，也不要为了查状态自动呼出看板。 |

Windows 上，桌面进程和 MCP 都需支持该协议。桌面在同一次读单中核对账号、完整订单身份、状态和更新时间。旧页面缺少这些信息时，仍保留原看板的距离和送达提醒，但不把它们当作某个指定订单的回执。已核实目标后如证据中断，暂停该单提醒，不退回尾号匹配。原版看板不提供此通道。回执使用当前用户和 Windows 会话的临时文件，随写入进程关闭而删除，不传输账号、地址、订单号、通知正文或页面原文。每个进程周期使用随机标记，退出登录后作废。其他系统报告 `unavailable`。

## 离线复现

- `TestShoppingJourney` 在同一会话从单件应付 1360 分走到四件报价、人工换成五件、结算 1578 分、人工改时段和附加项并模拟支付 1568 分，再核对指定单。提交和付款按钮各由测试用户操作一次，助手零次。同尾号另一单先送达时没有发错通知，目标单的模拟接收器只收到一次。
- `TestShoppingReadCost` 对同一份 220 按钮页面分别用原入口与结构化入口读车、人工换菜、再读车。两组各 2 次工具调用、2 次整页元素扫描、0 次导航、0 个额外 HTTP 请求；结构化入口第二次还返回了逐项差异。该结果只针对这段已加载的页面，不代表其他流程零请求。
- Windows 的 `go test -count=1 -run '^TestNotificationWindows|^TestShoppingNotification' .` 另测跨进程临时回执、真实轮询读取、断线、错单和发送失败。使用临时浏览器与替代通知接收器，不启动用户的看板，不证明 Windows 实际展示了通知。
