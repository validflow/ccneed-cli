# 采集方案与确认

先检查安装版本的 `ccneed kb platforms --help`、`ccneed kb plan --help`、`ccneed kb start --help`。命令不存在或服务接口未部署时明确说明，不绕过成 HTTP 写请求。平台查询还需要 Club 允许 CLI 访问现有平台接口；认证失败时按登录说明处理，不读取网站 Cookie。采集不会因为用户查看平台、方案、余额或已有数据而开始。

## 直接获取数据

1. 先运行 `ccneed kb platforms`，读取服务端返回的 `platforms` ID 列表及 `collection_capabilities` 中每个平台支持的内容形式、采集范围和排序。创建和补采集方案均以当前环境为准，不维护静态名单、不从知识库历史推断。查询失败、列表为空或未返回规则时说明实际情况，不猜规则继续。一次采集只有一组全局设置；不支持当前设置的平台不能加入。用户需要互不兼容的平台时说明原因，分别准备和确认多次采集。宿主根据完整研究需求与可用平台生成结构化方案；不调用网页的“优化意图/解析意图”。用户未指定数量时，所有平台合计默认 **300 条**；明确的总量或分平台数量优先。
2. 把方案写入普通 JSON 文件，用 `ccneed kb plan --plan-file ./plan.json --output ./prepared.json` 交平台校验、分配每词数量、计算积分并比较余额。这一步不创建知识库、不扣款、不采集。
3. 插件通过 PostToolUse 或宿主原生工具事件把最终方案送入上下文；Kimi 由 Agent 读取 CLI 完整输出和 `--output` 文件。每次请用户确认时，用自然语言按下方要求完整展示，不能因前文展示过而省略关键词，也不原样粘贴内部说明。保存完整返回 JSON，不能只存 token 或自行改展示字段；不用 shell 重定向隐藏 stdout。`invalid_plan` 的字段错误应修复后重新提交。
4. 等待用户在对话中确认或提出修改。用户可修改需求、平台、实体词、其他关键词或配额；两类关键词都可增删或替换，但每个平台至少保留一个有效实体词。修改后重新调用 `kb plan`，完整展示新结果再确认。`insufficient_credits`、无 token、过期或校验失败都不能执行。
5. 对话确认后，使用同一 prepared 文件执行 `ccneed kb start --plan-file ./prepared.json --request-id REQUEST_UUID`。执行前只短提示，不重复整份方案。接收未知时保留同一 request ID，先查状态，不换 ID 重发。Kimi 的 `--output` 使用新的绝对文件路径。
6. 按返回的真实 KB ID 查询状态；CLI 提交后由平台执行统一采集、打标流程，不另起打标任务。服务确认本次流程完成后，通常自动执行 `kb export --kb-id KB_ID --format csv` 并交付本地文件链接，无需再问是否导出。用户指定 JSON、两种格式或目录时按其要求；明确只需要云端分析时不额外导出。采集中、打标中继续有界查询同一 KB；失败或等待确认时说明实际状态，不以已接收、已有部分数据或云端回合结束代替任务完成。只需数据的用户不必创建云端分析会话或报告任务。

示例输入结构（使用用户的真实研究需求与词；示例平台仅在本次查询返回对应 ID 时可用，不照抄样例）：

```json
{
  "research_requirement": "研究某品牌产品的用户体验与购买顾虑",
  "kb_name": "某品牌用户反馈",
  "content_scope": "both",
  "collection_media": "image_text",
  "collection_sort": "hotest",
  "platforms": [
    {
      "platform": "xhs",
      "quota": 150,
      "keywords": [
        {"keyword": "某品牌产品", "tier": 1, "keyword_type": "entity"},
        {"keyword": "某品牌产品 使用体验", "tier": 1, "keyword_type": "preferred"},
        {"keyword": "某品牌产品 购买顾虑", "tier": 2, "keyword_type": "generated"}
      ]
    },
    {
      "platform": "lemon8",
      "quota": 150,
      "keywords": [
        {"keyword": "某品牌产品", "tier": 1, "keyword_type": "entity"},
        {"keyword": "某品牌产品 评价", "tier": 2, "keyword_type": "generated"}
      ]
    }
  ]
}
```

补采集使用真实 `kb_id`，保留完整研究需求。平台负责验证所有权；不能因同名知识库猜 ID。

## Agent 生成的内部方案

T1/T2/T3 是宿主与平台的内部字段，不向用户解释术语或逐词数量。T1 包含实体词，以及与需求有关的用户偏好词。实体组必须非空，具体词可以修改。沿用平台分配：T1 占 80%，有实体和偏好词时内部为 30%/70%；剩余 20% 按 T2/T3 每词 3:2 分配，缺组时由现有组承接。平台完成最小配额、取整和总量校验，以返回方案为准。

实体词和其他关键词均可增删、替换，但每个平台的实体组不能删空；修改后由平台重新分配配额。新增实体词归实体组，新增的其他关键词归 T2，之后重新校验、报价、完整展示。不能为了修复 schema 或余额错误而静默丢掉研究对象、扩大预算或直接启动。

## 用户看到的方案

由 Agent 用自然语言说明研究需求、全局采集范围、内容形式和排序，再按平台完整列出**实体词、其他关键词、整个平台多少条**；可用表格或列表，不要求固定话术或照抄 hook 的 Markdown。说明服务端返回的实际排序或降级提示，不把可选项说成严格排序保证。其他关键词包括 T1 偏好词与 T2/T3；不展示 tier、ratio、逐词 quota、token 或其他内部字段。再说明总条数、预计积分、当前余额及平台做过的缩量/修改说明。每次向用户发起方案确认，都应完整展示这些信息，不能只引用前文或省略关键词；正式执行前不再重复整份方案。

平台配额展示为“采集目标”，并说明平台按整页返回数据，实际采集条数可能超过目标；保留完整末页，不把目标描述成严格上限。

这是最终执行方案，两类关键词和配额仍可调整。修改后重新校验并确认。

## 云端 Agent 对话中的采集

`tasks get/watch` 返回采集类 `waiting_user` 时，Agent 完整读取 `pending_action.suggested`，展示需求、平台、配额与积分并等待用户确认；Kimi 用绝对 `--output` 快照保留全文。按当前 `resume_schema` 提交用户的批准、拒绝或修改意见；方案修改后重新校验、展示并确认。批准后云端会进入 `waiting_external` 执行后台采集与入库，并在完成后自动绑定到当前会话继续同一回合的分析或报告；沿用同一回合有界观察 `tasks watch` / `tasks get` 直至 `completed` 交付结果，不重开新回合。仅当用户额外要求导出 CSV/JSON 原始数据时，在采集绑定完成后通过 `ccneed threads resources --thread-id THREAD_UUID` 读取已绑定的真实 KB ID 再执行 `kb export`；缺少 KB ID 时说明情况，不按名称猜测。

其他 AskUser 澄清与云端选库（`kb_selection`）仍按[会话与任务](tasks.md)处理，不把所有 HITL 都改成采集授权。
