# 本地事件与动作协议草案 0.1

## 传输与版本

本草案约束 MCP 工具参数和输出，任意语言均可实现。示例只实现 MCP stdio `2025-06-18` 的顺序工具子集。UTF-8，每行一条 JSON-RPC 2.0 消息，字段名大小写敏感，调用者不得发送重复成员。无批处理、分页发现、推送或自动重试。测试宿主每次调用新起进程。

1. 示例未实现无状态 `server/discover`。探测得到 `-32601`，会话仍可初始化。
2. `initialize.params.protocolVersion` 必须为严格的 `YYYY-MM-DD` 有效日期字符串。缺失、空值、非字符串、格式错误或无效日期返回 `-32602`，会话保持未初始化。合法日期不要求预先出现在版本清单中。
3. 若支持提议的版本，服务端应原样返回。否则应返回服务端支持的首选版本。示例只支持 `2025-06-18`，因此两种情况都返回该值，能力只声明 `{"tools":{}}`。如果客户端不支持响应版本，应断开连接。
4. 客户端接受后发送 `notifications/initialized`，随后才能 `tools/list` 和 `tools/call`。例如官方 Go SDK v1.9.1 默认提议 `2025-11-25` 时，示例的初始化结果如下。

```json
{"jsonrpc":"2.0","id":2,"result":{"capabilities":{"tools":{}},"protocolVersion":"2025-06-18","serverInfo":{"name":"sample","version":"1.0.0"}}}
```

`protocol` 是数据契约版本，与 MCP 版本、插件软件版本分开。除 manifest 外三个工具均要求字符串 `"0.1"`，不做协商。插件的 manifest 必须声明同一数据版本。各请求的工具参数字段必填，拒绝额外字段。`manifest` 参数为空对象。成功返回一个 `content` 文本块，`text` 内为一个 JSON 对象。示例 SDK 输入行小于 1 MiB，测试宿主请求含换行至多 4096 字节，回复至多 128 KiB，每会话等待回复上限 5 秒。这些大小与超时限制属于具体实现。

| 工具 | arguments | 返回 | 需要的能力 |
|---|---|---|---|
| manifest | {} | Manifest | 无需数据或动作授权 |
| events_next | protocol, cursor | Page | events.read |
| action_apply | Action | Receipt | 宿主逐次授权该 capability |
| action_lookup | protocol, key | Receipt | receipt.read，限制在本授权域 |

发现和清单不能依赖读写授权。提供方状态须能跨会话查证，在同一授权域使用同一外部数据源。进程工作目录随时可能被清理。目录、凭据和授权选择均由可信启动配置管理，不由事件或工具输入决定。

示例请求与实际返回的编码形式如下。以下代码块各行是独立的 JSON。

```json
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"action_lookup","arguments":{"protocol":"0.1","key":"r1.apply"}}}
{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"{\"protocol\":\"0.1\",\"key\":\"r1.apply\",\"status\":\"succeeded\",\"output\":{\"receipt\":\"r1.apply\",\"request\":\"r1\"},\"reason\":\"\"}"}]}}
```

## 数据对象

以下均为解码后的对象。除特别指出，标量均为非空字符串。`data`、`input`、`output` 为字符串到字符串的映射，允许空对象。示例使用短标识符，标识符均为不透明值。

**Manifest** 声明插件名称、软件版本、稳定来源和能力字符串数组。宿主必须通过预设身份和允许清单核对声明。插件自述、工具只读提示和事件正文都不能产生授权。

```json
{"protocol":"0.1","name":"sample","version":"1.0.0","source":"sample","capabilities":["events.read","message.send","request.apply","receipt.read"]}
```

**Page** 返回一个事件和下一位置。初始 `cursor` 为空字符串，按绑定与来源独立保存。游标对宿主不透明。示例中的数字位置及[可选通知](WAKE.md)的前缀摘要仅适用于该适配器。提供方可重放，宿主原样回传 `next`。有事件时位置必须前进。末尾返回 `event:null` 并保留当前位置。游标无效应当报错，不能静默从头消费。

```json
{"protocol":"0.1","next":"1","event":{"source":"sample","id":"e1","time":"2026-01-01T00:00:00Z","conversation":"dm-one","correlation":"r1","kind":"request","origin":"live","data":{"text":"please review r1"}}}
{"protocol":"0.1","next":"1","event":null}
```

- `source` 由宿主和已绑定来源核对，`id` 在该来源中稳定且唯一。`time` 用带时区的 RFC 3339，不能作去重键或恢复位置。`conversation` 用于限定会话，`correlation` 关联同一事项的多次事件，`kind` 标识事件类型。`data` 一律按外部输入处理。
- `origin` 由可信来源分类，`live` 为新事件，`echo` 为己方动作回显，`backfill` 为历史补拉。示例只让指定私聊的已登记新请求进入流程，回显和补拉仅入收件记录。真实来源无法区分时应暂停自动写。
- 去重用 (source, id)。业务步骤另按宿主核实的事项和步骤去重。事件、待办和新位置同事务落盘后才能推进已提交进度。可以按条或按校验完整的一批提交。基础示例绑定一个来源、一个会话、一件事，跨域接入需把授权域、来源和事项版本纳入步骤键。

**Action** 的 `key` 由宿主生成，同一意图跨进程不变。能力、关联和参数必须与原意图一致。提供方按授权域和键去重，同键同参返回原效果，同键异参拒绝。工具参数只表达请求，授权从宿主独立下发。

```json
{"protocol":"0.1","key":"r1.send","capability":"message.send","correlation":"r1","input":{"target":"room-one","text":"r1"}}
{"protocol":"0.1","key":"r1.mention","capability":"message.send","correlation":"r1","input":{"target":"room-one","text":"missing_evidence","mention":"person-one"}}
{"protocol":"0.1","key":"r1.apply","capability":"request.apply","correlation":"r1","input":{"request":"r1"}}
```

**Receipt** 必须返回原键。成功时 `reason` 为空，示例输出包含 `receipt` 和全部已确认参数。失败或未知时 `reason` 给出原因，输出为空对象。

```json
{"protocol":"0.1","key":"r1.apply","status":"succeeded","output":{"receipt":"r1.apply","request":"r1"},"reason":""}
{"protocol":"0.1","key":"r1.apply","status":"failed","output":{},"reason":"rejected"}
{"protocol":"0.1","key":"r1.apply","status":"unknown","output":{},"reason":"not_found"}
```

| 观察到的结果 | 参考宿主的保守策略 |
|---|---|
| 明确 rejected | 当前尝试确定被拒，记录失败并保留待办 |
| key_conflict 或 invalid_input | 禁止覆盖原意图，排查参数。示例插件直接拒绝，驱动遇到非预期回复只查证 |
| 成功响应 | 按原键再查，逐项核对版本、键、状态、输出和原因，匹配才推进 |
| EOF、超时、工具错误、未找到、账本不可用、进程重启时有未决意图 | 保持未知，只读查证。查不到无法证明未提交 |
| 查证结果不符 | 记录 mismatch，保持未决，不结案也不盲重试 |

`-32602` 表示参数无效、MCP 版本提议不合法或数据契约不匹配，`-32601` 表示未知方法。示例进程缺少相应授权时返回 `isError:true` 与单个 `provider error` 文本块。已授权但业务拒绝时返回 `failed/rejected` 回执。插件执行错误统一返回 `isError:true`，不外传原始内部错误。不能把传输层成功当作业务成功。宿主在发出前持久化意图，崩溃可能发生在发出之前，保守策略会留下需要人工核实的待办。此契约无法替代提供方对幂等和可信查证的支持。
