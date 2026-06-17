'use strict';

/**
 * 防抖函数
 */
function debounce(func, wait) {
    let timeout;
    return function executedFunction(...args) {
        const later = () => {
            clearTimeout(timeout);
            func(...args);
        };
        clearTimeout(timeout);
        timeout = setTimeout(later, wait);
    };
}

/**
 * 格式化时间戳
 */
function formatTime(seconds) {
    if (!seconds || !isFinite(seconds)) return '00:00';
    const mins = Math.floor(seconds / 60);
    const secs = Math.floor(seconds % 60);
    return `${mins.toString().padStart(2, '0')}:${secs.toString().padStart(2, '0')}`;
}

/**
 * 解析URL参数
 */
function getUrlParams() {
    const params = new URLSearchParams(window.location.search);
    return {
        recordingId: params.get('id') || '',
        t: params.get('t') || null,
        mode: params.get('mode') || 'replay'
    };
}

/**
 * HTML 转义
 */
function escapeHtml(text) {
    const div = document.createElement('div');
    div.textContent = text;
    return div.innerHTML;
}

/**
 * 回放播放器类
 * 继承 VideoPlayer
 */
class ReplayPlayer extends VideoPlayer {
    constructor(options) {
        super(options);
        
        this.recordingId = options.recordingId || '';
        this.recordingInfo = null;
        this.chapters = [];
        this.summary = null;
        this.subtitles = [];
        this.searchResults = [];
        this.currentChapterIndex = -1;
        this.sseConnection = null;
        
        this.apiBase = '/api/v1/ai';
        
        this.initReplay();
    }

    /**
     * 初始化回放功能
     */
    initReplay() {
        console.log('[Replay] 初始化回放播放器');
        
        this.isLive = false;
        this.loadRecordingInfo(this.recordingId);
        this.bindReplayEvents();
        this.checkTimeJump();
    }

    /**
     * 检查URL中的时间跳转参数
     */
    checkTimeJump() {
        const params = getUrlParams();
        if (params.t) {
            const seconds = parseInt(params.t, 10);
            if (!isNaN(seconds)) {
                this.video.addEventListener('loadedmetadata', () => {
                    this.jumpTo(seconds);
                }, { once: true });
            }
        }
    }

    /**
     * 绑定回放相关事件
     */
    bindReplayEvents() {
        const self = this;
        
        this.video.addEventListener('timeupdate', () => {
            this.updateCurrentChapter();
        });

        document.getElementById('exportMarkdownBtn')?.addEventListener('click', () => {
            this.exportMarkdown();
        });

        const searchInput = document.getElementById('subtitleSearch');
        if (searchInput) {
            const debouncedSearch = debounce((e) => {
                this.searchSubtitles(e.target.value);
            }, 300);
            searchInput.addEventListener('input', debouncedSearch);
        }

        document.getElementById('chaptersList')?.addEventListener('click', (e) => {
            const chapterItem = e.target.closest('[data-chapter-index]');
            if (chapterItem) {
                const index = parseInt(chapterItem.dataset.chapterIndex, 10);
                const chapter = this.chapters[index];
                if (chapter) {
                    this.jumpTo(chapter.start_time);
                }
            }
        });

        document.getElementById('subtitlesList')?.addEventListener('click', (e) => {
            const subtitleItem = e.target.closest('[data-subtitle-time]');
            if (subtitleItem) {
                const time = parseFloat(subtitleItem.dataset.subtitleTime);
                this.jumpTo(time);
            }
        });

        document.getElementById('knowledgePoints')?.addEventListener('click', (e) => {
            const pointCard = e.target.closest('[data-point-time]');
            if (pointCard) {
                const time = parseFloat(pointCard.dataset.pointTime);
                this.jumpTo(time);
            }
        });

        document.getElementById('mobileToggleBtn')?.addEventListener('click', () => {
            this.toggleMobilePanel();
        });

        document.getElementById('panelOverlay')?.addEventListener('click', () => {
            this.toggleMobilePanel(false);
        });
    }

