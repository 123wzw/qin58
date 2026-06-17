package webrtc

import (
	"sync"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v3"
)

type TrackKind string

const (
	TrackKindVideo TrackKind = "video"
	TrackKindAudio TrackKind = "audio"
)

type RTPForwarder interface {
	OnPacket(roomID string, kind TrackKind, packet *rtp.Packet) error
	OnTrackAdded(roomID string, track *webrtc.TrackRemote)
	OnTrackRemoved(roomID string, track *webrtc.TrackRemote)
	Close(roomID string)
}

type ForwarderManager struct {
	mu         sync.RWMutex
	forwarders map[string]RTPForwarder
}

func NewForwarderManager() *ForwarderManager {
	return &ForwarderManager{
		forwarders: make(map[string]RTPForwarder),
	}
}

func (fm *ForwarderManager) Register(name string, forwarder RTPForwarder) {
	fm.mu.Lock()
	defer fm.mu.Unlock()
	fm.forwarders[name] = forwarder
}

func (fm *ForwarderManager) Unregister(name string) {
	fm.mu.Lock()
	defer fm.mu.Unlock()
	delete(fm.forwarders, name)
}

func (fm *ForwarderManager) ForwardPacket(roomID string, kind TrackKind, packet *rtp.Packet) {
	fm.mu.RLock()
	defer fm.mu.RUnlock()
	for _, f := range fm.forwarders {
		_ = f.OnPacket(roomID, kind, packet)
	}
}

func (fm *ForwarderManager) NotifyTrackAdded(roomID string, track *webrtc.TrackRemote) {
	fm.mu.RLock()
	defer fm.mu.RUnlock()
	for _, f := range fm.forwarders {
		f.OnTrackAdded(roomID, track)
	}
}

func (fm *ForwarderManager) NotifyTrackRemoved(roomID string, track *webrtc.TrackRemote) {
	fm.mu.RLock()
	defer fm.mu.RUnlock()
	for _, f := range fm.forwarders {
		f.OnTrackRemoved(roomID, track)
	}
}

func (fm *ForwarderManager) CloseRoom(roomID string) {
	fm.mu.RLock()
	defer fm.mu.RUnlock()
	for _, f := range fm.forwarders {
		f.Close(roomID)
	}
}

type TranscodeForwarder struct {
	transcodeChan chan *RTPMessage
}

type RTPMessage struct {
	RoomID   string
	Kind     TrackKind
	Packet   *rtp.Packet
	Codec    string
	ClockRate uint32
}

func NewTranscodeForwarder(bufferSize int) *TranscodeForwarder {
	return &TranscodeForwarder{
		transcodeChan: make(chan *RTPMessage, bufferSize),
	}
}

func (tf *TranscodeForwarder) OnPacket(roomID string, kind TrackKind, packet *rtp.Packet) error {
	msg := &RTPMessage{
		RoomID: roomID,
		Kind:   kind,
		Packet: packet,
	}
	select {
	case tf.transcodeChan <- msg:
	default:
	}
	return nil
}

func (tf *TranscodeForwarder) OnTrackAdded(roomID string, track *webrtc.TrackRemote) {
}

func (tf *TranscodeForwarder) OnTrackRemoved(roomID string, track *webrtc.TrackRemote) {
}

func (tf *TranscodeForwarder) Close(roomID string) {
}

func (tf *TranscodeForwarder) Channel() <-chan *RTPMessage {
	return tf.transcodeChan
}
