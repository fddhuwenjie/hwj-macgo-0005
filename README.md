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
