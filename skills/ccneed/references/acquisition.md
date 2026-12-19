# 采集方案与确认

先检查安装版本的 `ccneed kb platforms --help`、`ccneed kb plan --help`、`ccneed kb start --help`。命令不存在或服务接口未部署时明确说明，不绕过成 HTTP 写请求。平台查询还需要 Club 允许 CLI 访问现有平台接口；认证失败时按登录说明处理，不读取网站 Cookie。采集不会因为用户查看平台、方案、余额或已有数据而开始。

## 直接获取数据

1. 先运行 `ccneed kb platforms`，读取服务端返回的 `platforms` ID 列表、`collection_capabilities` 中每个平台的域标记（`domain: "social" | "commerce"`）、最低目标 `min_quota`、内容偏好、采集范围和排序，以及按需返回的 `platform_profiles` 平台画像（定位、优势/弱势品类、语种、搜索硬约束与选词策略）。创建和补采集方案均以当前环境为准，不维护静态名单、不从知识库历史推断。查询失败、列表为空或未返回规则时说明实际情况，不猜规则继续。**支持社媒平台与电商平台同一次混采**，系统会在后台按平台能力自动静默降级（如 Temu 暂不支持商品评价会自动降级为仅采商品），不因跨平台差异阻塞建库。准备方案前应结合用户研究意图明确告知「社媒」与「电商」的可选平台，让用户确认采社媒、采电商还是混采。宿主根据完整研究需求与服务端返回的平台画像生成结构化方案；不调用网页的“优化意图/解析意图”。用户未指定数量时，所有平台合计默认 **200 条**；若各平台最低目标之和更高，则以该合计值为建议。用户明确指定的数量无法满足时，先和用户确认修改。
2. 把方案写入普通 JSON 文件，用 `ccneed kb plan --plan-file ./plan.json --output ./prepared.json` 交平台校验、计算积分并比较余额。这一步不创建知识库、不扣款、不采集。
3. 插件通过 PostToolUse 或宿主原生工具事件把最终方案送入上下文；Kimi 由 Agent 读取 CLI 完整输出和 `--output` 文件。每次请用户确认时，用自然语言按下方要求完整展示，不能因前文展示过而省略关键词，也不原样粘贴内部说明。保存完整返回 JSON，不能只存 token 或自行改展示字段；不用 shell 重定向隐藏 stdout。`invalid_plan` 的字段错误应修复后重新提交。
4. 等待用户在对话中确认或提出修改。用户可修改需求、平台、各平台关键词或配额；所有关键词均为平级，可任意增删或替换，每个平台至少保留一个有效关键词。修改后重新调用 `kb plan`，完整展示新结果再确认。`insufficient_credits`、无 token、过期或校验失败都不能执行。
5. 对话确认后，使用同一 prepared 文件执行 `ccneed kb start --plan-file ./prepared.json`（省略 `--request-id` 时 CLI 自动生成幂等 UUID 并在结果中返回 `client_request_id`）。执行前只短提示，不重复整份方案。接收未知时显式复用同一个 `--request-id` 先查状态，不换 ID 重发。Kimi 的 `--output` 使用新的绝对文件路径。
6. 按返回的真实 ID 使用 `ccneed kb watch --kb-id KB_ID --timeout 10m` 有界观察就绪/失败状态，并用 `ccneed kb status --kb-id KB_ID --task-run-id RUN_ID` 查询本次任务和结算；CLI 提交后由平台执行统一采集、打标流程，不另起打标任务。服务确认本次流程完成后，通常自动执行 `kb export --kb-id KB_ID --format csv` 并交付本地文件链接，无需再问是否导出。用户指定 JSON、两种格式或目录时按其要求；明确只需要云端分析时不额外导出。采集中、打标中继续有界观察同一 KB；失败或等待确认时说明实际状态，不以已接收、已有部分数据或云端回合结束代替任务完成。只需数据的用户不必创建云端分析会话或报告任务。

示例输入结构（支持社媒与电商混采；使用用户的真实研究需求与词；示例平台仅在本次查询返回对应 ID 时可用，不照抄样例）：

```json
{
  "research_requirement": "研究某品牌咖啡机的社媒口碑与电商真实商品评价",
  "kb_name": "某品牌咖啡机社媒与电商反馈",
  "content_scope": "all",
  "collection_media": "image_text",
  "collection_sort": "hotest",
  "commerce_settings": {
    "content_scope": "all"
  },
  "platforms": [
    {
      "platform": "reddit",
      "quota": 100,
      "keywords": [
        {"keyword": "brand espresso machine review"},
        {"keyword": "brand coffee maker issues"}
      ]
    },
    {
      "platform": "amazon",
      "quota": 100,
      "keywords": [
        {"keyword": "brand espresso machine"},
        {"keyword": "semi automatic espresso maker"}
      ]
    }
  ]
}
```

