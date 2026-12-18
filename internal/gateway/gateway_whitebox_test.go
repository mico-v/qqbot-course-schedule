package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/mico-v/qqbot-course-schedule/internal/bot"
	"github.com/mico-v/qqbot-course-schedule/internal/config"
	"github.com/mico-v/qqbot-course-schedule/internal/qqapi"
	"github.com/mico-v/qqbot-course-schedule/internal/webhook"
)

const testSecret = "test-secret"

type platform struct {
	t        *testing.T
	server   *httptest.Server
	onConn   func(conn *websocket.Conn)
	sendCh   chan map[string]any
	mu       sync.Mutex
	sends    []map[string]any
	gatewayE int
	gatewayF int
}

func newPlatform(t *testing.T) *platform {
	t.Helper()
	p := &platform{t: t, sendCh: make(chan map[string]any, 16)}
	upgrader := websocket.Upgrader{}
	mux := http.NewServeMux()
	mux.HandleFunc("/app/getAppAccessToken", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "test-token", "expires_in": "7200"})
	})
	mux.HandleFunc("/gateway", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.gatewayE++
		p.mu.Unlock()
		if r.Header.Get("Authorization") != "QQBot test-token" {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		url := "ws" + strings.TrimPrefix(p.server.URL, "http") + "/ws"
		_ = json.NewEncoder(w).Encode(map[string]string{"url": url})
	})
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		if p.onConn != nil {
			p.onConn(conn)
			return
		}
		_ = conn.Close()
	})
	mux.HandleFunc("/v2/groups/", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		p.mu.Lock()
		p.sends = append(p.sends, body)
		p.mu.Unlock()
		p.sendCh <- body
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "sent-1"})
	})
	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	return p
}

func (p *platform) config() *config.Config {
	return &config.Config{
		AppID:         "10000",
		Secret:        testSecret,
		Domain:        p.server.URL,
		TokenEndpoint: p.server.URL + "/app/getAppAccessToken",
		EventMode:     config.EventModeWebSocket,
		Database:      "test.db",
		DataDir:       p.t.TempDir(),
		LogLevel:      "error",
	}
}

func (p *platform) newClient(t *testing.T) (*Client, *webhook.Dispatcher) {
	t.Helper()
	cfg := p.config()
	api := qqapi.New(cfg)
	dispatcher := webhook.NewDispatcher(api, cfg.Secret, bot.NewDefaultHandler(nil))
	client := New(cfg, api, dispatcher)
	client.backoffMin = 10 * time.Millisecond
	client.backoffMax = 20 * time.Millisecond
	return client, dispatcher
}

type authFrame struct {
	Op int            `json:"op"`
	D  map[string]any `json:"d"`
}

func receiveAuth(t *testing.T, ch <-chan authFrame) authFrame {
	t.Helper()
	select {
	case auth := <-ch:
		return auth
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for Identify/Resume")
		return authFrame{}
	}
}

func waitSend(t *testing.T, ch <-chan map[string]any) map[string]any {
	t.Helper()
	select {
	case message := <-ch:
		return message
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for outgoing message")
		return nil
	}
}

func TestGatewayDispatchesGroupMessageAndResumes(t *testing.T) {
	p := newPlatform(t)
	authCh := make(chan authFrame, 4)
	var connections atomic.Int32
	p.onConn = func(conn *websocket.Conn) {
		defer conn.Close()
		index := connections.Add(1)
		_ = conn.WriteJSON(map[string]any{"op": opHello, "d": map[string]any{"heartbeat_interval": 60000}})
		var auth authFrame
		if err := conn.ReadJSON(&auth); err != nil {
			return
		}
		authCh <- auth
		_ = conn.WriteJSON(map[string]any{"op": 0, "s": 1, "t": "READY", "d": map[string]any{"session_id": "sess-1234"}})
		if index == 1 {
			_ = conn.WriteJSON(map[string]any{
				"id": "evt-1", "op": 0, "s": 2, "t": "GROUP_AT_MESSAGE_CREATE",
				"d": map[string]any{
					"id": "msg-1", "content": "/ping", "group_openid": "GROUP",
					"author": map[string]any{"id": "U1", "member_openid": "U1", "bot": false},
				},
			})
			_ = conn.WriteJSON(map[string]any{"op": opReconnect})
			return
		}
		_ = conn.WriteJSON(map[string]any{"op": 0, "s": 0, "t": "RESUMED", "d": ""})
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}

	client, _ := p.newClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		client.Run(ctx)
		close(done)
	}()

	identify := receiveAuth(t, authCh)
	if identify.Op != opIdentify {
		t.Fatalf("first auth op = %d, want Identify", identify.Op)
	}
	if got := identify.D["token"]; got != "QQBot test-token" {
		t.Errorf("token = %v", got)
	}
	if got := identify.D["intents"]; got != float64(Intents) {
		t.Errorf("intents = %v, want %d", got, Intents)
	}

	message := waitSend(t, p.sendCh)
	if message["content"] != "pong" {
		t.Fatalf("content = %v, want pong", message["content"])
	}

	resume := receiveAuth(t, authCh)
	if resume.Op != opResume {
		t.Fatalf("second auth op = %d, want Resume", resume.Op)
	}
	if resume.D["session_id"] != "sess-1234" {
		t.Errorf("session_id = %v", resume.D["session_id"])
	}
	if resume.D["seq"] != float64(2) {
		t.Errorf("seq = %v, want 2", resume.D["seq"])
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop after cancel")
	}
}

