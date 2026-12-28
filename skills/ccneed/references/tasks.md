# 会话、回合与用户确认

以下命令已随 CLI 发行并有本地契约测试；具体云端能力仍取决于正式服务接口是否上线。示例中的 `THREAD_UUID`、`TURN_UUID`、`REQUEST_UUID`、`ACTION_ID` 必须替换成当前环境真实返回的标识，不能照抄或从会话标题推导。

## 开启或选择会话

```bash
ccneed threads list --view active --limit 50
ccneed run "分析已选资料并生成报告" --kb-id KB_ID
```

`--view` 为 `active` 或 `archived`，`--limit` 范围 1–200，仅显示近期窗口。标题用来帮助用户选择，后续调用以真实 `thread_id` 为准；同名会话有歧义时问用户。

开启新会话时把第一句话和用户指定的已有 `--kb-id`、`--file-id` 一起交给 `run`；也可以只绑定知识库、只绑定已上传文件，或都不绑定。`--title` 可选，未指定时服务端取首句作为标题。已导出的 CSV 无需重新上传才能使用原知识库。接收状态未知时先查列表/网站，不能盲目再开启。

新研究且用户未指定旧会话时新建；同一宿主对话中，明显延续刚才云端研究的提问、调整和新报告请求，自动使用已返回的真实 `thread_id` 继续，不因每次追问新建会话或重问分析方式。用户仅要求查看或导出已有报告时使用已有产物，不提交新回合。用户明确要求新会话或本地分析时尊重最新选择；无法判断是否延续时，询问用户。跨宿主对话恢复时查询已有会话，不仅凭标题相似或“最近一个”猜测；多项可能时让用户选择。

## 在已有会话提交一轮

```bash
ccneed run "分析已绑定资料并生成报告" --thread-id THREAD_UUID
```

输入是用户此次明确委托的内容。首次 `run` 和后续 `run --thread-id` 都返回 `status: accepted`、`cloud_status`、`thread_id`、`turn_id`、`client_request_id`、`conversation_turn_idx`、`existing`，即云端已接收，不是分析完成。保存公开标识以继续观察同一回合；后续消息可在同一会话提交新回合，HITL 回答则用 `tasks reply` 而不是新建回合。已有会话的 `run --thread-id` 不接受 `--kb-id` / `--file-id`；需要新增资料时先按[资源与产出](resources.md)查询和追加，不能把文件或知识库参数直接附在续聊命令上。

用户追问时若上一轮仍在运行或状态不明，先查询该轮并说明状态，不把待确认的回答或不确定的提交误当成新一轮。若为 `waiting_user`，按真实 `pending_action`、用户回答和 schema 使用 `tasks reply`；不能替用户选择。新一轮明确完成后仍继续原会话，除非用户要求更换。

CLI 在单次提交前保存按 origin/thread 隔离的不可变 request ID 与输入摘要，不保存输入正文或凭证。

若 `error.code: acceptance_unknown`，接收情况不明，读取 `recovery.thread_id`、`recovery.client_request_id`。确需恢复提交时只能显式沿用原 ID 和**完全相同的输入**：

```bash
ccneed run "原始完整输入" --thread-id THREAD_UUID --request-id REQUEST_UUID
```

不能更换 ID 自动重发；同一 ID 不同输入会 `request_id_conflict`。拿到回合 ID 后查询该回合；无法确认原输入或身份时向用户说明，不猜测恢复。

## 历史与终端退出后的恢复

```bash
ccneed tasks list --thread-id THREAD_UUID
ccneed tasks list --thread-id THREAD_UUID --request-id REQUEST_UUID
ccneed requests list --thread-id THREAD_UUID
```

`tasks list` 是只读历史页，返回原始回合标识、顺序、提交标识和 `cloud_status`；默认 20，`--limit` 范围 1–100。下一页原样传 `next_before_turn_index` 为 `--before-turn-index`。用目标 `turn_id` 再 `get` 获取该轮回答，不能把最近一页说成完整历史。

