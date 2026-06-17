## 1. 架构设计

```mermaid
flowchart LR
    subgraph "前端播放器"
        A["Player Core"]
        B["HLS.js"]
        C["dash.js"]
        D["FLV.js"]
        D1["Native HTML5 Video"]
        E["ABR Controller"]
        F["Stats Collector"]
        G["UI Controller"]
    end

    subgraph "后端服务"
        H["ABR Decision API"]
        I["Stats API"]
        J["Streaming Server"]
        K["Chat Service"]
    end

    A --> B
    A --> C
    A --> D
    A --> D1
    A --> E
    A --> F
    A --> G

    E --> H
    F --> I
    B --> J
    C --> J
    D --> J
    G --> K
```

## 2. 技术描述

- **前端技术栈**: 原生 HTML5 + JavaScript (ES6+) + CSS3
- **CSS框架**: Tailwind CSS v3 (CDN引入)
- **播放库**:
  - hls.js v1.5.x (HLS播放)
  - dash.js v4.7.x (DASH播放)
  - flv.js v1.6.x (FLV播放)
- **后端接口**: RESTful API
- **初始化方式**: 纯静态文件，无需构建工具

## 3. 文件结构

```
web/player/
├── player.html          # 主页面
├── js/
│   └── player.js    # 播放器核心逻辑
├── css/
│   └── style.css   # 自定义样式
```

## 4. 核心类设计

### 4.1 VideoPlayer 类

| 方法 | 描述 |
|------|------|
| `constructor(options)` | 初始化播放器配置 |
| `init()` | 初始化播放器，检测浏览器支持 |
| `load(source, protocol)` | 加载视频源 |
| `play()` | 播放 |
| `pause()` | 暂停 |
| `destroy()` | 销毁播放器 |
| `setQuality(level)` | 设置播放质量 |
| `setProtocol(protocol)` | 切换协议 |
| `toggleLowLatency(enable)` | 开关低延迟模式 |

### 4.2 ABRController 类

| 方法 | 描述 |
|------|------|
| `getDecision()` | 获取服务端ABR决策 |
| `estimateBandwidth()` | 客户端带宽估计 |
| `switchQuality(targetLevel)` | 平滑切换质量 |
| `reportBandwidth()` | 上报带宽数据 |

### 4.3 StatsCollector 类

| 方法 | 描述 |
|------|------|
| `start()` | 开始统计收集 |
| `stop()` | 停止统计收集 |
| `sendHeartbeat()` | 发送观看心跳 |
| `logQualitySwitch(from, to)` | 记录码率切换日志 |
| `getStats()` | 获取当前统计数据 |

## 5. API 定义

### 5.1 ABR决策接口

**GET /api/v1/abr/decision**

请求参数：
```typescript
interface AbrDecisionRequest {
  streamId: string;
  currentBitrate: number;
  estimatedBandwidth: number;
  bufferLevel: number;
  playerState: string;
}
```

响应：
```typescript
interface AbrDecisionResponse {
  targetBitrate: number;
  targetLevel: number;
  confidence: number;
  reason: string;
}
```

### 5.2 带宽上报接口

**POST /api/v1/abr/bandwidth**

请求体：
```typescript
interface BandwidthReport {
  streamId: string;
  measuredBandwidth: number;
  timestamp: number;
  bufferLevel: number;
  currentBitrate: number;
}
```

### 5.3 观看心跳接口

**POST /api/v1/stats/view/heartbeat**

请求体：
```typescript
interface ViewHeartbeat {
  streamId: string;
  viewerId: string;
  playbackTime: number;
  bufferHealth: number;
  playerState: string;
}
```

### 5.4 码率切换日志接口

**POST /api/v1/stats/quality-switch**

请求体：
```typescript
interface QualitySwitchLog {
  streamId: string;
  fromLevel: number;
  toLevel: number;
  fromBitrate: number;
  toBitrate: number;
  reason: string;
  timestamp: number;
  bufferBefore: number;
}
```

## 6. 播放器状态模型

### 6.1 播放器状态枚举

```typescript
enum PlayerState {
  IDLE = 'idle',
  LOADING = 'loading',
  PLAYING = 'playing',
  PAUSED = 'paused',
  BUFFERING = 'buffering',
  ERROR = 'error'
}
```

### 6.2 播放质量等级

```typescript
interface QualityLevel {
  id: number;
  height: number;
  width: number;
  bitrate: number;
  codecs: string;
}
```

### 6.3 统计数据

```typescript
interface PlaybackStats {
  currentBitrate: number;
  estimatedBandwidth: number;
  bufferDuration: number;
  currentResolution: { width: number; height: number };
  latency: number;
  droppedFrames: number;
  totalFrames: number;
}
```

## 7. 低延迟配置参数

| 参数 | 默认值 | 描述 |
|------|--------|------|
| `liveSyncDuration` | 3.0 | 直播同步时长(秒) |
| `maxBufferLength` | 5.0 | 最大缓冲长度(秒) |
| `lowLatencyMode` | true | 低延迟模式开关 |
| `maxLiveSyncPlaybackRate` | 1.4 | 最大追赶播放速率 |
| `liveSyncPlaybackRate` | 1.0 | 正常追赶播放速率 |
| `liveMaxLatencyDuration` | 5.0 | 最大容忍延迟(秒) |

## 8. 错误处理与重连策略

1. **错误分级**：
   - 网络错误：指数退避重连，最多5次
   - 解码错误：尝试降级到更低码率
   - 不支持错误：自动切换协议

2. **自动降级**：
   - HLS失败 → 尝试DASH → 尝试FLV → 原生HTML5

3. **缓冲不足处理**：
   - 缓冲 < 1秒：自动降一级
   - 缓冲 < 0.5秒：暂停等待缓冲

## 9. 性能优化

1. **首屏快速启动**：利用GOP缓存，优先加载关键帧
2. **预加载策略**：智能预取下一个分片
3. **内存管理**：及时清理旧分片数据
4. **防抖机制**：质量切换防抖(500ms)
