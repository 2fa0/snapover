package history

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/2fa0/snapover/internal/clip"
)

const backupRecordLimit = 30 << 20
const backupTotalLimit = 1 << 30
const backupEntryLimit = 100_000

type backupRecord struct {
	Kind   string `json:"kind"`
	Text   string `json:"text,omitempty"`
	Text64 []byte `json:"text64,omitempty"`
	PNG    []byte `json:"png,omitempty"`
	Note   string `json:"note,omitempty"`
}

// ExportPinned writes a single archive atomically; file references are not portable.
func (s *Store) ExportPinned(ctx context.Context, path string) (int, error) {
	n, _, err := s.writeBackup(ctx, path, backupTotalLimit, backupEntryLimit, false)
	return n, err
}

// ExportPinnedParts writes independently importable archives. Additional
// filenames are reserved exclusively so another backup is never overwritten.
func (s *Store) ExportPinnedParts(ctx context.Context, path string) (int, int, error) {
	return s.exportPinnedParts(ctx, path, backupTotalLimit, backupEntryLimit)
}

func (s *Store) exportPinnedParts(ctx context.Context, path string, byteLimit, entryLimit int) (int, int, error) {
	return s.writeBackup(ctx, path, byteLimit, entryLimit, true)
}

func (s *Store) writeBackup(ctx context.Context, path string, byteLimit, entryLimit int, split bool) (int, int, error) {
	if entryLimit <= 0 || byteLimit <= 0 {
		return 0, 0, errors.New("备份分卷上限无效")
	}
	entries := s.pinnedEntries()
	var paths []string
	committed := false
	defer func() {
		for i, p := range paths {
			if !committed || i == 0 {
				_ = os.Remove(p)
			}
		}
	}()
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	// Keep at most one encoded record across part boundaries. Each asset
	// is read exactly once, even when exporting multiple archives.
	var pending []byte
	n := 0
	for {
		pattern := ".snapover-backup-*"
		if len(paths) > 0 {
			if !split {
				return 0, 0, errors.New("置顶备份超过单卷上限，请分卷导出")
			}
			pattern = fmt.Sprintf("%s-part-%03d-*.zip", stem, len(paths)+1)
		}
		f, err := os.CreateTemp(filepath.Dir(path), pattern)
		if err != nil {
			return 0, 0, err
		}
		paths = append(paths, f.Name())
		z := zip.NewWriter(f)
		header, err := z.Create("snapover-pins-v1")
		if err == nil {
			_, err = header.Write([]byte("1\n"))
		}
		total := 0
		for start := n; err == nil && n < len(entries) && n-start < entryLimit; {
			if err = ctx.Err(); err != nil {
				break
			}
			if pending == nil {
				pending, err = s.encodeBackupRecord(entries[n])
				if err != nil {
					break
				}
			}
			if len(pending) > backupRecordLimit || len(pending) > byteLimit {
				err = errors.New("历史内容超过备份记录上限")
				break
			}
			if len(pending) > byteLimit-total {
				break
			}
			var w io.Writer
			w, err = z.Create(fmt.Sprintf("%04d.json", n-start))
			if err == nil {
				_, err = w.Write(pending)
			}
			total += len(pending)
			pending = nil
			n++
		}
		if err == nil {
			err = z.Close()
		}
		if err == nil {
			err = f.Sync()
		}
		if err = errors.Join(err, f.Close()); err != nil {
			return 0, 0, err
		}
		if n == len(entries) {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	if err := os.Rename(paths[0], path); err != nil {
		return 0, 0, err
	}
	committed = true
	return n, len(paths), nil
}

func (s *Store) pinnedEntries() []Entry {
	var out []Entry
	for _, e := range s.List() {
		if e.Pinned && (e.Kind == string(clip.KindText) || e.Kind == string(clip.KindImage)) {
			out = append(out, e)
		}
	}
	return out
}

func (s *Store) encodeBackupRecord(e Entry) ([]byte, error) {
	record, err := s.backupRecord(e)
	if err != nil {
		return nil, err
	}
	// Avoid HTML escaping for plain text. Only use the optional byte field
	// when the escaped JSON string would exceed the old record limit.
	// Six bytes per escaped byte is the JSON worst case. Reserve room for
	// the record keys and the bounded note before skipping the size scan.
	if len(record.Text) > (backupRecordLimit-4096)/6 {
		text := record.Text
		record.Text = ""
		meta, err := json.Marshal(record)
		if err != nil {
			return nil, err
		}
		size := len(meta) + len(`,"text":""`) + len(text)
		for _, r := range text {
			switch r {
			case '"', '\\', '\b', '\f', '\n', '\r', '\t':
				size++
			case '\u2028', '\u2029':
				size += 3
			default:
				if r < 32 {
					size += 5
				}
			}
		}
		if size > backupRecordLimit {
			record.Text64 = []byte(text)
		} else {
			record.Text = text
		}
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(record); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func (s *Store) backupRecord(e Entry) (backupRecord, error) {
	record := backupRecord{Kind: e.Kind, Note: e.Note, Text: e.Text}
	var path string
	var limit int64
	if e.Kind == string(clip.KindImage) {
		path = filepath.Join(s.dir, "blobs", e.ImageFile)
		limit = clip.MaxImageBytes
		record.Text = ""
	} else if e.TextFile != "" {
		var err error
		path, err = s.textPath(e.TextFile)
		if err != nil {
			return record, err
		}
		limit = clip.MaxTextBytes
	} else {
		return record, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return record, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return record, err
	}
	if int64(len(raw)) > limit {
		return record, errors.New("历史内容超过备份记录上限")
	}
	if e.Kind == string(clip.KindImage) {
		record.PNG = raw
	} else {
		record.Text = string(raw)
	}
	return record, nil
}

func readBackupRecord(f *zip.File, prepare bool) (backupRecord, clip.Item, int64, error) {
	var record backupRecord
	if f.UncompressedSize64 > backupRecordLimit {
		return record, clip.Item{}, 0, errors.New("备份记录超过大小上限")
	}
	r, err := f.Open()
	if err != nil {
		return record, clip.Item{}, 0, err
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, backupRecordLimit+1))
	if err != nil {
		return record, clip.Item{}, 0, err
	}
	readBytes := int64(len(raw))
	if readBytes > backupRecordLimit {
		return record, clip.Item{}, readBytes, errors.New("备份记录超过大小上限")
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		return record, clip.Item{}, readBytes, err
	}
	if record.Text64 != nil {
		if record.Kind != string(clip.KindText) || record.Text != "" || len(record.Text64) > clip.MaxTextBytes || !utf8.Valid(record.Text64) {
			return record, clip.Item{}, readBytes, errors.New("备份文本无效")
		}
		record.Text = string(record.Text64)
		record.Text64 = nil
	}
	var item clip.Item
	switch record.Kind {
	case string(clip.KindText):
		if len(record.PNG) != 0 {
			return record, item, readBytes, errors.New("文本备份含无效图片字段")
		}
		item, err = clip.FromText(record.Text)
	case string(clip.KindImage):
		if len(record.PNG) > clip.MaxImageBytes {
			return record, item, readBytes, errors.New("备份图片超过大小上限")
		}
		if prepare {
			item, err = clip.FromPNG(record.PNG)
		} else {
			// Fully validate the body, but don't hash or build previews that are discarded.
			item, err = clip.PNGForPaste(record.PNG)
		}
	default:
		err = errors.New("备份含不支持的记录类型")
	}
	item.ReleaseDecoded()
	return record, item, readBytes, err
}

// ImportPinned validates the whole archive before appending. Disk failures may
// leave a completed prefix; the returned count always names that prefix.
func (s *Store) ImportPinned(ctx context.Context, path string) (int, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return 0, err
	}
	defer z.Close()
	if len(z.File) == 0 || len(z.File) > backupEntryLimit+1 || z.File[0].Name != "snapover-pins-v1" {
		return 0, errors.New("不是支持的 Snapover 置顶备份")
	}
	h, err := z.File[0].Open()
	if err != nil {
		return 0, err
	}
	header, err := io.ReadAll(io.LimitReader(h, 3))
	h.Close()
	if err != nil || string(header) != "1\n" {
		return 0, errors.New("不支持的置顶备份版本")
	}
	var total uint64
	for _, f := range z.File[1:] {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if f.UncompressedSize64 > backupRecordLimit {
			return 0, errors.New("备份记录超过大小上限")
		}
		_, _, n, err := readBackupRecord(f, false)
		if err != nil {
			return 0, err
		}
		if n < 0 || uint64(n) > backupTotalLimit-total {
			return 0, errors.New("备份超过 1 GiB 上限")
		}
		total += uint64(n)
	}
	n := 0
	for _, f := range z.File[1:] {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		record, item, _, err := readBackupRecord(f, true)
		if err != nil {
			return n, err
		}
		e, err := s.add(DirLocal, "", item, true, record.Note)
		// A committed record may still report a failure deleting old assets.
		if e.ID != "" {
			n++
		}
		if err != nil {
			return n, err
		}
	}
	return n, nil
}
