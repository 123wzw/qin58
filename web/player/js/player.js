/**
 * 多协议视频播放器核心类
 * 支持 HLS / DASH / FLV / LL-HLS 协议
 * 包含 ABR 自适应码率、低延迟控制、统计上报等功能
 */

'use strict';

/**
 * 播放器状态枚举
 */
const PlayerState = {
    IDLE: 'idle',
    LOADING: 'loading',
    PLAYING: 'playing',
    PAUSED: 'paused',
    BUFFERING: 'buffering',
    ERROR: 'error'
};

/**
 * 协议类型枚举
 */
const ProtocolType = {
    HLS: 'hls',
    DASH: 'dash',
    FLV: 'flv',
    NATIVE: 'native'
};

/**
 * 质量等级配置
 */
const QualityLevels = [
    { id: 0, height: 1080, bitrate: 8000000, label: '1080p' },
    { id: 1, height: 720, bitrate: 4000000, label: '720p' },
    { id: 2, height: 480, bitrate: 2000000, label: '480p' },
    { id: 3, height: 360, bitrate: 1000000, label: '360p' }
];

/**
 * ABR 控制器类
 * 负责自适应码率决策、带宽估计、质量切换
 */
class ABRController {
    constructor(options) {
        this.player = options.player;
        this.streamId = options.streamId;
        this.enabled = options.enabled !== false;
        this.currentLevel = -1; // -1 表示自动
        this.targetLevel = -1;
        this.estimatedBandwidth = 0;
        this.bandwidthHistory = [];
        this.lastSwitchTime = 0;
        this.switchDebounceMs = 500;
        this.abrDecisionInterval = null;
        this.bandwidthReportInterval = null;
    }

    /**
     * 初始化 ABR 控制器
     */
    init() {
        if (!this.enabled) return;
        
        this.abrDecisionInterval = setInterval(() => {
            this.makeABRDecision();
        }, 2000);
        
        this.bandwidthReportInterval = setInterval(() => {
            this.reportBandwidth();
        }, 5000);
    }

    /**
     * 销毁 ABR 控制器
     */
    destroy() {
        if (this.abrDecisionInterval) {
            clearInterval(this.abrDecisionInterval);
            this.abrDecisionInterval = null;
        }
        if (this.bandwidthReportInterval) {
            clearInterval(this.bandwidthReportInterval);
            this.bandwidthReportInterval = null;
        }
    }

    /**
     * 获取服务端 ABR 决策
     */
    async getServerDecision() {
        try {
            const params = new URLSearchParams({
                streamId: this.streamId,
                currentBitrate: this.player.stats.currentBitrate || 0,
                estimatedBandwidth: this.estimatedBandwidth || 0,
                bufferLevel: this.player.stats.bufferDuration || 0,
                playerState: this.player.state
            });

            const response = await fetch(`/api/v1/abr/decision?${params}`, {
                method: 'GET',
                headers: { 'Content-Type': 'application/json' }
            });

            if (response.ok) {
                return await response.json();
            }
        } catch (error) {
            console.debug('[ABR] 获取服务端决策失败:', error);
        }
        return null;
    }

    /**
     * 客户端带宽估计
     */
    estimateBandwidth() {
        const player = this.player;
        
        if (player.hls && player.hls.bandwidthEstimate) {
            this.estimatedBandwidth = player.hls.bandwidthEstimate;
        } else if (player.dash && player.dash.getBandwidthEstimate) {
            this.estimatedBandwidth = player.dash.getBandwidthEstimate();
        } else if (player.stats.currentBitrate) {
            this.estimatedBandwidth = player.stats.currentBitrate * 1.2;
        }

        this.bandwidthHistory.push(this.estimatedBandwidth);
        if (this.bandwidthHistory.length > 10) {
            this.bandwidthHistory.shift();
        }

        if (this.bandwidthHistory.length > 0) {
            const avg = this.bandwidthHistory.reduce((a, b) => a + b, 0) / this.bandwidthHistory.length;
            this.estimatedBandwidth = avg;
        }

        return this.estimatedBandwidth;
    }

    /**
     * 上报带宽数据
     */
    async reportBandwidth() {
        try {
            await fetch('/api/v1/abr/bandwidth', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({
                    streamId: this.streamId,
                    measuredBandwidth: this.estimatedBandwidth,
                    timestamp: Date.now(),
                    bufferLevel: this.player.stats.bufferDuration,
                    currentBitrate: this.player.stats.currentBitrate
                })
            });
        } catch (error) {
            console.debug('[ABR] 带宽上报失败:', error);
        }
    }

    /**
     * 做出 ABR 决策
     */
    async makeABRDecision() {
        if (!this.enabled || this.currentLevel !== -1) return;

        this.estimateBandwidth();

        let decision = await this.getServerDecision();
        
        if (!decision) {
            decision = this.makeLocalDecision();
        }

        if (decision && decision.targetLevel !== undefined) {
            await this.switchQuality(decision.targetLevel, decision.reason || 'abr');
        }
    }

    /**
     * 本地 ABR 决策（当服务端不可用时）
     */
    makeLocalDecision() {
        const buffer = this.player.stats.bufferDuration || 0;
        const bandwidth = this.estimatedBandwidth;
        const currentBitrate = this.player.stats.currentBitrate || 0;

        if (buffer < 0.5) {
            return { targetLevel: QualityLevels.length - 1, reason: 'buffer_empty' };
        }
        
        if (buffer < 1.0) {
            return { targetLevel: Math.min(this.player.currentQualityLevel + 1, QualityLevels.length - 1), reason: 'buffer_low' };
        }

        if (bandwidth > 0) {
            for (let i = 0; i < QualityLevels.length; i++) {
                const level = QualityLevels[i];
                if (bandwidth >= level.bitrate * 1.2) {
                    return { targetLevel: i, reason: 'bandwidth_sufficient' };
                }
            }
        }

        if (currentBitrate > 0 && bandwidth > currentBitrate * 1.5 && buffer > 3) {
            return { targetLevel: Math.max(this.player.currentQualityLevel - 1, 0), reason: 'bandwidth_high' };
        }

        return null;
    }

    /**
     * 设置质量等级
     */
    async setQuality(level) {
        this.currentLevel = level;
        if (level === -1) {
            this.enableABR();
        } else {
            this.disableABR();
            await this.switchQuality(level, 'manual');
        }
    }

    /**
     * 启用 ABR
     */
    enableABR() {
        this.enabled = true;
        this.currentLevel = -1;
        
        if (this.player.hls) {
            this.player.hls.currentLevel = -1;
        }
        if (this.player.dash) {
            this.player.dash.updateSettings({ 'streaming': { 'abr': { 'autoSwitchBitrate': { 'video': true } } } });
        }
    }

    /**
     * 禁用 ABR
     */
    disableABR() {
        if (this.player.hls) {
            this.player.hls.currentLevel = this.currentLevel;
        }
        if (this.player.dash) {
            this.player.dash.updateSettings({ 'streaming': { 'abr': { 'autoSwitchBitrate': { 'video': false } } } });
        }
    }

    /**
     * 平滑切换质量
     */
    async switchQuality(targetLevel, reason = 'auto') {
        const now = Date.now();
        if (now - this.lastSwitchTime < this.switchDebounceMs) {
            return;
        }

        const fromLevel = this.player.currentQualityLevel;
        if (fromLevel === targetLevel) return;

        this.lastSwitchTime = now;
        this.targetLevel = targetLevel;

        const fromBitrate = QualityLevels[fromLevel]?.bitrate || 0;
        const toBitrate = QualityLevels[targetLevel]?.bitrate || 0;

        console.log(`[ABR] 切换质量: ${fromLevel} -> ${targetLevel}, 原因: ${reason}`);

        this.player.statsCollector.logQualitySwitch(fromLevel, targetLevel, fromBitrate, toBitrate, reason);

        if (this.player.hls) {
            this.player.hls.currentLevel = targetLevel;
        } else if (this.player.dash) {
            const qualities = this.player.dash.getBitrateInfoListFor('video');
            if (qualities && qualities[targetLevel]) {
                this.player.dash.setQualityFor('video', targetLevel);
            }
        } else if (this.player.flvPlayer) {
            console.warn('[ABR] FLV 协议不支持动态码率切换');
        }

        this.player.updateQualityUI();
    }
}

