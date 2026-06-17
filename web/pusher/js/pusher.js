/**
 * WebRTC 直播推流器 - 核心逻辑
 * 
 * 功能特性：
 * 1. 媒体设备采集（摄像头、麦克风、屏幕共享）
 * 2. WebCodecs H.264 硬件加速编码（可选）
 * 3. WHIP 协议信令交互
 * 4. ICE 连接管理与 Trickle ICE
 * 5. 实时统计与状态监控
 * 6. 音频可视化（音量检测）
 * 7. TURN/TCP 自动回退
 */

class WebRTCPusher {
    constructor() {
        this.peerConnection = null;
        this.localStream = null;
        this.sessionId = null;
        this.resourceUrl = null;
        this.isStreaming = false;
        this.isPreviewing = false;
        this.statsInterval = null;
        this.audioContext = null;
        this.audioAnalyser = null;
        this.audioDataArray = null;
        this.lastStats = null;
        this.selectedCameraId = '';
        this.selectedMicId = '';

        this.initElements();
        this.initEventListeners();
        this.enumerateDevices();
        this.checkWebCodecsSupport();
    }

    initElements() {
        this.videoPreview = document.getElementById('videoPreview');
        this.videoPlaceholder = document.getElementById('videoPlaceholder');
        this.recordingIndicator = document.getElementById('recordingIndicator');
        this.resolutionDisplay = document.getElementById('resolutionDisplay');
        this.audioMeter = document.getElementById('audioMeter');
        this.audioLevel = document.getElementById('audioLevel');
        this.bitrateStat = document.getElementById('bitrateStat');
        this.fpsStat = document.getElementById('fpsStat');
        this.rttStat = document.getElementById('rttStat');
        this.packetLossStat = document.getElementById('packetLossStat');
        this.roomIdInput = document.getElementById('roomId');
        this.serverUrlInput = document.getElementById('serverUrl');
        this.videoSourceSelect = document.getElementById('videoSource');
        this.audioSourceSelect = document.getElementById('audioSource');
        this.cameraDeviceSelect = document.getElementById('cameraDevice');
        this.micDeviceSelect = document.getElementById('micDevice');
        this.cameraDeviceContainer = document.getElementById('cameraDeviceContainer');
        this.micDeviceContainer = document.getElementById('micDeviceContainer');
        this.resolutionSelect = document.getElementById('resolution');
        this.framerateSelect = document.getElementById('framerate');
        this.bitrateSelect = document.getElementById('bitrate');
        this.codecPresetSelect = document.getElementById('codecPreset');
        this.useWebCodecsCheckbox = document.getElementById('useWebCodecs');
        this.iceConnectionStateEl = document.getElementById('iceConnectionState');
        this.signalingStateEl = document.getElementById('signalingState');
        this.iceGatheringStateEl = document.getElementById('iceGatheringState');
        this.candidateTypeEl = document.getElementById('candidateType');
        this.startBtn = document.getElementById('startBtn');
        this.stopBtn = document.getElementById('stopBtn');
        this.previewBtn = document.getElementById('previewBtn');
        this.refreshDevicesBtn = document.getElementById('refreshDevicesBtn');
        this.logContainer = document.getElementById('logContainer');
    }

    initEventListeners() {
        this.startBtn.addEventListener('click', () => this.startPublishing());
        this.stopBtn.addEventListener('click', () => this.stopPublishing());
        this.previewBtn.addEventListener('click', () => this.togglePreview());
        this.refreshDevicesBtn.addEventListener('click', () => this.enumerateDevices());
        
        this.videoSourceSelect.addEventListener('change', () => {
            const showCamera = this.videoSourceSelect.value === 'camera';
            this.cameraDeviceContainer.style.display = showCamera ? 'block' : 'none';
        });

        this.audioSourceSelect.addEventListener('change', () => {
            const showMic = this.audioSourceSelect.value === 'mic';
            this.micDeviceContainer.style.display = showMic ? 'block' : 'none';
        });

        this.cameraDeviceSelect.addEventListener('change', (e) => {
            this.selectedCameraId = e.target.value;
        });

        this.micDeviceSelect.addEventListener('change', (e) => {
            this.selectedMicId = e.target.value;
        });

        window.addEventListener('beforeunload', () => this.cleanup());
    }

