// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const spiritAudioMaxBytes = 16 << 20
const spiritAudioMaxDuration = 15 * time.Second

type spiritAudioBackend struct {
	Executable string
	Legacy     bool
	Kind       string // "gstreamer" (also the zero value) or "kinamp"
	LibDir     string
}

// Empty Executable means unavailable. Never search PATH or install software.
func detectSpiritAudioBackend() spiritAudioBackend {
	return detectSpiritAudioBackendWith(func(path string) bool {
		info, err := os.Stat(path)
		return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0
	})
}

func detectSpiritAudioBackendAt(base string) spiritAudioBackend {
	b := detectSpiritAudioBackendAtWith(base, func(path string, executable bool) bool {
		info, err := os.Stat(path)
		return err == nil && info.Mode().IsRegular() && (!executable || info.Mode().Perm()&0111 != 0)
	})
	if b.Kind == "kinamp" && !spiritKinampAvailable() {
		return spiritAudioBackend{}
	}
	return b
}

var spiritKinampMu sync.Mutex
var errSpiritKinampBusy = errors.New("kinamp unavailable or busy")

// KinAMP owns a fixed global FIFO. Do not touch or remove any existing FIFO,
// and do not start while a visible KinAMP process exists. The mutex serializes
// this program's own players; external programs cannot be made to honor it.
func spiritKinampAvailable() bool {
	if runtime.GOOS != "linux" || !spiritKinampPipeAbsent() {
		return false
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		comm, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "comm"))
		if errors.Is(err, os.ErrNotExist) {
			continue // Process exited while scanning.
		}
		if err != nil || strings.HasPrefix(strings.ToLower(strings.TrimSpace(string(comm))), "kinamp") {
			return false
		}
	}
	return spiritKinampPipeAbsent()
}

func spiritKinampPipeAbsent() bool {
	_, err := os.Lstat("/tmp/kinamp_audio_pipe")
	return errors.Is(err, os.ErrNotExist)
}

func detectSpiritAudioBackendAtWith(base string, exists func(string, bool) bool) spiritAudioBackend {
	b := detectSpiritAudioBackendWith(func(path string) bool { return exists(path, true) })
	if b.Executable != "" || !filepath.IsAbs(base) {
		return b
	}
	exe := filepath.Join(base, "audio-player", "KinAMP-minimal-pw2")
	libs := filepath.Join(base, "audio-player", "libs")
	if exists(exe, true) && exists(filepath.Join(libs, "libfaad.so.2"), false) {
		return spiritAudioBackend{Executable: exe, Kind: "kinamp", LibDir: libs}
	}
	return spiritAudioBackend{}
}

func detectSpiritAudioBackendWith(exists func(string) bool) spiritAudioBackend {
	for _, b := range []spiritAudioBackend{
		{Executable: "/usr/bin/gst-launch-1.0"},
		{Executable: "/usr/bin/gst-launch-0.10", Legacy: true},
		{Executable: "/usr/bin/gst-launch", Legacy: true},
	} {
		if exists(b.Executable) {
			return b
		}
	}
	return spiritAudioBackend{}
}

type spiritAudioCommand struct {
	Executable string
	Args       []string
	Env        []string
	Dir        string
}

type spiritAudioRunner func(context.Context, spiritAudioCommand) error

type spiritAudioSnapshot struct {
	Playing bool
	Status  string // unavailable, idle, playing, stopped, completed, failed, timeout
	Error   string // Generic, without paths or raw subprocess output.
}

type spiritAudioPlayer struct {
	mu              sync.Mutex
	backend         spiritAudioBackend
	runner          spiritAudioRunner
	timeout         time.Duration
	kinampAvailable func() bool
	cancel          context.CancelFunc
	done            <-chan struct{}
	seq             uint64
	state           spiritAudioSnapshot
}

func newSpiritAudioPlayer(backend spiritAudioBackend) *spiritAudioPlayer {
	return newSpiritAudioPlayerWithRunner(backend, runSpiritAudio, 20*time.Second)
}

func newSpiritAudioPlayerWithRunner(backend spiritAudioBackend, runner spiritAudioRunner, timeout time.Duration) *spiritAudioPlayer {
	status := "idle"
	if backend.Executable == "" {
		status = "unavailable"
	}
	return &spiritAudioPlayer{backend: backend, runner: runner, timeout: timeout, kinampAvailable: spiritKinampAvailable, state: spiritAudioSnapshot{Status: status}}
}

