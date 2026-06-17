package flv

import (
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"live-platform/internal/logger"
)

type Client struct {
	id           string
	streamKey    string
	conn         net.Conn
	writer       io.Writer
	flusher      http.Flusher
	reader       *io.PipeReader
	writerPipe   *io.PipeWriter
	sendChan     chan []byte
	doneChan     chan struct{}
	once         sync.Once
	connectedAt  time.Time
	lastActive   time.Time
	bytesSent    int64
	packetsSent  int64
	closed       int32
	remoteAddr   string
	userAgent    string
	droppedCount int64
}

type ClientStats struct {
	ID          string
	StreamKey   string
	RemoteAddr  string
	UserAgent   string
	ConnectedAt time.Time
	Duration    time.Duration
	BytesSent   int64
	PacketsSent int64
}

const (
	maxSendChanSize = 64
	maxSendChanDropThreshold = 48
)

func NewClient(id, streamKey string, c *gin.Context) *Client {
	reader, writer := io.Pipe()

	flusher, _ := c.Writer.(http.Flusher)

	return &Client{
		id:          id,
		streamKey:   streamKey,
		writer:      c.Writer,
		flusher:     flusher,
		reader:      reader,
		writerPipe:  writer,
		sendChan:    make(chan []byte, maxSendChanSize),
		doneChan:    make(chan struct{}),
		connectedAt: time.Now(),
		lastActive:  time.Now(),
		remoteAddr:  c.ClientIP(),
		userAgent:   c.Request.UserAgent(),
	}
}

func (cl *Client) Start() {
	go cl.writeLoop()
}

func (cl *Client) writeLoop() {
	defer cl.Close()

	for {
		select {
		case <-cl.doneChan:
			return
		case data, ok := <-cl.sendChan:
			if !ok {
				return
			}
			if err := cl.writeData(data); err != nil {
				logger.Warn("FLV客户端写入失败",
					zap.String("client_id", cl.id),
					zap.String("stream_key", cl.streamKey),
					zap.Error(err),
				)
				return
			}
			cl.lastActive = time.Now()
		}
	}
}

func (cl *Client) writeData(data []byte) error {
	if atomic.LoadInt32(&cl.closed) != 0 {
		return io.ErrClosedPipe
	}

	n, err := cl.writer.Write(data)
	if err != nil {
		return err
	}

	atomic.AddInt64(&cl.bytesSent, int64(n))
	atomic.AddInt64(&cl.packetsSent, 1)

	if cl.flusher != nil {
		cl.flusher.Flush()
	}

	return nil
}

func (cl *Client) Send(data []byte) bool {
	if atomic.LoadInt32(&cl.closed) != 0 {
		return false
	}

	for {
		select {
		case cl.sendChan <- data:
			return true
		default:
			if len(cl.sendChan) < maxSendChanDropThreshold {
				return true
			}
			select {
			case dropped := <-cl.sendChan:
				cl.droppedCount++
				if cl.droppedCount == 1 || cl.droppedCount%50 == 0 {
					logger.Warn("FLV环形缓冲丢弃旧数据",
						zap.String("client_id", cl.id),
						zap.String("stream_key", cl.streamKey),
						zap.Int("channel_len", len(cl.sendChan)),
						zap.Int64("dropped_total", cl.droppedCount),
						zap.Int("dropped_size", len(dropped)),
					)
				}
				_ = dropped
			default:
			}
		}
	}
}

func (cl *Client) SendNonBlocking(data []byte) bool {
	if atomic.LoadInt32(&cl.closed) != 0 {
		return false
	}

	select {
	case cl.sendChan <- data:
		return true
	default:
		if len(cl.sendChan) < maxSendChanSize {
			return true
		}
		select {
		case <-cl.sendChan:
			cl.droppedCount++
		default:
		}
		select {
		case cl.sendChan <- data:
			return true
		default:
			return false
		}
	}
}

func (cl *Client) Close() {
	cl.once.Do(func() {
		atomic.StoreInt32(&cl.closed, 1)
		close(cl.doneChan)
		close(cl.sendChan)
		_ = cl.writerPipe.Close()
		_ = cl.reader.Close()

		logger.Debug("FLV客户端已关闭",
			zap.String("client_id", cl.id),
			zap.String("stream_key", cl.streamKey),
			zap.Duration("duration", time.Since(cl.connectedAt)),
			zap.Int64("bytes_sent", cl.bytesSent),
			zap.Int64("packets_sent", cl.packetsSent),
		)
	})
}

func (cl *Client) IsClosed() bool {
	return atomic.LoadInt32(&cl.closed) != 0
}

func (cl *Client) ID() string {
	return cl.id
}

func (cl *Client) StreamKey() string {
	return cl.streamKey
}