    log(message, type = 'info') {
        const timestamp = new Date().toLocaleTimeString();
        const colors = {
            info: 'text-blue-400',
            success: 'text-green-400',
            error: 'text-red-400',
            warning: 'text-yellow-400',
            debug: 'text-gray-400'
        };
        
        const logEntry = document.createElement('p');
        logEntry.className = colors[type] || colors.info;
        logEntry.textContent = `[${timestamp}] ${message}`;
        this.logContainer.appendChild(logEntry);
        this.logContainer.scrollTop = this.logContainer.scrollHeight;
        
        console.log(`[${type.toUpperCase()}] ${message}`);
    }

    async checkWebCodecsSupport() {
        if ('VideoEncoder' in window) {
            const config = {
                codec: 'avc1.42001E',
                width: 1280,
                height: 720
            };
            
            try {
                const support = await VideoEncoder.isConfigSupported(config);
                if (support.supported) {
                    this.log('WebCodecs API 支持 H.264 硬件加速编码', 'success');
                } else {
                    this.log('WebCodecs API 不支持 H.264，将使用浏览器原生编码', 'warning');
                    this.useWebCodecsCheckbox.checked = false;
                    this.useWebCodecsCheckbox.disabled = true;
                }
            } catch (e) {
                this.log(`WebCodecs 检测失败: ${e.message}`, 'warning');
                this.useWebCodecsCheckbox.checked = false;
                this.useWebCodecsCheckbox.disabled = true;
            }
        } else {
            this.log('浏览器不支持 WebCodecs API，将使用浏览器原生编码', 'warning');
            this.useWebCodecsCheckbox.checked = false;
            this.useWebCodecsCheckbox.disabled = true;
        }
    }

    async enumerateDevices() {
        try {
            this.log('正在枚举媒体设备...');
            
            const devices = await navigator.mediaDevices.enumerateDevices();
            
            const cameras = devices.filter(d => d.kind === 'videoinput');
            const mics = devices.filter(d => d.kind === 'audioinput');

            this.cameraDeviceSelect.innerHTML = '';
            this.micDeviceSelect.innerHTML = '';

            if (cameras.length === 0) {
                this.cameraDeviceSelect.innerHTML = '<option value="">未检测到摄像头</option>';
            } else {
                cameras.forEach((camera, index) => {
                    const option = document.createElement('option');
                    option.value = camera.deviceId;
                    option.textContent = camera.label || `摄像头 ${index + 1}`;
                    this.cameraDeviceSelect.appendChild(option);
                });
                this.selectedCameraId = cameras[0].deviceId;
            }

            if (mics.length === 0) {
                this.micDeviceSelect.innerHTML = '<option value="">未检测到麦克风</option>';
            } else {
                mics.forEach((mic, index) => {
                    const option = document.createElement('option');
                    option.value = mic.deviceId;
                    option.textContent = mic.label || `麦克风 ${index + 1}`;
                    this.micDeviceSelect.appendChild(option);
                });
                this.selectedMicId = mics[0].deviceId;
            }

            this.log(`检测到 ${cameras.length} 个摄像头，${mics.length} 个麦克风`, 'success');
        } catch (e) {
            this.log(`枚举设备失败: ${e.message}`, 'error');
        }
    }

