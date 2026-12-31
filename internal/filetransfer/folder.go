package filetransfer

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/2fa0/snapover/internal/atomicfile"
	"github.com/zeebo/blake3"
)

const (
	folderStagePrefix = ".snapover-folder-"
	folderMarkerName  = "folder.snapover"
	MaxFolderEntries  = MaxBundleEntries
)

// FolderEntryDesc describes one validated item inside a folder tree.
// Entry 0 is always the root directory with Path == "".
type FolderEntryDesc struct {
	Index     int
	Path      string
	Directory bool
	Size      int64
	Exec      bool
	ModTime   time.Time
}

// FolderPlan is a preflighted directory snapshot ready for streaming transfer.
type FolderPlan struct {
	SourcePath string
	Name       string
	Entries    []FolderEntryDesc
	TotalSize  int64
	RootInfo   os.FileInfo
}

// PathSummary describes one selected file or folder for pre-send UI checks.
type PathSummary struct {
	Path      string
	IsDir     bool
	Size      int64
	ItemCount int
}

// InspectPaths validates an explicit selection of regular files and/or folders.
// Symlinks, special files, invalid names, and disk roots are rejected before any
// transfer begins.
func InspectPaths(paths []string) (items []PathSummary, totalSize int64, hasFolders bool, err error) {
	if len(paths) == 0 {
		return nil, 0, false, errors.New("请选择要发送的文件或文件夹")
	}
	items = make([]PathSummary, 0, len(paths))
	for _, p := range paths {
		if !filepath.IsAbs(p) || filepath.Clean(p) == filepath.VolumeName(p)+string(filepath.Separator) {
			return nil, 0, false, fmt.Errorf("%s：不能发送整个磁盘或相对路径", filepath.Base(p))
		}
		info, e := os.Lstat(p)
		if e != nil {
			if len(paths) == 1 {
				return nil, 0, false, fmt.Errorf("无法读取文件：%w", e)
			}
			return nil, 0, false, fmt.Errorf("%s：无法读取：%w", filepath.Base(p), e)
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			return nil, 0, false, fmt.Errorf("%s：暂不支持发送符号链接", filepath.Base(p))
		case info.IsDir():
			plan, e := ScanFolder(p)
			if e != nil {
				if len(paths) == 1 {
					return nil, 0, false, e
				}
				return nil, 0, false, fmt.Errorf("%s：%w", filepath.Base(p), e)
			}
			if plan.TotalSize > math.MaxInt64-totalSize {
				return nil, 0, false, errors.New("发送批次总大小超出可表示范围，请分批发送")
			}
			totalSize += plan.TotalSize
			hasFolders = true
			items = append(items, PathSummary{Path: p, IsDir: true, Size: plan.TotalSize, ItemCount: len(plan.Entries) - 1})
		case info.Mode().IsRegular():
			if info.Size() > math.MaxInt64-totalSize {
				return nil, 0, false, errors.New("发送批次总大小超出可表示范围，请分批发送")
			}
			totalSize += info.Size()
			items = append(items, PathSummary{Path: p, IsDir: false, Size: info.Size(), ItemCount: 1})
		default:
			return nil, 0, false, fmt.Errorf("%s：暂不支持发送特殊文件", filepath.Base(p))
		}
	}
	return items, totalSize, hasFolders, nil
}

// WalkDir normally reads and sorts a whole directory before invoking the
// visitor. Bound that allocation too, including siblings waiting on recursion.
type folderScanFS struct {
	fs.FS
	remaining int
}

func (s *folderScanFS) ReadDir(name string) ([]fs.DirEntry, error) {
	dir, err := s.Open(name)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	entries, err := dir.(fs.ReadDirFile).ReadDir(s.remaining + 1)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(entries) > s.remaining {
		return nil, fmt.Errorf("文件和文件夹合计超过 %d 项", MaxFolderEntries)
	}
	s.remaining -= len(entries)
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, nil
}

