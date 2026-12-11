// Package localsend implements the LocalSend Protocol v2.2 for LAN discovery
// and bidirectional file/text transfer without pairing.
package localsend

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"time"
)

const (
	DefaultPort     = 53317
	MulticastAddr   = "224.0.0.167"
	ProtocolVersion = "2.1"

	maxPortFallback        = 15
	peerTTL                = 10 * time.Minute
	confirmTimeout         = 60 * time.Second
	uploadIdleTimeout      = 45 * time.Second
	maxMessagePreviewBytes = 16 * 1024
)

var (
	ErrPlaintextPIN = errors.New("对方需要 PIN，请在对方设备开启 HTTPS 后重试")
	ErrPINRequired  = errors.New("对方需要 PIN 码")
	ErrRejected     = errors.New("对方拒绝了此次发送")
	ErrBusy         = errors.New("对方正在接收其他文件，请稍后重试")
	ErrCancelled    = errors.New("传输已取消")
)

// DeviceInfo is the LocalSend v2 device announcement and registration payload.
type DeviceInfo struct {
	Alias       string `json:"alias"`
	Version     string `json:"version"`
	DeviceModel string `json:"deviceModel,omitempty"`
	DeviceType  string `json:"deviceType,omitempty"`
	Fingerprint string `json:"fingerprint"`
	Port        int    `json:"port"`
	Protocol    string `json:"protocol"`
	Download    bool   `json:"download"`
}

// MulticastMessage is broadcast on 224.0.0.167:53317.
type MulticastMessage struct {
	Alias       string `json:"alias"`
	Version     string `json:"version"`
	DeviceModel string `json:"deviceModel,omitempty"`
	DeviceType  string `json:"deviceType,omitempty"`
	Fingerprint string `json:"fingerprint"`
	Port        int    `json:"port"`
	Protocol    string `json:"protocol"`
	Download    bool   `json:"download"`
	Announce    bool   `json:"announce"`
}

// Peer represents a discovered LocalSend device on the local network.
type Peer struct {
	Info      DeviceInfo
	IP        string
	LastSeen  time.Time
	AllowHTTP bool
}

// DisplayName returns a readable label for UI lists.
func (p Peer) DisplayName() string {
	if strings.TrimSpace(p.Info.Alias) != "" {
		return p.Info.Alias
	}
	if p.Info.DeviceModel != "" {
		return p.Info.DeviceModel
	}
	return p.IP
}

// FileMetadata describes one file or text item in prepare-upload.
type FileMetadata struct {
	ID       string         `json:"id"`
	FileName string         `json:"fileName"`
	Size     int64          `json:"size"`
	FileType string         `json:"fileType"`
	SHA256   string         `json:"sha256,omitempty"`
	Preview  string         `json:"preview,omitempty"`
	Metadata *FileTimestamp `json:"metadata,omitempty"`
}

// FileTimestamp holds optional RFC3339 file timestamps.
type FileTimestamp struct {
	Modified string `json:"modified,omitempty"`
	Accessed string `json:"accessed,omitempty"`
}

// PrepareUploadRequest is POST /api/localsend/v2/prepare-upload.
type PrepareUploadRequest struct {
	Info  DeviceInfo              `json:"info"`
	Files map[string]FileMetadata `json:"files"`
}

// PrepareUploadResponse returns the session ID and per-file upload tokens.
type PrepareUploadResponse struct {
	SessionID string            `json:"sessionId"`
	Files     map[string]string `json:"files"`
}

// IncomingDecision represents the user's choice for an incoming LocalSend request.
type IncomingDecision int

const (
	DecisionReject IncomingDecision = iota
	DecisionAccept
	DecisionAcceptCopy // for text-only requests: save to history AND copy to clipboard
)

// IncomingRequest is delivered to the UI when a remote LocalSend peer initiates a transfer.
type IncomingRequest struct {
	SessionID   string
	Sender      DeviceInfo
	RemoteIP    string
	Files       []FileMetadata
	TotalSize   int64
	IsTextOnly  bool
	TextContent string
	decisionCh  chan IncomingDecision
	ctx         context.Context
}

// Cancelled reports whether the sender or service has closed the request.
func (r *IncomingRequest) Cancelled() bool { return r.ctx != nil && r.ctx.Err() != nil }

// Decide resolves the incoming request once. Safe to call multiple times.
func (r *IncomingRequest) Decide(d IncomingDecision) {
	select {
	case r.decisionCh <- d:
	default:
	}
}

// TransferEvent reports the outcome of an incoming LocalSend transfer.
type TransferEvent struct {
	SessionID  string
	SenderName string
	State      string // "complete", "error", "cancelled"
	FileName   string
	FilePath   string
	FileCount  int
	Message    string
	IsText     bool
	Text       string
	CopyText   bool
}

func defaultDeviceModel() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	default:
		return runtime.GOOS
	}
}

// isTextOnlyRequest recognizes a single inline message carrying its full payload in Preview.
func isTextOnlyRequest(files []FileMetadata) (bool, string) {
	if len(files) != 1 {
		return false, ""
	}
	f := files[0]
	ft := strings.ToLower(strings.TrimSpace(f.FileType))
	if ft != "text/plain" && !strings.HasPrefix(ft, "text/plain;") {
		return false, ""
	}
	if f.Preview != "" && len(f.Preview) <= maxMessagePreviewBytes && int64(len(f.Preview)) == f.Size {
		return true, f.Preview
	}
	return false, ""
}