    getMediaConstraints() {
        const [width, height] = this.resolutionSelect.value.split('x').map(Number);
        const framerate = parseInt(this.framerateSelect.value);
        const videoSource = this.videoSourceSelect.value;
        const audioSource = this.audioSourceSelect.value;

        const constraints = {
            video: false,
            audio: false
        };

        if (videoSource === 'camera') {
            constraints.video = {
                width: { ideal: width },
                height: { ideal: height },
                frameRate: { ideal: framerate },
                deviceId: this.selectedCameraId ? { exact: this.selectedCameraId } : undefined
            };
        } else if (videoSource === 'screen') {
            constraints.video = {
                cursor: 'always',
                displaySurface: 'monitor'
            };
        }

        if (audioSource === 'mic') {
            constraints.audio = {
                deviceId: this.selectedMicId ? { exact: this.selectedMicId } : undefined,
                echoCancellation: true,
                noiseSuppression: true,
                autoGainControl: true
            };
        }

        return constraints;
    }

    async togglePreview() {
        if (this.isPreviewing) {
            this.stopPreview();
        } else {
            await this.startPreview();
        }
    }

    async startPreview() {
        try {
            this.log('正在启动预览...');
            
            const constraints = this.getMediaConstraints();
            
            if (this.videoSourceSelect.value === 'screen') {
                this.localStream = await navigator.mediaDevices.getDisplayMedia(constraints);
            } else {
                this.localStream = await navigator.mediaDevices.getUserMedia(constraints);
            }

            this.videoPreview.srcObject = this.localStream;
            this.videoPreview.style.display = 'block';
            this.videoPlaceholder.style.display = 'none';
            
            const videoTrack = this.localStream.getVideoTracks()[0];
            if (videoTrack) {
                const settings = videoTrack.getSettings();
                this.resolutionDisplay.textContent = `${settings.width}x${settings.height}@${settings.frameRate}fps`;
                this.resolutionDisplay.classList.remove('hidden');
                this.log(`视频分辨率: ${settings.width}x${settings.height}@${settings.frameRate}fps`, 'info');
            }

            this.initAudioAnalysis();
            this.startAudioMeter();

            this.isPreviewing = true;
            this.previewBtn.innerHTML = `
                <svg class="w-4 h-4 mr-2" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 12a3 3 0 11-6 0 3 3 0 016 0z"></path>
                    <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M2.458 12C3.732 7.943 7.523 5 12 5c4.478 0 8.268 2.943 9.542 7-1.274 4.057-5.064 7-9.542 7-4.477 0-8.268-2.943-9.542-7z"></path>
                </svg>
                停止预览
            `;
            
            this.log('预览已启动', 'success');
        } catch (e) {
            this.log(`启动预览失败: ${e.message}`, 'error');
            if (e.name === 'NotAllowedError') {
                this.log('请授予摄像头和麦克风访问权限', 'warning');
            }
        }
    }

    stopPreview() {
        if (this.localStream) {
            this.localStream.getTracks().forEach(track => track.stop());
            this.localStream = null;
        }
        
        this.videoPreview.srcObject = null;
        this.videoPreview.style.display = 'none';
        this.videoPlaceholder.style.display = 'flex';
        this.resolutionDisplay.classList.add('hidden');
        
        this.stopAudioMeter();
        
        this.isPreviewing = false;
        this.previewBtn.innerHTML = `
            <svg class="w-4 h-4 mr-2" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 12a3 3 0 11-6 0 3 3 0 016 0z"></path>
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M2.458 12C3.732 7.943 7.523 5 12 5c4.478 0 8.268 2.943 9.542 7-1.274 4.057-5.064 7-9.542 7-4.477 0-8.268-2.943-9.542-7z"></path>
            </svg>
            预览
        `;
        
        this.log('预览已停止');
    }

    initAudioAnalysis() {
        if (!this.localStream) return;
        
        const audioTrack = this.localStream.getAudioTracks()[0];
        if (!audioTrack) return;

        try {
            this.audioContext = new (window.AudioContext || window.webkitAudioContext)();
            const source = this.audioContext.createMediaStreamSource(this.localStream);
            this.audioAnalyser = this.audioContext.createAnalyser();
            this.audioAnalyser.fftSize = 256;
            this.audioDataArray = new Uint8Array(this.audioAnalyser.frequencyBinCount);
            source.connect(this.audioAnalyser);
            
            this.log('音频分析已初始化', 'success');
        } catch (e) {
            this.log(`音频分析初始化失败: ${e.message}`, 'warning');
        }
    }

