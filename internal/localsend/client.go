package localsend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/2fa0/snapover/internal/filetransfer"
	"github.com/2fa0/snapover/internal/identity"
	"github.com/2fa0/snapover/internal/lan"
)

type peerClient struct {
	*http.Client
	baseURL string
}

func (s *Service) clientFor(peer Peer, discovery bool) (peerClient, error) {
	ip := net.ParseIP(peer.IP).To4()
	port := peer.Info.Port
	if ip == nil || port < 1 || port > 65535 {
		return peerClient{}, errors.New("LocalSend 设备地址无效")
	}
	protocol := peer.Info.Protocol
	if protocol != "https" && (protocol != "http" || (!discovery && !peer.AllowHTTP)) {
		return peerClient{}, errors.New("未确认明文 LocalSend 传输")
	}
	fingerprint := normalizeFingerprint(peer.Info.Fingerprint)
	if protocol == "https" && fingerprint == "" {
		return peerClient{}, errors.New("LocalSend 设备的证书指纹无效")
	}
	// LocalSend 1.18.2 and later (protocol 2.2) ask for a client certificate and
	// abort the handshake with "tls: certificate required" when none arrives.
	// Their request lists a CA our self-signed certificate can never be signed
	// by, so Go would drop it from Certificates; answer the request directly.
	own := s.cert
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			// LocalSend uses self-signed certificates. Check the selected leaf instead of a CA.
			InsecureSkipVerify: true,
			MinVersion:         tls.VersionTLS12,
			GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
				if len(own.Certificate) == 0 {
					return &tls.Certificate{}, nil
				}
				cert := own
				return &cert, nil
			},
			VerifyConnection: func(state tls.ConnectionState) error {
				if len(state.PeerCertificates) == 0 || identity.Fingerprint(state.PeerCertificates[0]) != fingerprint {
					return errors.New("LocalSend 设备证书已变化，请刷新后重新选择")
				}
				return nil
			},
		},
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			dialer := net.Dialer{Timeout: 8 * time.Second}
			if bind := physicalAddr(nil, ip, lan.IPv4()); bind != nil {
				dialer.LocalAddr = &net.TCPAddr{IP: bind}
			} else if !s.disableMulticast || !ip.IsLoopback() {
				return nil, errors.New("LocalSend 设备不在同一物理局域网")
			}
			conn, err := dialer.DialContext(ctx, "tcp4", addr)
			if err != nil {
				return nil, err
			}
			return uploadConn{Conn: conn}, nil
		},
		TLSHandshakeTimeout:   10 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 2 * time.Minute,
	}
	return peerClient{
		Client: &http.Client{
			Transport:     transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		baseURL: protocol + "://" + net.JoinHostPort(ip.String(), strconv.Itoa(port)),
	}, nil
}

// A receiver that stops reading also stops the sender within the upload idle limit.
type uploadConn struct{ net.Conn }

func (c uploadConn) Write(buf []byte) (int, error) {
	if err := c.SetWriteDeadline(time.Now().Add(uploadIdleTimeout)); err != nil {
		return 0, err
	}
	return c.Conn.Write(buf)
}

func normalizeFingerprint(value string) string {
	value = strings.ReplaceAll(strings.TrimSpace(value), ":", "")
	if raw, err := hex.DecodeString(value); err == nil && len(raw) == sha256.Size {
		return strings.ToLower(value)
	}
	return ""
}

func requestError(err error) error {
	var requestErr *url.Error
	if errors.As(err, &requestErr) {
		return requestErr.Err
	}
	return err
}