// Discard subprocess output rather than expose paths or unbounded diagnostics.
func runSpiritAudio(ctx context.Context, command spiritAudioCommand) error {
	cmd := exec.CommandContext(ctx, command.Executable, command.Args...)
	if runtime.GOOS == "linux" {
		cmd.Cancel = func() error {
			if cmd.Process == nil {
				return os.ErrProcessDone
			}
			return cmd.Process.Signal(syscall.SIGTERM)
		}
		cmd.WaitDelay = 2 * time.Second
	}
	cmd.Env = command.Env
	cmd.Dir = command.Dir
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	return cmd.Run()
}

func spiritAudioArgs(legacy bool, path string, _ int) []string {
	caps := "audio/x-raw,format=S16LE,layout=interleaved,channels=2,rate=44100"
	if legacy {
		caps = "audio/x-raw-int,signed=true,endianness=1234,width=16,depth=16,channels=2,rate=44100"
	}
	return []string{"-q", "filesrc", "location=" + path, "!", caps, "!", "queue", "!", "mixersink"}
}

// Play validates a bounded WAV header and schedules playback without waiting for
// the process. A replacement cancels its predecessor and starts only after that
// predecessor exits; process errors are observed through Snapshot.
func (p *spiritAudioPlayer) Play(parent context.Context, path string, volume int) error {
	if parent == nil || parent.Err() != nil {
		return errors.New("audio context unavailable")
	}
	if p.backend.Executable == "" {
		return errors.New("audio backend unavailable")
	}
	if volume < 0 || volume > 100 {
		return errors.New("audio volume out of range")
	}
	if p.backend.Kind == "kinamp" && (!filepath.IsAbs(path) || strings.ContainsAny(path, "\r\n")) {
		return errors.New("invalid audio path")
	}
	if err := validateSpiritWAV(path); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, p.timeout)
	p.mu.Lock()
	previous := p.done
	if p.cancel != nil {
		p.cancel()
	}
	p.seq++
	seq := p.seq
	done := make(chan struct{})
	p.done, p.cancel = done, cancel
	p.state = spiritAudioSnapshot{Playing: true, Status: "playing"}
	p.mu.Unlock()
	go func() {
		defer close(done)
		defer cancel()
		if previous != nil {
			<-previous
		}
		var err error
		if ctx.Err() != nil {
			err = ctx.Err()
		} else {
			err = p.run(ctx, path, volume)
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if seq != p.seq {
			return
		}
		p.cancel = nil
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			p.state = spiritAudioSnapshot{Status: "timeout", Error: "音频播放超时"}
		case errors.Is(ctx.Err(), context.Canceled):
			p.state = spiritAudioSnapshot{Status: "stopped"}
		case errors.Is(err, errSpiritKinampBusy):
			p.state = spiritAudioSnapshot{Status: "failed", Error: "音频后端不可用或正在使用"}
		case err != nil:
			p.state = spiritAudioSnapshot{Status: "failed", Error: "音频播放失败"}
		default:
			p.state = spiritAudioSnapshot{Status: "completed"}
		}
	}()
	return nil
}

