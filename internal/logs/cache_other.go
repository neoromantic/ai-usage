//go:build !unix

package logs

import "io/fs"

// fileID is zero where the file info carries no inode, as on Windows: the
// parse cache then tells files apart by path, size, time and edge hashes.
func fileID(fs.FileInfo) (dev, ino uint64) { return 0, 0 }
