# 本质评测环境说明

## 项目

- 项目编号：`hwj-macgo-0005`
- 项目名称：海洋遥测流解码与分片重组库
- 项目说明：用于海洋传感器二进制遥测帧解码、TLV 解析、分片重组与序列窗口管理的线程安全 Go 库

## 固定环境

- Go toolchain：`go1.26.5`
- go.mod language version：`go 1.21`
- GOTOOLCHAIN：`local`
- 支持平台：`linux/amd64`、`linux/arm64`
- Docker 基础镜像：`golang:1.26.5-bookworm`
- Docker manifest：`golang@sha256:53eeac89074db483fdf0ab3be1df32bf6e47562263d2d0d6baa7f26acb4957dd`

## 构建

```bash
./build_benzhi_docker.sh hwj-macgo-0005:benzhi-amd64 linux/amd64
./build_benzhi_docker.sh hwj-macgo-0005:benzhi-arm64 linux/arm64
```

## 运行

```bash
docker run --rm -it --network none hwj-macgo-0005:benzhi-amd64 bash
```

## 容器内验证

```bash
go version
go env GOTOOLCHAIN GOPROXY GOMODCACHE GOCACHE
go test ./...
go vet ./...
go build ./...
```

---

# 项目 README 同步内容

# 海洋传感器二进制遥测流解码与分片重组库

本库用于从噪声、截断和乱序字节流中恢复海洋传感器二进制遥测帧，并将分片消息重组为完整负载。

## 特性

- 边界任意的字节块输入，自动从噪声中定位帧。
- 帧格式包含魔数、版本、标志、序列号、时间戳、负载长度和 CRC32C 校验。
- 负载采用 TLV 编码，已知字段严格校验长度和重复规则，未知字段原样保留。
- 分片可乱序、重复、跨多次输入到达，重复幂等，内容冲突使消息失效。
- 序列号窗口正确处理回绕、重放和缺口。
- 重组状态受单消息大小、在途数量、总内存和注入时钟超时限制。
- 线程安全实现，可并发使用。

## 包结构

- `framing`：帧格式定义、TLV 编解码、CRC32C 校验。
- `stream`：流式解码器，从字节流中提取完整帧。
- `sequence`：序列号窗口，处理回绕和重放。
- `reassembly`：分片重组器，聚合分片并交付完整消息。

## 快速开始

```go
package main

import (
    "fmt"
    "time"

    "github.com/example/marine-telemetry/framing"
    "github.com/example/marine-telemetry/reassembly"
    "github.com/example/marine-telemetry/stream"
)

func main() {
    // 创建流解码器
    dec := stream.NewDecoder()
    // 创建重组器
    asm := reassembly.NewAssembler(reassembly.DefaultConfig())

    // 模拟接收字节块
    chunks := [][]byte{
        // ... 噪声、截断的帧数据 ...
    }

    for _, chunk := range chunks {
        frames, err := dec.Push(chunk)
        if err != nil {
            // 处理解码错误，不影响后续数据
        }
        for _, f := range frames {
            msg, err := asm.Push(f)
            if err != nil {
                // 该帧无效或消息失效
                continue
            }
            if msg != nil {
                fmt.Printf("交付消息: %x\n", msg)
            }
        }
    }
}
```

详细设计见 `docs/design.md`，使用示例见 `docs/usage.md`。

## 测试

运行 `go test ./...` 进行单元测试，包含模糊测试种子。
