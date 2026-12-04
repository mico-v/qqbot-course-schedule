package bot

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func waitAvatarFlights(t *testing.T, env *Env) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		env.avatarMu.Lock()
		flights := len(env.avatarFlights)
		env.avatarMu.Unlock()
		if flights == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("avatar downloads did not cancel")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestAvatarBudgetReturnsStaleAndDoesNotPoisonFailureCache(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(server.Close)
	oldURL := qqAvatarURL
	qqAvatarURL = func(qq string) string { return server.URL + "/" + qq }
	t.Cleanup(func() { qqAvatarURL = oldURL })
	env := &Env{DataDir: t.TempDir()}
	stale := image.NewRGBA(image.Rect(0, 0, 2, 2))
	env.rememberAvatar("1", stale, -time.Hour)
	bindings := map[string]string{}
	var ids []string
	for i := 1; i <= 20; i++ {
		id := fmt.Sprint(i)
		bindings[id] = id
		ids = append(ids, id)
	}
	start := time.Now()
	got := env.memberAvatarsForBindings(context.Background(), bindings, ids)
	if time.Since(start) > time.Second {
		t.Fatal("avatar budget exceeded")
	}
	if got["1"] != stale {
		t.Fatal("stale avatar not retained")
	}
	waitAvatarFlights(t, env)
	env.avatarMu.Lock()
	defer env.avatarMu.Unlock()
	if len(env.avatarCache) != 1 || env.avatarCache["1"].expires.After(time.Now()) {
		t.Fatalf("cancellation poisoned cache: %+v", env.avatarCache)
	}
}

func TestAvatarDownloadDeduplication(t *testing.T) {
	var hits atomic.Int32
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_ = png.Encode(w, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	}))
	t.Cleanup(server.Close)
	oldURL := qqAvatarURL
	qqAvatarURL = func(string) string { return server.URL }
	t.Cleanup(func() { qqAvatarURL = oldURL })
	env := &Env{DataDir: t.TempDir()}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	result := make(chan image.Image, 2)
	go func() { result <- env.fetchQQAvatar(ctx, "123") }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("request did not start")
	}
	go func() { result <- env.fetchQQAvatar(ctx, "123") }()
	close(release)
	for i := 0; i < 2; i++ {
		select {
		case img := <-result:
			if img == nil {
				t.Fatal("missing shared image")
			}
		case <-ctx.Done():
			t.Fatal("shared fetch stalled")
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("downloads=%d", hits.Load())
	}
}

func TestAvatarConcurrentCommandsShareDownloadLimit(t *testing.T) {
	var active, peak atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := active.Add(1)
		for old := peak.Load(); n > old; old = peak.Load() {
			if peak.CompareAndSwap(old, n) {
				break
			}
		}
		defer active.Add(-1)
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)
	oldURL := qqAvatarURL
	qqAvatarURL = func(qq string) string { return server.URL + "/" + qq }
	t.Cleanup(func() { qqAvatarURL = oldURL })
	env := &Env{DataDir: t.TempDir()}
	var wg sync.WaitGroup
	for call := 0; call < 2; call++ {
		wg.Add(1)
		go func(call int) {
			defer wg.Done()
			bindings := map[string]string{}
			var ids []string
			for i := 0; i < 12; i++ {
				id := fmt.Sprintf("%d-%d", call, i)
				bindings[id] = id
				ids = append(ids, id)
			}
			env.memberAvatarsForBindings(context.Background(), bindings, ids)
		}(call)
	}
	wg.Wait()
	waitAvatarFlights(t, env)
	if peak.Load() > qqAvatarFetchLimit || peak.Load() == 0 {
		t.Fatalf("peak=%d", peak.Load())
	}
}

func TestAvatarCacheCapacityAndStaleOnHTTPFailure(t *testing.T) {
	env := &Env{DataDir: t.TempDir()}
	for i := 0; i < qqAvatarCacheLimit+10; i++ {
		env.rememberAvatar(fmt.Sprint(i), nil, time.Hour)
	}
	if len(env.avatarCache) > qqAvatarCacheLimit {
		t.Fatalf("cache=%d", len(env.avatarCache))
	}
	env.rememberAvatar("expired", nil, -time.Hour)
	env.rememberAvatar("new", nil, time.Hour)
	if len(env.avatarCache) > qqAvatarCacheLimit {
		t.Fatal("expired eviction failed")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	t.Cleanup(server.Close)
	oldURL := qqAvatarURL
	qqAvatarURL = func(string) string { return server.URL }
	t.Cleanup(func() { qqAvatarURL = oldURL })
	stale := image.NewRGBA(image.Rect(0, 0, 2, 2))
	env.rememberAvatar("stale", stale, -time.Hour)
	if got := env.fetchQQAvatar(context.Background(), "stale"); got != stale {
		t.Fatal("HTTP failure discarded stale image")
	}
	if got, ok := env.avatarFromCache("stale"); !ok || got != stale {
		t.Fatal("stale fallback was not cached briefly")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if img := env.fetchQQAvatar(ctx, "canceled"); img != nil {
		t.Fatal("canceled request returned unexpected avatar")
	}
}