确认响应丢失时先用 `--request-id` 找原回合，不重提任务。终端未能输出标识时，`requests list` 找本地原 ID，只返回当前 origin/thread 的非秘密引用；`cloud_acceptance: unknown` 不是服务已接收。无法读出恢复记录时说明错误，不造新 ID 规避。查询无匹配也不代表原请求永远不会被云端接收，仍遵守原 ID/原输入的恢复约束。

## 查询与有界观察

```bash
ccneed tasks get --thread-id THREAD_UUID --turn-id TURN_UUID
ccneed tasks watch --thread-id THREAD_UUID --turn-id TURN_UUID --timeout 60s
ccneed tasks watch --thread-id THREAD_UUID --turn-id TURN_UUID --after-action-id ACTION_ID --timeout 60s
```

两者返回目标回合的 `status`、`cloud_status`、公开 `answer`、`answer_truncated`、`pending_action`（含可选 `tool_name`）、`artifacts`、`artifacts_has_more`、`progress`、可选 `todos`（阶段级规划列表）和 `web_url`，并保留会话/回合标识。`watch` 额外返回 `stop_reason`。`web_url` 是当前登录环境中这个会话的网页入口；用户想仔细查看完整分析过程时，优先建议打开这个链接。

`--after-action-id ACTION_ID` 用于连续多轮 HITL 场景：提交 `tasks reply` 后若云端尚未完成状态切换，轮询到仍是 `status: "waiting_user"` 且 `pending_action.action_id == ACTION_ID` 的旧快照时会继续等待，直到切换为下一动作、外部等待或终态（或到达 `--timeout`）。

`progress.events` 只含本轮的安全里程碑（`seq`、时间、阶段含 `knowledge_base` / `data_collection` / `analysis` / `report` / `research` / `planning` / `work`、状态含 `started` / `completed` / `failed` / `waiting_user` / `waiting_external`、固定摘要），不含原始工具输入输出、知识库正文或思维链。`get` 默认返回最近 20 条，按 `seq` 升序展示；如需从首条顺序读取，用 `--after-seq 0`；需要更多历史时，用返回的 `next_before_seq` 继续向前翻页；只要新增进度时，记住最新的 `next_after_seq`，稍后再查询。两个游标不能同时使用，`--limit` 范围 1–100：

```bash
ccneed tasks get --thread-id THREAD_UUID --turn-id TURN_UUID --limit 20
ccneed tasks get --thread-id THREAD_UUID --turn-id TURN_UUID --after-seq 0
ccneed tasks get --thread-id THREAD_UUID --turn-id TURN_UUID --before-seq 120
ccneed tasks get --thread-id THREAD_UUID --turn-id TURN_UUID --after-seq 140
```

没有新增事件时，`progress.events` 可以为空；仍以同一响应的 `status`、`pending_action` 和产出判断任务当前状态，不把空事件误认为完成。`after-seq` 返回空页时保留原游标，下次继续查；多轮会话先用 `tasks list --thread-id` 选定 `turn_id`，不要跨轮复用游标。`watch` 返回截止时最近的一页进度，不是持续向宿主 Agent 推送的事件流。

- `waiting_user`：立即把待确认项交给用户，不继续等待。
- `waiting_external`（`cloud_status: waiting`）：表示云端正在等待外部任务（例如已确认的社媒/电商数据采集与入库）。完成后云端会自动绑定知识库并继续同一回合分析，不是失败也不是卡死；不要重开新回合（此时提交新回合可能返回 `409 external_wait_active`），继续有界 `tasks watch` / `tasks get` 观察即可。
- `completed`：交付这一轮的公开回答与关联产出；`answer_truncated` 为真时不能声称回答完整。
- `failed`、`cancelled`、`interrupted`：说明实际状态，不声称已完成，也不自动重新提交。
- `stop_reason: timeout`：只停止本地观察，不取消云端任务；稍后仍查同一回合。首次查询未得到快照时状态可能是 `unknown`，不能猜成正在运行或完成。

