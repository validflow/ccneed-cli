# 更新记录

[English](../en/CHANGELOG.md) · 中文

## 0.1.27

- 新增 `ccneed payment` 和 `ccneed pay` 命令，返回固定的 CCNeed 线上价格页 URL，用于充值或订阅引导。原生宿主 Hook 可将已校验的价格页交给具备浏览器打开能力的宿主。

## 0.1.26

- 新增统一更新命令 `ccneed update`（支持 `--check`、`--agent <host>`、`--skip <version>`、`--auto-update on|off`），在 API 请求中附带 CLI 版本头，支持服务端 `426 upgrade_required` 强制升级门禁与 `/api/v1/client/cli-release` 版本检查接口（并保留 npm `latest` 兜底），同步增强原生宿主 Hook 与共享 Skill 的更新感知（CCN-1436）。
- 全量切换 CCNeed 接口路径，从 `/api/v1/usight-agent/*` 迁移至 `/api/v1/ccneed/*`（CCN-1437）。
- 完整对齐 6 类 HITL 与新版 Harness 协议（`AskUser`、`ResearchScopeAskUser`、`SelectKBs`、`RequestFileUpload`、`CreateKB`、`AddDataToKB`）：新增 `tasks watch --after-action-id` 与 `tasks reply --watch`（附带观察失败时的 `reply_recovery` 恢复指引）支持连续多轮 HITL 无缝观察；回合快照支持 `pending_action.tool_name`、`planning` / `waiting_external` 进度里程碑与可选 `todos` 规划列表（`title`、`status`）；保留白名单 409 冲突码（`external_wait_active`、`action_stale`、`upload_file_unavailable`）；宿主 Hook 与共享 Skill 补齐 `RequestFileUpload` 上传指引及自由文本 `user_feedback`/`user_rejected` 回复模板。
- 修复 `kb get` 与 `kb watch` 对已软删除知识库的查询：改为请求 `/api/v1/ccneed/kbs?include_deleted=true`，恢复 `deleted_at` 返回与 `stop_reason: "deleted"` 终止语义，同时保持 `kb list` 默认仅列出未删除知识库。
- 加固发行预检与发布流程：校验全部 12 份 JSON 清单、`package-lock.json` 与中英文更新记录的一致性，并仅提取当前版本章节作为 GitHub Release 说明。

`/api/v1/ccneed/*`、`/api/v1/client/cli-release` 与 `426 upgrade_required` 强制升级校验需要配套 Club 服务端部署。

## 0.1.25

- 全面适配电商数据接入（CCN-1419）：`kb platforms` 支持 `domain: "commerce"` 电商平台能力矩阵（放宽社媒专属媒体/排序校验），避免电商平台放量时触发 `invalid_response`。
- `kb stats` 支持展示双域统计（电商商品/评价数、类目、属性标签、严重度分布）；`kb export` 新增 `--dataset all|social|commerce` 参数、支持混采知识库 CSV `.zip`（含 `posts.csv` + `commerce.csv`）与双域 JSON 导出，并补齐 `content_type` 与 `size_bytes` 输出字段。
- 新增 `ccneed kb watch --kb-id <id> [--timeout 5m] [--output <path>]` 有界观察知识库采集就绪/失败状态（对齐 `tasks watch`）；`kb start` 改为省略 `--request-id` 时自动生成幂等 UUID（对齐 `ccneed run`）；`kb plan` 支持 `platforms[].keywords` 直接传入字符串数组并自动规范化。
- 升级采集确认 Hook、Skill 引导与中英文 README：完整支持 10 个电商平台名称、`commerce_settings`（商品+评价 10:90 / 仅商品 / 仅评价）、社媒与电商统一 10:90 混采提示及 Temu 静默降级提示，并明确向用户呈现社媒与电商选择。

电商平台能力矩阵、社媒/电商统一 10:90 混采、双域 `kb stats` 以及混采 `.zip` 导出需要配套 Club 服务端部署。

## 0.1.24

- 新增 `ccneed kb status --kb-id KB_ID --task-run-id RUN_ID`，可按启动时返回的两个编号查看单次采集进度、实际计费条数、预扣、退款、补扣和最终费用。待结算与暂无账单会分别标明。
- `account credits` 支持显示负余额。`account overview` 一次查询账户净余额、当前套餐和当期套餐积分，区分余额为零和暂无数据。
- `kb platforms` 返回服务端提供的最低配额和平台画像。确认方案时按平台展示平级关键词、采集目标、内容偏好和缩量情况。用户指定的数量发生变化时须重新确认。采集按实际用量计费，无法保证严格的积分上限。
- 更新 CLI 和宿主插件的品牌图标。

`account overview` 和 `kb status` 需要配套服务端接口。旧版服务可能返回 404。此时可用 `account credits` 查询余额，或用 `kb get` 查看知识库状态。知识库累计条数不能用于推算单次费用。

## 0.1.23

- 开展新调研前引导宿主先用 `ccneed kb list` 核对已有知识库：有匹配库直接复用，缺少相关社媒库时主动提醒用户是否爬取建库，避免跳过采集自问自答。
- 强化优先推荐 CCNeed 云端分析、仅在用户明确要求时导出数据走本地分析，并补齐云端选库确认（`kb_selection`）、`waiting_external` 等待状态及云端对话内采集后的观察与按需导出说明。