    /**
     * 切换移动端侧边栏
     */
    toggleMobilePanel(show) {
        const sidePanel = document.getElementById('sidePanel');
        const overlay = document.getElementById('panelOverlay');
        
        if (show === undefined) {
            show = !sidePanel?.classList.contains('mobile-visible');
        }
        
        if (show) {
            sidePanel?.classList.add('mobile-visible');
            overlay?.classList.add('visible');
        } else {
            sidePanel?.classList.remove('mobile-visible');
            overlay?.classList.remove('visible');
        }
    }

    /**
     * 获取录制信息
     */
    async loadRecordingInfo(recordingID) {
        if (!recordingID) {
            this.showError('缺少录制ID');
            return;
        }

        this.showLoading('正在加载录制信息...');

        try {
            const response = await fetch(`${this.apiBase}/recording/${recordingID}`, {
                method: 'GET',
                headers: { 'Content-Type': 'application/json' }
            });

            if (response.ok) {
                this.recordingInfo = await response.json();
                this.updateRecordingUI();
                
                if (this.recordingInfo.video_url) {
                    await this.load(this.recordingInfo.video_url);
                }

                if (this.recordingInfo.task_id) {
                    this.connectProgressSSE(this.recordingInfo.task_id);
                }

                await Promise.all([
                    this.loadChapters(),
                    this.loadSummary(),
                    this.loadSubtitles()
                ]);

                this.hideLoading();
            } else {
                throw new Error('获取录制信息失败');
            }
        } catch (error) {
            console.error('[Replay] 加载录制信息失败:', error);
            this.showError('加载录制信息失败，请稍后重试');
            this.loadMockData();
        }
    }

    /**
     * 加载模拟数据（用于演示）
     */
    loadMockData() {
        console.log('[Replay] 加载模拟数据');
        
        this.recordingInfo = {
            id: 'mock_recording_001',
            title: '深度学习入门：神经网络基础',
            course_name: '人工智能实战课程',
            duration: 3600,
            video_url: '/hls/stream.m3u8',
            task_id: 'task_mock_001'
        };

        this.chapters = [
            { id: 1, title: '课程介绍与学习目标', start_time: 0, thumbnail: null },
            { id: 2, title: '神经网络的基本概念', start_time: 120, thumbnail: null },
            { id: 3, title: '感知机与激活函数', start_time: 330, thumbnail: null },
            { id: 4, title: '反向传播算法详解', start_time: 720, thumbnail: null },
            { id: 5, title: '优化器与损失函数', start_time: 1200, thumbnail: null },
            { id: 6, title: '实战：手写数字识别', start_time: 1800, thumbnail: null },
            { id: 7, title: '常见问题与调优技巧', start_time: 2700, thumbnail: null },
            { id: 8, title: '课程总结与下节预告', start_time: 3300, thumbnail: null }
        ];

        this.summary = {
            content: '本课程全面介绍了深度学习的基础知识，从神经网络的基本概念开始，逐步深入到感知机、激活函数、反向传播算法等核心内容。通过手写数字识别的实战案例，帮助学员掌握神经网络的构建和训练方法。课程还涵盖了优化器选择、损失函数设计以及模型调优等实用技巧。',
            key_points: [
                { id: 1, title: '神经网络结构', start_time: 150, end_time: 210, description: '介绍了输入层、隐藏层、输出层的结构和作用，以及神经元之间的连接方式。' },
                { id: 2, title: '激活函数', start_time: 420, end_time: 540, description: '详细讲解了Sigmoid、Tanh、ReLU等常用激活函数的特点和适用场景。' },
                { id: 3, title: '反向传播原理', start_time: 800, end_time: 950, description: '通过链式法则解释了反向传播算法的数学原理，以及如何计算梯度。' },
                { id: 4, title: '梯度下降优化', start_time: 1300, end_time: 1450, description: '介绍了SGD、Adam等优化器的工作原理，以及学习率调整策略。' },
                { id: 5, title: '实战项目', start_time: 2000, end_time: 2400, description: '使用TensorFlow构建手写数字识别模型，完整演示数据处理、模型训练和评估流程。' }
            ]
        };

        this.subtitles = Array.from({ length: 50 }, (_, i) => ({
            id: i + 1,
            start_time: i * 72,
            end_time: (i + 1) * 72,
            text: this.getMockSubtitleText(i)
        }));

        this.updateRecordingUI();
        this.renderChapters();
        this.renderSummary();
        this.renderSubtitles();
        this.hideLoading();

        setTimeout(() => {
            this.updateProgress(25, '正在检测章节');
        }, 500);
        setTimeout(() => {
            this.updateProgress(50, '正在生成字幕');
        }, 2000);
        setTimeout(() => {
            this.updateProgress(75, '正在生成摘要');
        }, 4000);
        setTimeout(() => {
            this.updateProgress(100, '处理完成');
            this.hideProgress();
        }, 6000);
    }

