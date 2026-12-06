// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// Reproduce the real KT3 failure at Play, not just at an argument helper.
func TestLegacyKindleAudioDoesNotRequireWAVPlugin(t *testing.T) {
	source := testWAV(t, 2, 24000, 1)
	original, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	player := newSpiritAudioPlayerWithRunner(spiritAudioBackend{Executable: "/gst", Legacy: true}, func(ctx context.Context, cmd spiritAudioCommand) error {
		for _, arg := range cmd.Args {
			if arg == "wavparse" {
				return errors.New("错误管道: 无组件wavparse")
			}
			if arg == "audioconvert" || arg == "audioresample" || arg == "volume" {
				return errors.New("unexpected optional plugin")
			}
		}
		raw := ""
		for _, arg := range cmd.Args {
			if strings.HasPrefix(arg, "location=") {
				raw = strings.TrimPrefix(arg, "location=")
			}
		}
		if raw == "" || raw == source {
			t.Error("player did not prepare independent PCM")
			return errors.New("missing raw PCM")
		}
		data, err := os.ReadFile(raw)
		if err != nil {
			return err
		}
		if len(data) != 44100*4 || strings.HasPrefix(string(data), "RIFF") {
			t.Error("unexpected PCM sample count or retained WAV header")
			return errors.New("wrong raw format")
		}
		return nil
	}, time.Second)
	if err := player.Play(context.Background(), source, 45); err != nil {
		t.Fatal(err)
	}
	waitAudio(t, player, "completed")
	after, _ := os.ReadFile(source)
	if string(after) != string(original) {
		t.Fatal("original voice changed")
	}
}
