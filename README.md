# 企业直播平台 (Live Platform)

一个面向企业内部培训场景的直播推流和转码平台，类似OBS+RTMP服务器，但使用WebRTC技术实现浏览器直接推流。

## 架构概览

```
┌─────────────────────────────────────────────────────────────────────────┐
│                              企业内网                                    │
│  ┌─────────────┐      WebRTC/WHIP      ┌──────────────────────────┐     │
│  │ 浏览器推流端 │ ─────────────────────► │  Go后端服务              │     │
│  │ (WebCodecs) │    H.264/Opus        │  ┌─────────────────────┐ │     │
│  └─────────────┘                        │  │ WebRTC/WHIP服务    │ │     │
│                                          │  └─────────────────────┘ │     │
│                                          │            │             │     │
│                                          │            ▼             │     │
│                                          │  ┌─────────────────────┐ │     │
│                                          │  │  FFmpeg转码服务     │ │     │
│                                          │  │ 1080p/720p/480p     │ │     │
│                                          │  └─────────────────────┘ │     │
│                                          │            │             │     │
│                        ┌─────────────────┴────────────┴─────────────┘     │
│                        │         │              │                         │
│                        ▼         ▼              ▼                         │
│                  ┌─────────┐ ┌────────┐    ┌───────┐     ┌───────────┐ │
│                  │ HLS服务 │ │ DASH服务│    │FLV服务│     │录制服务   │ │
│                  │ LL-HLS  │ │  ABR   │    │低延迟 │     │MinIO上传 │ │
│                  └─────────┘ └────────┘    └───────┘     └───────────┘ │
│                        │         │              │             │          │
│                        ▼         ▼              ▼             ▼          │
│  ┌─────────────┐   hls.js    dash.js      http-flv      回放视频       │
│  │ 浏览器播放器 │ ◄───────────────────────────────────────────────────────┤
│  │  + ABR      │   多协议自适应 + 低延迟模式 <3s                          │
│  └─────────────┘                                                          │
│                                                                           │
│  ┌─────────────┐     PostgreSQL     ┌──────────┐                         │
│  │ 管理后台    │◄──────────────────►│ 数据库   │                         │
│  │ 统计分析    │                    └──────────┘                         │
│  └─────────────┘                                                          │
└─────────────────────────────────────────────────────────────────────────┘
```

## 核心特性

### 推流端
- ✅ 浏览器直接推流，无需安装OBS
- ✅ WebRTC采集摄像头和屏幕共享
- ✅ WebCodecs API硬件加速H.264编码
- ✅ WHIP协议标准推流
- ✅ TURN over TCP回退（应对企业防火墙UDP阻断）
- ✅ 支持多码率自适应

### 服务端
- ✅ Go语言实现，高性能
- ✅ FFmpeg多路码率转码（1080p/720p/480p）
- ✅ HLS输出（TS切片 + LL-HLS低延迟 <3秒）
- ✅ DASH输出（MPD + fMP4分片）
- ✅ HTTP-FLV输出（低延迟直播）
- ✅ 自研流媒体服务器（不用Nginx-RTMP）
- ✅ 自适应码率切换（ABR）
- ✅ TURN服务器（UDP + TCP）

### 播放器
- ✅ hls.js + dash.js封装
- ✅ LL-HLS低延迟模式（<3秒）
- ✅ 多协议自动降级（HLS→DASH→FLV→Native）
- ✅ 带宽自适应码率切换
- ✅ 实时统计（码率、延迟、缓冲等）

### 录制与存储
- ✅ 自动录制直播
- ✅ 直播结束自动上传到MinIO对象存储
- ✅ 回放视频管理
- ✅ 预签名URL下载

### 数据管理
- ✅ PostgreSQL数据库
- ✅ 直播房间管理
- ✅ 观看统计分析
- ✅ 码率切换日志
- ✅ 录制文件元数据

## 快速开始

### 环境要求

- Go 1.21+
- FFmpeg 5.0+
- PostgreSQL 14+
- MinIO（或兼容S3的对象存储）
- 现代浏览器（Chrome/Edge 94+, Firefox 113+, Safari 15.4+）

### Docker Compose 一键部署

```bash
# 克隆项目
git clone <repository>
cd live-platform

# 一键启动所有服务
make docker-up

# 查看服务状态
make docker-logs

# 停止服务
make docker-down
```

