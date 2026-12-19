# 资源与产出

以下命令已随 CLI 发行并有本地契约测试；具体云端能力仍取决于正式服务接口是否上线。示例 `THREAD_UUID`、`FILE_UUID`、`ARTIFACT_UUID`、`VERSION` 必须换成服务实际返回值；知识库用正整数 ID，文件/会话/产出用真实 UUID。

## 知识库：查询、采集与原生数据导出

```bash
ccneed kb list
ccneed kb get --kb-id 7
ccneed kb status --kb-id 7 --task-run-id 9
ccneed kb stats --kb-id 7
ccneed kb watch --kb-id 7 --timeout 10m
```

`list/get` 显示归属当前用户的采集状态、已发布数据和可选择性。绑定前检查 `can_select`；不可选时说明 `disabled_reason` 或采集状态，不自行猜测可用。

`status` 用启动时返回的两个编号查询指定任务，按[采集说明](acquisition.md)展示本次进度与结算。

`stats` 只返回已发布、可分析内容的双域聚合统计：社媒帖子总数（`available_post_count`）、电商记录总数（`available_commerce_count` / `product_count` / `review_count`）、平台与情绪分布、社媒高频话题（`top_topics`）、电商类目/属性标签/严重度分布（`top_categories` / `top_aspects` / `severities`），以及同环境的 `web_url`。它不返回帖子或商品评价正文明细。用于选库和判断覆盖范围；用户选择 CCNeed 云端分析时，用 `ccneed run ... --kb-id 7` 提交研究，选择本地分析则导出数据供当前 Agent 分析。需要在网页浏览具体内容时，把 `web_url` 交给用户，不通过其他网页接口绕过 CLI 的聚合边界。采集中的数据尚未发布时，统计可能暂时为零，不把零解释为采集失败。

新建知识库或补采集数据时，按[采集方案与确认](acquisition.md)准备方案，用户确认后执行 `kb start`。

需要让用户自己的 Agent 分析时，直接导出已有知识库。用户要求开展新分析或生成新报告但未指定分析主体时，按主 Skill 的“分析方式选择”先询问并推荐 CCNeed 云端 Agent；用户已指定本地、云端或只要数据时不重复询问。仅查看或导出已有报告时按下方产物流程直接处理，不新建分析回合。对于本次创建或补采集，确认采集完成后通常自动导出 CSV 并交付本地文件链接，不再单独询问是否导出；用户指定 JSON、两种格式、目录或明确只要云端分析时按其要求处理。采集中或失败不能按完整导出交付。

```bash
ccneed kb export --kb-id 7 --format csv
ccneed kb export --kb-id 7 --format csv --dataset commerce
ccneed kb export --kb-id 7 --format json --output ./brand-feedback.json
```

两种格式来自同一份知识库数据，不自动采集、补充作者信息或启动报告任务。支持可选 `--dataset all|social|commerce`（默认 `all`）：纯社媒库或纯电商库导出单个 `.csv` / `.json`；**同时包含社媒与电商数据的混采库**在 `--format csv --dataset all` 下会导出包含 `posts.csv` 与 `commerce.csv` 的 `.zip` 压缩包，在 `--format json` 下导出包含 `posts` 与 `commerce_records` 的双域 JSON 对象。未指定路径时使用服务端安全文件名（如 `ccneed-kb-7-某品牌用户反馈-20261106T073025Z.csv` 或 `.zip`）。保留返回的 KB ID、名称、格式、导出时间与本地路径，以免混淆多个知识库。目标存在会报错，不覆盖旧数据；自行指定路径也必须不存在。

导出后即使宿主没有注入 Hook 提醒，也应结合对话检查用户是否还要求开展新分析或生成新报告且尚未选择方式；需要选择时先询问，不从导出行为推断用户同意本地或云端分析。已有导出可继续交付，选择云端时直接使用同一 KB ID，不必重新上传导出文件。

## 文件：先上传，再绑定

