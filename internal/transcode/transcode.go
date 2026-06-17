package transcode

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

type TranscodeService struct {
	mu         sync.RWMutex
	config     *Config
	monitor    *Monitor
	hlsEnc     *HLSEncoder
	dashEnc    *DASHEncoder
	recordEnc  *RecordingEncoder
	prober     *Prober
	sessions   map[string]*TranscodeSession
}

type TranscodeSession struct {
	mu          sync.RWMutex
	StreamKey   string
	InputSource InputSource
	process     *FFmpegProcess
	config      *Config
	hlsEnc      *HLSEncoder
	dashEnc     *DASHEncoder
	recordEnc   *RecordingEncoder
	startedAt   time.Time
	lastError   atomic.Value
	autoRestart bool
	AutoRestart bool
	udpConn     *net.UDPConn
	stopChan    chan struct{}
}

func NewTranscodeService(config *Config) *TranscodeService {
	return &TranscodeService{
		config:    config,
		monitor:   NewMonitor(5 * time.Second),
		hlsEnc:    NewHLSEncoder(&config.HLS),
		dashEnc:   NewDASHEncoder(&config.DASH),
		recordEnc: NewRecordingEncoder(&config.Recording),
		prober:    NewProber(config.FFprobePath),
		sessions:  make(map[string]*TranscodeSession),
	}
}

func (s *TranscodeService) Start() {
	s.monitor.Start()
}

func (s *TranscodeService) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.monitor.Stop()

	for _, session := range s.sessions {
		_ = session.Stop()
	}
	s.sessions = make(map[string]*TranscodeSession)
}

func (s *TranscodeService) StartSession(streamKey string, input InputSource) (*TranscodeSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.sessions[streamKey]; exists {
		return nil, fmt.Errorf("session %s already exists", streamKey)
	}

	session := &TranscodeSession{
		StreamKey:   streamKey,
		InputSource: input,
		config:      s.config,
		hlsEnc:      s.hlsEnc,
		dashEnc:     s.dashEnc,
		recordEnc:   s.recordEnc,
		autoRestart: true,
		AutoRestart: true,
		stopChan:    make(chan struct{}),
	}

	if err := session.ensureOutputDirs(); err != nil {
		return nil, err
	}

	args, err := session.buildFFmpegArgs()
	if err != nil {
		return nil, err
	}

	process := NewFFmpegProcess(streamKey, s.config, args)
	process.SetOnExit(func(err error) {
		if err != nil {
			session.lastError.Store(err.Error())
		}
	})
	session.process = process

	if err := session.Start(); err != nil {
		return nil, err
	}

	s.sessions[streamKey] = session
	s.monitor.AddSession(session)

	return session, nil
}

func (s *TranscodeService) StopSession(streamKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, exists := s.sessions[streamKey]
	if !exists {
		return fmt.Errorf("session %s not found", streamKey)
	}

	s.monitor.RemoveSession(streamKey)
	delete(s.sessions, streamKey)

	return session.Stop()
}

func (s *TranscodeService) GetSession(streamKey string) (*TranscodeSession, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	session, ok := s.sessions[streamKey]
	return session, ok
}

func (s *TranscodeService) ListSessions() []*TranscodeSession {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sessions := make([]*TranscodeSession, 0, len(s.sessions))
	for _, s := range s.sessions {
		sessions = append(sessions, s)
	}
	return sessions
}

func (s *TranscodeService) ResetSession(streamKey string) error {
	s.mu.RLock()
	session, exists := s.sessions[streamKey]
	s.mu.RUnlock()

	if !exists {
		s.logger.Info("ResetSession: session not found, creating new",
			zap.String("stream_key", streamKey),
		)
		return nil
	}

	s.logger.Info("Resetting transcode session for stream reconnection",
		zap.String("stream_key", streamKey),
		zap.Duration("uptime", session.Uptime()),
		zap.Int("restart_count", session.RestartCount()),
	)

	return session.Restart()
}

func (s *TranscodeService) Prober() *Prober {
	return s.prober
}

func (s *TranscodeService) Monitor() *Monitor {
	return s.monitor
}

func (s *TranscodeService) HLSEncoder() *HLSEncoder {
	return s.hlsEnc
}

