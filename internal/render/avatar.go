package render

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	xdraw "golang.org/x/image/draw"
)

const (
	botAvatarTTL        = 24 * time.Hour
	botAvatarTimeout    = 3 * time.Second
	maxAvatarBytes      = 5 << 20
	botAvatarSize       = 88
	maxAvatarPixels     = 4 << 20
	maxCachedAvatarSize = 128
)

// FetchBotAvatar downloads the bot's own avatar (URL comes from GET /users/@me),
// caching it under dataDir/avatars for 24h. It returns nil on any failure so a
// missing avatar never blocks rendering.
func FetchBotAvatar(ctx context.Context, avatarURL, dataDir string) *image.RGBA {
	avatarURL = stringTrimSpace(avatarURL)
	if avatarURL == "" {
		return nil
	}
	img := FetchImage(ctx, avatarURL, filepath.Join(dataDir, "avatars", "bot.png"), botAvatarTTL)
	if img == nil {
		return nil
	}
	return circleImage(img, botAvatarSize)
}

// FetchImage returns a cached remote image when fresh, otherwise downloads and
// caches it. It returns nil on any failure; callers fall back to placeholders.
func FetchImage(ctx context.Context, url, cachePath string, ttl time.Duration) image.Image {
	if cached := readFreshImage(cachePath, ttl); cached != nil {
		return cached
	}
	client := &http.Client{Timeout: botAvatarTimeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	downloaded, err := decodeAvatar(resp.Body)
	if err != nil {
		return nil
	}
	writeImageCache(cachePath, downloaded)
	return downloaded
}

// decodeAvatar bounds both compressed input and decoded pixels before decoding,
// then retains only the resolution used by cards rather than full-size photos.
func decodeAvatar(reader io.Reader) (image.Image, error) {
	raw, err := io.ReadAll(io.LimitReader(reader, maxAvatarBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxAvatarBytes {
		return nil, fmt.Errorf("头像文件过大")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if config.Width < 1 || config.Height < 1 || config.Width > maxAvatarPixels/config.Height {
		return nil, fmt.Errorf("头像像素过多")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	longest := max(config.Width, config.Height)
	if longest <= maxCachedAvatarSize {
		return img, nil
	}
	width := max(1, config.Width*maxCachedAvatarSize/longest)
	height := max(1, config.Height*maxCachedAvatarSize/longest)
	small := image.NewRGBA(image.Rect(0, 0, width, height))
	xdraw.BiLinear.Scale(small, small.Bounds(), img, img.Bounds(), xdraw.Src, nil)
	return small, nil
}

func readFreshImage(path string, maxAge time.Duration) image.Image {
	info, err := os.Stat(path)
	if err != nil || time.Since(info.ModTime()) > maxAge {
		return nil
	}
	return readImage(path)
}

func readImage(path string) image.Image {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	img, err := decodeAvatar(file)
	if err != nil {
		return nil
	}
	return img
}

// LoadCachedBotAvatar returns the on-disk bot avatar for immediate display
// after a restart, regardless of the refresh TTL. It returns nil when absent.
func LoadCachedBotAvatar(dataDir string) *image.RGBA {
	img := readImage(filepath.Join(dataDir, "avatars", "bot.png"))
	if img == nil {
		return nil
	}
	return circleImage(img, botAvatarSize)
}

func writeImageCache(path string, img image.Image) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, time.Now().UnixNano())
	file, err := os.Create(tmp)
	if err != nil {
		return
	}
	if err := png.Encode(file, img); err != nil {
		file.Close()
		os.Remove(tmp)
		return
	}
	file.Close()
	_ = os.Rename(tmp, path)
}

func stringTrimSpace(value string) string {
	for len(value) > 0 && (value[0] == ' ' || value[0] == '\t' || value[0] == '\n' || value[0] == '\r') {
		value = value[1:]
	}
	for len(value) > 0 {
		last := value[len(value)-1]
		if last != ' ' && last != '\t' && last != '\n' && last != '\r' {
			break
		}
		value = value[:len(value)-1]
	}
	return value
}
