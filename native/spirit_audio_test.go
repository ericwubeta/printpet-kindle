// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testWAV(t *testing.T, channels uint16, rate uint32, seconds int) string {
	t.Helper()
	n := int(rate) * int(channels) * 2 * seconds
	b := make([]byte, 44+n)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], channels)
	binary.LittleEndian.PutUint32(b[24:], rate)
	binary.LittleEndian.PutUint32(b[28:], rate*uint32(channels)*2)
	binary.LittleEndian.PutUint16(b[32:], channels*2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(n))
	path := filepath.Join(t.TempDir(), "voice.wav")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func waitAudio(t *testing.T, p *spiritAudioPlayer, status string) spiritAudioSnapshot {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s := p.Snapshot()
		if s.Status == status {
			return s
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("wanted %q, got %+v", status, p.Snapshot())
	return spiritAudioSnapshot{}
}

func TestSpiritDetectBackend(t *testing.T) {
	seen := []string{}
	b := detectSpiritAudioBackendWith(func(p string) bool { seen = append(seen, p); return strings.HasSuffix(p, "0.10") })
	if !b.Legacy || b.Executable != "/usr/bin/gst-launch-0.10" || len(seen) != 2 {
		t.Fatalf("%+v %v", b, seen)
	}
	base, err := filepath.Abs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b = detectSpiritAudioBackendAtWith(base, func(path string, executable bool) bool { return strings.Contains(path, "audio-player") })
	if b.Kind != "kinamp" || !strings.HasSuffix(b.LibDir, "libs") {
		t.Fatalf("%+v", b)
	}
	b = detectSpiritAudioBackendAtWith(base, func(path string, executable bool) bool {
		return strings.HasSuffix(path, "gst-launch-1.0") || strings.Contains(path, "audio-player")
	})
	if b.Kind == "kinamp" || b.Executable != "/usr/bin/gst-launch-1.0" {
		t.Fatalf("%+v", b)
	}
	if detectSpiritAudioBackendAtWith(base, func(string, bool) bool { return false }).Executable != "" {
		t.Fatal("missing backend available")
	}
}

func TestSpiritWAVValidation(t *testing.T) {
	for _, channels := range []uint16{1, 2} {
		if err := validateSpiritWAV(testWAV(t, channels, 8000, 15)); err != nil {
			t.Fatal(err)
		}
	}
	if err := validateSpiritWAV(testWAV(t, 1, 8000, 16)); err == nil {
		t.Fatal("accepted >15 seconds")
	}
	good := testWAV(t, 1, 8000, 1)
	original, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{"float", func(b []byte) []byte { binary.LittleEndian.PutUint16(b[20:], 3); return b }},
		{"adpcm", func(b []byte) []byte { binary.LittleEndian.PutUint16(b[20:], 2); return b }},
		{"channels", func(b []byte) []byte { binary.LittleEndian.PutUint16(b[22:], 3); return b }},
		{"bits", func(b []byte) []byte { binary.LittleEndian.PutUint16(b[34:], 24); return b }},
		{"truncated", func(b []byte) []byte { return b[:len(b)-1] }},
		{"bad chunk", func(b []byte) []byte { binary.LittleEndian.PutUint32(b[40:], 999999); return b }},
		{"bad rate", func(b []byte) []byte { binary.LittleEndian.PutUint32(b[28:], 1); return b }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "private.wav")
			if err := os.WriteFile(p, tc.mutate(append([]byte(nil), original...)), 0600); err != nil {
				t.Fatal(err)
			}
			err := validateSpiritWAV(p)
			if err == nil || strings.Contains(err.Error(), p) {
				t.Fatalf("unsafe result %v", err)
			}
		})
	}
	oversized := filepath.Join(t.TempDir(), "big.wav")
	f, err := os.Create(oversized)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(spiritAudioMaxBytes + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if validateSpiritWAV(oversized) == nil {
		t.Fatal("accepted oversized")
	}
}

func TestSpiritGStreamerArgumentsAndFailure(t *testing.T) {
	path := testWAV(t, 2, 8000, 1)
	for _, legacy := range []bool{false, true} {
		got := make(chan spiritAudioCommand, 1)
		p := newSpiritAudioPlayerWithRunner(spiritAudioBackend{Executable: "/gst", Legacy: legacy}, func(ctx context.Context, c spiritAudioCommand) error {
			got <- c
			return errors.New("sensitive " + path)
		}, time.Second)
		if err := p.Play(context.Background(), path, 37); err != nil {
			t.Fatal(err)
		}
		cmd := <-got
		raw := ""
		for _, arg := range cmd.Args {
			if strings.HasPrefix(arg, "location=") {
				raw = strings.TrimPrefix(arg, "location=")
			}
		}
		if cmd.Executable != "/gst" || raw == "" || raw == path || !reflect.DeepEqual(cmd.Args, spiritAudioArgs(legacy, raw, 37)) || strings.Contains(strings.Join(cmd.Args, " "), "wavparse") {
			t.Fatalf("%+v", cmd)
		}
		caps := "audio/x-raw,format=S16LE,layout=interleaved,channels=2,rate=44100"
		if legacy {
			caps = "audio/x-raw-int,signed=true,endianness=1234,width=16,depth=16,channels=2,rate=44100"
		}
		if !strings.Contains(strings.Join(cmd.Args, " "), caps) {
			t.Fatal("wrong caps")
		}
		s := waitAudio(t, p, "failed")
		if strings.Contains(s.Error, path) || len(s.Error) > 2048 {
			t.Fatal("sensitive error")
		}
	}
}

