# alex-sdk

用任何语言实现[事件与动作契约](PROTOCOL.md)，或用 Go 的 [Plugin 接口](types.go) 和 [Serve](serve.go) 处理 MCP 标准输入输出。这个模块只有标准库依赖，不含调度、消息源或业务授权。模块名 `github.com/open-alex/alex-sdk` 是预留坐标，未发布。

本包自有代码采用 [Apache-2.0](LICENSE)。第三方材料保留各自的许可和声明。

## 从解压目录验证

在本目录用 Go 1.22 或更高版本执行。无需模块缓存、网络、其他仓库或预设 GOPATH。

```sh
export GOWORK=off GOENV=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local
go vet ./...
go test -count=1 -v ./...
go build ./...
```

[服务端测试](serve_test.go)覆盖握手、发现、四工具声明、参数约束、错误处理和帧大小。[补充测试](wake_test.go)检查不透明游标往返，并独立重算[可选通知向量](testdata/wake1.json)。构建目标是库。实际程序实现四个方法后调用 `sdk.Serve(os.Stdin, os.Stdout, plugin)`，只向标准输出写协议帧。

|层次|取值|如何使用|
|---|---|---|
|事件与动作|字符串 `0.1`，即 `sdk.Version`|清单声明，三个数据工具严格匹配|
|MCP stdio|`2025-06-18`，即 `sdk.MCPVersion`|初始化时协商，只有这一个受支持的响应版本|
|Go 模块|[v0.0.0-local.2](VERSION)|本地预发布标识，供下游锁定源码，不上线传输|
|插件软件|示例为 `1.0.0`|清单和 serverInfo 报告|
|[可选本地通知](WAKE.md)|wake/1|独立通道，由宿主启用，不扩充工具集|

## 四个调用

`manifest → Manifest` 允许无授权发现。宿主核对来源与能力后，传给 `events_next → Next` 的是上次已提交的游标。对 `action_apply → Apply` 每次只给该动作所需能力。对 `action_lookup → Lookup` 单独授予查证权，按原键和完整输出核对效果。服务端检查封包和参数，提供方负责授权、语义校验、幂等写入及跨进程可查证性。宿主负责登记绑定、调度、进度、待办和未决意图。

来源可自行定义游标。仅随附的本机合成通知示例采用连续数字和前缀摘要。断线重连后主动追到当前边界，连接持续但最后一条通知丢失时须等下次信号或重连。未验证真实上游、生产授权或长连接。