func (cl *Client) Stats() *ClientStats {
	return &ClientStats{
		ID:          cl.id,
		StreamKey:   cl.streamKey,
		RemoteAddr:  cl.remoteAddr,
		UserAgent:   cl.userAgent,
		ConnectedAt: cl.connectedAt,
		Duration:    time.Since(cl.connectedAt),
		BytesSent:   atomic.LoadInt64(&cl.bytesSent),
		PacketsSent: atomic.LoadInt64(&cl.packetsSent),
	}
}

func (cl *Client) Done() <-chan struct{} {
	return cl.doneChan
}

type ClientManager struct {
	mu        sync.RWMutex
	clients   map[string]*Client
	maxClients int
	totalConnected int64
	totalDisconnected int64
	totalBytesSent int64
}

func NewClientManager(maxClients int) *ClientManager {
	return &ClientManager{
		clients:    make(map[string]*Client),
		maxClients: maxClients,
	}
}

func (m *ClientManager) Add(client *Client) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.clients) >= m.maxClients {
		return false
	}

	if _, exists := m.clients[client.ID()]; exists {
		return false
	}

	m.clients[client.ID()] = client
	atomic.AddInt64(&m.totalConnected, 1)

	logger.Info("FLV客户端已连接",
		zap.String("client_id", client.ID()),
		zap.String("stream_key", client.StreamKey()),
		zap.String("remote_addr", client.remoteAddr),
		zap.Int("current_clients", len(m.clients)),
	)

	return true
}

func (m *ClientManager) Remove(clientID string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	client, exists := m.clients[clientID]
	if !exists {
		return
	}

	stats := client.Stats()
	atomic.AddInt64(&m.totalDisconnected, 1)
	atomic.AddInt64(&m.totalBytesSent, stats.BytesSent)

	delete(m.clients, clientID)

	logger.Info("FLV客户端已断开",
		zap.String("client_id", clientID),
		zap.String("stream_key", client.StreamKey()),
		zap.Duration("duration", stats.Duration),
		zap.Int64("bytes_sent", stats.BytesSent),
		zap.Int("current_clients", len(m.clients)),
	)
}

func (m *ClientManager) Get(clientID string) (*Client, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	client, exists := m.clients[clientID]
	return client, exists
}

func (m *ClientManager) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return len(m.clients)
}

func (m *ClientManager) List() []*ClientStats {
	m.mu.RLock()
	defer m.mu.RUnlock()

	stats := make([]*ClientStats, 0, len(m.clients))
	for _, client := range m.clients {
		stats = append(stats, client.Stats())
	}
	return stats
}

func (m *ClientManager) Broadcast(data []byte) {
	m.mu.RLock()
	clients := make([]*Client, 0, len(m.clients))
	for _, client := range m.clients {
		clients = append(clients, client)
	}
	m.mu.RUnlock()

	for _, client := range clients {
		if !client.IsClosed() {
			if !client.SendNonBlocking(data) {
				logger.Warn("FLV广播失败，客户端可能已断开",
					zap.String("client_id", client.ID()),
					zap.String("stream_key", client.StreamKey()),
				)
			}
		}
	}
}

func (m *ClientManager) CloseAll() {
	m.mu.Lock()
	defer m.mu.Unlock()

	for id, client := range m.clients {
		client.Close()
		delete(m.clients, id)
	}

	logger.Info("所有FLV客户端已关闭",
		zap.Int64("total_connected", atomic.LoadInt64(&m.totalConnected)),
		zap.Int64("total_disconnected", atomic.LoadInt64(&m.totalDisconnected)),
		zap.Int64("total_bytes_sent", atomic.LoadInt64(&m.totalBytesSent)),
	)
}

func (m *ClientManager) CleanupInactive(timeout time.Duration) int {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	cleaned := 0

	for id, client := range m.clients {
		if now.Sub(client.lastActive) > timeout || client.IsClosed() {
			client.Close()
			delete(m.clients, id)
			atomic.AddInt64(&m.totalDisconnected, 1)
			cleaned++
		}
	}

	if cleaned > 0 {
		logger.Debug("清理不活跃FLV客户端",
			zap.Int("cleaned_count", cleaned),
			zap.Int("remaining", len(m.clients)),
		)
	}

	return cleaned
}

func (m *ClientManager) Stats() map[string]interface{} {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return map[string]interface{}{
		"current_clients":     len(m.clients),
		"max_clients":         m.maxClients,
		"total_connected":     atomic.LoadInt64(&m.totalConnected),
		"total_disconnected":  atomic.LoadInt64(&m.totalDisconnected),
		"total_bytes_sent":    atomic.LoadInt64(&m.totalBytesSent),
	}
}