func TestGatewayReidentifiesAfterInvalidSession(t *testing.T) {
	p := newPlatform(t)
	authCh := make(chan authFrame, 4)
	var connections atomic.Int32
	p.onConn = func(conn *websocket.Conn) {
		defer conn.Close()
		index := connections.Add(1)
		_ = conn.WriteJSON(map[string]any{"op": opHello, "d": map[string]any{"heartbeat_interval": 60000}})
		var auth authFrame
		if err := conn.ReadJSON(&auth); err != nil {
			return
		}
		authCh <- auth
		if index == 1 {
			_ = conn.WriteJSON(map[string]any{"op": 0, "s": 1, "t": "READY", "d": map[string]any{"session_id": "gone-session"}})
			_ = conn.WriteJSON(map[string]any{"id": "evt-1", "op": 0, "s": 2, "t": "GROUP_AT_MESSAGE_CREATE", "d": map[string]any{}})
			_ = conn.WriteJSON(map[string]any{"op": opInvalidSession, "d": true})
			return
		}
		_ = conn.WriteJSON(map[string]any{"op": 0, "s": 1, "t": "READY", "d": map[string]any{"session_id": "fresh-session"}})
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}

	client, _ := p.newClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		client.Run(ctx)
		close(done)
	}()

	if first := receiveAuth(t, authCh); first.Op != opIdentify {
		t.Fatalf("first auth op = %d", first.Op)
	}
	second := receiveAuth(t, authCh)
	if second.Op != opIdentify {
		t.Fatalf("after invalid session op = %d, want Identify", second.Op)
	}

	cancel()
	<-done
}

func TestGatewaySendsHeartbeatsAndReconnectsWhenUnacked(t *testing.T) {
	p := newPlatform(t)
	var connections atomic.Int32
	var heartbeats atomic.Int32
	firstHeartbeat := make(chan json.RawMessage, 1)
	var once sync.Once
	authCh := make(chan authFrame, 4)
	p.onConn = func(conn *websocket.Conn) {
		defer conn.Close()
		connections.Add(1)
		_ = conn.WriteJSON(map[string]any{"op": opHello, "d": map[string]any{"heartbeat_interval": 20}})
		var auth authFrame
		if err := conn.ReadJSON(&auth); err != nil {
			return
		}
		authCh <- auth
		_ = conn.WriteJSON(map[string]any{"op": 0, "s": 1, "t": "READY", "d": map[string]any{"session_id": "hb-session"}})
		for {
			var message frame
			if err := conn.ReadJSON(&message); err != nil {
				return
			}
			if message.Op != opHeartbeat {
				continue
			}
			count := heartbeats.Add(1)
			once.Do(func() { firstHeartbeat <- message.D })
			if count == 1 {
				_ = conn.WriteJSON(map[string]any{"op": opHeartbeatAck})
			}
			// Stop acknowledging: the client must drop the connection.
		}
	}

	client, _ := p.newClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		client.Run(ctx)
		close(done)
	}()

	receiveAuth(t, authCh)
	deadline := time.After(5 * time.Second)
	for connections.Load() < 2 {
		select {
		case <-deadline:
			t.Fatal("gateway did not reconnect after missed heartbeats")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if heartbeats.Load() < 3 {
		t.Errorf("heartbeats = %d, want at least 3", heartbeats.Load())
	}
	if d := <-firstHeartbeat; string(d) != "1" {
		t.Errorf("first heartbeat d = %s, want the READY sequence 1", d)
	}
	if second := receiveAuth(t, authCh); second.Op != opResume {
		t.Errorf("resume op = %d, want %d", second.Op, opResume)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop after cancel")
	}
}

func TestGatewayEndpointErrors(t *testing.T) {
	p := newPlatform(t)
	client, _ := p.newClient(t)

	url, err := client.endpoint(context.Background(), "test-token")
	if err != nil {
		t.Fatalf("endpoint: %v", err)
	}
	if !strings.HasPrefix(url, "ws") {
		t.Errorf("endpoint url = %q", url)
	}
	if _, err := client.endpoint(context.Background(), "wrong-token"); err == nil {
		t.Fatal("401 gateway response should fail")
	}
	if client.heartbeatPayload() != nil {
		t.Error("heartbeat payload should be null before the first dispatch")
	}
	client.seq.Store(42)
	if got := client.heartbeatPayload(); got != int64(42) {
		t.Errorf("heartbeat payload = %v, want 42", got)
	}
}

func TestGatewayHandshakeRejectsUnexpectedFirstFrame(t *testing.T) {
	p := newPlatform(t)
	p.onConn = func(conn *websocket.Conn) {
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"op": opHeartbeatAck})
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}
	client, _ := p.newClient(t)
	dialer := *websocket.DefaultDialer
	dialer.Subprotocols = nil
	conn, _, err := dialer.Dial("ws"+strings.TrimPrefix(p.server.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	if _, err := client.handshake(conn, "test-token"); err == nil {
		t.Fatal("handshake with non-Hello first frame should fail")
	}
}
