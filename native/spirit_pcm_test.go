// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func pcmTestWAV(t *testing.T, channels uint16, rate uint32, samples []int16, extra bool) string {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(0))
	b.WriteString("WAVE")
	if extra {
		b.WriteString("LIST")
		_ = binary.Write(&b, binary.LittleEndian, uint32(3))
		b.Write([]byte{'a', 'b', 'c', 0})
	}
	b.WriteString("fmt ")
	_ = binary.Write(&b, binary.LittleEndian, uint32(16))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	_ = binary.Write(&b, binary.LittleEndian, channels)
	_ = binary.Write(&b, binary.LittleEndian, rate)
	_ = binary.Write(&b, binary.LittleEndian, rate*uint32(channels)*2)
	_ = binary.Write(&b, binary.LittleEndian, channels*2)
	_ = binary.Write(&b, binary.LittleEndian, uint16(16))
	if extra {
		b.WriteString("JUNK")
		_ = binary.Write(&b, binary.LittleEndian, uint32(2))
		b.Write([]byte{0, 0})
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(samples)*2))
	for _, s := range samples {
		_ = binary.Write(&b, binary.LittleEndian, s)
	}
	data := b.Bytes()
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	path := filepath.Join(t.TempDir(), "source.wav")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readRawSamples(t *testing.T, path string) []int16 {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(b)%2 != 0 {
		t.Fatal("partial sample")
	}
	out := make([]int16, len(b)/2)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(b[i*2:]))
	}
	return out
}

func TestPCM44100IdentityAndVolume(t *testing.T) {
	samples := []int16{-32768, 32767, -1, 1, 1000, -1000, 12345, -23456}
	path := pcmTestWAV(t, 2, 44100, samples, true)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		volume int
		want   []int16
	}{
		{100, samples},
		{0, []int16{0, 0, 0, 0, 0, 0, 0, 0}},
		{45, []int16{-14746, 14745, 0, 0, 450, -450, 5555, -10555}},
	} {
		out := filepath.Join(t.TempDir(), "audio.raw")
		if err := prepareSpiritRawPCM(context.Background(), path, out, tc.volume); err != nil {
			t.Fatal(err)
		}
		if got := readRawSamples(t, out); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("volume %d: %v want %v", tc.volume, got, tc.want)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("source changed")
	}
}

func TestPCMMonoToStereo(t *testing.T) {
	path := pcmTestWAV(t, 1, 44100, []int16{-32768, 0, 32767}, false)
	out := filepath.Join(t.TempDir(), "voice.raw")
	if err := prepareSpiritRawPCM(context.Background(), path, out, 100); err != nil {
		t.Fatal(err)
	}
	if got, want := readRawSamples(t, out), []int16{-32768, -32768, 0, 0, 32767, 32767}; !reflect.DeepEqual(got, want) {
		t.Fatalf("%v != %v", got, want)
	}
}

func TestPCMResample24kAndDuration(t *testing.T) {
	samples := make([]int16, 24000)
	samples[1] = 1000
	samples[2] = 2000
	path := pcmTestWAV(t, 1, 24000, samples, true)
	out := filepath.Join(t.TempDir(), "voice.raw")
	if err := prepareSpiritRawPCM(context.Background(), path, out, 100); err != nil {
		t.Fatal(err)
	}
	got := readRawSamples(t, out)
	if len(got) != 44100*2 {
		t.Fatalf("wrong frame count %d", len(got)/2)
	}
	if want := []int16{0, 0, 544, 544, 1088, 1088, 1633, 1633}; !reflect.DeepEqual(got[:8], want) {
		t.Fatalf("interpolation got %v want %v", got[:8], want)
	}
	short := pcmTestWAV(t, 1, 24000, []int16{0, 1000, 2000}, false)
	out = filepath.Join(t.TempDir(), "short.raw")
	if err := prepareSpiritRawPCM(context.Background(), short, out, 100); err != nil {
		t.Fatal(err)
	}
	if got = readRawSamples(t, out); len(got) != 12 {
		t.Fatalf("round duration: %d frames", len(got)/2)
	}
}

type cancelWhenCreated struct {
	context.Context
	path string
}

func (c cancelWhenCreated) Err() error {
	if _, err := os.Stat(c.path); err == nil {
		return context.Canceled
	}
	return c.Context.Err()
}

func TestPCMFailurePreservesExistingAndRemovesPartial(t *testing.T) {
	path := pcmTestWAV(t, 1, 24000, []int16{10, 20, 30, 40}, false)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "existing.raw")
	if err = os.WriteFile(out, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if prepareSpiritRawPCM(context.Background(), path, out, 100) == nil {
		t.Fatal("overwrote target")
	}
	if b, _ := os.ReadFile(out); string(b) != "preserve" {
		t.Fatal("target changed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out = filepath.Join(t.TempDir(), "cancelled.raw")
	if !errors.Is(prepareSpiritRawPCM(ctx, path, out, 100), context.Canceled) {
		t.Fatal("did not cancel")
	}
	if _, err = os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("created file on cancellation")
	}
	out = filepath.Join(t.TempDir(), "partial.raw")
	ctx2 := cancelWhenCreated{Context: context.Background(), path: out}
	if !errors.Is(prepareSpiritRawPCM(ctx2, path, out, 100), context.Canceled) {
		t.Fatal("did not cancel after create")
	}
	if _, err = os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("partial file retained")
	}
	if err = os.WriteFile(path, original[:len(original)-1], 0600); err != nil {
		t.Fatal(err)
	}
	out = filepath.Join(t.TempDir(), "invalid.raw")
	if prepareSpiritRawPCM(context.Background(), path, out, 100) == nil {
		t.Fatal("accepted truncated WAV")
	}
	if _, err = os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("created file for bad WAV")
	}
}

func TestPCMRejectsPartialFrameAndInvalidVolume(t *testing.T) {
	partial := pcmTestWAV(t, 2, 44100, []int16{123}, false)
	out := filepath.Join(t.TempDir(), "partial.raw")
	if prepareSpiritRawPCM(context.Background(), partial, out, 100) == nil {
		t.Fatal("accepted incomplete stereo frame")
	}
	valid := pcmTestWAV(t, 1, 44100, []int16{123}, false)
	for _, volume := range []int{-1, 101} {
		if prepareSpiritRawPCM(context.Background(), valid, out, volume) == nil {
			t.Fatalf("accepted invalid volume %d", volume)
		}
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("created output for invalid input")
	}
}
