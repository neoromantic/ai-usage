package probe

import (
	"context"
	"sync"
)

// Run shares binary discovery and successful quota reads across homes for
// this collection only. The next run always asks again.
func (e Env) Run(ctx context.Context, cacheDir string) Env {
	e.run = &run{
		cacheDir: cacheDir,
		claude:   sync.OnceValue(func() []candidate { return e.claudeCandidates(ctx) }),
		codex:    sync.OnceValue(func() []string { return e.bins("codex") }),
	}
	return e
}

type run struct {
	cacheDir string
	claude   func() []candidate
	codex    func() []string
	quota    sync.Map
}

// Each home still identifies itself. If one login could not read its
// quota, another login to the same account can still do so.
func (e Env) readQuota(key string, read func() (Reading, error)) (Reading, error) {
	if e.run == nil || key == "" {
		return read()
	}
	fn, loaded := e.run.quota.LoadOrStore(key, sync.OnceValues(read))
	r, err := fn.(func() (Reading, error))()
	if loaded && (err != nil || r.Quota == nil) {
		return read()
	}
	return r, err
}
