package qqapi

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	maxGroupMediaBytes      int64 = 200 << 20
	mediaHashPrefixBytes    int64 = 10002432
	defaultUploadRetryLimit       = 300 * time.Second
	defaultUploadRetryDelay       = time.Second
)

type uploadPrepareRequest struct {
	FileType int    `json:"file_type"`
	FileSize string `json:"file_size"`
	FileName string `json:"file_name"`
	MD5      string `json:"md5"`
	SHA1     string `json:"sha1"`
	MD5TenM  string `json:"md5_10m"`
}

type uploadPrepareResponse struct {
	UploadID     string       `json:"upload_id"`
	BlockSize    flexString   `json:"block_size"`
	Parts        []uploadPart `json:"parts"`
	UploadConfig uploadConfig `json:"upload_config"`
}

type uploadPart struct {
	Index        int        `json:"index"`
	PresignedURL string     `json:"presigned_url"`
	BlockSize    flexString `json:"block_size"`
}

type uploadConfig struct {
	RetryTimeout *int `json:"retry_timeout"`
	RetryDelay   *int `json:"retry_delay"`
}

type resolvedUploadPart struct {
	Index  int
	URL    string
	Offset int64
	Size   int64
}

type uploadPartFinishRequest struct {
	UploadID  string `json:"upload_id"`
	PartIndex int    `json:"part_index"`
	BlockSize string `json:"block_size"`
	MD5       string `json:"md5"`
}

type uploadCompleteRequest struct {
	FileType   int    `json:"file_type"`
	FileName   string `json:"file_name"`
	UploadID   string `json:"upload_id"`
	SrvSendMsg bool   `json:"srv_send_msg"`
}

// flexString accepts either a JSON string or integer for API fields documented
// as strings but emitted as numbers by some gateway deployments.
type flexString string

func (value *flexString) UnmarshalJSON(raw []byte) error {
	text := bytes.TrimSpace(raw)
	if len(text) == 0 || bytes.Equal(text, []byte("null")) {
		*value = ""
		return nil
	}
	if text[0] == '"' {
		var decoded string
		if err := json.Unmarshal(text, &decoded); err != nil {
			return err
		}
		*value = flexString(decoded)
		return nil
	}
	if _, err := strconv.ParseInt(string(text), 10, 64); err != nil {
		return fmt.Errorf("无法解析上传字段 %q: %w", text, err)
	}
	*value = flexString(text)
	return nil
}