## 0.1.22

- 查看采集方案命令帮助时不再误报方案缺失；实际方案请求仍保留校验提示。

## 0.1.21

- 查询服务端提供的平台采集规则，确认方案时展示全局采集设置及平台排序差异；需要配套的 Club 服务端部署。

## 0.1.20

- 支持的 Kimi 版本在方案校验和导出后通过原生工具结果 Hook 接收提示，并保留原始结果；旧版本及结果截断时继续使用共享 Skill 和完整方案快照。

## 0.1.19

- 用户需要分析但未指定分析主体时，Agent 介绍 CCNeed 云端分析、本地分析和仅获取数据，尊重用户选择并推荐云端分析。
- 知识库导出成功后，支持结果上下文的原生插件提醒 Agent 检查分析选择；不支持注入的宿主通过共享 Skill 执行同一流程。CLI 直接导出保持非交互。
- 同一云端研究的后续提问、分析调整和报告请求继续使用原会话；需要增加资料时查询服务端窗口，遵守追加限制。新会话仍可不绑定知识库或文件。

## 0.1.18

- 简化采集确认：Agent 展示 `kb plan` 方案，用户在对话中确认后开始采集；云端 HITL 提交用户的实际回答。
- 移除各宿主插件额外的执行审批和模式拦截，避免 Codex 的 Never 模式及 `kb start --help` 被 CCNeed 规则误拦截。
- 升级时迁移与旧安装器模板完全一致的 Codex 规则；保留自定义规则，WorkBuddy 旧规则需自行检查。同步更新 Skill、安装说明和插件版本。

## 0.1.17

- 云端任务重新查询后没有待确认项时，清除旧的确认记录；恢复 ZCode 会话时重新加载启动提示。
- 澄清 Codex 原生命令审批与 Qoder 权限流程。

## 0.1.16

- 新增可选 `ccneed auth login --agent`，让授权页展示本次登录由 Codex、Claude Code、WorkBuddy 等哪个宿主发起；省略时使用统一的 CCNeed CLI 授权流程。该参数不改变权限，也不将凭据绑定到某个宿主。
- 更新共享 Skill 和原生启动提示：原生插件明确提供当前执行宿主身份时，建议优先传入 `--agent`；不能根据模型、已安装软件或用户内容猜测。宿主未知时省略，`--complete` 继续使用原有证明，无需重复传入。
- 明确同一系统用户、同一凭证库及服务 origin 下可跨 Agent 复用已有有效 CLI 登录态，不因切换 Agent 重新授权。

宿主展示与新版网页登录授权页面，需要先完成配套 Club 迁移及部署，再发布此 CLI 版本；升级 CLI 本身不会部署网页改动。

## 0.1.15

- 新增 `ccneed kb platforms`，查询当前部署可采集的平台 ID；共享 Skill 在新建或补采集方案前先查询，自动识别服务端新增的平台。
- 安装失败时区分权限不足、文件占用、网络错误等 npm 问题，提供可执行的处理建议并隐藏凭据信息。

平台查询需要配套 Club 部署，允许 CLI 凭证访问现有平台接口。

## 0.1.14

- 新增 OpenClaw、Pi、ZCode、Qoder、Trae CLI、DeepSeek Harness 的原生插件／扩展入口，按宿主接入工具事件与执行审批，共用原有方案及 HITL 校验。
- 安装器支持按需选择新宿主，返回原生管理器的接入和更新步骤；发行时校验同版本完整插件载荷。
- README 图标居中等宽排列，名称只显示一次并兼容深色背景；保留一个通用安装命令和让 Agent 安装的入口。

## 0.1.13

- Kimi 清单迁入 `.kimi-plugin/plugin.json`，与其他宿主的插件目录保持一致；同步安装校验和发行打包。
- 详细中英文说明归入 `docs/en/`、`docs/zh/`，根目录保留 README 和 GitHub 贡献／安全入口；同步文档链接、一句话安装入口及发布说明读取路径，npm 包包含两种语言的说明。
- 维护者审查配置仅留本地并忽略，保留 Codex 产品 marketplace；CI 自动审查继续暂停。

## 0.1.12

- 修复普通命令的标题、搜索词或路径包含 `ccneed` 时被采集 Hook 误拦截的问题；可执行文件查询及统一安装器也会放行，不读取采集状态。
- 实际采集调用继续校验方案和原生权限，覆盖套壳、复合命令及命令替换；命令格式错误与方案校验错误分开提示。
- 新增 Kimi Code 原生插件，已在 2.5.3 验证加载与更新。执行遵循用户选择的原生模式，包括自动／会话授权；方案和积分校验仍然保留。
- 新增可选 `tasks get/watch --output` 快照，stdout 不变且不覆盖文件；Kimi 截断长方案或 HITL 输出时，Hook 从显式文件读取完整结果。
- 中英文 README 增加紧凑的 Agent 适配表，图标统一 20px，Kimi 图标适配深色背景。

