// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// The writer never opens a shared player FIFO. Its descriptor is nonblocking
// and close-on-exec, so a child gst-launch cannot inherit a writer and hide EOF.
type spiritPCMWriter struct {
	mu     sync.Mutex
	fd     int
	closed bool
}

func (w *spiritPCMWriter) attach(fd int) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		syscall.Close(fd)
		return false
	}
	w.fd = fd
	return true
}

func (w *spiritPCMWriter) write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.fd < 0 {
		return 0, os.ErrClosed
	}
	return syscall.Write(w.fd, data)
}

func (w *spiritPCMWriter) close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	if w.fd < 0 {
		return nil
	}
	fd := w.fd
	w.fd = -1
	// Do not retry close on EINTR: Linux has already released the descriptor.
	return syscall.Close(fd)
}

func waitSpiritPCM(ctx context.Context) error {
	timer := time.NewTimer(10 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type spiritPCMSourceResult struct {
	bytes int64
	eof   bool
	err   error
}

func streamSpiritPCM(ctx context.Context, source *os.File, size int64, pipe string, writer *spiritPCMWriter) spiritPCMSourceResult {
	var result spiritPCMSourceResult
	for {
		if err := ctx.Err(); err != nil {
			result.err = err
			return result
		}
		fd, err := syscall.Open(pipe, syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		if err == nil {
			if !writer.attach(fd) {
				result.err = context.Canceled
				return result
			}
			if spiritPCMTracing(ctx) {
				fmt.Println("PCM_FIFO_OPENED=1")
			}
			break
		}
		if err != syscall.ENXIO && err != syscall.EAGAIN && err != syscall.EINTR {
			result.err = fmt.Errorf("PCM FIFO open failed: %w", err)
			return result
		}
		if result.err = waitSpiritPCM(ctx); result.err != nil {
			return result
		}
	}
	buffer := make([]byte, 32<<10)
	remaining := size
	for remaining > 0 {
		if result.err = ctx.Err(); result.err != nil {
			return result
		}
		n, readErr := source.Read(buffer[:min(int64(len(buffer)), remaining)])
		for pending := buffer[:n]; len(pending) > 0; {
			if result.err = ctx.Err(); result.err != nil {
				return result
			}
			written, err := writer.write(pending)
			if written > 0 {
				result.bytes += int64(written)
				pending = pending[written:]
			}
			if err != nil && err != syscall.EAGAIN && err != syscall.EINTR {
				result.err = fmt.Errorf("PCM FIFO write failed: %w", err)
				return result
			}
			if len(pending) > 0 {
				if result.err = waitSpiritPCM(ctx); result.err != nil {
					return result
				}
			}
		}
		remaining -= int64(n)
		if readErr != nil {
			if readErr == io.EOF && remaining == 0 {
				result.eof = true
				return result
			}
			result.err = errors.New("PCM source ended before its expected length")
			return result
		}
		if n == 0 {
			result.err = io.ErrNoProgress
			return result
		}
	}
	if result.err = ctx.Err(); result.err != nil {
		return result
	}
	// Confirm actual EOF without streaming bytes added after preparation. Reads
	// remain bounded by the validated initial length plus this one-byte check.
	var extra [1]byte
	n, err := source.Read(extra[:])
	if n == 0 && err == io.EOF {
		result.eof = true
	} else {
		result.err = errors.New("PCM source changed after preparation")
	}
	return result
}

func startSpiritPCMSource(parent context.Context, rawPath, workDir string) (string, func() error, error) {
	if parent == nil || parent.Err() != nil {
		return "", nil, errors.New("PCM source context unavailable")
	}
	info, err := os.Lstat(workDir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", nil, errors.New("PCM source requires an existing private directory")
	}
	source, err := os.Open(rawPath)
	if err != nil {
		return "", nil, errors.New("PCM source unavailable")
	}
	info, err = source.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > spiritAudioMaxBytes || info.Size()%4 != 0 {
		source.Close()
		return "", nil, errors.New("PCM source length invalid")
	}
	size := info.Size()
	pipe := filepath.Join(workDir, "voice.pipe")
	if err = syscall.Mkfifo(pipe, 0600); err != nil {
		source.Close()
		return "", nil, errors.New("private PCM FIFO could not be created")
	}
	ownedPipe, err := os.Lstat(pipe)
	if err != nil || ownedPipe.Mode()&os.ModeNamedPipe == 0 {
		source.Close()
		return "", nil, errors.New("private PCM FIFO could not be verified")
	}
	removeOwned := func() error {
		current, err := os.Lstat(pipe)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || !os.SameFile(ownedPipe, current) || current.Mode()&os.ModeNamedPipe == 0 {
			return errors.New("private PCM FIFO changed before cleanup")
		}
		return os.Remove(pipe)
	}
	ctx, cancel := context.WithCancel(parent)
	writer := &spiritPCMWriter{fd: -1}
	done := make(chan struct{})
	var completed atomic.Bool
	var result spiritPCMSourceResult
	go func() {
		result = streamSpiritPCM(ctx, source, size, pipe, writer)
		// Publish source EOF before closing the writer: gst-launch can exit as
		// soon as that close delivers EOS, before our logging/cleanup runs.
		completed.Store(result.eof && result.err == nil)
		if closeErr := writer.close(); result.err == nil && closeErr != nil {
			result.err = errors.New("PCM writer close failed")
		}
		if closeErr := source.Close(); result.err == nil && closeErr != nil {
			result.err = errors.New("PCM source close failed")
		}
		if spiritPCMTracing(ctx) {
			fmt.Printf("PCM_FIFO_FINISHED bytes=%d eof=%t\n", result.bytes, result.eof)
		}
		close(done)
		cancel()
	}()
	var finishOnce sync.Once
	var finishErr error
	finish := func() error {
		finishOnce.Do(func() {
			defer cancel()
			interrupted := false
			select {
			case <-done:
			default:
				if !completed.Load() {
					interrupted = true
					cancel()
				}
				timer := time.NewTimer(2 * time.Second)
				defer timer.Stop()
				select {
				case <-done:
				case <-timer.C:
					// Nonblocking syscalls normally finish within one polling step.
					// This bounded fallback also closes any acquired descriptors.
					writer.close()
					source.Close()
					finishErr = errors.New("PCM source did not stop within its deadline")
				}
			}
			if finishErr == nil {
				finishErr = result.err
				if interrupted && finishErr == nil {
					finishErr = context.Canceled
				}
			}
			if cleanupErr := removeOwned(); finishErr == nil {
				finishErr = cleanupErr
			}
		})
		return finishErr
	}
	return pipe, finish, nil
}