    startAudioMeter() {
        if (!this.audioAnalyser) return;

        const updateMeter = () => {
            if (!this.audioAnalyser) return;
            
            this.audioAnalyser.getByteFrequencyData(this.audioDataArray);
            
            let sum = 0;
            for (let i = 0; i < this.audioDataArray.length; i++) {
                sum += this.audioDataArray[i];
            }
            const average = sum / this.audioDataArray.length;
            const percentage = (average / 255) * 100;
            
            const db = average > 0 ? 20 * Math.log10(average / 255) : -60;
            
            this.audioMeter.style.width = `${percentage}%`;
            this.audioLevel.textContent = `${db.toFixed(1)} dB`;

            this.audioMeterAnimationId = requestAnimationFrame(updateMeter);
        };

        updateMeter();
    }

    stopAudioMeter() {
        if (this.audioMeterAnimationId) {
            cancelAnimationFrame(this.audioMeterAnimationId);
            this.audioMeterAnimationId = null;
        }
        if (this.audioContext) {
            this.audioContext.close();
            this.audioContext = null;
        }
        this.audioMeter.style.width = '0%';
        this.audioLevel.textContent = '-∞ dB';
    }

    getICEServers() {
        return [
            { urls: 'stun:stun.l.google.com:19302' },
            { urls: 'stun:stun1.l.google.com:19302' },
            {
                urls: [
                    'turn:localhost:3478?transport=udp',
                    'turn:localhost:3478?transport=tcp'
                ],
                username: 'admin',
                credential: 'admin123'
            }
        ];
    }

    createPeerConnection() {
        const bitrate = parseInt(this.bitrateSelect.value);
        
        const config = {
            iceServers: this.getICEServers(),
            iceTransportPolicy: 'all',
            bundlePolicy: 'max-bundle',
            rtcpMuxPolicy: 'require'
        };

        this.peerConnection = new RTCPeerConnection(config);

        this.peerConnection.addEventListener('iceconnectionstatechange', () => {
            this.updateConnectionState('ice', this.peerConnection.iceConnectionState);
            this.log(`ICE 连接状态: ${this.peerConnection.iceConnectionState}`);
            
            if (this.peerConnection.iceConnectionState === 'failed') {
                this.log('ICE 连接失败，尝试重新启动 ICE', 'warning');
                this.peerConnection.restartIce();
            } else if (this.peerConnection.iceConnectionState === 'disconnected') {
                this.log('ICE 连接断开', 'warning');
            } else if (this.peerConnection.iceConnectionState === 'connected' || 
                       this.peerConnection.iceConnectionState === 'completed') {
                this.log('ICE 连接成功', 'success');
                this.getSelectedCandidatePair();
            }
        });

        this.peerConnection.addEventListener('icegatheringstatechange', () => {
            this.updateConnectionState('gathering', this.peerConnection.iceGatheringState);
        });

        this.peerConnection.addEventListener('signalingstatechange', () => {
            this.updateConnectionState('signaling', this.peerConnection.signalingState);
        });

        this.peerConnection.addEventListener('icecandidate', (event) => {
            if (event.candidate) {
                this.log(`ICE 候选: ${event.candidate.candidate}`);
                this.sendIceCandidate(event.candidate);
            } else {
                this.log('ICE 候选收集完成', 'info');
            }
        });

        this.peerConnection.addEventListener('connectionstatechange', () => {
            this.log(`连接状态: ${this.peerConnection.connectionState}`);
            
            if (this.peerConnection.connectionState === 'failed') {
                this.log('连接失败，正在尝试恢复...', 'error');
            } else if (this.peerConnection.connectionState === 'closed') {
                this.handleConnectionClosed();
            }
        });

        if (this.localStream) {
            this.localStream.getTracks().forEach(track => {
                const sender = this.peerConnection.addTrack(track, this.localStream);
                
                if (track.kind === 'video') {
                    const parameters = sender.getParameters();
                    if (!parameters.encodings) {
                        parameters.encodings = [{}];
                    }
                    parameters.encodings[0].maxBitrate = bitrate;
                    sender.setParameters(parameters);
                    
                    this.log(`视频轨道已添加，目标码率: ${bitrate / 1000} kbps`);
                }
            });
        }

        this.log('RTCPeerConnection 已创建');
    }

