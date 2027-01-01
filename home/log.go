// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"sync"
)

// logFile starts anew at 5 MB and keeps the one before.
type logFile struct {
	mu   sync.Mutex
	path string
	f    *os.File
	n    int64
}

func (l *logFile) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil && l.n > 5_000_000 {
		_ = l.f.Close()
		_ = os.Rename(l.path, l.path+".old")
		l.f = nil
	}
	if l.f == nil {
		f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return 0, err
		}
		l.f = f
		if fi, err := f.Stat(); err == nil {
			l.n = fi.Size()
		}
	}
	n, err := l.f.Write(b)
	l.n += int64(n)
	return n, err
}