func TestSpiritReplacementStopAndTimeout(t *testing.T) {
	path := testWAV(t, 1, 8000, 1)
	started := make(chan int, 3)
	release := make(chan struct{})
	var count, active, maxActive atomic.Int32
	runner := func(ctx context.Context, _ spiritAudioCommand) error {
		n := int(count.Add(1))
		v := active.Add(1)
		if v > maxActive.Load() {
			maxActive.Store(v)
		}
		started <- n
		<-ctx.Done()
		if n == 1 {
			<-release
		}
		active.Add(-1)
		return ctx.Err()
	}
	p := newSpiritAudioPlayerWithRunner(spiritAudioBackend{Executable: "/gst"}, runner, time.Second)
	if err := p.Play(context.Background(), path, 10); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := p.Play(context.Background(), path, 20); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
		t.Fatal("replacement overlapped")
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("replacement not started")
	}
	p.Stop()
	waitAudio(t, p, "stopped")
	if maxActive.Load() != 1 {
		t.Fatal("overlapping playback")
	}
	timeoutRunner := func(ctx context.Context, _ spiritAudioCommand) error { <-ctx.Done(); return ctx.Err() }
	p = newSpiritAudioPlayerWithRunner(spiritAudioBackend{Executable: "/gst"}, timeoutRunner, 15*time.Millisecond)
	if err := p.Play(context.Background(), path, 100); err != nil {
		t.Fatal(err)
	}
	waitAudio(t, p, "timeout")
}

func TestSpiritKinampPlaylistCleanup(t *testing.T) {
	path := testWAV(t, 1, 8000, 1)
	seen := make(chan string, 1)
	b := spiritAudioBackend{Executable: "/kinamp", Kind: "kinamp", LibDir: "/libs"}
	p := newSpiritAudioPlayerWithRunner(b, func(ctx context.Context, c spiritAudioCommand) error {
		if len(c.Args) != 2 || c.Args[0] != "--music" {
			t.Errorf("bad args: %v", c.Args)
			return errors.New("bad")
		}
		data, err := os.ReadFile(c.Args[1])
		if err != nil {
			t.Error(err)
		}
		if string(data) != "#EXTM3U\n"+path+"\n" {
			t.Errorf("bad list %q", data)
		}
		if c.Dir != filepath.Dir(c.Args[1]) || !strings.Contains(strings.Join(c.Env, "\n"), "LD_LIBRARY_PATH=/libs") || !strings.Contains(strings.Join(c.Env, "\n"), "KINAMP_RUNTIME_DIR="+c.Dir) {
			t.Error("missing env or wrong working directory")
		}
		config, err := os.ReadFile(filepath.Join(c.Dir, ".kinamp.conf"))
		if err != nil || string(config) != "volume=0.25\n" {
			t.Errorf("wrong volume config %q %v", config, err)
		}
		seen <- c.Args[1]
		<-ctx.Done()
		return ctx.Err()
	}, time.Second)
	p.kinampAvailable = func() bool { return true }
	if err := p.Play(context.Background(), path, 25); err != nil {
		t.Fatal(err)
	}
	list := <-seen
	p.Stop()
	waitAudio(t, p, "stopped")
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(list); os.IsNotExist(err) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("playlist not removed")
}

func TestSpiritKinampBusyDoesNotRun(t *testing.T) {
	path := testWAV(t, 1, 8000, 1)
	var calls atomic.Int32
	p := newSpiritAudioPlayerWithRunner(spiritAudioBackend{Executable: "/kinamp", Kind: "kinamp"}, func(context.Context, spiritAudioCommand) error {
		calls.Add(1)
		return nil
	}, time.Second)
	p.kinampAvailable = func() bool { return false }
	if err := p.Play(context.Background(), path, 100); err != nil {
		t.Fatal(err)
	}
	s := waitAudio(t, p, "failed")
	if calls.Load() != 0 || s.Error != "音频后端不可用或正在使用" {
		t.Fatalf("unsafe start: calls=%d state=%+v", calls.Load(), s)
	}
}