func (p *spiritAudioPlayer) run(ctx context.Context, path string, volume int) error {
	command := spiritAudioCommand{Executable: p.backend.Executable}
	var finishPCM func() error
	if p.backend.Kind == "kinamp" {
		spiritKinampMu.Lock()
		defer spiritKinampMu.Unlock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !p.kinampAvailable() {
			return errSpiritKinampBusy
		}
		dir, err := os.MkdirTemp("", "kt3-audio-playlist-")
		if err != nil {
			return errors.New("audio preparation failed")
		}
		defer os.RemoveAll(dir) // Only the fresh, private directory created above.
		list := filepath.Join(dir, "once.m3u")
		if err := os.WriteFile(list, []byte("#EXTM3U\n"+path+"\n"), 0600); err != nil {
			return errors.New("audio preparation failed")
		}
		config := "volume=" + strconv.FormatFloat(float64(volume)/100, 'f', 2, 64) + "\n"
		if err := os.WriteFile(filepath.Join(dir, ".kinamp.conf"), []byte(config), 0600); err != nil {
			return errors.New("audio preparation failed")
		}
		libPath := p.backend.LibDir
		if old := os.Getenv("LD_LIBRARY_PATH"); old != "" {
			libPath += string(os.PathListSeparator) + old
		}
		command.Args = []string{"--music", list}
		command.Dir = dir
		command.Env = append(os.Environ(), "LD_LIBRARY_PATH="+libPath, "KINAMP_RUNTIME_DIR="+dir)
	} else {
		tempRoot := ""
		if runtime.GOOS == "linux" {
			tempRoot = "/tmp"
		}
		dir, err := os.MkdirTemp(tempRoot, "kt3-audio-pcm-")
		if err != nil {
			return errors.New("audio preparation failed")
		}
		defer os.RemoveAll(dir) // Only our newly-created temporary PCM directory.
		raw := filepath.Join(dir, "voice.raw")
		if err = prepareSpiritRawPCM(ctx, path, raw, volume); err != nil {
			return errors.New("audio PCM conversion failed")
		}
		stream, finish, err := startSpiritPCMSource(ctx, raw, dir)
		if err != nil {
			return errors.New("audio PCM stream preparation failed")
		}
		finishPCM = finish
		defer finish()
		command.Args = spiritAudioArgs(p.backend.Legacy, stream, volume)
	}
	err := p.runner(ctx, command)
	if finishPCM != nil {
		streamErr := finishPCM()
		if err == nil {
			err = streamErr
		}
	}
	return err
}

func (p *spiritAudioPlayer) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
		p.seq++
		p.state = spiritAudioSnapshot{Status: "stopped"}
	}
}

func (p *spiritAudioPlayer) Snapshot() spiritAudioSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Accept RIFF/WAVE PCM integer 16-bit mono/stereo only; parse bounded chunks
// without loading sample data into memory. No paths are included in errors.
func validateSpiritWAV(path string) error {
	bad := errors.New("invalid or unsupported WAV")
	f, err := os.Open(path)
	if err != nil {
		return bad
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 44 || info.Size() > spiritAudioMaxBytes {
		return bad
	}
	var head [12]byte
	if _, err = io.ReadFull(f, head[:]); err != nil || string(head[:4]) != "RIFF" || string(head[8:]) != "WAVE" {
		return bad
	}
	end := int64(binary.LittleEndian.Uint32(head[4:8])) + 8
	if end != info.Size() || end < 44 {
		return bad
	}
	var byteRate uint64
	var blockAlign uint16
	var dataBytes uint64
	gotFmt, gotData := false, false
	chunks := 0
	for offset := int64(12); offset < end; {
		chunks++
		if chunks > 1024 {
			return bad
		}
		if end-offset < 8 {
			return bad
		}
		var chunk [8]byte
		if _, err = f.ReadAt(chunk[:], offset); err != nil {
			return bad
		}
		size := int64(binary.LittleEndian.Uint32(chunk[4:8]))
		start := offset + 8
		next := start + size + size%2
		if next > end || next < start {
			return bad
		}
		switch string(chunk[:4]) {
		case "fmt ":
			if gotFmt || size < 16 {
				return bad
			}
			var format [16]byte
			if _, err = f.ReadAt(format[:], start); err != nil {
				return bad
			}
			channels := binary.LittleEndian.Uint16(format[2:4])
			rate := binary.LittleEndian.Uint32(format[4:8])
			blockAlign = binary.LittleEndian.Uint16(format[12:14])
			byteRate = uint64(binary.LittleEndian.Uint32(format[8:12]))
			if binary.LittleEndian.Uint16(format[:2]) != 1 || (channels != 1 && channels != 2) || rate == 0 || binary.LittleEndian.Uint16(format[14:16]) != 16 || blockAlign != channels*2 || byteRate != uint64(rate)*uint64(blockAlign) {
				return bad
			}
			gotFmt = true
		case "data":
			if gotData {
				return bad
			}
			dataBytes = uint64(size)
			gotData = true
		}
		offset = next
	}
	if !gotFmt || !gotData || dataBytes == 0 || dataBytes%uint64(blockAlign) != 0 || dataBytes > byteRate*uint64(spiritAudioMaxDuration/time.Second) {
		return bad
	}
	return nil
}