/**
 * 统计收集器类
 * 负责收集播放统计、发送心跳、记录事件
 */
class StatsCollector {
    constructor(options) {
        this.player = options.player;
        this.streamId = options.streamId;
        this.viewerId = this.generateViewerId();
        this.enabled = true;
        this.heartbeatInterval = null;
        this.statsUpdateInterval = null;
        this.qualitySwitches = [];
    }

    /**
     * 生成唯一观众ID
     */
    generateViewerId() {
        const stored = localStorage.getItem('viewer_id');
        if (stored) return stored;
        
        const newId = 'viewer_' + Math.random().toString(36).substr(2, 9) + '_' + Date.now();
        localStorage.setItem('viewer_id', newId);
        return newId;
    }

    /**
     * 启动统计收集
     */
    start() {
        if (!this.enabled) return;

        this.heartbeatInterval = setInterval(() => {
            this.sendHeartbeat();
        }, 30000);

        this.statsUpdateInterval = setInterval(() => {
            this.updateStats();
        }, 500);

        this.sendHeartbeat();
    }

    /**
     * 停止统计收集
     */
    stop() {
        if (this.heartbeatInterval) {
            clearInterval(this.heartbeatInterval);
            this.heartbeatInterval = null;
        }
        if (this.statsUpdateInterval) {
            clearInterval(this.statsUpdateInterval);
            this.statsUpdateInterval = null;
        }
    }

    /**
     * 更新统计数据
     */
    updateStats() {
        const stats = this.player.stats;
        const video = this.player.video;
        const now = performance.now();

        if (!video) return;

        stats.bufferDuration = video.buffered.length > 0 
            ? video.buffered.end(video.buffered.length - 1) - video.currentTime 
            : 0;

        if (this.player.hls) {
            stats.currentBitrate = this.player.hls.currentLevel > -1 
                ? (this.player.hls.levels[this.player.hls.currentLevel]?.bitrate || 0) / 1000000 
                : 0;
        } else if (this.player.dash) {
            const dash = this.player.dash;
            const qualities = dash.getBitrateInfoListFor('video');
            const currentQuality = dash.getQualityFor('video');
            stats.currentBitrate = qualities && qualities[currentQuality] 
                ? qualities[currentQuality].bitrate / 1000000 
                : 0;
        }

        if (video.videoWidth && video.videoHeight) {
            stats.currentResolution = {
                width: video.videoWidth,
                height: video.videoHeight
            };
        }

        if (video.getVideoPlaybackQuality) {
            const vq = video.getVideoPlaybackQuality();
            stats.droppedFrames = vq.droppedVideoFrames;
            stats.totalFrames = vq.totalVideoFrames;
        }

        stats.playbackRate = video.playbackRate;

        if (this.player.isLive && this.player.hls) {
            const hls = this.player.hls;
            if (hls.media && hls.media.currentTime && hls.latency) {
                stats.latency = hls.latency;
            }
        }

        this.player.updateStatsUI();
    }

    /**
     * 获取当前统计数据
     */
    getStats() {
        return { ...this.player.stats };
    }

    /**
     * 发送观看心跳
     */
    async sendHeartbeat() {
        try {
            await fetch('/api/v1/stats/view/heartbeat', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({
                    streamId: this.streamId,
                    viewerId: this.viewerId,
                    playbackTime: this.player.video?.currentTime || 0,
                    bufferHealth: this.player.stats.bufferDuration || 0,
                    playerState: this.player.state
                })
            });
        } catch (error) {
            console.debug('[Stats] 心跳发送失败:', error);
        }
    }

    /**
     * 记录码率切换日志
     */
    async logQualitySwitch(fromLevel, toLevel, fromBitrate, toBitrate, reason) {
        const log = {
            streamId: this.streamId,
            fromLevel,
            toLevel,
            fromBitrate,
            toBitrate,
            reason,
            timestamp: Date.now(),
            bufferBefore: this.player.stats.bufferDuration || 0
        };

        this.qualitySwitches.push(log);
        if (this.qualitySwitches.length > 100) {
            this.qualitySwitches.shift();
        }

        try {
            await fetch('/api/v1/stats/quality-switch', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify(log)
            });
        } catch (error) {
            console.debug('[Stats] 质量切换日志上报失败:', error);
        }
    }
}

/**
 * 视频播放器主类
 */
