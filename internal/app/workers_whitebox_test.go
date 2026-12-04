package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/bot"
	"github.com/mico-v/qqbot-course-schedule/internal/render"
)

func TestImageWorkerPrunesAtStartupAndJoinsOnCancellation(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old.jpg")
	if err := os.WriteFile(old, []byte("expired"), 0o600); err != nil {
		t.Fatal(err)
	}
	expired := time.Now().Add(-2 * render.ImageTTL)
	if err := os.Chtimes(old, expired, expired); err != nil {
		t.Fatal(err)
	}
	application := &App{env: &bot.Env{ImagesDir: dir}}
	if err := application.startWorkers(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { application.cancelWorker(); application.workers.Wait() })
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(old); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("startup worker did not prune expired image")
		}
		time.Sleep(time.Millisecond)
	}
	application.cancelWorker()
	joined := make(chan struct{})
	go func() { application.workers.Wait(); close(joined) }()
	select {
	case <-joined:
	case <-time.After(time.Second):
		t.Fatal("workers did not join")
	}
}
