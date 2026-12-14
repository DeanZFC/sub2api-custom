# 在本机使用 Sign in with ChatGPT（SIWC）

此接入面向管理员控制的 Sub2API 实例。管理员完成一次 ChatGPT 授权后，该账号可以像普通 OpenAI OAuth 账号一样加入分组，分组内的 Sub2API 用户都能用自己的密钥调用这条授权。原有 Codex OAuth 和 API Key 账号可继续使用，无需转换或迁移表结构。

> 注意：把同一条 ChatGPT 套餐授权提供给多个 Sub2API 用户使用，可能不符合 OpenAI SIWC 预览条款。请仅对可信用户开放，并自行确认合规性；如只需本人使用，建议单独建立只含本人密钥的分组。

## 首次连接

1. 用管理员账号登录面板，进入「账号管理 → 添加账号 → OpenAI → SIWC」。如需明确选择这条上游，建议创建只含此账号的 OpenAI 分组，并把需要使用该授权的用户密钥绑定到这个分组。混合分组仍会按原有调度规则选取其他可用上游。
2. 「智能体名称」默认留空，新增账号时必须填写实际应用名称。它与本地账号名称相互独立，去除首尾空白后不能为空，最多 512 个 UTF-8 字节。仅首次注册时发送，重新授权会复用原注册。生成链接后，在浏览器确认应用名和 ChatGPT 工作区并授权。复制浏览器地址栏内完整的回调网址，粘贴回本地授权表单。网址以 `http://127.0.0.1:1455/auth/callback` 开头，本地没有监听时可显示无法连接。回调包含临时授权信息，请勿分享。
3. 在同一实例完成保存。交换成功后的一次性引用仅保存在当前进程，5 分钟后失效。若授权过程被重启打断，重新生成链接即可。
4. 在管理页手动获取上游模型列表，选用该工作区有权使用的文本模型进行连接测试。同步支持标准目录的 `data[].id` 和套餐目录中标有 `visibility=list` 的 `models[].slug`，会过滤隐藏模型。测试会实际消耗套餐额度。分组内用户可分别使用自己的密钥，保持现有 Responses 客户端配置。

## 调用与用量