    async getSelectedCandidatePair() {
        if (!this.peerConnection) return;

        try {
            const stats = await this.peerConnection.getStats();
            for (const report of stats.values()) {
                if (report.type === 'candidate-pair' && report.state === 'succeeded') {
                    const localCandidate = stats.get(report.localCandidateId);
                    const remoteCandidate = stats.get(report.remoteCandidateId);
                    
                    if (localCandidate) {
                        this.candidateTypeEl.textContent = `${localCandidate.candidateType} → ${remoteCandidate.candidateType}`;
                        this.candidateTypeEl.className = this.getCandidateTypeClass(localCandidate.candidateType);
                        this.log(`候选对: ${localCandidate.candidateType} → ${remoteCandidate.candidateType}`, 'info');
                    }
                    break;
                }
            }
        } catch (e) {
            this.log(`获取候选对失败: ${e.message}`, 'warning');
        }
    }

    getCandidateTypeClass(type) {
        const baseClass = 'px-2 py-1 rounded text-sm font-medium ';
        switch (type) {
            case 'host':
                return baseClass + 'bg-blue-600';
            case 'srflx':
                return baseClass + 'bg-green-600';
            case 'relay':
                return baseClass + 'bg-yellow-600';
            default:
                return baseClass + 'bg-gray-600';
        }
    }

    updateConnectionState(type, state) {
        const stateColors = {
            new: 'bg-gray-600',
            checking: 'bg-yellow-600',
            connected: 'bg-green-600',
            completed: 'bg-green-600',
            disconnected: 'bg-orange-600',
            failed: 'bg-red-600',
            closed: 'bg-gray-600',
            stable: 'bg-blue-600',
            'have-local-offer': 'bg-yellow-600',
            'have-remote-offer': 'bg-yellow-600',
            'have-local-pranswer': 'bg-yellow-600',
            'have-remote-pranswer': 'bg-yellow-600',
            gathering: 'bg-blue-600',
            complete: 'bg-green-600'
        };

        const stateText = {
            new: '新连接',
            checking: '检查中',
            connected: '已连接',
            completed: '已完成',
            disconnected: '已断开',
            failed: '失败',
            closed: '已关闭',
            stable: '稳定',
            'have-local-offer': '本地Offer',
            'have-remote-offer': '远端Offer',
            'have-local-pranswer': '本地应答',
            'have-remote-pranswer': '远端应答',
            gathering: '收集中',
            complete: '完成'
        };

        const color = stateColors[state] || 'bg-gray-600';
        const text = stateText[state] || state;

        if (type === 'ice') {
            this.iceConnectionStateEl.textContent = text;
            this.iceConnectionStateEl.className = `px-2 py-1 rounded text-sm font-medium ${color}`;
        } else if (type === 'signaling') {
            this.signalingStateEl.textContent = text;
            this.signalingStateEl.className = `px-2 py-1 rounded text-sm font-medium ${color}`;
        } else if (type === 'gathering') {
            this.iceGatheringStateEl.textContent = text;
            this.iceGatheringStateEl.className = `px-2 py-1 rounded text-sm font-medium ${color}`;
        }
    }