```bash
ccneed files list --limit 200
ccneed files upload ./research-brief.pdf
```

列表 `--limit` 范围 1–500，关注 `has_more_possible`，不宣称完整历史。上传只接受非空普通支持文件，最大 100 MiB，不跟随符号链接；支持 csv、txt、md、json、ipynb、pdf、docx、xlsx 及 png/jpg/jpeg/webp/gif。

这里上传的是用户自己的文件。成功返回 `library_file_id`、`display_name`、`size_bytes`、`status`，**尚未绑定会话或启动任务**。接收未知先查 `files list`/网站核对，不自动重传制造重复资料。

开启会话时用第一句话绑定已有资源：

```bash
ccneed run "分析这些资料并生成报告" --kb-id 7 --file-id FILE_UUID
```

`--kb-id` 和 `--file-id` 可重复或逗号分隔；不要把本地文件路径传给 `--file-id`。先确认用户要分析的资料，不按同名文件自动绑定。

## 追加绑定：受窗口与版本约束

```bash
ccneed threads resources --thread-id THREAD_UUID
ccneed threads append --thread-id THREAD_UUID --file-id FILE_UUID --expected-version VERSION
```

读取返回 `kb_ids`、`library_file_ids`、`metadata_version`、`resource_window_state`。仅当用户希望给已有会话增加资料时读取，不能凭报告文本或本地缓存推断窗口。当前资料已满足需求时直接继续该会话；确需新增时先汇总本次要添加的知识库和文件，一次追加。追加时沿用原样 `metadata_version`（不是随意编造的整数），只在服务器允许的 `report_window` 操作；也可追加 `--kb-id`。成功后窗口重新锁定，追加本身不会启动分析，仍需按用户要求向原会话提交后续问题。

只支持增加已有资源，不支持解绑、替换或运行中任意修改。窗口关闭或版本冲突时重新读取并与用户对齐，不改参数绕过，也不静默使用旧版本重试；确需新会话时先向用户解释并取得其选择，不擅自切换。追加结果不明时先重新读取绑定，不盲目重复追加。

## findings/reports：列表、文本、原文件下载与 PDF 导出

```bash
ccneed artifacts list --thread-id THREAD_UUID
ccneed artifacts read --thread-id THREAD_UUID --artifact-id ARTIFACT_UUID
ccneed artifacts download --thread-id THREAD_UUID --artifact-id ARTIFACT_UUID --output ./report.md
ccneed artifacts export-pdf --thread-id THREAD_UUID --artifact-id REPORT_UUID --output ./report.pdf
```

列表仅暴露网站可见的 findings/reports，`has_more` 为真不能声称列出了全部。需要**本轮产出**时，以 `tasks get` 的关联 `artifacts` 为准，不能把会话目录里的所有旧文件都归给本轮。

`read` 返回 JSON 文本 `text`；二进制为 `binary_artifact`，应在用户需要文件时使用显式下载，不直接打印二进制。读取和下载都受当前 5 MiB 上限约束，超限明确报错。

用户说“看完整报告”“发我报告”或关心图表、分析呈现和排版时，优先对 `report` 类型使用 `export-pdf`：它调用同一环境 Club 的 PDF 渲染服务，保存真正的 `.pdf`。用户明确要原始内容、继续编辑或机器处理时，才用 `download` 保存原始 artifact 字节；Markdown 报告用 `.md` 后缀。`export-pdf` 不能用于 findings，也不能把 `.md` 改后缀冒充 PDF。服务端尚未部署此接口时如实说明，别把原文件下载说成导出成功。

下载必须指定本地目标；不采用服务器文件名、不覆盖已有文件。现有目标冲突时选新名字或询问用户，不删除旧文件来绕过保护。只有完整下载安全发布后才能声称文件已保存。

读取/下载是当前工作空间字节，不是不可变历史快照。没有公开产出时如实说明，不扫描隐藏路径、对象存储地址或任意沙箱文件。
