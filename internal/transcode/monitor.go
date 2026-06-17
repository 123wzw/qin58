package transcode

import (
	"sync"
	"time"
)

type Monitor struct {
	mu          sync.RWMutex
	sessions    map[string]*TranscodeSession
	interval    time.Duration
	stopChan    chan struct{}
	running     bool
}

type SessionStatus struct {
	StreamKey    string
	State        ProcessState
	Uptime       time.Duration
	RestartCount int
	InputSource  InputSource
	StartedAt    time.Time
	LastError    string
}

func NewMonitor(interval time.Duration) *Monitor {
	return &Monitor{
		sessions: make(map[string]*TranscodeSession),
		interval: interval,
		stopChan: make(chan struct{}),
	}
}

func (m *Monitor) Start() {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return
	}
	m.running = true
	m.mu.Unlock()

	go m.monitorLoop()
}

func (m *Monitor) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.running {
		return
	}

	m.running = false
	close(m.stopChan)
	m.stopChan = make(chan struct{})
}

func (m *Monitor) AddSession(session *TranscodeSession) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[session.StreamKey] = session
}

func (m *Monitor) RemoveSession(streamKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, streamKey)
}

func (m *Monitor) GetSession(streamKey string) (*TranscodeSession, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	session, ok := m.sessions[streamKey]
	return session, ok
}

func (m *Monitor) GetAllSessions() []*TranscodeSession {
	m.mu.RLock()
	defer m.mu.RUnlock()

	sessions := make([]*TranscodeSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	return sessions
}

func (m *Monitor) GetStatus(streamKey string) (*SessionStatus, bool) {
	m.mu.RLock()
	session, ok := m.sessions[streamKey]
	m.mu.RUnlock()

	if !ok {
		return nil, false
	}

	return &SessionStatus{
		StreamKey:    session.StreamKey,
		State:        session.State(),
		Uptime:       session.Uptime(),
		RestartCount: session.RestartCount(),
		InputSource:  session.InputSource,
		StartedAt:    session.StartedAt(),
		LastError:    session.LastError(),
	}, true
}

func (m *Monitor) GetAllStatus() []SessionStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()

	statuses := make([]SessionStatus, 0, len(m.sessions))
	for _, s := range m.sessions {
		statuses = append(statuses, SessionStatus{
			StreamKey:    s.StreamKey,
			State:        s.State(),
			Uptime:       s.Uptime(),
			RestartCount: s.RestartCount(),
			InputSource:  s.InputSource,
			StartedAt:    s.StartedAt(),
			LastError:    s.LastError(),
		})
	}
	return statuses
}

func (m *Monitor) monitorLoop() {
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopChan:
			return
		case <-ticker.C:
			m.checkSessions()
		}
	}
}

func (m *Monitor) checkSessions() {
	m.mu.RLock()
	sessions := make([]*TranscodeSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.mu.RUnlock()

	for _, session := range sessions {
		m.checkAndRestart(session)
	}
}

func (m *Monitor) checkAndRestart(session *TranscodeSession) {
	state := session.State()

	if state == StateError || state == StateStopped {
		if session.AutoRestart {
			_ = session.Restart()
		}
	}
}