### 本地开发

```bash
# 1. 安装依赖
make install-deps

# 2. 初始化目录
make init-dir

# 3. 启动PostgreSQL和MinIO（用Docker）
docker-compose up -d postgres minio createbuckets

# 4. 初始化数据库
make init-db

# 5. 运行服务
make run
```

### 访问地址

| 服务 | 地址 |
|------|------|
| 推流端 | http://localhost:8080/pusher/pusher.html |
| 播放器 | http://localhost:8080/player/player.html |
| API文档 | http://localhost:8080/api/v1/ |
| 健康检查 | http://localhost:8080/health |
| MinIO控制台 | http://localhost:9001 |
| MinIO API | http://localhost:9000 |

## API 文档

### 房间管理

| 方法 | 端点 | 说明 |
|------|------|------|
| POST | `/api/v1/rooms` | 创建房间 |
| GET | `/api/v1/rooms` | 获取房间列表 |
| GET | `/api/v1/rooms/{roomId}` | 获取房间详情 |
| PUT | `/api/v1/rooms/{roomId}` | 更新房间信息 |
| DELETE | `/api/v1/rooms/{roomId}` | 删除房间 |
| POST | `/api/v1/rooms/{roomId}/start` | 开始直播 |
| POST | `/api/v1/rooms/{roomId}/end` | 结束直播 |
| GET | `/api/v1/rooms/{roomId}/stream-key` | 获取推流密钥 |

### 观看统计

| 方法 | 端点 | 说明 |
|------|------|------|
| GET | `/api/v1/stats/rooms/{roomId}/current` | 当前直播统计 |
| GET | `/api/v1/stats/rooms/{roomId}/daily` | 按天统计 |
| GET | `/api/v1/stats/rooms/{roomId}/viewers` | 观看者列表 |
| GET | `/api/v1/stats/quality-switches` | 码率切换日志 |
| GET | `/api/v1/stats/overview` | 系统概览统计 |
| POST | `/api/v1/stats/view/join` | 用户加入观看 |
| POST | `/api/v1/stats/view/heartbeat` | 观看心跳 |
| POST | `/api/v1/stats/view/leave` | 用户离开 |

### ABR自适应码率

| 方法 | 端点 | 说明 |
|------|------|------|
| POST | `/api/v1/abr/bandwidth` | 客户端带宽上报 |
| GET | `/api/v1/abr/decision` | 获取码率决策 |
| GET | `/api/v1/abr/quality-levels` | 获取质量等级列表 |

### 录制管理

| 方法 | 端点 | 说明 |
|------|------|------|
| POST | `/api/v1/recording/start` | 开始录制 |
| POST | `/api/v1/recording/stop` | 停止录制 |
| GET | `/api/v1/recording/active` | 活跃录制列表 |
| GET | `/api/v1/recording/list` | 录制列表 |
| GET | `/api/v1/recording/{id}` | 录制详情 |
| DELETE | `/api/v1/recording/{id}` | 删除录制 |
| GET | `/api/v1/recording/{id}/play-url` | 获取播放URL |

### WHIP推流

| 方法 | 端点 | 说明 |
|------|------|------|
| POST | `/api/whip/{roomId}` | 发送SDP Offer |
| PATCH | `/api/whip/{roomId}/{sessionId}` | ICE候选中继 |
| DELETE | `/api/whip/{roomId}/{sessionId}` | 结束推流 |

### 流媒体播放

| 协议 | 地址 | 说明 |
|------|------|------|
| HLS | `/stream/hls/{streamKey}/master.m3u8` | HLS主播放列表 |
| HLS | `/stream/hls/{streamKey}/{quality}/index.m3u8` | 指定质量播放列表 |
| LL-HLS | `/stream/hls/{streamKey}/{quality}/index.m3u8?ll=1` | 低延迟HLS |
| DASH | `/stream/dash/{streamKey}/manifest.mpd` | DASH清单 |
| FLV | `/stream/flv/{streamKey}.flv` | HTTP-FLV直播流 |

## 配置说明

主要配置文件：`config.yaml`

### WebRTC配置

```yaml
webrtc:
  ice_servers:
    - urls:
      - "stun:stun.l.google.com:19302"
  turn_server:
    enabled: true
    host: "localhost"
    port: 3478
    tcp_port: 3479
    realm: "live-platform"
    username: "admin"
    password: "admin123"
```

