package qqapi

import (
	"crypto/md5"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestHashUploadFileUsesExactTenMiBPrefix(t *testing.T) {
	size := int(mediaHashPrefixBytes) + 1
	content := make([]byte, size)
	for index := range content {
		content[index] = byte(index % 251)
	}
	path := filepath.Join(t.TempDir(), "large.bin")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	md5Sum, sha1Sum, prefixSum, err := hashUploadFile(file, int64(size))
	if err != nil {
		t.Fatalf("hashUploadFile: %v", err)
	}
	wholeMD5 := md5.Sum(content)
	wholeSHA1 := sha1.Sum(content)
	prefixMD5 := md5.Sum(content[:mediaHashPrefixBytes])
	if md5Sum != hex.EncodeToString(wholeMD5[:]) ||
		sha1Sum != hex.EncodeToString(wholeSHA1[:]) ||
		prefixSum != hex.EncodeToString(prefixMD5[:]) {
		t.Fatalf("checksums = %s %s %s", md5Sum, sha1Sum, prefixSum)
	}
}