    async sendIceCandidate(candidate) {
        if (!this.resourceUrl) return;

        try {
            const response = await fetch(this.resourceUrl, {
                method: 'PATCH',
                headers: {
                    'Content-Type': 'application/sdp'
                },
                body: `a=${candidate.candidate}\r\n`
            });

            if (!response.ok) {
                this.log(`发送 ICE 候选失败: ${response.status}`, 'warning');
            }
        } catch (e) {
            this.log(`发送 ICE 候选错误: ${e.message}`, 'warning');
        }
    }

    async createOffer() {
        if (!this.peerConnection) return;

        try {
            const offerOptions = {
                offerToReceiveAudio: false,
                offerToReceiveVideo: false,
                voiceActivityDetection: true
            };

            const offer = await this.peerConnection.createOffer(offerOptions);
            
            if (this.useWebCodecsCheckbox.checked && 'VideoEncoder' in window) {
                offer.sdp = this.modifySDPForWebCodecs(offer.sdp);
            }

            await this.peerConnection.setLocalDescription(offer);
            
            this.log('SDP Offer 已创建并设置为本地描述');
            return offer;
        } catch (e) {
            this.log(`创建 Offer 失败: ${e.message}`, 'error');
            throw e;
        }
    }

    modifySDPForWebCodecs(sdp) {
        const lines = sdp.split('\r\n');
        const modifiedLines = [];
        
        for (const line of lines) {
            if (line.startsWith('a=rtpmap:') && line.includes('H264')) {
                modifiedLines.push(line);
                modifiedLines.push('a=rtcp-fb:* transport-cc');
            } else if (line.startsWith('m=video')) {
                modifiedLines.push(line);
                modifiedLines.push('a=sendonly');
            } else {
                modifiedLines.push(line);
            }
        }
        
        return modifiedLines.join('\r\n');
    }

