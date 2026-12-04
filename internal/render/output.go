package render

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ImageTTL is how long generated cards stay on disk.
const ImageTTL = 24 * time.Hour

// SaveJPEG writes img as a JPEG into dir and returns the generated file name.
// The file name is unguessable so the public image route cannot be enumerated.
func SaveJPEG(img image.Image, dir, baseName string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建图片目录失败: %w", err)
	}
	name := fmt.Sprintf("%s_%s.jpg", sanitizeName(baseName), randomHex(16))
	path := filepath.Join(dir, name)
	file, err := os.Create(path)
	if err != nil {
		return "", fmt.Errorf("创建图片失败: %w", err)
	}
	defer file.Close()
	if err := jpeg.Encode(file, img, &jpeg.Options{Quality: 80}); err != nil {
		file.Close()
		os.Remove(path)
		return "", fmt.Errorf("编码 JPEG 失败: %w", err)
	}
	if err := file.Close(); err != nil {
		os.Remove(path)
		return "", fmt.Errorf("关闭图片失败: %w", err)
	}
	return name, nil
}

const imagePruneBatch = 128

// PruneImages removes expired JPEG files in bounded, cancellable directory batches.
// Missing directories are normal before the first card is generated.
func PruneImages(ctx context.Context, dir string, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	directory, err := os.Open(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("打开图片目录失败: %w", err)
	}
	defer directory.Close()
	for {
		entries, readErr := directory.ReadDir(imagePruneBatch)
		if readErr != nil && readErr != io.EOF {
			return fmt.Errorf("读取图片目录失败: %w", readErr)
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || strings.ToLower(filepath.Ext(entry.Name())) != ".jpg" {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return fmt.Errorf("读取图片信息失败: %w", err)
			}
			if now.Sub(info.ModTime()) > ImageTTL {
				if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !os.IsNotExist(err) {
					return fmt.Errorf("清理图片失败: %w", err)
				}
			}
		}
		if readErr == io.EOF {
			return nil
		}
	}
}

func sanitizeName(name string) string {
	var builder strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			builder.WriteRune(r)
		default:
			builder.WriteByte('_')
		}
	}
	result := strings.Trim(builder.String(), "_")
	if result == "" {
		return "card"
	}
	return result
}

func randomHex(bytes int) string {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}