func (s *Service) registerWithPeer(ctx context.Context, peer Peer) error {
	client, err := s.clientFor(peer, true)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	body, err := json.Marshal(s.SelfInfo())
	if err != nil {
		return err
	}
	endpoint := client.baseURL + "/api/localsend/v2/register"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("register status %d", resp.StatusCode)
	}
	var remote DeviceInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxJSONBodyBytes)).Decode(&remote); err == nil {
		if remote.Fingerprint != "" && remote.Fingerprint != s.fingerprint {
			if peer.Info.Protocol == "https" {
				remote.Protocol = "https"
				remote.Fingerprint = normalizeFingerprint(peer.Info.Fingerprint)
			}
			if remote.Port <= 0 {
				remote.Port = peer.Info.Port
			}
			if remote.Protocol == "" {
				remote.Protocol = peer.Info.Protocol
			}
			s.upsertPeer(ctx, Peer{
				Info:     remote,
				IP:       peer.IP,
				LastSeen: time.Now(),
			})
		}
	}
	return nil
}

// SendFiles returns the number of files the receiver confirmed, including on partial failure.
func (s *Service) SendFiles(ctx context.Context, peer Peer, paths []string, pin string, onProgress func(index, totalFiles int, name string, done, total int64)) (int, error) {
	sizes, err := filetransfer.ValidatePaths(paths, math.MaxInt64)
	if err != nil {
		return 0, err
	}
	client, err := s.clientFor(peer, false)
	if err != nil {
		return 0, err
	}
	defer client.CloseIdleConnections()

	files := make(map[string]FileMetadata, len(paths))
	var totalBytes int64
	for i, path := range paths {
		id := strconv.Itoa(i + 1)
		name := filepath.Base(path)
		fileType := mime.TypeByExtension(filepath.Ext(name))
		if fileType == "" {
			fileType = "application/octet-stream"
		}
		var timestamp *FileTimestamp
		if stat, err := os.Stat(path); err == nil {
			timestamp = &FileTimestamp{Modified: stat.ModTime().UTC().Format(time.RFC3339)}
		}
		files[id] = FileMetadata{ID: id, FileName: name, Size: sizes[i], FileType: fileType, Metadata: timestamp}
		totalBytes += sizes[i]
	}

	prepared, err := s.prepareUpload(ctx, client, files, pin)
	if err != nil {
		return 0, err
	}
	if prepared == nil {
		return 0, ErrRejected
	}
	var skippedBytes int64
	for id, file := range files {
		if prepared.Files[id] == "" {
			skippedBytes += file.Size
		}
	}
	var sent int
	var sentBytes int64
	for i, path := range paths {
		id := strconv.Itoa(i + 1)
		token := prepared.Files[id]
		if token == "" {
			continue
		}
		name := filepath.Base(path)
		err := client.uploadFilePath(ctx, prepared.SessionID, id, token, path, sizes[i], func(done int64) {
			if onProgress != nil {
				onProgress(sent, len(prepared.Files), name, sentBytes+done, totalBytes-skippedBytes)
			}
		})
		if err != nil {
			return sent, client.finishFailedUpload(ctx, prepared.SessionID, err)
		}
		sent++
		sentBytes += sizes[i]
	}
	return sent, nil
}