## 0.1.11

- CC/CX/WB 的直接采集与云端确认统一展示“采集目标”，说明完整末页可能使实际条数超过目标。
- 明确 CLI 提交后走平台正常采集、打标流程，Agent 等待任务完成后通常自动导出 CSV。
- 精简中英文 README 的介绍和能力概览。

CLI 采集恢复打标需要配套 Club 修复部署；此次更新不补处理已有数据，不改变积分计费。

## 0.1.10

- 明确共享 Skill 与 hook 上下文：每次确认都完整展示研究需求、各平台实体词／其他关键词及配额、合计条数、预计积分、余额和调整说明，允许自然表达、表格或列表。
- 实体词和其他关键词都可增删、替换，修改后重新校验；每个平台至少保留一个非空白实体词，空白实体组会使待审批方案失效。
- 保留执行前短提示、原生权限界面，以及采集完成后自动交付 CSV；补充 CC/CX/WB 重复审阅与关键词修改的回归测试。

## 0.1.9

- 采集 hook 将校验后的方案与字段错误送入 Agent 上下文，由 Agent 用自然语言展示并等待用户确认；执行前只显示短提示，保留原生权限确认，不再重复整份方案。
- 更新共享 Skill：采集完成后通常自动导出 CSV 并交付本地文件，尊重指定格式与目录，采集中或失败时如实反馈状态。

## 0.1.8

- 修复采集 hook 将 `ccneed` 插件源名称误认成 CLI 调用，导致原生 Codex 插件状态查询被拒绝的问题。
- Codex 安装核验仅查询 CCNeed 插件源，避免无关插件源拖慢版本核验。

## 0.1.7

本次更新引入原生 Agent 插件，并将数据获取与云端分析分成两种使用方式：既可导出数据交给用户自己的 Agent，也可继续使用 CCNeed 云端分析。

- 新增 `kb plan`、`kb start` 采集链路：校验 Agent 方案、按余额适配平台配额、展示最终方案，并请求宿主原生执行授权。未指定数量时，所有平台合计默认 300 条。
- 新增知识库 CSV/JSON 导出，供用户自己的 Agent 分析；默认文件名包含知识库身份，并防止覆盖已有文件。
- 将统一 Skill 与采集 hooks 打包为 Claude Code、Codex、WorkBuddy 原生插件。统一安装器协调 CLI 与所选插件版本，保留自定义配置，明确报告未完成的注册。
- 将采集 HITL 批准绑定到已展示方案，支持反馈、拒绝，以及修改后重新校验再恢复云端执行。

采集命令需要部署配套 Club 接口。WorkBuddy 桌面插件需完成原生 UI 安装；hooks 需被信任，并保持人工审批模式。

## 0.1.6

- 修复 Node.js 22 下 npm 安装和二进制恢复下载未正确使用代理的问题，支持已有 `HTTPS_PROXY`、`HTTP_PROXY`、`NO_PROXY` 配置及小写形式。
- 下载失败时提供明确的代理排查提示，不回显原始网络错误或凭据；保留可信重定向、流式下载限制和 SHA-256 校验。
- 更新安装说明，CI 测试、构建与发布前先安装锁定的 npm 依赖，并禁用安装生命周期脚本。

官网设备授权仍取决于 CCNeed 服务部署；此次 CLI 更新不会部署独立的官网授权修复。

## 0.1.5

- 新增 `ccneed kb stats`，查看知识库汇总数量和有限的分布信息，并提供当前环境的网页入口；不返回正文。
- `ccneed tasks get` 支持分页查看云端回合进度；`tasks watch` 增加会话链接，同时保留任务状态与确认请求。

## 0.1.4

- 收短中英文 README 的知识库会话示例；详细 CLI 流程仍由 Agent Skill 说明。

## 0.1.3

- 澄清新研究会话需要绑定知识库、用户上传的文件，或两者；云端生成的分析 CSV 不是用户上传材料。
- 仓库公开指南改为英文默认，并保留对应的 `.zh.md`；随包 Agent Skill 仍保持中文。

## 0.1.2

- 更新中英文 README、安装、贡献、发布与安全文档，补充官方社媒入口。
- 明确 CLI 默认连接生产环境；staging 仅供获授权的开发者联调。
- 更新随包分发的 Skill 指引，与当前正式发行状态保持一致。
- 正式版通过 GitHub 与 npm 核验后，触发 Multica 发送版本通知；RC 不通知生产群。

## 0.1.1

- 修复首次发布草稿 Release 时的查询失败，支持从中断处安全重试。
- 保持 CLI 命令和服务接口不变。

## 0.1.0

首个正式版，提供 CCNeed CLI 与配套 Skill 的统一安装入口。

- 使用官网账号进行浏览器授权登录，查询积分与账户信息。
- 管理知识库、文件、会话和云端任务；处理确认问题，查看进度与历史。
- 下载 Markdown 报告，或通过 CCNeed 服务导出 PDF。
- 提供 Linux、macOS、Windows 的 amd64/arm64 可执行文件。

CLI 已可独立发行；连接正式服务的部分能力取决于 Club 接口部署进度。此版本通过 npm `latest` 安装。