class VideoPlayer {
    constructor(options) {
        this.options = {
            videoElement: 'videoPlayer',
            container: 'videoContainer',
            streamId: 'stream1',
            autoPlay: false,
            lowLatency: true,
            abrEnabled: true,
            ...options
        };

        this.video = document.getElementById(this.options.videoElement);
        this.container = document.getElementById(this.options.container);
        
        if (!this.video) {
            throw new Error('视频元素未找到');
        }

        this.state = PlayerState.IDLE;
        this.protocol = ProtocolType.HLS;
        this.currentQualityLevel = -1;
        this.isLive = true;
        this.lowLatencyEnabled = this.options.lowLatency;
        
        this.hls = null;
        this.dash = null;
        this.flvPlayer = null;
        
        this.sourceUrl = null;
        this.reconnectAttempts = 0;
        this.maxReconnectAttempts = 5;
        this.reconnectDelay = 1000;
        
        this.stats = {
            currentBitrate: 0,
            estimatedBandwidth: 0,
            bufferDuration: 0,
            currentResolution: { width: 0, height: 0 },
            latency: 0,
            droppedFrames: 0,
            totalFrames: 0,
            playbackRate: 1.0
        };

        this.abrController = new ABRController({
            player: this,
            streamId: this.options.streamId,
            enabled: this.options.abrEnabled
        });

        this.statsCollector = new StatsCollector({
            player: this,
            streamId: this.options.streamId
        });

        this.init();
    }

    /**
     * 初始化播放器
     */
    init() {
        console.log('[Player] 初始化播放器');
        this.detectBrowserSupport();
        this.bindEvents();
        this.abrController.init();
        this.statsCollector.start();
        this.updateLowLatencyUI();
    }

    /**
     * 检测浏览器支持
     */
    detectBrowserSupport() {
        this.support = {
            hls: window.Hls && Hls.isSupported(),
            dash: window.dashjs,
            flv: window.flvjs && flvjs.isSupported(),
            nativeHls: this.video.canPlayType('application/vnd.apple.mpegurl') !== '',
            nativeMp4: this.video.canPlayType('video/mp4') !== ''
        };

        console.log('[Player] 浏览器支持检测:', this.support);
    }

    /**
     * 自动选择最佳协议
     */
    autoSelectProtocol() {
        if (this.support.hls) {
            return ProtocolType.HLS;
        } else if (this.support.dash) {
            return ProtocolType.DASH;
        } else if (this.support.flv) {
            return ProtocolType.FLV;
        } else if (this.support.nativeHls) {
            return ProtocolType.HLS;
        }
        return ProtocolType.NATIVE;
    }

    /**
     * 从URL检测协议
     */
    detectProtocolFromUrl(url) {
        if (url.includes('.m3u8')) return ProtocolType.HLS;
        if (url.includes('.mpd')) return ProtocolType.DASH;
        if (url.includes('.flv')) return ProtocolType.FLV;
        return ProtocolType.NATIVE;
    }

    /**
     * 加载视频源
     */
    async load(sourceUrl, protocol = null) {
        console.log(`[Player] 加载视频源: ${sourceUrl}, 协议: ${protocol || 'auto'}`);
        
        this.sourceUrl = sourceUrl;
        this.reconnectAttempts = 0;
        this.setState(PlayerState.LOADING);
        this.showLoading('正在加载视频...');

        if (!protocol) {
            protocol = this.detectProtocolFromUrl(sourceUrl);
        }

        this.protocol = protocol;
        this.updateProtocolUI();

        try {
            await this.loadWithProtocol(sourceUrl, protocol);
        } catch (error) {
            console.error(`[Player] 使用 ${protocol} 加载失败:`, error);
            this.handleLoadError(error, sourceUrl, protocol);
        }
    }

    /**
     * 使用指定协议加载
     */
    async loadWithProtocol(sourceUrl, protocol) {
        this.destroyCurrentPlayer();

        switch (protocol) {
            case ProtocolType.HLS:
                await this.loadHLS(sourceUrl);
                break;
            case ProtocolType.DASH:
                await this.loadDASH(sourceUrl);
                break;
            case ProtocolType.FLV:
                await this.loadFLV(sourceUrl);
                break;
            case ProtocolType.NATIVE:
            default:
                await this.loadNative(sourceUrl);
                break;
        }
    }

    /**
     * 加载 HLS 流
     */
    async loadHLS(sourceUrl) {
        if (!this.support.hls && !this.support.nativeHls) {
            throw new Error('浏览器不支持 HLS');
        }

        if (this.support.hls) {
            const hlsConfig = {
                enableWorker: true,
                lowLatencyMode: this.lowLatencyEnabled,
                liveSyncDuration: this.lowLatencyEnabled ? 3.0 : 10.0,
                liveMaxLatencyDuration: this.lowLatencyEnabled ? 5.0 : 30.0,
                maxBufferLength: this.lowLatencyEnabled ? 5.0 : 30.0,
                maxBufferSize: 60 * 1000 * 1000,
                liveSyncPlaybackRate: 1.0,
                maxLiveSyncPlaybackRate: 1.4,
                liveDurationInfinity: true,
                enableWorker: true,
                backBufferLength: 90,
            };

            this.hls = new Hls(hlsConfig);
            this.hls.loadSource(sourceUrl);
            this.hls.attachMedia(this.video);

            this.hls.on(Hls.Events.MANIFEST_PARSED, (event, data) => {
                console.log('[HLS] 清单解析完成, 质量等级:', data.levels.length);
                this.hideLoading();
                if (this.options.autoPlay) {
                    this.play();
                }
                this.updateQualityMenu(data.levels);
            });

            this.hls.on(Hls.Events.LEVEL_SWITCHED, (event, data) => {
                console.log(`[HLS] 质量切换到等级 ${data.level}`);
                this.currentQualityLevel = data.level;
                this.updateQualityUI();
            });

            this.hls.on(Hls.Events.ERROR, (event, data) => {
                console.error('[HLS] 错误:', data);
                if (data.fatal) {
                    this.handleFatalError(data);
                }
            });

            this.hls.on(Hls.Events.FRAG_BUFFERED, () => {
                if (this.lowLatencyEnabled) {
                    this.adjustPlaybackRateForLatency();
                }
            });

        } else {
            this.video.src = sourceUrl;
            this.video.addEventListener('loadedmetadata', () => {
                this.hideLoading();
                if (this.options.autoPlay) {
                    this.play();
                }
            });
        }
    }