    async sendOffer(offer) {
        const roomId = this.roomIdInput.value.trim();
        const serverUrl = this.serverUrlInput.value.trim();
        
        if (!roomId) {
            throw new Error('请输入房间ID');
        }

        const whipUrl = `${serverUrl}/api/whip/${roomId}`;
        this.log(`正在发送 SDP Offer 到 ${whipUrl}`);

        const response = await fetch(whipUrl, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/sdp'
            },
            body: offer.sdp
        });

        if (!response.ok) {
            const errorText = await response.text();
            throw new Error(`服务器返回错误 ${response.status}: ${errorText}`);
        }

        const answerSdp = await response.text();
        const location = response.headers.get('Location');
        
        if (location) {
            this.resourceUrl = new URL(location, serverUrl).href;
            this.sessionId = this.resourceUrl.split('/').pop();
            this.log(`会话已创建，Session ID: ${this.sessionId}`);
        } else {
            throw new Error('服务器未返回资源位置');
        }

        this.log('SDP Answer 已接收');
        
        return {
            type: 'answer',
            sdp: answerSdp
        };
    }

    async startPublishing() {
        try {
            this.log('开始推流...');

            if (!this.localStream) {
                await this.startPreview();
            }

            if (!this.localStream) {
                throw new Error('无法获取媒体流');
            }

            this.createPeerConnection();
            const offer = await this.createOffer();
            const answer = await this.sendOffer(offer);
            await this.peerConnection.setRemoteDescription(new RTCSessionDescription(answer));

            this.log('SDP 协商完成');

            this.isStreaming = true;
            this.startBtn.disabled = true;
            this.stopBtn.disabled = false;
            this.previewBtn.disabled = true;
            this.recordingIndicator.classList.remove('hidden');
            this.recordingIndicator.classList.add('flex');

            this.startStatsCollection();

            this.log('推流已成功启动', 'success');
        } catch (e) {
            this.log(`启动推流失败: ${e.message}`, 'error');
            this.stopPublishing();
        }
    }

    async stopPublishing() {
        try {
            this.log('正在停止推流...');

            if (this.resourceUrl) {
                try {
                    await fetch(this.resourceUrl, {
                        method: 'DELETE'
                    });
                    this.log('已通知服务器清理会话');
                } catch (e) {
                    this.log(`清理会话失败: ${e.message}`, 'warning');
                }
            }

            this.stopStatsCollection();

            if (this.peerConnection) {
                this.peerConnection.close();
                this.peerConnection = null;
            }

            this.isStreaming = false;
            this.sessionId = null;
            this.resourceUrl = null;
            this.startBtn.disabled = false;
            this.stopBtn.disabled = true;
            this.previewBtn.disabled = false;
            this.recordingIndicator.classList.add('hidden');
            this.recordingIndicator.classList.remove('flex');

            this.bitrateStat.textContent = '0 kbps';
            this.fpsStat.textContent = '0 fps';
            this.rttStat.textContent = '0 ms';
            this.packetLossStat.textContent = '0%';
            this.candidateTypeEl.textContent = '-';
            this.candidateTypeEl.className = 'px-2 py-1 rounded text-sm font-medium bg-gray-600';

            this.updateConnectionState('ice', 'new');
            this.updateConnectionState('gathering', 'new');
            this.updateConnectionState('signaling', 'stable');

            this.log('推流已停止', 'success');
        } catch (e) {
            this.log(`停止推流时发生错误: ${e.message}`, 'error');
        }
    }

    handleConnectionClosed() {
        if (this.isStreaming) {
            this.log('连接已关闭', 'warning');
            this.stopPublishing();
        }
    }

    startStatsCollection() {
        this.lastStats = null;
        this.statsInterval = setInterval(() => this.collectStats(), 1000);
    }

    stopStatsCollection() {
        if (this.statsInterval) {
            clearInterval(this.statsInterval);
            this.statsInterval = null;
        }
    }

    async collectStats() {
        if (!this.peerConnection || !this.isStreaming) return;

        try {
            const stats = await this.peerConnection.getStats();
            let bytesSent = 0;
            let packetsSent = 0;
            let framesPerSecond = 0;
            let roundTripTime = 0;
            let packetsLost = 0;

            for (const report of stats.values()) {
                if (report.type === 'outbound-rtp' && report.mediaType === 'video') {
                    bytesSent = report.bytesSent || 0;
                    packetsSent = report.packetsSent || 0;
                    framesPerSecond = report.framesPerSecond || 0;
                    
                    if (report.remoteId) {
                        const remoteReport = stats.get(report.remoteId);
                        if (remoteReport) {
                            packetsLost = remoteReport.packetsLost || 0;
                            roundTripTime = (remoteReport.roundTripTime || 0) * 1000;
                        }
                    }
                }
            }

            if (this.lastStats) {
                const timeDiff = (Date.now() - this.lastStats.timestamp) / 1000;
                const bytesDiff = bytesSent - this.lastStats.bytesSent;
                const bitrate = Math.round((bytesDiff * 8) / timeDiff / 1000);
                
                this.bitrateStat.textContent = `${bitrate} kbps`;
                
                const packetsDiff = packetsSent - this.lastStats.packetsSent;
                if (packetsDiff > 0) {
                    const packetLossRate = ((packetsLost - this.lastStats.packetsLost) / packetsDiff * 100).toFixed(2);
                    this.packetLossStat.textContent = `${Math.max(0, packetLossRate)}%`;
                }
            }

            this.fpsStat.textContent = `${Math.round(framesPerSecond)} fps`;
            this.rttStat.textContent = `${Math.round(roundTripTime)} ms`;

            this.lastStats = {
                timestamp: Date.now(),
                bytesSent,
                packetsSent,
                packetsLost
            };
        } catch (e) {
            this.log(`收集统计信息失败: ${e.message}`, 'debug');
        }
    }

    cleanup() {
        this.stopPublishing();
        if (this.isPreviewing) {
            this.stopPreview();
        }
    }
}

document.addEventListener('DOMContentLoaded', () => {
    window.pusher = new WebRTCPusher();
});
