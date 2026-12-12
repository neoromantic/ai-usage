package logs

import (
	"bufio"
	"bytes"
	"encoding/gob"
	"fmt"
	"hash/crc32"
	"hash/fnv"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/neoromantic/ai-usage/internal/fsutil"
)

// A LogCache holds only file-local parse state. Each read still decides which
// logs are in the window, which requests they share and who owns them.
type LogCache[T any] struct {
	dir, name  string
	version    int
	prev, next map[string]logEntry[T]
	dirty      bool
}

type cacheFile[T any] struct {
	Version int
	Files   map[string]logEntry[T]
}

type logEntry[T any] struct {
	Key      fileKey
	Edges    uint64
	PathHash uint32
	// Offset leaves a partial last line for the next append.
	Offset int64
	State  T
}

type fileKey struct {
	Dev, Ino                  uint64
	Size, ModTime, ChangeTime int64
}

func keyOf(info fs.FileInfo) fileKey {
	dev, ino := fileID(info)
	return fileKey{Dev: dev, Ino: ino, Size: info.Size(), ModTime: info.ModTime().UnixNano(), ChangeTime: changeTime(info)}
}

func (c *LogCache[T]) path(version int) string {
	return filepath.Join(c.dir, fmt.Sprintf("%s-v%d.gob", c.name, version))
}

// Bump the version when the meaning of a parsed line changes. A damaged
// cache, or one another version wrote, is an empty cache.
func LoadLogCache[T any](dir, name string, version int) *LogCache[T] {
	if dir == "" {
		return nil
	}
	c := &LogCache[T]{dir: dir, name: name, version: version, next: map[string]logEntry[T]{}}
	f, err := os.Open(c.path(version))
	if err != nil {
		return c
	}
	defer f.Close()
	var cf cacheFile[T]
	if gob.NewDecoder(bufio.NewReader(f)).Decode(&cf) == nil && cf.Version == version {
		c.prev = cf.Files
	}
	return c
}

// A read only keeps the files it visited. A failed write costs the next
// read time, never a sample. WriteFile publishes by atomic rename.
func (c *LogCache[T]) Save() error {
	if c == nil || (!c.dirty && len(c.next) == len(c.prev)) {
		return nil
	}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(cacheFile[T]{Version: c.version, Files: c.next}); err != nil {
		return err
	}
	if err := fsutil.WriteFile(c.path(c.version), buf.Bytes(), 0o600); err != nil {
		return err
	}
	for v := 1; v < c.version; v++ {
		_ = os.Remove(c.path(v))
	}
	return nil
}

// Read parses at most the size observed on opening. parse reports how many
// bytes at the end have not formed a JSON line yet. It may update state in
// place: a cache belongs to one read, under the collector's run lock.
func (c *LogCache[T]) Read(path string, info fs.FileInfo, state *T, parse func(io.Reader) (int64, error)) (int64, error) {
	var old logEntry[T]
	id := path
	var pathHash uint32
	if c != nil && info.Mode().IsRegular() {
		key := keyOf(info)
		// Codex moves a rollout between sessions and archived_sessions.
		if c.name == "codex" && key.Ino != 0 {
			id = fmt.Sprintf("%d:%d", key.Dev, key.Ino)
			pathHash = crc32.ChecksumIEEE([]byte(path))
		}
		old = c.prev[id]
		if old.Key == key && key.ChangeTime != 0 {
			c.next[id], *state = old, old.State
			return 0, nil
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return 0, err
	}
	key := keyOf(info)
	var from int64
	// An in-place edit can preserve both size and mtime. Only a move
	// can explain a changed ctime without invalidating a closed file.
	unchanged := key.Size == old.Key.Size && key.ModTime == old.Key.ModTime &&
		(key.ChangeTime == 0 || pathHash != old.PathHash)
	growing := key.Size > old.Key.Size && old.Offset >= 0
	if (unchanged || growing) && old.Edges != 0 && key.Dev == old.Key.Dev && key.Ino == old.Key.Ino &&
		edgeHash(f, old.Key.Size) == old.Edges {
		if unchanged {
			c.dirty = c.dirty || old.Key != key
			old.Key, old.PathHash = key, pathHash
			c.next[id], *state = old, old.State
			return 0, nil
		}
		*state, from = old.State, old.Offset
	}
	r := io.NewSectionReader(f, from, key.Size-from)
	tail, err := parse(r)
	n, _ := r.Seek(0, io.SeekCurrent)
	if err == nil && n < r.Size() {
		err = io.ErrUnexpectedEOF
	}
	if c != nil && err == nil {
		// Don't memoize a moving target.
		if after, statErr := f.Stat(); statErr == nil && keyOf(after) == key {
			offset := key.Size - tail
			if tail < 0 {
				offset = -1
			}
			c.next[id] = logEntry[T]{Key: key, PathHash: pathHash, Edges: edgeHash(f, key.Size), Offset: offset, State: *state}
			c.dirty = true
		}
	}
	return n, err
}

// Check the start, middle and former end before resuming a growing log.
// The samples themselves may contain private text. Only their hash stays.
func edgeHash(r io.ReaderAt, size int64) uint64 {
	const edgeBytes = 256
	if size == 0 {
		return 0
	}
	n := min(size, edgeBytes)
	var buf [edgeBytes]byte
	h := fnv.New64a()
	for _, at := range []int64{0, (size - n) / 2, size - n} {
		if _, err := r.ReadAt(buf[:n], at); err != nil {
			return 0
		}
		h.Write(buf[:n])
		if n == size {
			break
		}
	}
	return h.Sum64()
}