func (s *TranscodeService) DASHEncoder() *DASHEncoder {
	return s.dashEnc
}

func (s *TranscodeService) RecordingEncoder() *RecordingEncoder {
	return s.recordEnc
}

func (session *TranscodeSession) Start() error {
	session.mu.Lock()
	defer session.mu.Unlock()

	if session.process == nil {
		return fmt.Errorf("process not initialized")
	}

	if err := session.process.Start(); err != nil {
		return err
	}

	session.startedAt = time.Now()

	if session.InputSource.Type == "udp" {
		if err := session.startUDPListener(); err != nil {
			_ = session.process.Stop()
			return err
		}
	}

	return nil
}

func (session *TranscodeSession) Stop() error {
	session.mu.Lock()
	defer session.mu.Unlock()

	select {
	case <-session.stopChan:
	default:
		close(session.stopChan)
	}

	if session.udpConn != nil {
		_ = session.udpConn.Close()
		session.udpConn = nil
	}

	if session.process != nil {
		return session.process.Stop()
	}

	return nil
}

func (session *TranscodeSession) Restart() error {
	session.mu.Lock()
	defer session.mu.Unlock()

	if session.process == nil {
		return fmt.Errorf("process not initialized")
	}

	if session.udpConn != nil {
		_ = session.udpConn.Close()
		session.udpConn = nil
	}

	err := session.process.Restart()
	if err != nil {
		return err
	}

	if session.InputSource.Type == "udp" {
		if err := session.startUDPListener(); err != nil {
			return err
		}
	}

	session.startedAt = time.Now()
	return nil
}

func (session *TranscodeSession) State() ProcessState {
	if session.process == nil {
		return StateStopped
	}
	return session.process.State()
}

func (session *TranscodeSession) Uptime() time.Duration {
	session.mu.RLock()
	defer session.mu.RUnlock()
	if session.startedAt.IsZero() {
		return 0
	}
	return time.Since(session.startedAt)
}

func (session *TranscodeSession) RestartCount() int {
	if session.process == nil {
		return 0
	}
	return session.process.RestartCount()
}

func (session *TranscodeSession) StartedAt() time.Time {
	session.mu.RLock()
	defer session.mu.RUnlock()
	return session.startedAt
}

func (session *TranscodeSession) LastError() string {
	v := session.lastError.Load()
	if v == nil {
		return ""
	}
	return v.(string)
}

func (session *TranscodeSession) Write(data []byte) (int, error) {
	if session.process == nil {
		return 0, fmt.Errorf("process not initialized")
	}
	return session.process.Write(data)
}

func (session *TranscodeSession) Stdin() io.WriteCloser {
	if session.process == nil {
		return nil
	}
	return session.process.Stdin()
}

func (session *TranscodeSession) ensureOutputDirs() error {
	dirs := []string{
		session.config.TempDir,
	}

	if session.config.HLS.Enabled {
		dirs = append(dirs, session.hlsEnc.GetStreamDir(session.StreamKey))
		for _, profile := range session.config.Profiles {
			dirs = append(dirs, filepath.Join(session.hlsEnc.GetStreamDir(session.StreamKey), "v"+profile.Name))
			dirs = append(dirs, filepath.Join(session.hlsEnc.GetStreamDir(session.StreamKey), profile.Name))
		}
	}

	if session.config.DASH.Enabled {
		dirs = append(dirs, session.dashEnc.GetStreamDir(session.StreamKey))
	}

	if session.config.Recording.Enabled {
		dirs = append(dirs, session.recordEnc.GetOutputDir(session.StreamKey))
	}

	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("create dir %s: %w", dir, err)
		}
	}

	return nil
}

