// Package gateway keeps the QQ bot WebSocket event connection alive and feeds
// received dispatches into the shared webhook dispatcher.
package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/mico-v/qqbot-course-schedule/internal/config"
	"github.com/mico-v/qqbot-course-schedule/internal/qqapi"
	"github.com/mico-v/qqbot-course-schedule/internal/webhook"
)

// Gateway opcodes.
const (
	opDispatch       = 0
	opHeartbeat      = 1
	opIdentify       = 2
	opResume         = 6
	opReconnect      = 7
	opInvalidSession = 9
	opHello          = 10
	opHeartbeatAck   = 11
)

// Intents subscribes GROUP_AND_C2C_EVENT (1<<25) and INTERACTION (1<<26),
// which cover GROUP_AT_MESSAGE_CREATE, GROUP_MESSAGE_CREATE and the card
// button INTERACTION_CREATE events the dispatcher handles.
const Intents = 1<<25 | 1<<26

const (
	defaultHeartbeatInterval = 45 * time.Second
	connectTimeout           = 15 * time.Second
	writeTimeout             = 10 * time.Second
	httpTimeout              = 10 * time.Second
	readSlack                = 30 * time.Second
	maxResponseBytes         = 1 << 20
	// maxConnectionAge drops the socket before the access token expires so the
	// reconnect authenticates with a refreshed token and resumes the session.
	maxConnectionAge = 90 * time.Minute
	initialBackoff   = 2 * time.Second
	maxBackoff       = 60 * time.Second
	maxMissedAcks    = 2
	reconnectPause   = 500 * time.Millisecond
)

// frame is the gateway envelope used in both directions.
type frame struct {
	ID string          `json:"id,omitempty"`
	Op int             `json:"op"`
	S  *int64          `json:"s,omitempty"`
	T  string          `json:"t,omitempty"`
	D  json.RawMessage `json:"d,omitempty"`
}

// Client owns the gateway session state that survives reconnects.
type Client struct {
	cfg      *config.Config
	api      *qqapi.Client
	dispatch *webhook.Dispatcher
	http     *http.Client
	dialer   *websocket.Dialer

	backoffMin time.Duration
	backoffMax time.Duration

	sessionID string
	seq       atomic.Int64
}

// New builds a gateway client for one bot application.
func New(cfg *config.Config, api *qqapi.Client, dispatch *webhook.Dispatcher) *Client {
	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = connectTimeout
	return &Client{
		cfg:        cfg,
		api:        api,
		dispatch:   dispatch,
		http:       &http.Client{Timeout: httpTimeout},
		dialer:     &dialer,
		backoffMin: initialBackoff,
		backoffMax: maxBackoff,
	}
}

// Run keeps the gateway connection alive until ctx is canceled.
func (c *Client) Run(ctx context.Context) {
	backoff := c.backoffMin
	for ctx.Err() == nil {
		started := time.Now()
		err := c.runOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			// Platform requested reconnect/resume; reconnect promptly.
			backoff = c.backoffMin
			sleep(ctx, reconnectPause)
			continue
		}
		if time.Since(started) > time.Minute {
			backoff = c.backoffMin
		}
		slog.Warn("gateway 连接异常，稍后重连", "err", err, "retry_in", backoff.String())
		sleep(ctx, backoff)
		if backoff < c.backoffMax {
			backoff *= 2
			if backoff > c.backoffMax {
				backoff = c.backoffMax
			}
		}
	}
}

func sleep(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

func (c *Client) runOnce(ctx context.Context) error {
	token, err := c.api.AccessToken(ctx)
	if err != nil {
		return fmt.Errorf("获取 AccessToken 失败: %w", err)
	}
	endpoint, err := c.endpoint(ctx, token)
	if err != nil {
		return err
	}
	dialCtx, cancelDial := context.WithTimeout(ctx, connectTimeout)
	defer cancelDial()
	conn, _, err := c.dialer.DialContext(dialCtx, endpoint, nil)
	if err != nil {
		return fmt.Errorf("连接 gateway 失败: %w", err)
	}
	defer conn.Close()

	interval, err := c.handshake(conn, token)
	if err != nil {
		return err
	}

	sessionCtx, stopSession := context.WithCancel(ctx)
	defer stopSession()
	go func() {
		<-sessionCtx.Done()
		_ = conn.Close()
	}()

	var (
		writeMu sync.Mutex
		missed  atomic.Int32
	)
	write := func(message any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		if err := conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
			return err
		}
		return conn.WriteJSON(message)
	}
	go c.heartbeat(sessionCtx, conn, interval, &missed, write)

	// Drop the socket before the access token expires.
	ageTimer := time.AfterFunc(maxConnectionAge, func() { _ = conn.Close() })
	defer ageTimer.Stop()

	for {
		readDeadline := time.Now().Add(interval*time.Duration(maxMissedAcks+1) + readSlack)
		if err := conn.SetReadDeadline(readDeadline); err != nil {
			return fmt.Errorf("设置 gateway 读超时失败: %w", err)
		}
		var message frame
		if err := conn.ReadJSON(&message); err != nil {
			if sessionCtx.Err() != nil {
				return sessionCtx.Err()
			}
			return fmt.Errorf("读取 gateway 消息失败: %w", err)
		}

		switch message.Op {
		case opDispatch:
			if message.S != nil {
				c.seq.Store(*message.S)
			}
			c.handleDispatch(message)
		case opHeartbeat:
			if err := write(map[string]any{"op": opHeartbeat, "d": c.heartbeatPayload()}); err != nil {
				return fmt.Errorf("回复 gateway 心跳失败: %w", err)
			}
		case opHeartbeatAck:
			missed.Store(0)
		case opReconnect:
			slog.Info("gateway 要求重连")
			return nil
		case opInvalidSession:
			slog.Warn("gateway 会话失效，重新鉴权")
			c.sessionID = ""
			c.seq.Store(0)
			return nil
		default:
			slog.Debug("gateway 未处理的操作码", "op", message.Op)
		}
	}
}