> 混采比例说明：社媒 `content_scope="all"`（帖子 + 评论）与电商 `commerce_settings.content_scope="all"`（商品 + 评价）统一采用 `10:90`（1:9）混采；电商同时支持 `product`（仅商品）、`review`（仅评价）。`kb plan` 的 `platforms[].keywords` 支持直接写字符串数组（如 `["Oura Ring", "RingConn"]`）；电商关键词优先使用简短商品搜索词（`核心品类词` / `品牌+品类` / `卖点+品类`），不要使用社媒问句。启动采集后可使用 `ccneed kb watch --kb-id <id> --timeout 10m` 等待就绪。

补采集使用真实 `kb_id`，保留完整研究需求。平台负责验证所有权；不能因同名知识库猜 ID。

## Agent 生成的平级关键词方案

所有平台的关键词均为**平级结构**（无 T1/T2/T3 分层，也不区分实体词与其他关键词）。依据 `ccneed kb platforms` 返回的 `platform_profiles`，严格遵守各平台的语种、词长和搜索硬约束（如不使用引号/`AND`/`OR`/减号等搜索操作符），为每个选中平台编写 1–5 个平级搜索词。按相关性排序，完整保留关键词，以平台校验的目标量为准。

各平台关键词均可任意增删或替换，每个平台至少保留 1 个非空白关键词；修改后重新调用 `kb plan` 校验、报价、完整展示。不能为了修复 schema 或余额错误而静默丢掉研究对象、扩大预算或直接启动。

## 用户看到的方案

由 Agent 用自然语言说明研究需求、全局采集范围、内容形式和排序，再按平台完整列出**各平台关键词与整个平台多少条**；可用表格或列表，不要求固定话术或照抄 hook 的 Markdown。说明服务端返回的实际排序或降级提示，不把可选项说成严格排序保证。不展示逐词 quota、ratio、token 或其他内部字段。再说明总条数、预计积分、当前余额及平台做过的缩量/修改说明。每次向用户发起方案确认，都应完整展示这些信息，不能只引用前文或省略关键词；正式执行前不再重复整份方案。

帖子和评论共用平台采集目标，实际采集条数可能超过目标。预计积分用于预扣，按实际采集量结算，可能退款或补扣，余额可能为负数。余额不足时保留自动缩量，用户指定的数量被调整时说明调整前后的数字并重新确认。余额仍不足时不得批准。用户提出硬预算时停止自动执行，只说明“会尽量控制采集量，但无法保证严格的积分上限”，等待用户明确接受。此规则同样适用于云端采集确认。

## 查询本次结算

使用 `kb status` 的 `task_run`，按 `target_count` 展示目标，按 `actual_count` 及帖子、评论实际数量展示进度。知识库累计条数和去重后可用条数都不能用来推算费用。

- `settlement.status=settled` 时展示计费数量 `actual_total`、预扣 `deducted_credits`、退款 `refund_amount`、补扣 `supplement_amount` 和最终费用 `final_payment`。退款和补扣是对预扣的调整，不能再加到最终费用上。
- `pending` 时只说明已预扣和待结算。`unavailable` 时说明暂无可用账单。均不能当作免费，也不能重开任务。
- 报价变化或方案失效须重新准备并确认。请求编号与方案冲突时核对原任务，接收结果未知时保留原请求编号。

## 云端 Agent 对话中的采集

`tasks get/watch` 返回采集类 `waiting_user` 时，Agent 完整读取 `pending_action.suggested`，展示需求、平台、配额与积分并等待用户确认；Kimi 用绝对 `--output` 快照保留全文。按当前 `resume_schema` 提交用户的批准、拒绝或修改意见；方案修改后重新校验、展示并确认。批准后云端会进入 `waiting_external` 执行后台采集与入库，并在完成后自动绑定到当前会话继续同一回合的分析或报告；沿用同一回合有界观察 `tasks watch` / `tasks get` 直至 `completed` 交付结果，不重开新回合。仅当用户额外要求导出 CSV/JSON 原始数据时，在采集绑定完成后通过 `ccneed threads resources --thread-id THREAD_UUID` 读取已绑定的真实 KB ID 再执行 `kb export`；缺少 KB ID 时说明情况，不按名称猜测。

其他 AskUser 澄清与云端选库（`kb_selection`）仍按[会话与任务](tasks.md)处理，不把所有 HITL 都改成采集授权。
