package webrtc

import (
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v3"
	"go.uber.org/zap"
)

type PeerConnection struct {
	mu             sync.RWMutex
	id             string
	roomID         string
	pc             *webrtc.PeerConnection
	config         *Config
	forwarderMgr   *ForwarderManager
	logger         *zap.Logger
	tracks         map[string]*webrtc.TrackRemote
	createdAt      time.Time
	lastActiveAt   time.Time
	onClosed       func(peerID string)
	onFirstTrack   func(roomID string, peerID string)
	firstTrackFired bool
}

func NewPeerConnection(roomID string, config *Config, api *webrtc.API,
	forwarderMgr *ForwarderManager, logger *zap.Logger) (*PeerConnection, error) {

	pcConfig := webrtc.Configuration{
		ICEServers:   convertToPionICEServers(config.ICEServers),
		BundlePolicy: webrtc.BundlePolicyMaxBundle,
		RTCPMuxPolicy: webrtc.RTCPMuxPolicyRequire,
	}

	pc, err := api.NewPeerConnection(pcConfig)
	if err != nil {
		return nil, err
	}

	peer := &PeerConnection{
		id:           uuid.New().String(),
		roomID:       roomID,
		pc:           pc,
		config:       config,
		forwarderMgr: forwarderMgr,
		logger:       logger,
		tracks:       make(map[string]*webrtc.TrackRemote),
		createdAt:    time.Now(),
		lastActiveAt: time.Now(),
	}

	pc.OnTrack(peer.onTrack)
	pc.OnICEConnectionStateChange(peer.onICEConnectionStateChange)
	pc.OnConnectionStateChange(peer.onConnectionStateChange)

	return peer, nil
}

func (p *PeerConnection) ID() string {
	return p.id
}

func (p *PeerConnection) RoomID() string {
	return p.roomID
}

func (p *PeerConnection) SetOnClosed(fn func(peerID string)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onClosed = fn
}

func (p *PeerConnection) SetOnFirstTrack(fn func(roomID string, peerID string)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onFirstTrack = fn
}

func (p *PeerConnection) SetRemoteDescription(sdp webrtc.SessionDescription) error {
	return p.pc.SetRemoteDescription(sdp)
}

func (p *PeerConnection) CreateAnswer() (webrtc.SessionDescription, error) {
	return p.pc.CreateAnswer(nil)
}

func (p *PeerConnection) SetLocalDescription(sdp webrtc.SessionDescription) error {
	return p.pc.SetLocalDescription(sdp)
}

func (p *PeerConnection) LocalDescription() *webrtc.SessionDescription {
	return p.pc.LocalDescription()
}

func (p *PeerConnection) onTrack(track *webrtc.TrackRemote, receiver *webrtc.RTPReceiver) {
	p.mu.Lock()
	p.tracks[track.ID()] = track
	p.lastActiveAt = time.Now()

	firstTrack := !p.firstTrackFired
	if firstTrack {
		p.firstTrackFired = true
	}
	onFirstTrack := p.onFirstTrack
	p.mu.Unlock()

	if firstTrack && onFirstTrack != nil {
		go onFirstTrack(p.roomID, p.id)
	}

	p.logger.Info("track added",
		zap.String("room_id", p.roomID),
		zap.String("peer_id", p.id),
		zap.String("track_id", track.ID()),
		zap.String("kind", track.Kind().String()),
		zap.Bool("first_track", firstTrack),
	)

	p.forwarderMgr.NotifyTrackAdded(p.roomID, track)

	kind := TrackKind(track.Kind().String())

	buf := make([]byte, p.config.MaxPacketSize)
	for {
		n, _, err := track.Read(buf)
		if err != nil {
			p.logger.Debug("track read ended",
				zap.String("track_id", track.ID()),
				zap.Error(err),
			)
			break
		}

		p.mu.Lock()
		p.lastActiveAt = time.Now()
		p.mu.Unlock()

		packet := &rtp.Packet{}
		if err := packet.Unmarshal(buf[:n]); err != nil {
			continue
		}

		p.forwarderMgr.ForwardPacket(p.roomID, kind, packet)
	}

	p.mu.Lock()
	delete(p.tracks, track.ID())
	p.mu.Unlock()

	p.forwarderMgr.NotifyTrackRemoved(p.roomID, track)

	p.logger.Info("track removed",
		zap.String("room_id", p.roomID),
		zap.String("peer_id", p.id),
		zap.String("track_id", track.ID()),
	)
}