    /**
     * 加载 DASH 流
     */
    async loadDASH(sourceUrl) {
        if (!this.support.dash) {
            throw new Error('浏览器不支持 DASH');
        }

        this.dash = dashjs.MediaPlayer().create();
        this.dash.initialize(this.video, sourceUrl, this.options.autoPlay);
        
        const dashConfig = {
            'streaming': {
                'lowLatencyEnabled': this.lowLatencyEnabled,
                'liveDelay': this.lowLatencyEnabled ? 3.0 : 10.0,
                'bufferTimeAtTopQuality': 30,
                'bufferTimeAtTopQualityLongForm': 60,
                'abr': {
                    'autoSwitchBitrate': { 'video': true, 'audio': true },
                    'useBufferOccupancyABR': true,
                    'maxBitrate': { 'video': -1, 'audio': -1 },
                    'minBitrate': { 'video': -1, 'audio': -1 }
                }
            }
        };

        this.dash.updateSettings(dashConfig);

        this.dash.on(dashjs.MediaPlayer.events.STREAM_INITIALIZED, () => {
            console.log('[DASH] 流初始化完成');
            this.hideLoading();
            const qualities = this.dash.getBitrateInfoListFor('video');
            this.updateQualityMenu(qualities);
        });

        this.dash.on(dashjs.MediaPlayer.events.QUALITY_CHANGE_RENDERED, (e) => {
            console.log(`[DASH] 质量切换到等级 ${e.newQuality}`);
            this.currentQualityLevel = e.newQuality;
            this.updateQualityUI();
        });

        this.dash.on(dashjs.MediaPlayer.events.ERROR, (e) => {
            console.error('[DASH] 错误:', e);
            if (e.fatal) {
                this.handleFatalError(e);
            }
        });
    }

    /**
     * 加载 FLV 流
     */
    async loadFLV(sourceUrl) {
        if (!this.support.flv) {
            throw new Error('浏览器不支持 FLV');
        }

        this.flvPlayer = flvjs.createPlayer({
            type: 'flv',
            url: sourceUrl,
            isLive: true,
            hasAudio: true,
            hasVideo: true
        }, {
            enableStashBuffer: !this.lowLatencyEnabled,
            stashInitialSize: this.lowLatencyEnabled ? 1 : 128,
            autoCleanupSourceBuffer: true,
            autoCleanupMaxBackwardDuration: 3,
            autoCleanupMinBackwardDuration: 2,
            fixAudioTimestampGap: true,
            lazyLoad: true,
            lazyLoadMaxDuration: 5 * 60,
            deferLoadAfterSourceOpen: true,
            loadTimeout: 20000,
            retryCount: 3,
            retryDelay: 1000
        });

        this.flvPlayer.attachMediaElement(this.video);
        this.flvPlayer.load();

        this.flvPlayer.on(flvjs.Events.LOADING_COMPLETE, () => {
            console.log('[FLV] 加载完成');
            this.hideLoading();
            if (this.options.autoPlay) {
                this.play();
            }
        });

        this.flvPlayer.on(flvjs.Events.ERROR, (e, err) => {
            console.error('[FLV] 错误:', err);
            this.handleFatalError(err);
        });

        this.flvPlayer.on(flvjs.Events.STATISTICS_INFO, (info) => {
            if (info && info.speed) {
                this.stats.estimatedBandwidth = info.speed * 8;
            }
        });
    }

    /**
     * 原生 HTML5 播放
     */
    async loadNative(sourceUrl) {
        console.log('[Native] 使用原生 HTML5 视频播放');
        this.video.src = sourceUrl;
        
        this.video.addEventListener('loadedmetadata', () => {
            this.hideLoading();
            if (this.options.autoPlay) {
                this.play();
            }
        }, { once: true });

        this.video.addEventListener('error', (e) => {
            console.error('[Native] 播放错误:', e);
            this.handleFatalError(e);
        }, { once: true });
    }

    /**
     * 处理加载错误，自动降级
     */
    async handleLoadError(error, sourceUrl, failedProtocol) {
        const fallbackOrder = [ProtocolType.HLS, ProtocolType.DASH, ProtocolType.FLV, ProtocolType.NATIVE];
        const currentIndex = fallbackOrder.indexOf(failedProtocol);
        
        for (let i = currentIndex + 1; i < fallbackOrder.length; i++) {
            const nextProtocol = fallbackOrder[i];
            console.log(`[Player] 尝试降级到 ${nextProtocol}`);
            
            try {
                let newUrl = sourceUrl;
                if (nextProtocol === ProtocolType.HLS && !sourceUrl.includes('.m3u8')) {
                    newUrl = sourceUrl.replace(/\.[^.]+$/, '.m3u8');
                } else if (nextProtocol === ProtocolType.DASH && !sourceUrl.includes('.mpd')) {
                    newUrl = sourceUrl.replace(/\.[^.]+$/, '.mpd');
                } else if (nextProtocol === ProtocolType.FLV && !sourceUrl.includes('.flv')) {
                    newUrl = sourceUrl.replace(/\.[^.]+$/, '.flv');
                }

                await this.loadWithProtocol(newUrl, nextProtocol);
                this.protocol = nextProtocol;
                this.updateProtocolUI();
                return;
            } catch (e) {
                console.warn(`[Player] ${nextProtocol} 也失败了:`, e);
                continue;
            }
        }

        this.setState(PlayerState.ERROR);
        this.hideLoading();
        this.showError('无法播放视频，请检查网络连接或刷新页面');
    }

    /**
     * 处理致命错误
     */
    handleFatalError(error) {
        console.error('[Player] 致命错误:', error);
        this.reconnect();
    }

    /**
     * 自动重连
     */
    async reconnect() {
        if (this.reconnectAttempts >= this.maxReconnectAttempts) {
            this.setState(PlayerState.ERROR);
            this.showError('连接失败次数过多，请手动刷新重试');
            return;
        }

        this.reconnectAttempts++;
        const delay = this.reconnectDelay * Math.pow(2, this.reconnectAttempts - 1);
        
        console.log(`[Player] 尝试重连 (${this.reconnectAttempts}/${this.maxReconnectAttempts}), ${delay}ms 后...`);
        this.showLoading(`连接中断，正在重连 (${this.reconnectAttempts}/${this.maxReconnectAttempts})...`);
        this.setState(PlayerState.LOADING);

        setTimeout(async () => {
            if (this.sourceUrl) {
                try {
                    await this.load(this.sourceUrl, this.protocol);
                } catch (e) {
                    console.error('[Player] 重连失败:', e);
                }
            }
        }, delay);
    }