func (session *TranscodeSession) buildFFmpegArgs() ([]string, error) {
	var args []string

	args = append(args, "-y")

	args = append(args, "-hide_banner")
	args = append(args, "-loglevel", "warning")

	switch session.InputSource.Type {
	case "stdin":
		args = append(args, "-f", "mpegts")
		args = append(args, "-i", "pipe:0")
	case "udp":
		args = append(args, "-f", "mpegts")
		args = append(args, "-i", fmt.Sprintf("udp://127.0.0.1:%d", session.InputSource.UDPPort))
	default:
		return nil, fmt.Errorf("unsupported input source type: %s", session.InputSource.Type)
	}

	hasHLS := session.config.HLS.Enabled
	hasDASH := session.config.DASH.Enabled
	hasRecord := session.config.Recording.Enabled

	if hasHLS {
		hlsArgs := session.buildHLSArgs()
		args = append(args, hlsArgs...)
	}

	if hasDASH {
		dashArgs := session.buildDASHArgs()
		args = append(args, dashArgs...)
	}

	if hasRecord {
		recordArgs, _ := session.buildRecordArgs()
		args = append(args, recordArgs...)
	}

	return args, nil
}

func (session *TranscodeSession) buildHLSArgs() []string {
	profiles := session.config.Profiles
	var args []string

	filterComplex := ""
	for i, profile := range profiles {
		if i > 0 {
			filterComplex += "; "
		}
		if i == 0 {
			filterComplex += fmt.Sprintf("[0:v]split=%d", len(profiles))
			for j := range profiles {
				filterComplex += fmt.Sprintf("[v%d]", j)
			}
		}
	}

	for i, profile := range profiles {
		filterComplex += fmt.Sprintf("; [v%d]scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=%d[v%df]",
			i, profile.Width, profile.Height, profile.Width, profile.Height, profile.FPS, i)
	}

	args = append(args, "-filter_complex", filterComplex)

	for i, profile := range profiles {
		args = append(args,
			"-map", fmt.Sprintf("[v%df]", i),
			fmt.Sprintf("-c:v:%d", i), "libx264",
			fmt.Sprintf("-preset:%d", i), profile.Preset,
			fmt.Sprintf("-b:v:%d", i), profile.VideoBitrate,
			fmt.Sprintf("-maxrate:%d", i), profile.VideoBitrate,
			fmt.Sprintf("-bufsize:%d", i), profile.VideoBitrate,
			fmt.Sprintf("-g:%d", i), fmt.Sprintf("%d", profile.FPS*2),
			fmt.Sprintf("-keyint_min:%d", i), fmt.Sprintf("%d", profile.FPS),
			fmt.Sprintf("-sc_threshold:%d", i), "0",
			fmt.Sprintf("-pix_fmt:%d", i), "yuv420p",
		)
	}

	for i, profile := range profiles {
		args = append(args,
			"-map", "0:a",
			fmt.Sprintf("-c:a:%d", i), "aac",
			fmt.Sprintf("-b:a:%d", i), profile.AudioBitrate,
			fmt.Sprintf("-ar:%d", i), "44100",
			fmt.Sprintf("-ac:%d", i), "2",
		)
	}

	streamDir := session.hlsEnc.GetStreamDir(session.StreamKey)
	varStreamMap := ""
	for i, profile := range profiles {
		if i > 0 {
			varStreamMap += " "
		}
		varStreamMap += fmt.Sprintf("v:%d,a:%d,name:%s", i, i, profile.Name)
	}

	hlsFlags := "independent_segments+delete_segments+program_date_time"
	if session.config.HLS.LLHLS.Enabled {
		hlsFlags += "+split_by_time"
	}

	args = append(args,
		"-var_stream_map", varStreamMap,
		"-f", "hls",
		"-hls_time", fmt.Sprintf("%.3f", session.config.HLS.SegmentDuration),
		"-hls_list_size", fmt.Sprintf("%d", session.config.HLS.PlaylistSize),
		"-hls_flags", hlsFlags,
		"-hls_segment_type", "mpegts",
		"-master_pl_name", "master.m3u8",
		"-hls_segment_filename", filepath.Join(streamDir, "%v", "segment_%03d.ts"),
		"-hls_subtitle_path", filepath.Join(streamDir, "%v"),
		filepath.Join(streamDir, "%v", "index.m3u8"),
	)

	return args
}

