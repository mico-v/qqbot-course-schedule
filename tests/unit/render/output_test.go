package render_test

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/render"
)

func TestSaveJPEGDoesNotScanAndCleanerOnlyRemovesExpiredImages(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for _, name := range []string{"old.jpg", "fresh.jpg", "keep.txt", "upper.JPG"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if name != "fresh.jpg" {
			if err := os.Chtimes(path, now.Add(-2*render.ImageTTL), now.Add(-2*render.ImageTTL)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "directory.jpg"), 0o700); err != nil {
		t.Fatal(err)
	}
	name, err := render.SaveJPEG(image.NewRGBA(image.Rect(0, 0, 20, 20)), dir, "中文/preview")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "old.jpg")); err != nil {
		t.Fatal("save unexpectedly swept old images")
	}
	if err := render.PruneImages(context.Background(), dir, now); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"old.jpg", "upper.JPG"} {
		if _, err := os.Stat(filepath.Join(dir, file)); !os.IsNotExist(err) {
			t.Fatalf("not pruned %s: %v", file, err)
		}
	}
	for _, file := range []string{"fresh.jpg", "keep.txt", "directory.jpg", name} {
		if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
			t.Fatalf("removed %s: %v", file, err)
		}
	}
}

func TestImageCleanerMissingDirectoryCancellationAndErrors(t *testing.T) {
	dir := t.TempDir()
	if err := render.PruneImages(context.Background(), filepath.Join(dir, "missing"), time.Now()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := render.PruneImages(ctx, dir, time.Now()); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := render.SaveJPEG(image.NewRGBA(image.Rect(0, 0, 1, 1)), file, "x"); err == nil {
		t.Fatal("accepted non-directory")
	}
	if err := render.PruneImages(context.Background(), file, time.Now()); err == nil {
		t.Fatal("accepted non-directory")
	}
}
