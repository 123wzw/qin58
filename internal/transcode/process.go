package transcode

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

type ProcessState string

const (
	StateStarting  ProcessState = "starting"
	StateRunning   ProcessState = "running"
	StateStopped   ProcessState = "stopped"
	StateError     ProcessState = "error"
	StateRestarting ProcessState = "restarting"
)

type FFmpegProcess struct {
	mu          sync.RWMutex
	id          string
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	stdout      io.ReadCloser
	stderr      io.ReadCloser
	state       atomic.Value
	startTime   time.Time
	restartCount int
	maxRestarts int
	config      *Config
	args        []string
	ctx         context.Context
	cancel      context.CancelFunc
	onExit      func(error)
	onOutput    func(string)
}

func NewFFmpegProcess(id string, config *Config, args []string) *FFmpegProcess {
	ctx, cancel := context.WithCancel(context.Background())
	p := &FFmpegProcess{
		id:          id,
		config:      config,
		args:        args,
		ctx:         ctx,
		cancel:      cancel,
		maxRestarts: 5,
	}
	p.state.Store(StateStopped)
	return p
}

func (p *FFmpegProcess) ID() string {
	return p.id
}

func (p *FFmpegProcess) State() ProcessState {
	return p.state.Load().(ProcessState)
}

func (p *FFmpegProcess) StartTime() time.Time {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.startTime
}

func (p *FFmpegProcess) RestartCount() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.restartCount
}

func (p *FFmpegProcess) SetOnExit(fn func(error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onExit = fn
}

func (p *FFmpegProcess) SetOnOutput(fn func(string)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onOutput = fn
}

func (p *FFmpegProcess) Start() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	state := p.State()
	if state == StateRunning || state == StateStarting {
		return fmt.Errorf("process already running")
	}

	p.state.Store(StateStarting)
	return p.spawn()
}

func (p *FFmpegProcess) spawn() error {
	cmd := exec.CommandContext(p.ctx, p.config.FFmpegPath, p.args...)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		p.state.Store(StateError)
		return fmt.Errorf("create stdin pipe: %w", err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		p.state.Store(StateError)
		return fmt.Errorf("create stdout pipe: %w", err)
	}

	stderr, err := cmd.StderrPipe()
	if err != nil {
		p.state.Store(StateError)
		return fmt.Errorf("create stderr pipe: %w", err)
	}

	p.cmd = cmd
	p.stdin = stdin
	p.stdout = stdout
	p.stderr = stderr

	if err := cmd.Start(); err != nil {
		p.state.Store(StateError)
		return fmt.Errorf("start ffmpeg: %w", err)
	}

	p.startTime = time.Now()
	p.state.Store(StateRunning)

	go p.monitorOutput()
	go p.waitForExit()

	return nil
}

func (p *FFmpegProcess) monitorOutput() {
	scanner := bufio.NewScanner(p.stderr)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		p.mu.RLock()
		fn := p.onOutput
		p.mu.RUnlock()
		if fn != nil {
			fn(line)
		}
	}
}

func (p *FFmpegProcess) waitForExit() {
	err := p.cmd.Wait()

	p.mu.Lock()
	fn := p.onExit
	p.mu.Unlock()

	if p.ctx.Err() != nil {
		p.state.Store(StateStopped)
		if fn != nil {
			fn(nil)
		}
		return
	}

	p.state.Store(StateError)
	if fn != nil {
		fn(err)
	}
}

func (p *FFmpegProcess) Stop() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	state := p.State()
	if state == StateStopped {
		return nil
	}

	p.cancel()

	if p.cmd != nil && p.cmd.Process != nil {
		if err := p.cmd.Process.Signal(os.Interrupt); err != nil {
			_ = p.cmd.Process.Kill()
		}
	}

	p.state.Store(StateStopped)
	return nil
}

func (p *FFmpegProcess) Restart() error {
	p.mu.Lock()
	p.restartCount++
	count := p.restartCount
	max := p.maxRestarts
	p.mu.Unlock()

	if count > max {
		return fmt.Errorf("max restarts exceeded: %d", max)
	}

	p.state.Store(StateRestarting)

	if err := p.stopInternal(); err != nil {
		return err
	}

	p.ctx, p.cancel = context.WithCancel(context.Background())

	return p.spawn()
}

func (p *FFmpegProcess) stopInternal() error {
	p.cancel()

	if p.cmd != nil && p.cmd.Process != nil {
		if err := p.cmd.Process.Signal(os.Interrupt); err != nil {
			_ = p.cmd.Process.Kill()
		}
		_ = p.cmd.Wait()
	}

	if p.stdin != nil {
		_ = p.stdin.Close()
	}
	if p.stdout != nil {
		_ = p.stdout.Close()
	}
	if p.stderr != nil {
		_ = p.stderr.Close()
	}

	return nil
}

func (p *FFmpegProcess) Write(data []byte) (int, error) {
	p.mu.RLock()
	stdin := p.stdin
	state := p.State()
	p.mu.RUnlock()

	if state != StateRunning && state != StateStarting {
		return 0, fmt.Errorf("process not running")
	}

	if stdin == nil {
		return 0, fmt.Errorf("stdin not available")
	}

	return stdin.Write(data)
}

func (p *FFmpegProcess) Stdin() io.WriteCloser {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.stdin
}

func (p *FFmpegProcess) Stdout() io.ReadCloser {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.stdout
}

func (p *FFmpegProcess) Uptime() time.Duration {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.startTime.IsZero() {
		return 0
	}
	return time.Since(p.startTime)
}

func (p *FFmpegProcess) IsRunning() bool {
	state := p.State()
	return state == StateRunning || state == StateStarting
}