func (c *Client) handleDispatch(message frame) {
	switch message.T {
	case "READY":
		var ready struct {
			SessionID string `json:"session_id"`
		}
		_ = json.Unmarshal(message.D, &ready)
		c.sessionID = ready.SessionID
		slog.Info("gateway 已就绪", "session", shortSession(c.sessionID))
	case "RESUMED":
		slog.Info("gateway 会话已恢复", "session", shortSession(c.sessionID), "seq", c.seq.Load())
	default:
		c.dispatch.HandleEvent(webhook.Payload{
			ID: message.ID,
			Op: message.Op,
			T:  message.T,
			D:  message.D,
		})
	}
}

func (c *Client) heartbeat(ctx context.Context, conn *websocket.Conn, interval time.Duration, missed *atomic.Int32, write func(any) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if missed.Load() >= maxMissedAcks {
				slog.Warn("gateway 心跳连续无应答，关闭连接")
				_ = conn.Close()
				return
			}
			missed.Add(1)
			if err := write(map[string]any{"op": opHeartbeat, "d": c.heartbeatPayload()}); err != nil {
				slog.Warn("发送 gateway 心跳失败", "err", err)
				_ = conn.Close()
				return
			}
		}
	}
}

// heartbeatPayload returns the last dispatch sequence, or nil before the first one.
func (c *Client) heartbeatPayload() any {
	if seq := c.seq.Load(); seq > 0 {
		return seq
	}
	return nil
}

// handshake reads Hello and authenticates with Identify or Resume.
func (c *Client) handshake(conn *websocket.Conn, token string) (time.Duration, error) {
	if err := conn.SetReadDeadline(time.Now().Add(connectTimeout)); err != nil {
		return 0, fmt.Errorf("设置 gateway 读超时失败: %w", err)
	}
	var hello frame
	if err := conn.ReadJSON(&hello); err != nil {
		return 0, fmt.Errorf("读取 gateway Hello 失败: %w", err)
	}
	if hello.Op != opHello {
		return 0, fmt.Errorf("gateway 首帧 op=%d，期望 Hello(%d)", hello.Op, opHello)
	}
	var data struct {
		HeartbeatInterval int `json:"heartbeat_interval"`
	}
	_ = json.Unmarshal(hello.D, &data)
	interval := time.Duration(data.HeartbeatInterval) * time.Millisecond
	if interval <= 0 {
		interval = defaultHeartbeatInterval
	}

	if c.sessionID != "" && c.seq.Load() > 0 {
		seq := c.seq.Load()
		payload := map[string]any{
			"op": opResume,
			"d": map[string]any{
				"token":      "QQBot " + token,
				"session_id": c.sessionID,
				"seq":        seq,
			},
		}
		if err := writeFrame(conn, payload); err != nil {
			return 0, fmt.Errorf("发送 Resume 失败: %w", err)
		}
		slog.Info("gateway 正在恢复会话", "session", shortSession(c.sessionID), "seq", seq)
		return interval, nil
	}

	payload := map[string]any{
		"op": opIdentify,
		"d": map[string]any{
			"token":   "QQBot " + token,
			"intents": Intents,
			"shard":   []int{0, 1},
			"properties": map[string]string{
				"$os":      "linux",
				"$browser": "qqbot-course-schedule",
				"$device":  "qqbot-course-schedule",
			},
		},
	}
	if err := writeFrame(conn, payload); err != nil {
		return 0, fmt.Errorf("发送 Identify 失败: %w", err)
	}
	return interval, nil
}

func writeFrame(conn *websocket.Conn, payload any) error {
	if err := conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return err
	}
	return conn.WriteJSON(payload)
}

func (c *Client) endpoint(ctx context.Context, token string) (string, error) {
	url := strings.TrimRight(c.cfg.Domain, "/") + "/gateway"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("构造 gateway 地址请求失败: %w", err)
	}
	request.Header.Set("Authorization", "QQBot "+token)
	response, err := c.http.Do(request)
	if err != nil {
		return "", fmt.Errorf("获取 gateway 地址失败: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if err != nil {
		return "", fmt.Errorf("读取 gateway 地址失败: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("获取 gateway 地址失败: HTTP %d", response.StatusCode)
	}
	var result struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("解析 gateway 地址失败: %w", err)
	}
	if strings.TrimSpace(result.URL) == "" {
		return "", errors.New("获取 gateway 地址失败: 响应缺少 url")
	}
	return result.URL, nil
}

func shortSession(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8] + "…"
}