// SendBytes sends an image or other in-memory file through the upload API.
func (s *Service) SendBytes(ctx context.Context, peer Peer, name, fileType string, data []byte, pin string) error {
	sum := sha256.Sum256(data)
	file := FileMetadata{ID: "1", FileName: name, FileType: fileType, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
	return s.sendPayload(ctx, peer, file, bytes.NewReader(data), pin)
}

// SendText uses the inline message format for short text and uploads longer text as a file.
func (s *Service) SendText(ctx context.Context, peer Peer, text string, pin string) error {
	file := FileMetadata{ID: "1", FileName: "message.txt", FileType: "text/plain", Size: int64(len(text))}
	if len(text) <= maxMessagePreviewBytes {
		file.Preview = text
	}
	return s.sendPayload(ctx, peer, file, strings.NewReader(text), pin)
}

func (s *Service) sendPayload(ctx context.Context, peer Peer, file FileMetadata, body io.Reader, pin string) error {
	client, err := s.clientFor(peer, false)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	prepared, err := s.prepareUpload(ctx, client, map[string]FileMetadata{file.ID: file}, pin)
	if err != nil {
		return err
	}
	if prepared == nil {
		if file.Preview != "" {
			return nil
		}
		return ErrRejected
	}
	token := prepared.Files[file.ID]
	if token == "" {
		return ErrRejected
	}
	if err := client.uploadStream(ctx, prepared.SessionID, file.ID, token, body, file.Size, nil); err != nil {
		return client.finishFailedUpload(ctx, prepared.SessionID, err)
	}
	return nil
}

func (s *Service) prepareUpload(ctx context.Context, client peerClient, files map[string]FileMetadata, pin string) (*PrepareUploadResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, confirmTimeout+30*time.Second)
	defer cancel()
	payload, err := json.Marshal(PrepareUploadRequest{Info: s.SelfInfo(), Files: files})
	if err != nil {
		return nil, err
	}
	endpoint := client.baseURL + "/api/localsend/v2/prepare-upload"
	plaintext := strings.HasPrefix(client.baseURL, "http:")
	if pin != "" {
		if plaintext {
			return nil, ErrPlaintextPIN
		}
		endpoint += "?pin=" + url.QueryEscape(pin)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, requestError(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, ErrCancelled
		}
		return nil, requestError(err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNoContent:
		return nil, nil
	case http.StatusOK:
		var out PrepareUploadResponse
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxJSONBodyBytes)).Decode(&out); err != nil {
			return nil, fmt.Errorf("解析对方响应失败：%w", err)
		}
		if out.SessionID == "" || len(out.Files) == 0 {
			return nil, ErrRejected
		}
		for id, token := range out.Files {
			if _, ok := files[id]; !ok || token == "" {
				return nil, errors.New("对方返回了无效的上传确认")
			}
		}
		return &out, nil
	case http.StatusUnauthorized:
		if plaintext {
			return nil, ErrPlaintextPIN
		}
		return nil, ErrPINRequired
	case http.StatusForbidden:
		return nil, ErrRejected
	case http.StatusConflict:
		return nil, ErrBusy
	default:
		return nil, fmt.Errorf("对方返回状态码 %d", resp.StatusCode)
	}
}

func (client peerClient) uploadFilePath(ctx context.Context, sessionID, fileID, token, path string, size int64, onProgress func(done int64)) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("无法打开文件：%w", err)
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return err
	}
	if !stat.Mode().IsRegular() || stat.Size() != size {
		return errors.New("发送文件已更改，请重新选择")
	}
	return client.uploadStream(ctx, sessionID, fileID, token, f, size, onProgress)
}

func (client peerClient) uploadStream(ctx context.Context, sessionID, fileID, token string, body io.Reader, size int64, onProgress func(done int64)) error {
	q := url.Values{}
	q.Set("sessionId", sessionID)
	q.Set("fileId", fileID)
	q.Set("token", token)
	endpoint := client.baseURL + "/api/localsend/v2/upload?" + q.Encode()

	pr := &progressReader{r: body, onProgress: onProgress}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, pr)
	if err != nil {
		return err
	}
	req.ContentLength = size
	if size == 0 {
		req.Body = http.NoBody
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return requestError(err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusNoContent:
		return nil
	case http.StatusForbidden:
		return ErrRejected
	case http.StatusUnprocessableEntity:
		return filetransfer.ErrChecksumMismatch
	default:
		return fmt.Errorf("上传失败（HTTP %d）", resp.StatusCode)
	}
}

func (client peerClient) finishFailedUpload(sendCtx context.Context, sessionID string, uploadErr error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	endpoint := client.baseURL + "/api/localsend/v2/cancel?sessionId=" + url.QueryEscape(sessionID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err == nil {
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
	}
	if sendCtx.Err() != nil {
		return ErrCancelled
	}
	return uploadErr
}

type progressReader struct {
	r          io.Reader
	done       int64
	lastReport time.Time
	onProgress func(done int64)
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 {
		p.done += int64(n)
		if p.onProgress != nil {
			now := time.Now()
			if err == io.EOF || now.Sub(p.lastReport) >= 50*time.Millisecond {
				p.lastReport = now
				p.onProgress(p.done)
			}
		}
	}
	return n, err
}
