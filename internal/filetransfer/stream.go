package filetransfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/2fa0/snapover/internal/atomicfile"
)

// ErrChecksumMismatch is returned when an incoming stream's SHA-256 digest does
// not match the expected hex digest.
var ErrChecksumMismatch = errors.New("文件校验失败")

// SaveStream writes a streamed file into dir using the same atomic staging,
// disk-space validation, and unique-name publishing as Incoming, while checking
// an optional hex-encoded SHA-256 digest.
func SaveStream(ctx context.Context, dir, name string, size int64, r io.Reader, expectedSHA256 string, onProgress func(done, total int64)) (string, error) {
	if size < 0 {
		return "", errors.New("文件大小无效")
	}
	safeName, err := SafeName(name)
	if err != nil {
		return "", err
	}
	if err := CheckReceiveDir(dir); err != nil {
		return "", err
	}
	if err := checkDiskSpace(dir, size); err != nil {
		return "", err
	}
	stageDir, err := os.MkdirTemp(dir, ".snapover-incoming-")
	if err != nil {
		return "", fmt.Errorf("无法创建接收暂存目录：%w", err)
	}
	partPath := filepath.Join(stageDir, "contents.part")
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		_ = os.Remove(stageDir)
		return "", fmt.Errorf("无法写入接收文件夹：%w", err)
	}
	activeParts.Store(partKey(stageDir), true)
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(partPath)
		_ = os.Remove(stageDir)
		activeParts.Delete(partKey(stageDir))
	}
	defer cleanup()

	var hasher = sha256.New()
	expectedSHA256 = strings.ToLower(strings.TrimSpace(expectedSHA256))
	buf := make([]byte, 64*1024)
	var written int64
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, readErr := r.Read(buf)
		if n > 0 {
			if int64(n) > size-written {
				return "", errors.New("文件大小超出声明值")
			}
			if wn, werr := f.Write(buf[:n]); werr != nil || wn != n {
				if werr == nil {
					werr = io.ErrShortWrite
				}
				return "", fmt.Errorf("写入文件失败：%w", werr)
			}
			if expectedSHA256 != "" {
				_, _ = hasher.Write(buf[:n])
			}
			written += int64(n)
			if onProgress != nil {
				onProgress(written, size)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", fmt.Errorf("读取传输流失败：%w", readErr)
		}
	}
	if written != size {
		return "", errors.New("文件不完整，请重新发送")
	}
	if expectedSHA256 != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if got != expectedSHA256 {
			return "", ErrChecksumMismatch
		}
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	ext := filepath.Ext(safeName)
	stem := strings.TrimSuffix(safeName, ext)
	for i := 0; i < 10000; i++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		candidate := safeName
		if i > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		target := filepath.Join(dir, candidate)
		if err := publishFile(partPath, target); err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return "", fmt.Errorf("保存文件失败：%w", err)
		}
		if err := atomicfile.SyncDir(dir); err != nil {
			slog.Warn("文件已保存，但目录同步失败，断电后可能无法保留", "file", candidate, "err", err)
		}
		return target, nil
	}
	return "", errors.New("同名文件过多，请清理接收文件夹")
}