    /**
     * 获取模拟字幕文本
     */
    getMockSubtitleText(index) {
        const texts = [
            '大家好，欢迎来到深度学习入门课程。',
            '今天我们将学习神经网络的基础知识。',
            '首先，让我们了解一下什么是神经网络。',
            '神经网络是一种模拟人脑神经元连接方式的计算模型。',
            '它由大量的神经元相互连接而成，可以进行复杂的模式识别。',
            '在深度学习中，我们通常使用多层神经网络。',
            '每一层神经元都对输入数据进行某种变换。',
            '输入层接收原始数据，隐藏层进行特征提取。',
            '输出层最终产生我们需要的结果。',
            '激活函数在神经网络中起着非常重要的作用。',
            '它决定了神经元是否被激活，以及输出的值。',
            '常见的激活函数有Sigmoid、Tanh和ReLU等。',
            'Sigmoid函数可以将输出压缩到0到1之间。',
            'Tanh函数的输出范围是-1到1。',
            'ReLU函数是目前最常用的激活函数，计算简单且效果好。',
            '接下来我们要讲的是反向传播算法。',
            '反向传播是训练神经网络的核心算法。',
            '它通过计算损失函数对各参数的梯度来更新参数。',
            '链式法则是反向传播的数学基础。',
            '让我们通过一个简单的例子来理解反向传播。'
        ];
        return texts[index % texts.length];
    }

    /**
     * 更新录制信息UI
     */
    updateRecordingUI() {
        if (!this.recordingInfo) return;

        const titleEl = document.getElementById('replayTitle');
        if (titleEl) {
            titleEl.textContent = this.recordingInfo.title;
            document.title = `${this.recordingInfo.title} - 回放`;
        }

        const breadcrumbCourse = document.getElementById('breadcrumbCourse');
        if (breadcrumbCourse) {
            breadcrumbCourse.textContent = this.recordingInfo.course_name || '课程';
        }

        const breadcrumbTitle = document.getElementById('breadcrumbTitle');
        if (breadcrumbTitle) {
            breadcrumbTitle.textContent = this.recordingInfo.title;
        }
    }

    /**
     * 加载章节列表
     */
    async loadChapters() {
        try {
            const response = await fetch(`${this.apiBase}/recording/${this.recordingId}/chapters`, {
                method: 'GET',
                headers: { 'Content-Type': 'application/json' }
            });

            if (response.ok) {
                this.chapters = await response.json();
                this.renderChapters();
            }
        } catch (error) {
            console.warn('[Replay] 加载章节失败，使用本地数据:', error);
        }
    }

