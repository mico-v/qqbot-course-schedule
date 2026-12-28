package bot

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const exportFileTTL = 24 * time.Hour

// SaveFile writes an export to data/files and returns its local path.
func (e *Env) SaveFile(content, extension string) (string, error) {
	dir := e.filesDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建导出目录失败: %w", err)
	}
	pruneFiles(dir)
	name := randomFileName(extension)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("写入导出文件失败: %w", err)
	}
	return path, nil
}

func (e *Env) filesDir() string {
	if e.FilesDir != "" {
		return e.FilesDir
	}
	return filepath.Join(e.DataDir, "files")
}

func randomFileName(extension string) string {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("schedule_%d%s", time.Now().UnixNano(), extension)
	}
	return "schedule_" + hex.EncodeToString(buf) + extension
}

func pruneFiles(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	now := time.Now()
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) > exportFileTTL {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

// exportFileName is the human-readable name shown in the chat file card.
func exportFileName(memberName string) string {
	name := strings.TrimSpace(memberName)
	name = strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\n', '\r', '\t':
			return -1
		default:
			return r
		}
	}, name)
	if name == "" {
		name = "成员"
	}
	runes := []rune(name)
	if len(runes) > 40 {
		name = string(runes[:40])
	}
	return name + "-课表.ics"
}