`watch` 默认 60 秒，期限范围 1 秒至 10 分钟；不是后台 daemon，也不是用户确认轮询。退出码 0 不表示云端任务成功，必须检查返回状态。此接口不展示隐藏推理、原始工具循环或整段对话全文。

## 通用 HITL 回答（全部 6 类工具）

`pending_action` 包含 `action_id`、`action_type`、可选 `tool_name`、`resume_schema`，以及可选 `reason`、`suggested`。向用户说明问题/选项、影响和所需参数，按实际 schema 收集选择；建议值不等于用户同意。不要假设每种 action 都只有一个 `approved` 字段。

| 云端 HITL 工具 | `action_type` / 识别方式 | 宿主展示与准备 | 典型 `answer.json` 载荷 |
| --- | --- | --- | --- |
| `AskUser` | `ask_user` | 原样展示 `reason` 与 `suggested.options`，不替用户挑选 | `{"reply":"<用户完整回答>"}` 或 `{"answers":[...]}` |
| `ResearchScopeAskUser` | `ask_user` | 原样展示研究范围问题与候选项，完整保留用户补充说明 | `{"answers":[...],"reply":"<补充说明>"}` 或 `{"reply":"..."}` |
| `SelectKBs` | `kb_selection` | 读取 `suggested.resource_refs`（名称、平台、条数、`is_suggested`）；缺名称时先只读 `kb list` / `files list` | 批准 `{"decision":"approved","modified_input":{"kb_ids":[...],"library_file_ids":[...]}}`；拒绝 `{"decision":"rejected"}` |
| `RequestFileUpload` | `action_type: "tool_approval"` 且 `tool_name: "RequestFileUpload"`（兼容 `file_upload` 或 schema 要求 `modified_input.library_file_ids`） | 说明缺失材料及原因；用户提供文件后用 `ccneed files upload <path>` 上传或 `ccneed files list` 查看已有文件，获取真实 `library_file_id` | 批准 `{"decision":"approved","modified_input":{"library_file_ids":["<FILE_UUID>"]}}`；拒绝 `{"decision":"rejected"}` |
| `CreateKB` | `tool_approval` | 按[采集说明](acquisition.md)完整展示研究需求、平台、关键词、配额、预扣积分与余额 | 批准 `{"decision":"approved"}`（按需附 `modified_input`）；拒绝 `{"decision":"rejected"}` |
| `AddDataToKB` | `tool_approval` | 同 `CreateKB`，明确说明补充采集的目标知识库、新增配额与预扣积分 | 批准 `{"decision":"approved"}`（按需附 `modified_input`）；拒绝 `{"decision":"rejected"}` |

### 自由文本反馈（`user_feedback` / `user_rejected`）

当用户不直接点选批准/拒绝，而是给出自由文本修改意见、补充说明或明确拒绝原因时，上述 HITL 均支持结构化反馈载荷（仍以当前 `resume_schema` 与服务端行为为准）：

- 自由文本反馈 / 调整需求：`{"response_kind":"user_feedback","reply":"<用户原话>"}`（仅在 `RequestFileUpload` 中若用户同时上传了文件，可附带 `"modified_input":{"library_file_ids":["<FILE_UUID>"]}`）。
- 带原因拒绝 / 取消：`{"response_kind":"user_rejected","reply":"<拒绝说明>"}`（或按 schema 使用 `{"decision":"rejected"}`）。

例如 `AskUser` 返回 `reason: 用户想研究的“苹果”具体指哪一个？` 和 `suggested.options: [苹果公司, 水果苹果]` 时，先把这两个选项发给用户，结束当前回复并等待。用户说“苹果公司，我想研究 iPhone 18”后，若 `resume_schema` 要求 `reply` 字符串，就把这段完整原话放入 `{"reply":"苹果公司，我想研究 iPhone 18"}`；不要只取选项、替用户挑选，或把 HITL 回答另发成 `ccneed run`。