    /**
     * 销毁当前播放器实例
     */
    destroyCurrentPlayer() {
        if (this.hls) {
            this.hls.destroy();
            this.hls = null;
        }
        if (this.dash) {
            this.dash.reset();
            this.dash = null;
        }
        if (this.flvPlayer) {
            this.flvPlayer.destroy();
            this.flvPlayer = null;
        }
        this.video.removeAttribute('src');
        this.video.load();
    }

    /**
     * 播放
     */
    async play() {
        try {
            await this.video.play();
            this.setState(PlayerState.PLAYING);
            this.updatePlayPauseUI();
            this.hideBigPlayBtn();
        } catch (error) {
            console.warn('[Player] 自动播放被阻止:', error);
            this.showBigPlayBtn();
        }
    }

    /**
     * 暂停
     */
    pause() {
        this.video.pause();
        this.setState(PlayerState.PAUSED);
        this.updatePlayPauseUI();
        this.showBigPlayBtn();
    }

    /**
     * 切换播放/暂停
     */
    togglePlayPause() {
        if (this.video.paused) {
            this.play();
        } else {
            this.pause();
        }
    }

    /**
     * 设置音量
     */
    setVolume(volume) {
        this.video.volume = Math.max(0, Math.min(1, volume));
        this.video.muted = this.video.volume === 0;
        this.updateVolumeUI();
    }

    /**
     * 切换静音
     */
    toggleMute() {
        this.video.muted = !this.video.muted;
        if (!this.video.muted && this.video.volume === 0) {
            this.video.volume = 0.5;
        }
        this.updateVolumeUI();
    }

    /**
     * 切换全屏
     */
    toggleFullscreen() {
        if (!document.fullscreenElement) {
            this.container.requestFullscreen?.() || 
            this.container.webkitRequestFullscreen?.() ||
            this.container.msRequestFullscreen?.();
        } else {
            document.exitFullscreen?.() ||
            document.webkitExitFullscreen?.() ||
            document.msExitFullscreen?.();
        }
    }

    /**
     * 切换低延迟模式
     */
    toggleLowLatency(enable) {
        this.lowLatencyEnabled = enable !== undefined ? enable : !this.lowLatencyEnabled;
        
        if (this.hls) {
            this.hls.destroy();
            this.hls = null;
            if (this.sourceUrl) {
                this.load(this.sourceUrl, ProtocolType.HLS);
            }
        } else if (this.dash) {
            this.dash.updateSettings({
                'streaming': {
                    'lowLatencyEnabled': this.lowLatencyEnabled,
                    'liveDelay': this.lowLatencyEnabled ? 3.0 : 10.0
                }
            });
        }

        this.updateLowLatencyUI();
    }

    /**
     * 跳转到指定时间点
     */
    jumpTo(seconds) {
        if (!this.video || !isFinite(seconds)) return;
        
        const clampedSeconds = Math.max(0, Math.min(seconds, this.video.duration || seconds));
        this.video.currentTime = clampedSeconds;
        
        if (this.video.paused) {
            this.play();
        }
        
        console.log(`[Player] 跳转到 ${this.formatTime(clampedSeconds)}`);
    }

    /**
     * 调整播放速度以追赶延迟
     */
    adjustPlaybackRateForLatency() {
        if (!this.lowLatencyEnabled || !this.hls) return;

        const latency = this.hls.latency;
        const targetLatency = 3.0;
        const maxLatency = 5.0;

        if (latency > maxLatency) {
            const speed = Math.min(1.4, 1.0 + (latency - targetLatency) * 0.1);
            this.video.playbackRate = speed;
            console.log(`[LL-HLS] 延迟过高 (${latency.toFixed(2)}s), 加速播放到 ${speed.toFixed(2)}x`);
        } else if (latency < targetLatency - 0.5) {
            const speed = Math.max(0.9, 1.0 - (targetLatency - latency) * 0.1);
            this.video.playbackRate = speed;
            console.log(`[LL-HLS] 延迟过低 (${latency.toFixed(2)}s), 减速播放到 ${speed.toFixed(2)}x`);
        } else {
            this.video.playbackRate = 1.0;
        }
    }

    /**
     * 设置协议
     */
    async setProtocol(protocol) {
        if (this.protocol === protocol) return;
        
        if (this.sourceUrl) {
            let newUrl = this.sourceUrl;
            const extMap = {
                [ProtocolType.HLS]: '.m3u8',
                [ProtocolType.DASH]: '.mpd',
                [ProtocolType.FLV]: '.flv'
            };
            
            if (extMap[protocol]) {
                newUrl = this.sourceUrl.replace(/\.[^.]+$/, extMap[protocol]);
            }
            
            await this.load(newUrl, protocol);
        }
    }

    /**
     * 设置质量等级
     */
    async setQuality(level) {
        this.currentQualityLevel = level;
        await this.abrController.setQuality(level);
        this.updateQualityUI();
    }

    /**
     * 设置播放状态
     */
    setState(state) {
        this.state = state;
        this.updateStateUI();
    }

    /**
     * 销毁播放器
     */
    destroy() {
        console.log('[Player] 销毁播放器');
        this.abrController.destroy();
        this.statsCollector.stop();
        this.destroyCurrentPlayer();
    }

    /**
     * 显示加载动画
     */
    showLoading(text) {
        const overlay = document.getElementById('loadingOverlay');
        const loadingText = document.getElementById('loadingText');
        if (overlay) {
            overlay.classList.remove('hidden');
        }
        if (loadingText && text) {
            loadingText.textContent = text;
        }
    }

    /**
     * 隐藏加载动画
     */
    hideLoading() {
        const overlay = document.getElementById('loadingOverlay');
        if (overlay) {
            overlay.classList.add('hidden');
        }
    }

    /**
     * 显示错误信息
     */
    showError(message) {
        const overlay = document.getElementById('loadingOverlay');
        const loadingText = document.getElementById('loadingText');
        if (overlay) {
            overlay.classList.remove('hidden');
            overlay.querySelector('.animate-spin')?.classList.add('hidden');
        }
        if (loadingText) {
            loadingText.textContent = message;
            loadingText.classList.add('text-danger');
        }
    }

    /**
     * 显示大播放按钮
     */
    showBigPlayBtn() {
        const btn = document.getElementById('bigPlayBtn');
        if (btn) btn.classList.remove('hidden');
    }