// ScanFolder validates a directory tree without following symlinks or buffering
// file bodies, returning entries in deterministic lexical order.
func ScanFolder(sourcePath string) (*FolderPlan, error) {
	if !filepath.IsAbs(sourcePath) || filepath.Clean(sourcePath) == filepath.VolumeName(sourcePath)+string(filepath.Separator) {
		return nil, errors.New("不能发送整个磁盘或相对路径")
	}
	info, err := os.Lstat(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("无法读取文件夹：%w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, errors.New("请选择一个普通文件夹，不支持符号链接")
	}
	name, err := SafeName(filepath.Base(sourcePath))
	if err != nil {
		return nil, fmt.Errorf("文件夹名称无法在 Windows 和 macOS 之间安全保存：%w", err)
	}
	root, err := os.OpenRoot(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("无法打开文件夹：%w", err)
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("源文件夹已改变，请重新选择")
	}
	seen := make(map[string]bool)
	spelling := make(map[string]string)
	var entries []FolderEntryDesc
	var total int64
	tree := &folderScanFS{FS: root.FS(), remaining: MaxFolderEntries - 1}
	err = fs.WalkDir(tree, ".", func(local string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		entryInfo, e := d.Info()
		if e != nil {
			return e
		}
		if entryInfo.Mode()&os.ModeSymlink != 0 {
			return errors.New("暂不支持发送符号链接")
		}
		if !entryInfo.IsDir() && !entryInfo.Mode().IsRegular() {
			return errors.New("暂不支持发送特殊文件")
		}
		if local == "." {
			entries = append(entries, FolderEntryDesc{
				Index:     0,
				Path:      "",
				Directory: true,
				ModTime:   entryInfo.ModTime(),
			})
			return nil
		}
		rel := filepath.ToSlash(local)
		if err := validateFolderRelPath(rel, seen, spelling); err != nil {
			return err
		}
		var size int64
		if !entryInfo.IsDir() {
			if entryInfo.Size() < 0 || entryInfo.Size() > math.MaxInt64-total {
				return errors.New("文件夹总大小超出可表示范围")
			}
			size = entryInfo.Size()
			total += size
		}
		entries = append(entries, FolderEntryDesc{
			Index:     len(entries),
			Path:      rel,
			Directory: entryInfo.IsDir(),
			Size:      size,
			Exec:      !entryInfo.IsDir() && entryInfo.Mode().Perm()&0o111 != 0,
			ModTime:   entryInfo.ModTime(),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &FolderPlan{
		SourcePath: sourcePath,
		Name:       name,
		Entries:    entries,
		TotalSize:  total,
		RootInfo:   opened,
	}, nil
}

func validateFolderRelPath(rel string, seen map[string]bool, spelling map[string]string) error {
	if strings.HasSuffix(rel, "/") {
		return fmt.Errorf("%s：文件路径无效或过长", rel)
	}
	if err := bundleName(rel); err != nil {
		msg := strings.ReplaceAll(err.Error(), "安全复制", "安全发送")
		return fmt.Errorf("%s：%s", rel, msg)
	}
	key := strings.ToLower(rel)
	if seen[key] {
		return fmt.Errorf("%s：文件夹包含跨平台重名路径", rel)
	}
	seen[key] = true
	parts := strings.Split(rel, "/")
	for i := range parts {
		component := strings.Join(parts[:i+1], "/")
		folded := strings.ToLower(component)
		if old, ok := spelling[folded]; ok && old != component {
			return fmt.Errorf("%s：文件夹包含跨平台重名路径", rel)
		}
		spelling[folded] = component
	}
	return nil
}

// FeedFolderManifest hashes one entry's metadata (and file BLAKE3 digest for
// regular files) into a running manifest digest.
func FeedFolderManifest(h *blake3.Hasher, index int, relPath string, isDir bool, size int64, fileHash []byte) {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(index))
	_, _ = h.Write(buf[:])
	binary.BigEndian.PutUint32(buf[:4], uint32(len(relPath)))
	_, _ = h.Write(buf[:4])
	_, _ = h.Write([]byte(relPath))
	if isDir {
		_, _ = h.Write([]byte{1})
	} else {
		_, _ = h.Write([]byte{0})
	}
	binary.BigEndian.PutUint64(buf[:], uint64(size))
	_, _ = h.Write(buf[:])
	if !isDir && len(fileHash) > 0 {
		_, _ = h.Write(fileHash)
	}
}

// IncomingFolder stages an entire directory tree under a private directory
// inside the receive folder and publishes it only after every entry and hash passes.
type IncomingFolder struct {
	dir        string
	Name       string
	stageDir   string
	rootDir    string
	root       *os.Root
	TotalSize  int64
	TotalCount int

	TotalWritten int64
	nextIndex    int
	seen         map[string]bool
	spelling     map[string]string
	dirs         map[string]bool
	manifest     *blake3.Hasher

	curFile    *os.File
	curIndex   int
	curPath    string
	curSize    int64
	curWritten int64
	curModTime time.Time
	curHash    *blake3.Hasher
}

func BeginFolder(dir, name string, totalSize int64, totalCount int) (*IncomingFolder, error) {
	if totalSize < 0 || totalCount <= 0 || totalCount > MaxFolderEntries {
		return nil, errors.New("文件夹大小或条目数量无效")
	}
	name, err := SafeName(name)
	if err != nil {
		return nil, err
	}
	if err := CheckReceiveDir(dir); err != nil {
		return nil, err
	}
	if err := checkAvailableSpace(dir, totalSize); err != nil {
		return nil, err
	}
	stageDir, err := os.MkdirTemp(dir, folderStagePrefix)
	if err != nil {
		return nil, fmt.Errorf("无法创建接收暂存目录：%w", err)
	}
	cleanup := func() { _ = os.RemoveAll(stageDir) }
	markerPath := filepath.Join(stageDir, folderMarkerName)
	marker, err := os.OpenFile(markerPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("无法写入接收暂存标记：%w", err)
	}
	_ = marker.Close()
	rootDir := filepath.Join(stageDir, "root")
	if err := os.Mkdir(rootDir, 0o700); err != nil {
		cleanup()
		return nil, fmt.Errorf("无法创建暂存文件夹：%w", err)
	}
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("无法打开暂存文件夹：%w", err)
	}
	activeParts.Store(partKey(stageDir), true)
	return &IncomingFolder{
		dir:        dir,
		Name:       name,
		stageDir:   stageDir,
		rootDir:    rootDir,
		root:       root,
		TotalSize:  totalSize,
		TotalCount: totalCount,
		seen:       make(map[string]bool),
		spelling:   make(map[string]string),
		dirs:       make(map[string]bool),
		manifest:   blake3.New(),
		curIndex:   -1,
	}, nil
}

// ResumePoint returns the entry index and byte offset needed to resume.
// If open is true, the entry at index is already created and open for chunks.
func (f *IncomingFolder) ResumePoint() (index int, offset int64, open bool) {
	if f.curFile != nil {
		return f.curIndex, f.curWritten, true
	}
	return f.nextIndex, 0, false
}

func (f *IncomingFolder) AddEntry(index int, relPath string, isDir bool, size int64, exec bool, modTimeNano int64) error {
	if f.curFile != nil {
		return errors.New("上一个文件尚未接收完成")
	}
	if index != f.nextIndex || index >= f.TotalCount {
		return errors.New("文件夹条目顺序无效")
	}
	if index == 0 {
		if !isDir || relPath != "" || size != 0 {
			return errors.New("文件夹根目录条目无效")
		}
		f.dirs[""] = true
		FeedFolderManifest(f.manifest, 0, "", true, 0, nil)
		f.nextIndex = 1
		return nil
	}
	if err := validateFolderRelPath(relPath, f.seen, f.spelling); err != nil {
		return err
	}
	parent := path.Dir(relPath)
	if parent == "." {
		parent = ""
	}
	if !f.dirs[parent] {
		return errors.New("文件夹条目缺少父目录")
	}
	if isDir {
		if size != 0 {
			return errors.New("目录条目不能包含文件大小")
		}
		if err := f.root.Mkdir(filepath.FromSlash(relPath), 0o700); err != nil {
			return fmt.Errorf("创建目录失败：%w", err)
		}
		f.dirs[relPath] = true
		FeedFolderManifest(f.manifest, index, relPath, true, 0, nil)
		f.nextIndex = index + 1
		return nil
	}
	if size < 0 || size > f.TotalSize-f.TotalWritten {
		return errors.New("文件夹内文件大小无效或超过声明总大小")
	}
	if size > 1<<32-1 {
		if err := checkDiskSpace(f.dir, size); err != nil {
			return err
		}
	}
	perm := os.FileMode(0o600)
	if exec {
		perm = 0o700
	}
	dst, err := f.root.OpenFile(filepath.FromSlash(relPath), os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return fmt.Errorf("创建文件失败：%w", err)
	}
	f.curFile = dst
	f.curIndex = index
	f.curPath = relPath
	f.curSize = size
	f.curWritten = 0
	if modTimeNano != 0 {
		f.curModTime = time.Unix(0, modTimeNano)
	} else {
		f.curModTime = time.Time{}
	}
	f.curHash = blake3.New()
	return nil
}

func (f *IncomingFolder) AppendChunk(index int, offset int64, data []byte) error {
	if f.curFile == nil || index != f.curIndex {
		return errors.New("文件分片对应的条目无效")
	}
	if offset != f.curWritten || len(data) == 0 || int64(len(data)) > f.curSize-f.curWritten {
		return errors.New("文件分片顺序或大小无效")
	}
	if n, err := f.curFile.Write(data); err != nil || n != len(data) {
		if err == nil {
			err = io.ErrShortWrite
		}
		return fmt.Errorf("写入文件失败：%w", err)
	}
	_, _ = f.curHash.Write(data)
	f.curWritten += int64(len(data))
	f.TotalWritten += int64(len(data))
	return nil
}

func (f *IncomingFolder) FinishEntry(index int, hash []byte) error {
	if f.curFile == nil || index != f.curIndex {
		return errors.New("文件校验对应的条目无效")
	}
	if f.curWritten != f.curSize || len(hash) != 32 || !bytes.Equal(hash, f.curHash.Sum(nil)) {
		return errors.New("文件夹内文件不完整或校验失败，请重新发送")
	}
	if err := f.curFile.Sync(); err != nil {
		return err
	}
	if err := f.curFile.Close(); err != nil {
		f.curFile = nil
		return err
	}
	f.curFile = nil
	if !f.curModTime.IsZero() {
		_ = f.root.Chtimes(filepath.FromSlash(f.curPath), f.curModTime, f.curModTime)
	}
	FeedFolderManifest(f.manifest, f.curIndex, f.curPath, false, f.curSize, hash)
	f.nextIndex = f.curIndex + 1
	f.curIndex = -1
	f.curPath = ""
	f.curSize = 0
	f.curWritten = 0
	f.curHash = nil
	return nil
}

func (f *IncomingFolder) CurWritten() int64 {
	return f.curWritten
}

func (f *IncomingFolder) CurIndex() int {
	return f.curIndex
}

func (f *IncomingFolder) Abort() {
	if f.curFile != nil {
		_ = f.curFile.Close()
		f.curFile = nil
	}
	if f.root != nil {
		_ = f.root.Close()
		f.root = nil
	}
	if f.stageDir != "" {
		_ = os.RemoveAll(f.stageDir)
		activeParts.Delete(partKey(f.stageDir))
		f.stageDir = ""
	}
}

func (f *IncomingFolder) Finish(totalCount int, totalSize int64, manifestHash []byte) (string, error) {
	defer f.Abort()
	if f.curFile != nil {
		return "", errors.New("文件夹仍有未完成的文件")
	}
	if totalCount != f.TotalCount || f.nextIndex != f.TotalCount || totalSize != f.TotalSize || f.TotalWritten != f.TotalSize {
		return "", errors.New("文件夹不完整，请重新发送")
	}
	if len(manifestHash) != 32 || !bytes.Equal(manifestHash, f.manifest.Sum(nil)) {
		return "", errors.New("文件夹目录校验失败，请重新发送")
	}
	if f.root != nil {
		if err := f.root.Close(); err != nil {
			return "", err
		}
		f.root = nil
	}
	for i := 0; i < 10000; i++ {
		name := f.Name
		if i > 0 {
			name = fmt.Sprintf("%s (%d)", f.Name, i)
		}
		// A published folder must never look like an abandoned transfer.
		if isStageName(name, folderStagePrefix) || isStageName(name, ".snapover-incoming-") {
			continue
		}
		target := filepath.Join(f.dir, name)
		if err := publishDir(f.rootDir, target); err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return "", fmt.Errorf("保存文件夹失败：%w", err)
		}
		if err := atomicfile.SyncDir(f.dir); err != nil {
			slog.Warn("文件夹已保存，但目录同步失败，断电后可能无法保留", "folder", name, "err", err)
		}
		return target, nil
	}
	return "", errors.New("同名文件夹过多，请清理接收文件夹")
}