func (c *Client) uploadGroupMedia(ctx context.Context, groupOpenID string, fileType int, filePath, fileName string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	file, err := os.Open(filePath)
	if err != nil {
		return "", fmt.Errorf("打开待上传文件失败: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", fmt.Errorf("读取待上传文件信息失败: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("待上传路径不是普通文件: %s", filePath)
	}
	size := info.Size()
	if size <= 0 {
		return "", fmt.Errorf("待上传文件为空: %s", filePath)
	}
	if size > maxGroupMediaBytes {
		return "", fmt.Errorf("待上传文件超过 200MB 限制")
	}
	if strings.TrimSpace(fileName) == "" {
		fileName = filepath.Base(filePath)
	}

	md5Sum, sha1Sum, md5Prefix, err := hashUploadFile(file, size)
	if err != nil {
		return "", err
	}
	prefix := fmt.Sprintf("/v2/groups/%s", url.PathEscape(groupOpenID))
	prepared, err := c.prepareGroupUpload(ctx, prefix, uploadPrepareRequest{
		FileType: fileType,
		FileSize: strconv.FormatInt(size, 10),
		FileName: fileName,
		MD5:      md5Sum,
		SHA1:     sha1Sum,
		MD5TenM:  md5Prefix,
	})
	if err != nil {
		return "", err
	}
	parts, err := resolveUploadParts(prepared, size)
	if err != nil {
		return "", err
	}
	retryLimit, retryDelay := uploadRetryPolicy(prepared.UploadConfig)
	for _, part := range parts {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		content := make([]byte, part.Size)
		n, readErr := file.ReadAt(content, part.Offset)
		if readErr != nil || int64(n) != part.Size {
			if readErr == nil {
				readErr = io.ErrUnexpectedEOF
			}
			return "", fmt.Errorf("读取上传分片 %d 失败: %w", part.Index, readErr)
		}
		if err := c.putUploadPart(ctx, part.URL, content, retryLimit, retryDelay); err != nil {
			return "", err
		}
		partMD5 := md5.Sum(content)
		if err := c.finishUploadPart(ctx, prefix, uploadPartFinishRequest{
			UploadID:  prepared.UploadID,
			PartIndex: part.Index,
			BlockSize: strconv.FormatInt(part.Size, 10),
			MD5:       hex.EncodeToString(partMD5[:]),
		}); err != nil {
			return "", err
		}
	}

	var uploaded mediaUploadResponse
	if err := c.request(ctx, http.MethodPost, prefix+"/files", uploadCompleteRequest{
		FileType: fileType,
		FileName: fileName,
		UploadID: prepared.UploadID,
	}, &uploaded, true); err != nil {
		return "", err
	}
	if uploaded.FileInfo == "" {
		return "", fmt.Errorf("媒体上传失败: 响应缺少 file_info")
	}
	return uploaded.FileInfo, nil
}

func hashUploadFile(file *os.File, size int64) (string, string, string, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", "", "", fmt.Errorf("定位待上传文件失败: %w", err)
	}
	wholeMD5 := md5.New()
	wholeSHA1 := sha1.New()
	prefixMD5 := md5.New()
	prefixSize := size
	if prefixSize > mediaHashPrefixBytes {
		prefixSize = mediaHashPrefixBytes
	}
	if _, err := io.CopyN(io.MultiWriter(wholeMD5, wholeSHA1, prefixMD5), file, prefixSize); err != nil {
		return "", "", "", fmt.Errorf("计算待上传文件校验值失败: %w", err)
	}
	if prefixSize < size {
		if _, err := io.CopyN(io.MultiWriter(wholeMD5, wholeSHA1), file, size-prefixSize); err != nil {
			return "", "", "", fmt.Errorf("计算待上传文件校验值失败: %w", err)
		}
	}
	return hex.EncodeToString(wholeMD5.Sum(nil)), hex.EncodeToString(wholeSHA1.Sum(nil)), hex.EncodeToString(prefixMD5.Sum(nil)), nil
}

func (c *Client) prepareGroupUpload(ctx context.Context, prefix string, request uploadPrepareRequest) (uploadPrepareResponse, error) {
	var prepared uploadPrepareResponse
	if err := c.request(ctx, http.MethodPost, prefix+"/upload_prepare", request, &prepared, true); err != nil {
		return uploadPrepareResponse{}, err
	}
	if strings.TrimSpace(prepared.UploadID) == "" {
		return uploadPrepareResponse{}, fmt.Errorf("预上传失败: 响应缺少 upload_id")
	}
	return prepared, nil
}

func resolveUploadParts(prepared uploadPrepareResponse, fileSize int64) ([]resolvedUploadPart, error) {
	if len(prepared.Parts) == 0 {
		return nil, fmt.Errorf("预上传失败: 响应缺少分片列表")
	}
	defaultSize, defaultErr := parsePositiveUploadSize(prepared.BlockSize)
	rawParts := append([]uploadPart(nil), prepared.Parts...)
	sort.SliceStable(rawParts, func(i, j int) bool {
		return rawParts[i].Index < rawParts[j].Index
	})
	resolved := make([]resolvedUploadPart, 0, len(rawParts))
	var offset int64
	for position, raw := range rawParts {
		if raw.Index < 0 || (position > 0 && raw.Index <= rawParts[position-1].Index) {
			return nil, fmt.Errorf("预上传响应分片序号无效: %d", raw.Index)
		}
		if strings.TrimSpace(raw.PresignedURL) == "" {
			return nil, fmt.Errorf("预上传响应缺少分片 %d 的上传地址", raw.Index)
		}
		partSize, err := parsePositiveUploadSize(raw.BlockSize)
		if err != nil {
			if defaultErr != nil {
				return nil, fmt.Errorf("预上传响应缺少分片 %d 大小", raw.Index)
			}
			partSize = defaultSize
		}
		if partSize > fileSize-offset {
			return nil, fmt.Errorf("预上传响应分片 %d 超出文件大小", raw.Index)
		}
		resolved = append(resolved, resolvedUploadPart{
			Index:  raw.Index,
			URL:    raw.PresignedURL,
			Offset: offset,
			Size:   partSize,
		})
		offset += partSize
	}
	if offset != fileSize {
		return nil, fmt.Errorf("预上传响应分片总大小 %d 与文件大小 %d 不一致", offset, fileSize)
	}
	return resolved, nil
}

func parsePositiveUploadSize(value flexString) (int64, error) {
	size, err := strconv.ParseInt(strings.TrimSpace(string(value)), 10, 64)
	if err != nil || size <= 0 {
		return 0, fmt.Errorf("上传大小无效: %q", value)
	}
	return size, nil
}

func uploadRetryPolicy(cfg uploadConfig) (time.Duration, time.Duration) {
	timeout := defaultUploadRetryLimit
	delay := defaultUploadRetryDelay
	if cfg.RetryTimeout != nil {
		timeout = time.Duration(*cfg.RetryTimeout) * time.Second
		if timeout < 0 {
			timeout = 0
		}
	}
	if cfg.RetryDelay != nil {
		delay = time.Duration(*cfg.RetryDelay) * time.Second
		if delay < 0 {
			delay = 0
		}
	}
	return timeout, delay
}

func (c *Client) putUploadPart(ctx context.Context, target string, content []byte, retryLimit, retryDelay time.Duration) error {
	deadline := time.Now().Add(retryLimit)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		retryable, err := c.putUploadPartOnce(ctx, target, content)
		if err == nil {
			return nil
		}
		if !retryable || retryLimit <= 0 {
			return err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 || retryDelay > remaining {
			return err
		}
		if retryDelay > 0 {
			timer := time.NewTimer(retryDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
}

func (c *Client) putUploadPartOnce(ctx context.Context, target string, content []byte) (bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, target, bytes.NewReader(content))
	if err != nil {
		return false, fmt.Errorf("构造分片上传请求失败: %w", err)
	}
	client := c.mediaHTTP
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return true, fmt.Errorf("上传媒体分片失败: %w", err)
	}
	defer response.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if response.StatusCode >= http.StatusOK && response.StatusCode < http.StatusMultipleChoices {
		if readErr != nil {
			return true, fmt.Errorf("读取分片上传响应失败: %w", readErr)
		}
		return false, nil
	}
	apiErr := parseAPIError(response.StatusCode, raw)
	retryable := response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= http.StatusInternalServerError
	return retryable, fmt.Errorf("上传媒体分片失败: %w", apiErr)
}

func (c *Client) finishUploadPart(ctx context.Context, prefix string, request uploadPartFinishRequest) error {
	return c.request(ctx, http.MethodPost, prefix+"/upload_part_finish", request, nil, true)
}