### 转码配置

```yaml
transcode:
  profiles:
    - name: "1080p"
      width: 1920
      height: 1080
      video_bitrate: "4000k"
      audio_bitrate: "128k"
      fps: 30
    - name: "720p"
      width: 1280
      height: 720
      video_bitrate: "2000k"
      audio_bitrate: "96k"
      fps: 30
    - name: "480p"
      width: 854
      height: 480
      video_bitrate: "800k"
      audio_bitrate: "64k"
      fps: 25
```

### HLS配置

```yaml
hls:
  enabled: true
  segment_duration: 2.0
  playlist_size: 6
  ll_hls:
    enabled: true
    part_duration: 0.2
    preload_hint: true
```

## 目录结构

```
live-platform/
├── cmd/
│   └── server/
│       └── main.go              # 主入口
├── internal/
│   ├── abr/                     # 自适应码率模块
│   ├── api/
│   │   ├── rooms/               # 房间管理API
│   │   └── stats/               # 观看统计API
│   ├── config/                  # 配置管理
│   ├── db/                      # 数据库连接
│   ├── logger/                  # 日志模块
│   ├── middleware/              # 中间件
│   ├── models/                  # 数据模型
│   ├── recording/               # 录制服务
│   ├── server/                  # HTTP服务器
│   ├── streaming/
│   │   ├── dash/                # DASH服务器
│   │   ├── flv/                 # FLV服务器
│   │   └── hls/                 # HLS服务器
│   ├── transcode/               # FFmpeg转码服务
│   └── webrtc/                  # WebRTC/WHIP服务
├── web/
│   ├── pusher/                  # 推流前端
│   │   ├── pusher.html
│   │   ├── js/pusher.js
│   │   └── css/style.css
│   └── player/                  # 播放器前端
│       ├── player.html
│       ├── js/player.js
│       └── css/style.css
├── database/
│   └── schema.sql               # 数据库Schema
├── config.yaml                  # 配置文件
├── docker-compose.yml           # Docker Compose
├── Dockerfile                   # Docker镜像
├── Makefile                     # 构建脚本
└── README.md                    # 项目文档
```

## 企业防火墙支持

### TURN over TCP

当企业内网防火墙阻断UDP时，系统会自动回退到TURN over TCP：

1. 浏览器优先尝试UDP直连
2. 如果UDP失败，自动尝试TURN UDP
3. 如果TURN UDP也失败，自动回退到TURN TCP
4. TCP端口：3479（可配置）

### 端口要求

| 端口 | 协议 | 用途 |
|------|------|------|
| 8080 | TCP | HTTP API和Web界面 |
| 3478 | UDP/TCP | STUN/TURN |
| 3479 | TCP | TURN over TCP |
| 5432 | TCP | PostgreSQL（内部） |
| 9000 | TCP | MinIO API（内部） |
| 9001 | TCP | MinIO控制台（内部） |

## 性能指标

- 单服务器支持并发推流：20+路
- 单服务器支持并发观看：1000+人
- LL-HLS端到端延迟：<3秒
- 码率切换响应时间：<1秒
- 转码CPU占用（1080p）：约2核/路

## 监控与告警

### 健康检查端点

```bash
curl http://localhost:8080/health
```

返回：
```json
{
  "status": "ok",
  "time": 1717234567,
  "services": {
    "webrtc": "running",
    "transcode": "running",
    "hls": "running",
    "dash": "running",
    "flv": "running",
    "recording": "running"
  }
}
```

### 日志位置

- 应用日志：`./logs/live-platform.log`
- 转码日志：FFmpeg输出会记录到应用日志
- 访问日志：每个HTTP请求都会记录

## 故障排查

### 推流失败

1. 检查浏览器是否有摄像头/屏幕共享权限
2. 检查是否在HTTPS或localhost环境下运行
3. 查看控制台日志中的WebRTC状态
4. 确认TURN服务器配置正确

### 播放卡顿

1. 检查网络带宽是否足够
2. 查看播放器统计面板中的缓冲状态
3. 尝试降低码率或切换协议
4. 检查服务器CPU和内存占用

### 转码失败

1. 确认FFmpeg已正确安装：`ffmpeg -version`
2. 检查转码配置是否正确
3. 查看应用日志中的FFmpeg错误输出

## 许可证

MIT License
