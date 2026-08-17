# 使用示例

## 发送端编码

```go
import (
    "time"
    "github.com/example/marine-telemetry/framing"
)

func encodeFragment(msgID uint32, idx, count uint16, payload []byte, totalLen uint32) []byte {
    tlvs := []framing.TLV{
        {Type: framing.TLVMessageID, Value: make([]byte, 4)},
        {Type: framing.TLVFragmentIndex, Value: make([]byte, 2)},
        {Type: framing.TLVFragmentCount, Value: make([]byte, 2)},
        {Type: framing.TLVFragmentPayload, Value: payload},
        {Type: framing.TLVTotalLength, Value: make([]byte, 4)},
    }
    // 填充数值...
    f := framing.NewFrame(seq, time.Now().UnixNano(), 0x01, tlvs)
    data, _ := f.Marshal()
    return data
}
```

## 接收端处理

```go
dec := stream.NewDecoder(stream.WithMaxFrameSize(1<<20), stream.WithMaxResync(64))
asm := reassembly.NewAssembler(reassembly.Config{
    MaxMessageSize: 1 << 20,
    MaxInFlight:    128,
    MaxMemory:      4 << 20,
    Timeout:        30 * time.Second,
    Now:            time.Now,
})

func handleChunk(chunk []byte) {
    frames, _ := dec.Push(chunk)
    for _, f := range frames {
        msg, err := asm.Push(f)
        if err != nil {
            // 处理无效帧或失效消息
            continue
        }
        if msg != nil {
            // 交付完整消息
        }
    }
}
```

## 统计信息

```go
stats := asm.Stats()
fmt.Printf("接收帧: %d, 交付消息: %d, 失效: %d, 超时丢弃: %d, 在途: %d, 内存: %d\n",
    stats.ReceivedFrames, stats.DeliveredMessages, stats.InvalidMessages,
    stats.TimeoutDrops, stats.InFlight, stats.MemoryUsed)
```