    /**
     * 隐藏大播放按钮
     */
    hideBigPlayBtn() {
        const btn = document.getElementById('bigPlayBtn');
        if (btn) btn.classList.add('hidden');
    }

    /**
     * 绑定事件
     */
    bindEvents() {
        const self = this;

        this.video.addEventListener('play', () => {
            this.setState(PlayerState.PLAYING);
            this.updatePlayPauseUI();
            this.hideBigPlayBtn();
        });

        this.video.addEventListener('pause', () => {
            if (this.state !== PlayerState.BUFFERING) {
                this.setState(PlayerState.PAUSED);
            }
            this.updatePlayPauseUI();
        });

        this.video.addEventListener('waiting', () => {
            this.setState(PlayerState.BUFFERING);
            this.showLoading('缓冲中...');
        });

        this.video.addEventListener('playing', () => {
            this.setState(PlayerState.PLAYING);
            this.hideLoading();
            this.reconnectAttempts = 0;
        });

        this.video.addEventListener('ended', () => {
            if (this.isLive) {
                this.reconnect();
            }
        });

        document.getElementById('playPauseBtn')?.addEventListener('click', () => {
            this.togglePlayPause();
        });

        document.getElementById('bigPlayBtn')?.addEventListener('click', () => {
            this.play();
        });

        document.getElementById('muteBtn')?.addEventListener('click', () => {
            this.toggleMute();
        });

        document.getElementById('volumeSlider')?.addEventListener('input', (e) => {
            this.setVolume(e.target.value / 100);
        });

        document.getElementById('fullscreenBtn')?.addEventListener('click', () => {
            this.toggleFullscreen();
        });

        document.addEventListener('fullscreenchange', () => {
            this.updateFullscreenUI();
        });

        document.getElementById('lowLatencyBtn')?.addEventListener('click', () => {
            this.toggleLowLatency();
        });

        document.getElementById('statsToggleBtn')?.addEventListener('click', () => {
            this.toggleStatsPanel();
        });

        document.getElementById('closeStatsBtn')?.addEventListener('click', () => {
            this.toggleStatsPanel(false);
        });

        document.getElementById('protocolBtn')?.addEventListener('click', (e) => {
            e.stopPropagation();
            this.toggleMenu('protocolMenu');
        });

        document.getElementById('qualityBtn')?.addEventListener('click', (e) => {
            e.stopPropagation();
            this.toggleMenu('qualityMenu');
        });

        document.querySelectorAll('.protocol-option').forEach(btn => {
            btn.addEventListener('click', (e) => {
                const protocol = e.currentTarget.dataset.protocol;
                this.setProtocol(protocol);
                this.hideMenu('protocolMenu');
            });
        });

        document.querySelectorAll('.quality-option').forEach(btn => {
            btn.addEventListener('click', (e) => {
                const level = parseInt(e.currentTarget.dataset.level);
                this.setQuality(level);
                this.hideMenu('qualityMenu');
            });
        });

        document.addEventListener('click', () => {
            this.hideMenu('protocolMenu');
            this.hideMenu('qualityMenu');
        });

        document.getElementById('loadBtn')?.addEventListener('click', () => {
            const url = document.getElementById('streamUrl').value;
            const streamId = document.getElementById('streamId').value;
            if (streamId) {
                this.statsCollector.streamId = streamId;
                this.abrController.streamId = streamId;
            }
            if (url) {
                this.load(url);
            }
        });

        document.getElementById('reconnectBtn')?.addEventListener('click', () => {
            this.reconnectAttempts = 0;
            if (this.sourceUrl) {
                this.load(this.sourceUrl, this.protocol);
            }
        });

        const progressContainer = document.getElementById('progressContainer');
        if (progressContainer) {
            progressContainer.addEventListener('click', (e) => {
                if (!this.isLive) {
                    const rect = progressContainer.getBoundingClientRect();
                    const pos = (e.clientX - rect.left) / rect.width;
                    this.video.currentTime = pos * this.video.duration;
                }
            });

            progressContainer.addEventListener('mousemove', (e) => {
                if (!this.isLive) {
                    const rect = progressContainer.getBoundingClientRect();
                    const pos = (e.clientX - rect.left) / rect.width;
                    const tooltip = document.getElementById('progressTooltip');
                    if (tooltip) {
                        const time = pos * this.video.duration;
                        tooltip.style.left = `${pos * 100}%`;
                        tooltip.style.transform = 'translateX(-50%)';
                        tooltip.textContent = this.formatTime(time);
                        tooltip.style.opacity = '1';
                    }
                }
            });

            progressContainer.addEventListener('mouseleave', () => {
                const tooltip = document.getElementById('progressTooltip');
                if (tooltip) tooltip.style.opacity = '0';
            });
        }

        this.video.addEventListener('timeupdate', () => {
            this.updateProgressUI();
        });

        this.video.addEventListener('progress', () => {
            this.updateBufferUI();
        });

        const chatForm = document.getElementById('chatForm');
        if (chatForm) {
            chatForm.addEventListener('submit', (e) => {
                e.preventDefault();
                this.handleChatSubmit();
            });
        }

        this.updateViewerCount();
        setInterval(() => this.updateViewerCount(), 10000);
    }

    /**
     * 处理聊天提交
     */
    handleChatSubmit() {
        const input = document.getElementById('chatInput');
        const message = input?.value.trim();
        
        if (!message) return;

        this.addChatMessage({
            type: 'self',
            user: '我',
            message: message,
            time: new Date()
        });

        input.value = '';
    }

    /**
     * 添加聊天消息
     */
    addChatMessage(msg) {
        const container = document.getElementById('chatMessages');
        if (!container) return;

        const welcome = container.querySelector('.text-center');
        if (welcome) welcome.remove();

        const div = document.createElement('div');
        div.className = `flex ${msg.type === 'self' ? 'justify-end' : 'justify-start'}`;
        
        const time = msg.time instanceof Date 
            ? msg.time.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' })
            : '';

        div.innerHTML = `
            <div class="max-w-[80%] ${msg.type === 'self' ? 'order-2' : ''}">
                <div class="text-xs text-gray-500 mb-1 ${msg.type === 'self' ? 'text-right' : ''}">
                    ${msg.user} · ${time}
                </div>
                <div class="px-3 py-2 rounded-lg ${msg.type === 'self' 
                    ? 'bg-primary text-white rounded-br-none' 
                    : 'bg-dark-700 text-white rounded-bl-none'}">
                    ${this.escapeHtml(msg.message)}
                </div>
            </div>
        `;

        container.appendChild(div);
        container.scrollTop = container.scrollHeight;
    }