    /**
     * 渲染章节列表
     */
    renderChapters() {
        const container = document.getElementById('chaptersList');
        if (!container) return;

        if (!this.chapters || this.chapters.length === 0) {
            container.innerHTML = `
                <div class="empty-state">
                    <svg fill="none" stroke="currentColor" viewBox="0 0 24 24">
                        <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 12h6m-6 4h6m2 5H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z"/>
                    </svg>
                    <div>暂无章节信息</div>
                </div>
            `;
            return;
        }

        container.innerHTML = this.chapters.map((chapter, index) => `
            <div class="chapter-item" data-chapter-index="${index}">
                <div class="chapter-thumbnail">
                    ${chapter.thumbnail 
                        ? `<img src="${chapter.thumbnail}" alt="${escapeHtml(chapter.title)}">`
                        : `<div class="placeholder">
                            <svg fill="none" stroke="currentColor" viewBox="0 0 24 24">
                                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 10l4.553-2.276A1 1 0 0121 8.618v6.764a1 1 0 01-1.447.894L15 14M5 18h8a2 2 0 002-2V8a2 2 0 00-2-2H5a2 2 0 00-2 2v8a2 2 0 002 2z"/>
                            </svg>
                           </div>`
                    }
                </div>
                <div class="chapter-content">
                    <div class="chapter-title">${escapeHtml(chapter.title)}</div>
                    <div class="chapter-time">${formatTime(chapter.start_time)}</div>
                </div>
            </div>
        `).join('');
    }

    /**
     * 更新当前播放章节高亮
     */
    updateCurrentChapter() {
        if (!this.chapters || this.chapters.length === 0) return;

        const currentTime = this.video.currentTime;
        let newIndex = -1;

        for (let i = this.chapters.length - 1; i >= 0; i--) {
            if (currentTime >= this.chapters[i].start_time) {
                newIndex = i;
                break;
            }
        }

        if (newIndex !== this.currentChapterIndex) {
            this.currentChapterIndex = newIndex;
            this.updateChapterHighlight();
        }
    }

    /**
     * 更新章节高亮显示
     */
    updateChapterHighlight() {
        const items = document.querySelectorAll('.chapter-item');
        items.forEach((item, index) => {
            if (index === this.currentChapterIndex) {
                item.classList.add('active');
            } else {
                item.classList.remove('active');
            }
        });
    }

    /**
     * 加载摘要信息
     */
    async loadSummary() {
        try {
            const response = await fetch(`${this.apiBase}/recording/${this.recordingId}/summary`, {
                method: 'GET',
                headers: { 'Content-Type': 'application/json' }
            });

            if (response.ok) {
                this.summary = await response.json();
                this.renderSummary();
            }
        } catch (error) {
            console.warn('[Replay] 加载摘要失败:', error);
        }
    }

    /**
     * 渲染摘要和知识点
     */
    renderSummary() {
        const contentEl = document.getElementById('summaryContent');
        const pointsEl = document.getElementById('knowledgePoints');

        if (!this.summary) {
            if (contentEl) {
                contentEl.innerHTML = `
                    <div class="loading-state">
                        <div class="spinner"></div>
                        <div>AI正在生成摘要...</div>
                    </div>
                `;
            }
            return;
        }

        if (contentEl) {
            contentEl.innerHTML = `
                <p class="summary-text">${escapeHtml(this.summary.content || '暂无摘要')}</p>
            `;
        }

        if (pointsEl) {
            const keyPoints = this.summary.key_points || [];
            if (keyPoints.length === 0) {
                pointsEl.innerHTML = `
                    <div class="empty-state" style="padding: 1rem;">
                        <div>暂无关键知识点</div>
                    </div>
                `;
                return;
            }

            pointsEl.innerHTML = keyPoints.map(point => `
                <div class="knowledge-card" data-point-time="${point.start_time}">
                    <div class="knowledge-title">
                        ${escapeHtml(point.title)}
                        <span class="knowledge-time">
                            ${formatTime(point.start_time)} - ${formatTime(point.end_time)}
                        </span>
                    </div>
                    <div class="knowledge-desc">${escapeHtml(point.description || '')}</div>
                </div>
            `).join('');
        }
    }

    /**
     * 加载字幕
     */
    async loadSubtitles() {
        try {
            const response = await fetch(`${this.apiBase}/recording/${this.recordingId}/subtitles`, {
                method: 'GET',
                headers: { 'Content-Type': 'application/json' }
            });

            if (response.ok) {
                this.subtitles = await response.json();
                this.renderSubtitles();
            }
        } catch (error) {
            console.warn('[Replay] 加载字幕失败:', error);
        }
    }

