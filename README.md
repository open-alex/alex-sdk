# alex-sdk

用 Go 写一个能被宿主调用的独立插件。你实现 [`sdk.Plugin` 的四个方法](types.go)，[`sdk.Serve`](serve.go) 负责 MCP 握手、工具发现、参数检查和调用分发。SDK 只依赖 Go 标准库，编译进插件，无需单独启动。

```mermaid
flowchart LR
    S["alex-sdk"] -->|编译进| P["Go 插件进程"]
    H["参考宿主"] <-->|MCP stdio| P
    H --> D["授权策略、游标和待办"]
    P --> E["事件流和动作账本"]
```

先用下面的插件读一条合成事件。要看完整交互，去 [alex-ext](https://github.com/open-alex/alex-ext) 运行 `sh run.sh`。它用 Python 参考宿主启动 Go 插件，所有读写都在本机模拟。通用 Workflow、真实私聊监听和线上业务均未集成。

## 写第一个插件

用 Go 1.22+ 和 POSIX shell，在空目录依次执行。首次安装需要联网。[GitHub 仓库](https://github.com/open-alex/alex-sdk)已公开，尚无版本标签。下面的 Go 伪版本锁定了[已验证的提交](https://github.com/open-alex/alex-sdk/commit/f985274458b52cf21ae82b7db6eb301211933420)。

```sh
export GOWORK=off
go mod init example.com/first-plugin
go get github.com/open-alex/alex-sdk@v0.0.0-20261230145727-f985274458b5
```

把下面的代码保存为 `main.go`。插件只声明 `events.read`，用启动时的 `LAB_GRANT` 模拟授权，仅允许读取一条固定事件。**stdout 只写协议帧**，日志写到 `stderr`。

```go
package main

import (
	"errors"
	"log"
	"os"

	sdk "github.com/open-alex/alex-sdk"
)

type plugin struct{}

func (plugin) Manifest() sdk.Manifest {
	return sdk.Manifest{
		Protocol: sdk.Version, Name: "first", Version: "1.0.0",
		Source: "sample", Capabilities: []string{"events.read"},
	}
}

func (plugin) Next(cursor string) (sdk.Page, error) {
	if os.Getenv("LAB_GRANT") != "events.read" {
		return sdk.Page{}, errors.New("read denied")
	}
	page := sdk.Page{Protocol: sdk.Version, Next: "1"}
	switch cursor {
	case "":
		page.Event = &sdk.Event{
			Source: "sample", ID: "e1", Time: "2026-01-01T00:00:00Z",
			Conversation: "dm-one", Correlation: "r1", Kind: "request",
			Origin: "live", Data: map[string]string{"text": "please review r1"},
		}
	case "1":
		// 已到末尾，保留游标，event 为 null。
	default:
		return sdk.Page{}, errors.New("invalid cursor")
	}
	return page, nil
}

func (plugin) Apply(sdk.Action) (sdk.Receipt, error) {
	return sdk.Receipt{}, errors.New("write denied")
}

func (plugin) Lookup(key string) (sdk.Receipt, error) {
	return sdk.Receipt{}, errors.New("lookup denied")
}

func main() {
	if err := sdk.Serve(os.Stdin, os.Stdout, plugin{}); err != nil {
		log.Fatal(err)
	}
}
```

编译后用几行 JSON 代替宿主输入。先协商 MCP 版本，发初始化完成通知，再读清单和第一条事件。每行一个请求或通知，输入结束后插件退出。

```sh
go mod tidy
go build -o first-plugin .
LAB_GRANT=events.read ./first-plugin <<'EOF'
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"demo","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"manifest","arguments":{}}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"events_next","arguments":{"protocol":"0.1","cursor":""}}}
EOF
```

你会看到三行响应。第一行确认 MCP 版本 `2025-06-18`，第二行列出插件能力。第三行的 `result.content[0].text` 是 JSON 字符串，解码后如下。

```json
{"protocol":"0.1","next":"1","event":{"source":"sample","id":"e1","time":"2026-01-01T00:00:00Z","conversation":"dm-one","correlation":"r1","kind":"request","origin":"live","data":{"text":"please review r1"}}}
```

把最后一个请求的 `cursor` 改为 `"1"` 再运行，会得到 `event: null` 和不变的 `next`。实际宿主应原样传回已保存的游标，不能假定它是数字。

## 宿主收到 e1 之后

[alex-ext 的参考宿主](https://github.com/open-alex/alex-ext/blob/main/driver/host.py)每次调用都启动一个独立的[示例插件](https://github.com/open-alex/alex-ext/blob/main/sample.go)进程。以 `dm-one` 收到的 `e1` 为例，看看事项 `r1` 通过模拟审核后，宿主怎样处理丢失的办理回执。图中省略了每次握手、`tools/list` 和末尾空页。

```mermaid
sequenceDiagram
    participant H as 参考宿主
    participant P as 示例插件
    H->>P: manifest {}
    P-->>H: 来源 sample 和能力清单
    H->>P: events_next 传入空游标
    P-->>H: dm-one 收到 e1，关联 r1，下一游标为 1
    H->>H: 去重，保存事件、待办和游标
    H->>P: action_apply 模拟发送 r1.send
    P-->>H: 发送回执
    H->>P: action_lookup 查 r1.send
    P-->>H: 账本中的发送结果
    H->>H: 核对结果，模拟审核通过后保存办理意图
    H->>P: action_apply 模拟办理 r1.apply
    P--xH: 已写入账本，响应丢失
    H->>P: action_lookup 查 r1.apply
    P-->>H: 办理回执或 unknown
    H->>H: 核对成功才结案，否则保留待办
```

| 工具 → Go 方法 | 请求与结果 | 宿主单独授予的能力 |
|---|---|---|
| `manifest` → `Manifest` | `{}` → 插件名、版本、来源和能力清单 | 无需授权，宿主核对预设绑定 |
| `events_next` → `Next` | `cursor` → 一条事件或 `null`，以及下一游标 `next` | `events.read` |
| `action_apply` → `Apply` | `key`、`capability`、`correlation`、`input` → 动作回执 | 本次所需的 `message.send` 或 `request.apply` |
| `action_lookup` → `Lookup` | 原 `key` → 同一授权域内的回执 | `receipt.read` |

除 `manifest` 外，每次请求还要带 `"protocol":"0.1"`。这是数据协议版本。它和 [VERSION](VERSION) 里的本地标识 `v0.0.0-local.2` 都不是已发布的 Go 版本标签。

- **宿主决定能做什么。** 事件本身不授权。宿主按来源和事件 ID 去重，只有已登记会话和事项的新请求（`live`）才进入待办。回显（`echo`）和历史补拉（`backfill`）只记收件，不再触发动作。宿主在 SQLite 中一起提交事件、待办和游标，发起动作前先保存意图。
- **插件核验授权并记录结果。** SDK 检查参数格式，插件检查权限和业务参数。示例按授权域和动作键写本地账本，跨进程可查。同键同参返回原结果，同键异参拒绝。
- **回执未知时先查证。** 宿主用原键查账，只有状态为 `succeeded` 且完整输出与意图一致才推进。查不到就保留待办，不盲目重发。

## 什么时候拉取

普通模式由宿主主动调用 `events_next` 直到读到空页。[可选的 wake/1](WAKE.md) 用独立的本机套接字通知宿主有变化，事件仍走同一个拉取工具。通知不带事件或授权。断线重连会从持久游标补拉，连接未断但最后一次信号丢失时，要等下一次信号或重连。

[完整协议与错误处理](PROTOCOL.md) · [wake/1 实现示例](https://github.com/open-alex/alex-ext/tree/main/live) · [SDK 测试](serve_test.go) · [Apache-2.0](LICENSE)