    /**
     * 更新观看人数
     */
    async updateViewerCount() {
        try {
            const response = await fetch(`/api/v1/stats/viewers?streamId=${this.options.streamId}`);
            if (response.ok) {
                const data = await response.json();
                const viewerCount = document.getElementById('viewerCount');
                const chatOnlineCount = document.getElementById('chatOnlineCount');
                if (viewerCount) viewerCount.textContent = data.count || 0;
                if (chatOnlineCount) chatOnlineCount.textContent = data.count || 0;
            }
        } catch (e) {
            const randomCount = Math.floor(Math.random() * 50) + 10;
            const viewerCount = document.getElementById('viewerCount');
            const chatOnlineCount = document.getElementById('chatOnlineCount');
            if (viewerCount) viewerCount.textContent = randomCount;
            if (chatOnlineCount) chatOnlineCount.textContent = randomCount;
        }
    }

    /**
     * 切换菜单显示
     */
    toggleMenu(menuId) {
        const menu = document.getElementById(menuId);
        if (!menu) return;
        
        const isHidden = menu.classList.contains('hidden');
        
        this.hideMenu('protocolMenu');
        this.hideMenu('qualityMenu');
        
        if (isHidden) {
            menu.classList.remove('hidden');
        }
    }

    /**
     * 隐藏菜单
     */
    hideMenu(menuId) {
        const menu = document.getElementById(menuId);
        if (menu) {
            menu.classList.add('hidden');
        }
    }

    /**
     * 切换统计面板
     */
    toggleStatsPanel(show) {
        const panel = document.getElementById('statsPanel');
        if (!panel) return;

        if (show === undefined) {
            show = panel.classList.contains('hidden');
        }

        if (show) {
            panel.classList.remove('hidden');
        } else {
            panel.classList.add('hidden');
        }
    }

    /**
     * 更新播放/暂停 UI
     */
    updatePlayPauseUI() {
        const playIcon = document.getElementById('playIcon');
        const pauseIcon = document.getElementById('pauseIcon');
        
        if (this.video.paused) {
            playIcon?.classList.remove('hidden');
            pauseIcon?.classList.add('hidden');
        } else {
            playIcon?.classList.add('hidden');
            pauseIcon?.classList.remove('hidden');
        }
    }

    /**
     * 更新音量 UI
     */
    updateVolumeUI() {
        const volumeIcon = document.getElementById('volumeIcon');
        const muteIcon = document.getElementById('muteIcon');
        const volumeSlider = document.getElementById('volumeSlider');

        if (this.video.muted || this.video.volume === 0) {
            volumeIcon?.classList.add('hidden');
            muteIcon?.classList.remove('hidden');
        } else {
            volumeIcon?.classList.remove('hidden');
            muteIcon?.classList.add('hidden');
        }

        if (volumeSlider) {
            volumeSlider.value = this.video.muted ? 0 : this.video.volume * 100;
        }
    }

    /**
     * 更新全屏 UI
     */
    updateFullscreenUI() {
        const enterIcon = document.getElementById('fullscreenEnterIcon');
        const exitIcon = document.getElementById('fullscreenExitIcon');
        
        if (document.fullscreenElement) {
            enterIcon?.classList.add('hidden');
            exitIcon?.classList.remove('hidden');
        } else {
            enterIcon?.classList.remove('hidden');
            exitIcon?.classList.add('hidden');
        }
    }

    /**
     * 更新协议 UI
     */
    updateProtocolUI() {
        const currentProtocol = document.getElementById('currentProtocol');
        const protocolBadge = document.getElementById('protocolBadge');
        
        const protocolNames = {
            [ProtocolType.HLS]: 'HLS',
            [ProtocolType.DASH]: 'DASH',
            [ProtocolType.FLV]: 'FLV',
            [ProtocolType.NATIVE]: '原生'
        };

        const name = protocolNames[this.protocol] || this.protocol;
        if (currentProtocol) currentProtocol.textContent = name;
        if (protocolBadge) protocolBadge.textContent = name;
    }

    /**
     * 更新质量 UI
     */
    updateQualityUI() {
        const currentQuality = document.getElementById('currentQuality');
        const qualityBadge = document.getElementById('qualityBadge');

        let label = '自动';
        if (this.currentQualityLevel >= 0 && QualityLevels[this.currentQualityLevel]) {
            label = QualityLevels[this.currentQualityLevel].label;
        }

        if (currentQuality) currentQuality.textContent = label;
        if (qualityBadge) qualityBadge.textContent = label;

        document.querySelectorAll('.quality-option').forEach(btn => {
            const level = parseInt(btn.dataset.level);
            const checkmark = btn.querySelector('svg');
            if (checkmark) {
                if (level === this.currentQualityLevel) {
                    checkmark.classList.remove('hidden');
                } else if (level !== -1) {
                    checkmark.classList.add('hidden');
                }
            }
        });
    }

    /**
     * 更新质量菜单
     */
    updateQualityMenu(levels) {
        if (!levels || levels.length === 0) return;

        const menu = document.getElementById('qualityMenu');
        if (!menu) return;

        const autoBtn = menu.querySelector('[data-level="-1"]');
        menu.innerHTML = '';
        if (autoBtn) menu.appendChild(autoBtn);

        levels.forEach((level, index) => {
            const btn = document.createElement('button');
            btn.className = 'quality-option w-full px-4 py-2 text-left hover:bg-dark-700 transition-colors text-sm flex items-center justify-between';
            btn.dataset.level = index;
            
            const height = level.height || (level.bitrate ? Math.round(level.bitrate / 10000) + 'k' : index);
            const bitrate = level.bitrate ? (level.bitrate / 1000000).toFixed(1) + ' Mbps' : '';
            
            btn.innerHTML = `
                <span>${height}p</span>
                <span class="text-xs text-gray-400">${bitrate}</span>
                <svg class="w-4 h-4 text-primary hidden" fill="currentColor" viewBox="0 0 24 24">
                    <path d="M12 2C6.48 2 2 6.48 2 12s4.48 10 10 10 10-4.48 10-10S17.52 2 12 2zm-2 15l-5-5 1.41-1.41L10 14.17l7.59-7.59L19 8l-9 9z"/>
                </svg>
            `;
            
            btn.addEventListener('click', () => {
                this.setQuality(index);
                this.hideMenu('qualityMenu');
            });
            
            menu.appendChild(btn);
        });
    }