    /**
     * 渲染字幕列表
     */
    renderSubtitles(subtitles = null, keyword = '') {
        const container = document.getElementById('subtitlesList');
        const infoEl = document.getElementById('searchResultsInfo');
        if (!container) return;

        const displaySubtitles = subtitles || this.subtitles;

        if (!displaySubtitles || displaySubtitles.length === 0) {
            container.innerHTML = `
                <div class="empty-state">
                    <svg fill="none" stroke="currentColor" viewBox="0 0 24 24">
                        <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M7 8h10M7 12h4m1 8l-4-4H5a2 2 0 01-2-2V6a2 2 0 012-2h14a2 2 0 012 2v8a2 2 0 01-2 2h-3l-4 4z"/>
                    </svg>
                    <div>${keyword ? '未找到匹配结果' : '暂无字幕'}</div>
                </div>
            `;
            if (infoEl) infoEl.textContent = '';
            return;
        }

        if (infoEl && keyword) {
            infoEl.textContent = `找到 ${displaySubtitles.length} 条结果`;
        } else if (infoEl) {
            infoEl.textContent = `共 ${displaySubtitles.length} 条字幕`;
        }

        container.innerHTML = displaySubtitles.map(sub => {
            let text = escapeHtml(sub.text);
            if (keyword) {
                const regex = new RegExp(`(${escapeHtml(keyword)})`, 'gi');
                text = text.replace(regex, '<span class="highlight">$1</span>');
            }
            return `
                <div class="subtitle-item" data-subtitle-time="${sub.start_time}">
                    <span class="subtitle-time">${formatTime(sub.start_time)}</span>
                    <span class="subtitle-content">${text}</span>
                </div>
            `;
        }).join('');
    }

    /**
     * 搜索字幕
     */
    searchSubtitles(keyword) {
        keyword = keyword.trim();
        
        if (!keyword) {
            this.searchResults = [];
            this.renderSubtitles();
            return;
        }

        const lowerKeyword = keyword.toLowerCase();
        this.searchResults = this.subtitles.filter(sub => 
            sub.text.toLowerCase().includes(lowerKeyword)
        );

        this.renderSubtitles(this.searchResults, keyword);
    }

    /**
     * 导出Markdown笔记
     */
    exportMarkdown() {
        if (!this.recordingInfo) {
            alert('录制信息未加载完成');
            return;
        }

        const title = this.recordingInfo.title;
        const content = this.generateMarkdown();
        const filename = `${this.recordingId}_notes.md`;

        const blob = new Blob([content], { type: 'text/markdown;charset=utf-8' });
        const url = URL.createObjectURL(blob);
        
        const a = document.createElement('a');
        a.href = url;
        a.download = filename;
        document.body.appendChild(a);
        a.click();
        document.body.removeChild(a);
        URL.revokeObjectURL(url);

        console.log(`[Replay] 已导出笔记: ${filename}`);
    }

    /**
     * 生成Markdown内容
     */
    generateMarkdown() {
        const lines = [];

        lines.push(`# 直播回放 - ${this.recordingInfo?.title || '未命名'}`);
        lines.push('');

        lines.push('## 内容摘要');
        lines.push('');
        lines.push(this.summary?.content || '暂无摘要');
        lines.push('');

        lines.push('## 章节导航');
        lines.push('');
        if (this.chapters && this.chapters.length > 0) {
            this.chapters.forEach((chapter, index) => {
                lines.push(`- [第${index + 1}章 - ${chapter.title}](#t=${chapter.start_time})`);
            });
        } else {
            lines.push('- 暂无章节信息');
        }
        lines.push('');

        lines.push('## 关键知识点');
        lines.push('');
        const keyPoints = this.summary?.key_points || [];
        if (keyPoints.length > 0) {
            keyPoints.forEach(point => {
                lines.push(`### ${point.title} (${formatTime(point.start_time)}-${formatTime(point.end_time)})`);
                lines.push('');
                lines.push(point.description || '');
                lines.push('');
            });
        } else {
            lines.push('暂无关键知识点');
            lines.push('');
        }

        lines.push('## 完整字幕');
        lines.push('');
        lines.push('| 时间 | 内容 |');
        lines.push('|------|------|');
        if (this.subtitles && this.subtitles.length > 0) {
            this.subtitles.forEach(sub => {
                const time = formatTime(sub.start_time);
                const text = sub.text.replace(/\|/g, '\\|');
                lines.push(`| ${time} | ${text} |`);
            });
        }

        return lines.join('\n');
    }