func (p *PeerConnection) onICEConnectionStateChange(state webrtc.ICEConnectionState) {
	p.logger.Debug("ice connection state change",
		zap.String("peer_id", p.id),
		zap.String("state", state.String()),
	)

	if state == webrtc.ICEConnectionStateFailed ||
		state == webrtc.ICEConnectionStateDisconnected {
		go p.checkAndClose()
	}
}

func (p *PeerConnection) onConnectionStateChange(state webrtc.PeerConnectionState) {
	p.logger.Debug("peer connection state change",
		zap.String("peer_id", p.id),
		zap.String("state", state.String()),
	)

	if state == webrtc.PeerConnectionStateClosed ||
		state == webrtc.PeerConnectionStateFailed {
		go p.Close()
	}
}

func (p *PeerConnection) checkAndClose() {
	time.Sleep(5 * time.Second)

	p.mu.RLock()
	state := p.pc.ICEConnectionState()
	p.mu.RUnlock()

	if state == webrtc.ICEConnectionStateFailed ||
		state == webrtc.ICEConnectionStateDisconnected {
		p.Close()
	}
}

func (p *PeerConnection) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.pc == nil {
		return nil
	}

	err := p.pc.Close()
	p.pc = nil

	if p.onClosed != nil {
		fn := p.onClosed
		p.onClosed = nil
		go fn(p.id)
	}

	p.logger.Info("peer connection closed",
		zap.String("room_id", p.roomID),
		zap.String("peer_id", p.id),
	)

	return err
}

func (p *PeerConnection) IsExpired(timeout time.Duration) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return time.Since(p.lastActiveAt) > timeout
}

func (p *PeerConnection) TrackCount() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.tracks)
}

func (p *PeerConnection) HasVideoTrack() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, t := range p.tracks {
		if t.Kind() == webrtc.RTPCodecTypeVideo {
			return true
		}
	}
	return false
}

func (p *PeerConnection) HasAudioTrack() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, t := range p.tracks {
		if t.Kind() == webrtc.RTPCodecTypeAudio {
			return true
		}
	}
	return false
}

func convertToPionICEServers(servers []ICEServer) []webrtc.ICEServer {
	result := make([]webrtc.ICEServer, len(servers))
	for i, s := range servers {
		result[i] = webrtc.ICEServer{
			URLs:           s.URLs,
			Username:       s.Username,
			Credential:     s.Credential,
			CredentialType: webrtc.ICECredentialTypePassword,
		}
	}
	return result
}

func NewWebRTCAPI(config *Config) (*webrtc.API, error) {
	if config == nil {
		return nil, errors.New("config is nil")
	}

	settingEngine := webrtc.SettingEngine{}

	mediaEngine := &webrtc.MediaEngine{}

	videoCodec := webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType:    webrtc.MimeTypeH264,
			ClockRate:   90000,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42001f",
		},
		PayloadType: 96,
	}
	if err := mediaEngine.RegisterCodec(videoCodec, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, err
	}

	h264High := webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType:    webrtc.MimeTypeH264,
			ClockRate:   90000,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=640032",
		},
		PayloadType: 97,
	}
	if err := mediaEngine.RegisterCodec(h264High, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, err
	}

	audioCodec := webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType:  webrtc.MimeTypeOpus,
			ClockRate: 48000,
			Channels:  2,
		},
		PayloadType: 111,
	}
	if err := mediaEngine.RegisterCodec(audioCodec, webrtc.RTPCodecTypeAudio); err != nil {
		return nil, err
	}

	api := webrtc.NewAPI(
		webrtc.WithSettingEngine(settingEngine),
		webrtc.WithMediaEngine(mediaEngine),
	)

	return api, nil
}