- 支持原生 `/v1/responses`。实例启用 OpenAI OAuth WebSocket V2，且 SIWC 账号的「WS mode」选择「透传（passthrough）」时，HTTP 请求优先通过上游 WebSocket 发送。客户端可选 HTTP 流式 SSE、一次性 JSON 或原生 WebSocket。
- **预热与续接**。发送 `generate: false` 可预热上游 WebSocket。将原上游连接最近一次可续接的响应 ID 填入 `previous_response_id`，即可发送增量输入或工具结果。下一轮可以切换客户端传输方式。续接要求原上游连接仍可用，且 Sub2API 用户、密钥、分组、上游账号、网络出口、授权凭据和网关进程均保持不变。
- **未带响应 ID**。请提交完整历史。连续请求使用相同的 `session-id` 请求头时，网关可复用符合上述条件的空闲上游连接。仅凭 `session-id` 无法恢复对话。
- **回退与重试**。关闭账号 WebSocket 或强制 HTTP 可固定使用上游 SSE。上游使用 SSE、原连接失效或收到 `previous_response_not_found` 时，请去掉旧 ID 并重新提交完整历史。普通生成请求过大、连接未建立或上游不支持协议升级时，可在发送生成请求前回退到 SSE。预热和依赖原连接的续接必须使用 WebSocket，无法满足时会报错。遇到认证失败、套餐限流或已开始写入生成请求时不会改用 SSE 重发。
- **输出上限**。网关固定使用 `store: false`，会转发 `max_output_tokens`，是否接受该参数以上游为准。若上游 WebSocket 返回 `response.incomplete`，且 `incomplete_details.reason` 为 `max_output_tokens` 并带有响应 ID，可将该 ID 填入下一轮的 `previous_response_id` 显式续写。
- 图片生成、远程压缩、后台生成、Chat Completions 和 Messages 入口不走此授权。工具与模型受上游限制。
- Codex 的 `x-codex-turn-metadata` 可用于本地识别线程和请求类型，不会转发到 SIWC 上游。携带过往工具结果时，请一并保留对应调用。网关不会调用模型总结历史，长对话的处理规则见下文。
- 账号管理的「用量窗口」按本站请求记录统计最近 5 小时（5h）和 7 天（7d）的请求数与 Token 用量。刷新只读取本站统计，不消耗套餐额度。套餐余额、应用限制和授权撤销可在 [ChatGPT 用量设置](https://chatgpt.com/settings/usage) 查看。
- 收到限流后暂停此授权。用量窗口的倒计时表示距允许重试的剩余时间，优先遵循上游 Retry-After，缺失时本地冷却 5 分钟。倒计时结束后允许再次尝试，不会主动生成探测请求，也不保证套餐额度已重置。
- 授权由本地服务保存并自动刷新。需保护本地数据库、缓存和备份，并保留数据目录中的 `siwc-host-id`。管理端通用账号导出不支持包含 SIWC 的选择，请单独选择其他账号。更换实例时重新授权。删除本地账号后，若需撤销应用权限，应在 ChatGPT 设置中解除授权。

参见 [OpenAI 套餐授权说明](https://developers.openai.com/siwc/token-sharing-open-source/)、[预览限制](https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations) 与 [使用条款](https://openai.com/policies/sign-in-with-chatgpt-terms/)。

## Codex 工具与历史兼容

Sub2API 为 SIWC 生成的 Codex 模型目录声明 `supports_search_tool=true`。使用支持动态发现的 Codex 时，客户端负责搜索本机可用的 MCP 工具并回填声明，仍由客户端决定工具权限和实际执行。网关把 `{"type":"tool_search","execution":"client"}` 转成普通函数发给上游，再把响应还原为 `tool_search_call`。HTTP JSON、SSE 和原生 WebSocket 均支持此流程。

- **完整历史**中保留客户端搜索声明、已完成的 `tool_search_call` 和匹配的 `tool_search_output`，调用和结果使用同一个 `call_id`。只有当前用户轮的结构化结果能补充函数、自定义工具或命名空间。旧轮次和普通文本中的工具清单不会重新生效。遇到 `tool_search_history` 时先检查配对、执行方式和重复 ID。
- **增量续接**可单独回填上轮的搜索结果。请保留搜索声明并提供 `previous_response_id`。网关只认原连接最近一次成功写回的完整响应，最多核对 64 个调用 ID，终帧须在 1 MiB 内且能完整检查。无法核实时请重发完整历史。
- **服务端搜索**受上游限制。仅有无参数搜索标记且已有显式工具时，网关可移除标记并展开工具。需要临时关闭动态发现时，可在仓库根目录运行以下脚本。请在本地终端按提示输入本人 Sub2API 密钥，避免把密钥写入命令历史。

```zsh
read -rs 'SUB2API_API_KEY?Sub2API API Key: '
echo
SUB2API_API_KEY="$SUB2API_API_KEY" ./tools/codex-siwc -m gpt-5.5
unset SUB2API_API_KEY
```

请按实际工作区权限选择模型。启动脚本仅在本次进程使用临时模型目录，通过 HTTP 连接到 `http://127.0.0.1:38080/v1`，保留模型名及其他工具偏好。需要 Python 3 和支持 `debug models --bundled` 的 Codex CLI。可用 `CODEX_BIN` 指定路径。已用本机 CLI 0.177.4 和模拟服务验证工具声明。该版本已移除旧的 `features.tool_search` 开关。

## 多智能体与备用账号

- 完整的纯文本 `agent_message` 按原顺序转成普通用户消息。部分客户端把明文任务写入 `encrypted_content`，网关只在标准任务头、收发路径和明文特征均匹配时处理。单词、代码或无法判定的内容仍可能报 `opaque_history`。网关不解密，保留原生推理密文和压缩摘要。
- 本地错误包含从零开始的位置，例如 `input[3].content[1]`。无法解析的引用、指向已转换智能体项的引用或缺失配对的工具结果均会报错。请补齐历史，或在新线程提供文字摘要。
- 初次选中 SIWC 且尚未发送时，遇到明确不支持的服务端工具搜索或可移交的内嵌图片智能体消息，网关可按现有分组和调度规则重选同模型的非 SIWC 原生 Responses 账号。仅检查不超过 1 MiB 且可完整解析的 HTTP 请求或 WebSocket 首帧。已绑定会话、预热、增量续接、密文、引用和复合平台池不参与此重选。没有合适账号时保留 HTTP 400 或 WebSocket 1008。若要求只走 SIWC，请使用仅含该授权且无其他回退配置的分组。
- 对外错误和响应元数据隐藏授权方式。套餐限流、权限不足和服务暂不可用分别使用 `rate_limit_exceeded`、`permission_denied` 和 `service_unavailable`。排障时可在管理员日志中查看内部诊断信息。

## 长历史与排障

- 请求达到 8 MiB 且输入不超过 16,384 项时，网关检查已结束轮次中至少 64 KiB 的纯文本工具结果。内容完全相同时，首份保留全文，重复项改为注明原位置与字节数的引用。带有 `x-codex-turn-metadata` 也可处理。含智能体消息、预热和显式续接的请求跳过此处理。当前轮、附件、结构化结果、带密文字段或被引用的工具项均保留。
- 默认保留每份不同的工具结果。仅在允许省略部分旧内容时，发送单个请求头 `X-Sub2API-Tool-History: excerpt`。符合条件且没有被重复引用的旧结果累计达到 8 MiB 时，从最早的结果开始保留首尾合计约 64 KiB，注明省略字节数。WebSocket 在握手时设置此头，作用于整条客户端连接。
- 未提供 `previous_response_id` 时，原生 WebSocket 仅在同一连接、相同的 `session-id` 和 `thread_id`、普通 `request_kind=turn` 下尝试自动增量续接。上轮须成功写回，模型选项一致，且完整纯文本历史精确匹配，只新增一条用户消息。候选帧上限为 1 MiB，预计节约至少 1 KiB 才改写。线程冲突、工具、密文、引用或不完整历史均不自动缩短。
- 按请求 ID 检索 `openai.siwc.preflight_rejected`、`openai.siwc.upstream_rejected`、`openai.siwc.compatibility_selection` 和 `openai.siwc.request_shape`。诊断仅记录结构、大小、密文标记及处理计数。`sent_bytes` 是规范化后报文大小，`history_reduction.saved_bytes` 统计节省的文本字节数。分项按解码后字符串字节数估算。仅列前 32 项，最多统计 512 项、4096 个节点和 12 层，`complete=false` 表示只统计了部分内容。
- 上述处理均在网关接收请求后进行，无法提高入口大小上限。超限时请先缩小附件、在客户端限制工具输出范围，或总结后开启新线程。入口层已拒绝的超限请求不会进入 SIWC 统计。