当 `pending_action` 为 `SelectKBs`（`kb_selection`）时：
- 直接读取 `pending_action.suggested.resource_refs` 中服务端返回的实时名称（`name` / `display_name`）、平台、已发布条数、可用状态与推荐标记（`is_suggested`）；仅当连接旧版服务端导致条目缺少名称时，才先调用只读 `ccneed kb list` 和 `ccneed files list` 补齐名称后再展示。
- 清楚列出云端预勾选的推荐项及其他可用资料，同时说明用户既可确认或调整选择，也可拒绝已有资料以改由云端发起新建采集，或直接回复文字意见。
- 等待用户明确决定后，严格按当前 `resume_schema` 提交 `tasks reply`；不得替用户批准。

当 `pending_action` 为 `RequestFileUpload`（`file_upload`）时：
- 先说明云端缺少哪份私有材料与原因，不编造文件 ID、不猜文件内容、不替用户批准。
- 用户提供本地文件后执行 `ccneed files upload <path>`（或 `ccneed files list` 查看已有文件），拿到真实的 `library_file_id` UUID 后再提交 `{"decision":"approved","modified_input":{"library_file_ids":["<FILE_UUID>"]}}`；若服务端返回 `409 upload_file_unavailable`，说明文件状态已变化，重新用 `ccneed files list` / `files upload` 确认后再提交。

### 提交回答与连续多轮 HITL 观察

用户确认后，把满足当前 `resume_schema` 的 JSON 对象写入普通文件（不超过 64 KiB），提交回答；推荐直接加 `--watch` 在单次命令中排队并跨过当前 `action_id` 等待下一动作或完成：

```bash
ccneed tasks reply --thread-id THREAD_UUID --turn-id TURN_UUID --action-id ACTION_ID --answer-file ./answer.json --watch --timeout 60s
```

也可分步执行，先排队再带 `--after-action-id` 观察：

```bash
ccneed tasks reply --thread-id THREAD_UUID --turn-id TURN_UUID --action-id ACTION_ID --answer-file ./answer.json
ccneed tasks watch --thread-id THREAD_UUID --turn-id TURN_UUID --after-action-id ACTION_ID --timeout 60s
```

未加 `--watch` 时，`status: queued` 只表示恢复请求排队，之后继续 `tasks watch --after-action-id ACTION_ID` 观察同一回合，不开启新回合。加 `--watch` 时返回 `WatchResult`（Kimi 可配合 `--output` 写入新路径保留完整快照）；若回复已排队但后续观察失败，错误 JSON 会附带 `reply_recovery`（含 `replied_action_id` 与 `next_command`），按 `next_command` 继续 `tasks watch` 即可，切勿重发 `tasks reply`。接收未知先查询，不自动重发；服务端返回 `409 action_stale` 表示该 action 已过期、被其他客户端回答或状态已改变，应重新 `tasks get` 读取最新快照，不套用旧选择；`409 external_wait_active` 表示外部采集等待中，继续 `tasks watch` 同一回合即可。schema 错误只修正答案，不绕过用户确认。

若原任务明确要求确认后只复述选择，回合完成后不能声称已执行用户后来提到的研究；需要新的实际研究任务时，向用户说明当前结果，并在用户明确委托后再提交下一回合。

网页登录授权与任务 HITL 是两个流程：前者使用 `auth login`，后者使用本回合的 `tasks reply`。


## 云端采集确认与结算

收到采集确认时按[采集说明](acquisition.md)展示调整后的目标、预扣与余额。用户指定的数量若有变动，须重新确认。要求硬预算时先说明无法保证严格上限，等待用户明确接受。余额仍不足时不得批准。任务结束后展示云端返回的本次结算。若有真实知识库和采集任务编号，可用 `ccneed kb status --kb-id KB_ID --task-run-id RUN_ID` 补查。不要用会话编号或分析回合编号代替采集任务编号。
