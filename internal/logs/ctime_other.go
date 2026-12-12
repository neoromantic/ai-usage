//go:build !darwin && !linux

package logs

import "io/fs"

// Without a change time, check the file's edges even on a cache hit.
func changeTime(fs.FileInfo) int64 { return 0 }