    /**
     * 更新低延迟 UI
     */
    updateLowLatencyUI() {
        const indicator = document.getElementById('lowLatencyIndicator');
        const btn = document.getElementById('lowLatencyBtn');
        
        if (this.lowLatencyEnabled) {
            indicator?.classList.remove('bg-gray-500');
            indicator?.classList.add('bg-success', 'animate-pulse');
            btn?.classList.add('bg-success/20');
        } else {
            indicator?.classList.add('bg-gray-500');
            indicator?.classList.remove('bg-success', 'animate-pulse');
            btn?.classList.remove('bg-success/20');
        }
    }

    /**
     * 更新进度条 UI
     */
    updateProgressUI() {
        const progressBar = document.getElementById('progressBar');
        const timeDisplay = document.getElementById('timeDisplay');
        
        if (!this.isLive && this.video.duration) {
            const progress = (this.video.currentTime / this.video.duration) * 100;
            if (progressBar) progressBar.style.width = `${progress}%`;
            if (timeDisplay) {
                timeDisplay.textContent = `${this.formatTime(this.video.currentTime)} / ${this.formatTime(this.video.duration)}`;
            }
        } else {
            if (progressBar) progressBar.style.width = '100%';
            if (timeDisplay) timeDisplay.textContent = 'LIVE';
        }
    }

    /**
     * 更新缓冲 UI
     */
    updateBufferUI() {
        const bufferBar = document.getElementById('bufferBar');
        const bufferProgress = document.getElementById('bufferProgress');
        const bufferIndicator = document.getElementById('bufferIndicator');
        
        if (this.video.buffered.length > 0) {
            const buffered = this.video.buffered.end(this.video.buffered.length - 1);
            const duration = this.video.duration || buffered + 10;
            const bufferPercent = (buffered / duration) * 100;
            
            if (bufferBar) bufferBar.style.width = `${bufferPercent}%`;
            if (bufferProgress) {
                bufferProgress.style.width = `${Math.min(100, (this.stats.bufferDuration / 10) * 100)}%`;
            }
            if (bufferIndicator) {
                bufferIndicator.classList.remove('hidden');
            }
        }
    }

    /**
     * 更新统计 UI
     */
    updateStatsUI() {
        const stats = this.stats;

        const bitrateEl = document.getElementById('bitrateValue');
        if (bitrateEl) {
            bitrateEl.textContent = stats.currentBitrate ? stats.currentBitrate.toFixed(2) : '--';
            document.getElementById('bitrateBar')?.style.setProperty('width', `${Math.min(100, stats.currentBitrate / 10 * 100)}%`);
        }

        const bandwidthEl = document.getElementById('bandwidthValue');
        if (bandwidthEl) {
            const bwMbps = (stats.estimatedBandwidth || this.abrController.estimatedBandwidth) / 1000000;
            bandwidthEl.textContent = bwMbps ? bwMbps.toFixed(2) : '--';
            document.getElementById('bandwidthBar')?.style.setProperty('width', `${Math.min(100, bwMbps / 10 * 100)}%`);
        }

        const bufferEl = document.getElementById('bufferValue');
        if (bufferEl) {
            bufferEl.textContent = stats.bufferDuration ? stats.bufferDuration.toFixed(1) : '--';
            document.getElementById('bufferBar')?.style.setProperty('width', `${Math.min(100, stats.bufferDuration / 10 * 100)}%`);
            
            if (stats.bufferDuration < 1) {
                bufferEl.classList.add('text-danger');
            } else if (stats.bufferDuration < 3) {
                bufferEl.classList.remove('text-danger');
                bufferEl.classList.add('text-warning');
            } else {
                bufferEl.classList.remove('text-danger', 'text-warning');
            }
        }

        const latencyEl = document.getElementById('latencyValue');
        if (latencyEl) {
            latencyEl.textContent = stats.latency ? stats.latency.toFixed(2) : '--';
            document.getElementById('latencyBar')?.style.setProperty('width', `${Math.min(100, stats.latency / 10 * 100)}%`);
        }

        const resolutionEl = document.getElementById('resolutionValue');
        if (resolutionEl && stats.currentResolution.width) {
            resolutionEl.textContent = `${stats.currentResolution.width} x ${stats.currentResolution.height}`;
        }

        const frameDropEl = document.getElementById('frameDropValue');
        if (frameDropEl && stats.totalFrames > 0) {
            const dropRate = (stats.droppedFrames / stats.totalFrames * 100).toFixed(2);
            frameDropEl.textContent = `${dropRate}%`;
        }

        const speedEl = document.getElementById('speedValue');
        if (speedEl) {
            speedEl.textContent = `${stats.playbackRate.toFixed(2)}x`;
        }
    }

    /**
     * 更新状态 UI
     */
    updateStateUI() {
        const stateEl = document.getElementById('playerStateValue');
        if (!stateEl) return;

        const stateNames = {
            [PlayerState.IDLE]: '空闲',
            [PlayerState.LOADING]: '加载中',
            [PlayerState.PLAYING]: '播放中',
            [PlayerState.PAUSED]: '已暂停',
            [PlayerState.BUFFERING]: '缓冲中',
            [PlayerState.ERROR]: '错误'
        };

        const stateColors = {
            [PlayerState.IDLE]: 'text-gray-400',
            [PlayerState.LOADING]: 'text-warning',
            [PlayerState.PLAYING]: 'text-success',
            [PlayerState.PAUSED]: 'text-gray-400',
            [PlayerState.BUFFERING]: 'text-warning',
            [PlayerState.ERROR]: 'text-danger'
        };

        stateEl.textContent = stateNames[this.state] || this.state;
        stateEl.className = `text-lg font-bold ${stateColors[this.state] || ''}`;
    }

    /**
     * 格式化时间
     */
    formatTime(seconds) {
        if (!seconds || !isFinite(seconds)) return '00:00';
        const mins = Math.floor(seconds / 60);
        const secs = Math.floor(seconds % 60);
        return `${mins.toString().padStart(2, '0')}:${secs.toString().padStart(2, '0')}`;
    }

    /**
     * HTML 转义
     */
    escapeHtml(text) {
        const div = document.createElement('div');
        div.textContent = text;
        return div.innerHTML;
    }
}