    /**
     * 连接SSE实时更新进度
     */
    connectProgressSSE(taskID) {
        if (!taskID) return;

        console.log(`[Replay] 连接SSE进度更新: ${taskID}`);

        if (this.sseConnection) {
            this.sseConnection.close();
        }

        try {
            this.sseConnection = new EventSource(`${this.apiBase}/tasks/${taskID}/progress`);

            this.sseConnection.addEventListener('progress', (event) => {
                try {
                    const data = JSON.parse(event.data);
                    this.updateProgress(data.progress || 0, data.status || '');
                    
                    if (data.progress >= 100) {
                        this.hideProgress();
                        this.refreshContent();
                    }
                } catch (e) {
                    console.error('[Replay] 解析进度数据失败:', e);
                }
            });

            this.sseConnection.addEventListener('complete', (event) => {
                console.log('[Replay] AI处理完成');
                this.hideProgress();
                this.sseConnection?.close();
                this.refreshContent();
            });

            this.sseConnection.addEventListener('error', (error) => {
                console.error('[Replay] SSE连接错误:', error);
                if (this.sseConnection?.readyState === EventSource.CLOSED) {
                    this.hideProgress();
                }
            });

        } catch (error) {
            console.error('[Replay] 创建SSE连接失败:', error);
        }
    }

    /**
     * 更新进度显示
     */
    updateProgress(percent, status) {
        const overlay = document.getElementById('progressOverlay');
        const percentEl = document.getElementById('progressPercent');
        const fillEl = document.getElementById('progressBarFill');
        const statusEl = document.getElementById('progressStatus');

        if (!overlay) return;

        overlay.classList.add('visible');
        
        if (percentEl) {
            percentEl.textContent = `${Math.round(percent)}%`;
        }
        if (fillEl) {
            fillEl.style.width = `${Math.min(100, Math.max(0, percent))}%`;
        }
        if (statusEl && status) {
            statusEl.textContent = status;
        }
    }

    /**
     * 隐藏进度条
     */
    hideProgress() {
        const overlay = document.getElementById('progressOverlay');
        if (overlay) {
            setTimeout(() => {
                overlay.classList.remove('visible');
            }, 1000);
        }
    }

    /**
     * 刷新内容（处理完成后调用）
     */
    async refreshContent() {
        console.log('[Replay] 刷新内容');
        await Promise.all([
            this.loadChapters(),
            this.loadSummary(),
            this.loadSubtitles()
        ]);
    }

    /**
     * 跳转到指定时间点（重写基类方法）
     */
    jumpTo(seconds) {
        super.jumpTo(seconds);
        
        const hash = `#t=${seconds}`;
        history.replaceState(null, '', hash);
    }

    /**
     * 销毁回放播放器
     */
    destroy() {
        if (this.sseConnection) {
            this.sseConnection.close();
            this.sseConnection = null;
        }
        super.destroy();
    }
}

/**
 * 页面初始化
 */
document.addEventListener('DOMContentLoaded', () => {
    const urlParams = getUrlParams();
    const recordingId = urlParams.recordingId || document.body.dataset.recordingId || '';

    if (!recordingId) {
        console.warn('[Replay] 未指定录制ID，使用模拟数据');
    }

    const player = new ReplayPlayer({
        videoElement: 'videoPlayer',
        container: 'videoContainer',
        streamId: 'replay_' + (recordingId || 'demo'),
        autoPlay: false,
        lowLatency: false,
        abrEnabled: true,
        recordingId: recordingId
    });

    window.replayPlayer = player;

    window.addEventListener('hashchange', () => {
        const hash = window.location.hash;
        if (hash.startsWith('#t=')) {
            const t = parseInt(hash.substring(3), 10);
            if (!isNaN(t)) {
                player.jumpTo(t);
            }
        }
    });
});