func (session *TranscodeSession) buildDASHArgs() []string {
	profiles := session.config.Profiles
	var args []string

	filterComplex := ""
	for i, profile := range profiles {
		if i > 0 {
			filterComplex += "; "
		}
		if i == 0 {
			filterComplex += fmt.Sprintf("[0:v]split=%d", len(profiles))
			for j := range profiles {
				filterComplex += fmt.Sprintf("[dv%d]", j)
			}
		}
	}

	for i, profile := range profiles {
		filterComplex += fmt.Sprintf("; [dv%d]scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=%d[dv%df]",
			i, profile.Width, profile.Height, profile.Width, profile.Height, profile.FPS, i)
	}

	args = append(args, "-filter_complex", filterComplex)

	for i, profile := range profiles {
		args = append(args,
			"-map", fmt.Sprintf("[dv%df]", i),
			fmt.Sprintf("-c:v:%d", i), "libx264",
			fmt.Sprintf("-preset:%d", i), profile.Preset,
			fmt.Sprintf("-b:v:%d", i), profile.VideoBitrate,
			fmt.Sprintf("-maxrate:%d", i), profile.VideoBitrate,
			fmt.Sprintf("-bufsize:%d", i), profile.VideoBitrate,
			fmt.Sprintf("-g:%d", i), fmt.Sprintf("%d", profile.FPS*2),
			fmt.Sprintf("-keyint_min:%d", i), fmt.Sprintf("%d", profile.FPS),
			fmt.Sprintf("-sc_threshold:%d", i), "0",
			fmt.Sprintf("-pix_fmt:%d", i), "yuv420p",
		)
	}

	for i, profile := range profiles {
		args = append(args,
			"-map", "0:a",
			fmt.Sprintf("-c:a:%d", i), "aac",
			fmt.Sprintf("-b:a:%d", i), profile.AudioBitrate,
			fmt.Sprintf("-ar:%d", i), "44100",
			fmt.Sprintf("-ac:%d", i), "2",
		)
	}

	streamDir := session.dashEnc.GetStreamDir(session.StreamKey)
	mpdPath := filepath.Join(streamDir, "manifest.mpd")

	args = append(args,
		"-f", "dash",
		"-seg_duration", fmt.Sprintf("%.3f", session.config.DASH.SegmentDuration),
		"-init_seg_name", "init-stream$RepresentationID$.m4s",
		"-media_seg_name", "chunk-stream$RepresentationID$-$Number%05d$.m4s",
		"-window_size", "5",
		"-extra_window_size", "2",
		"-remove_at_exit", "0",
		"-adaptation_sets", "id=0,streams=v id=1,streams=a",
		mpdPath,
	)

	return args
}

func (session *TranscodeSession) buildRecordArgs() ([]string, string) {
	profile := session.config.Profiles[0]
	timestamp := time.Now().Format("20060102_150405")
	filename := fmt.Sprintf("%s_%s.mp4", session.StreamKey, timestamp)
	filePath := filepath.Join(session.recordEnc.GetOutputDir(session.StreamKey), filename)

	args := []string{
		"-map", "0:v",
		"-map", "0:a",
		"-c:v", "libx264",
		"-preset", profile.Preset,
		"-b:v", profile.VideoBitrate,
		"-maxrate", profile.VideoBitrate,
		"-bufsize", profile.VideoBitrate,
		"-g", fmt.Sprintf("%d", profile.FPS*2),
		"-keyint_min", fmt.Sprintf("%d", profile.FPS),
		"-pix_fmt", "yuv420p",
		"-c:a", "aac",
		"-b:a", profile.AudioBitrate,
		"-ar", "44100",
		"-ac", "2",
		"-f", "mp4",
		"-movflags", "+faststart",
		filePath,
	}

	return args, filePath
}

func (session *TranscodeSession) startUDPListener() error {
	addr, err := net.ResolveUDPAddr("udp", fmt.Sprintf(":%d", session.InputSource.UDPPort))
	if err != nil {
		return fmt.Errorf("resolve udp addr: %w", err)
	}

	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		return fmt.Errorf("listen udp: %w", err)
	}

	session.udpConn = conn

	go session.udpReadLoop(conn)

	return nil
}

func (session *TranscodeSession) udpReadLoop(conn *net.UDPConn) {
	buf := make([]byte, 65536)

	for {
		select {
		case <-session.stopChan:
			return
		default:
		}

		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-session.stopChan:
				return
			default:
			}
			continue
		}

		if n > 0 {
			_, _ = session.Write(buf[:n])
		}
	}
}
