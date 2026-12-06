// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func diagnosticPack(t *testing.T) (string, string) {
	t.Helper()
	root, catalog := newSpiritTestPack(t)
	base := t.TempDir()
	if err := os.Rename(root, filepath.Join(base, "spirits")); err != nil {
		t.Fatal(err)
	}
	voice := filepath.Join(base, "spirits", "voices", "fish.wav")
	wav, err := os.ReadFile(testWAV(t, 2, 8000, 1))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(voice, wav, 0600); err != nil {
		t.Fatal(err)
	}
	p := spiritPreferences{Version: 1, Role: "fish", Art: "portrait", Sound: true, Volume: 45}
	if err = saveSpiritPreferences(filepath.Join(base, "preferences.json"), p, &catalog); err != nil {
		t.Fatal(err)
	}
	return base, voice
}

func TestDiagnosticUsesCurrentVoiceAndPipeline(t *testing.T) {
	base, voice := diagnosticPack(t)
	var command spiritAudioCommand
	report := spiritDiagnosticReport{Heard: "not_verified"}
	runner := func(ctx context.Context, got spiritAudioCommand) error { command = got; return nil }
	if err := runSpiritAudioDiagnosis(base, &report, spiritAudioBackend{Executable: "/gst", Legacy: true}, runner); err != nil {
		t.Fatal(err)
	}
	raw := ""
	for _, arg := range command.Args {
		if strings.HasPrefix(arg, "location=") {
			raw = strings.TrimPrefix(arg, "location=")
		}
	}
	if command.Executable != "/gst" || raw == "" || raw == voice || !reflect.DeepEqual(command.Args, spiritAudioArgs(true, raw, 45)) || strings.Contains(strings.Join(command.Args, " "), "wavparse") {
		t.Fatalf("unexpected command: %+v", command)
	}
	if report.Role != "fish" || report.Volume != 45 || !report.WAV.Valid || report.WAV.Format != "PCM16" || report.WAV.Channels != 2 || report.WAV.SampleRate != 8000 || report.WAV.DurationSeconds != 1 || report.Status != "completed" || report.Heard != "not_verified" {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func TestDiagnosticFailuresDoNotFallback(t *testing.T) {
	base, voice := diagnosticPack(t)
	called := false
	runner := func(context.Context, spiritAudioCommand) error { called = true; return nil }
	for _, backend := range []spiritAudioBackend{{}, {Executable: "/kinamp", Kind: "kinamp"}} {
		r := spiritDiagnosticReport{}
		if runSpiritAudioDiagnosis(base, &r, backend, runner) == nil || called {
			t.Fatalf("unexpected fallback: %+v", r)
		}
	}
	if err := os.WriteFile(voice, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	r := spiritDiagnosticReport{}
	if runSpiritAudioDiagnosis(base, &r, spiritAudioBackend{Executable: "/gst"}, runner) == nil || called || r.WAV.Valid {
		t.Fatal("invalid WAV accepted")
	}
}

func TestDiagnosticNoOverwriteAndPrivateReport(t *testing.T) {
	base, _ := diagnosticPack(t)
	out := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(out, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if diagnoseSpiritAudio([]string{"--base", base, "--out", out}) == nil {
		t.Fatal("existing output accepted")
	}
	b, err := os.ReadFile(out)
	if err != nil || string(b) != "untouched" {
		t.Fatal("existing output changed")
	}
	missingBase := filepath.Join(t.TempDir(), "missing")
	out = filepath.Join(t.TempDir(), "new.json")
	if diagnoseSpiritAudio([]string{"--base", missingBase, "--out", out}) == nil {
		t.Fatal("missing base accepted")
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		t.Fatal("report not private")
	}
	if _, err = os.ReadFile(out); err != nil {
		t.Fatal(err)
	}
}

func TestDiagnosticCapturedBytesAreBounded(t *testing.T) {
	buf := &spiritDiagnosticBuffer{}
	out := spiritDiagnosticWriter{buffer: buf}
	errout := spiritDiagnosticWriter{buffer: buf, stderr: true}
	a := bytes.Repeat([]byte("a"), 5000)
	b := bytes.Repeat([]byte("b"), 9000)
	if n, err := out.Write(a); n != len(a) || err != nil {
		t.Fatal("bad write")
	}
	if n, err := errout.Write(b); n != len(b) || err != nil {
		t.Fatal("bad write")
	}
	if len(buf.stdout)+len(buf.stderr) != 8192 || !buf.truncated {
		t.Fatal("capture not capped")
	}
}

func TestDiagnosticRunnerExitCapture(t *testing.T) {
	if os.Getenv("SPIRIT_DIAG_TEST_CHILD") == "1" {
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("x"), 9000))
		_, _ = os.Stderr.Write([]byte("error detail"))
		os.Exit(7)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var p spiritDiagnosticProcess
	run := spiritDiagnosticRunner(&p)
	err = run(context.Background(), spiritAudioCommand{Executable: exe, Args: []string{"-test.run=^TestDiagnosticRunnerExitCapture$"}, Env: append(os.Environ(), "SPIRIT_DIAG_TEST_CHILD=1")})
	if err == nil || !p.Started || p.ExitCode == nil || *p.ExitCode != 7 || len(p.Stdout)+len(p.Stderr) > 8192 || !p.Truncated || p.Stderr != "error detail" {
		t.Fatalf("result=%+v err=%v", p, err)
	}
}

func TestDiagnosticReportsProcessFailure(t *testing.T) {
	base, _ := diagnosticPack(t)
	r := spiritDiagnosticReport{}
	err := runSpiritAudioDiagnosis(base, &r, spiritAudioBackend{Executable: "/gst"}, func(context.Context, spiritAudioCommand) error { return errors.New("private data") })
	if err == nil || r.Status != "failed" || r.Error != "音频播放失败" {
		t.Fatalf("%+v", r)
	}
}

func TestDiagnosticRunnerHonorsCancellation(t *testing.T) {
	if os.Getenv("SPIRIT_DIAG_TEST_WAIT") == "1" {
		time.Sleep(10 * time.Second)
		os.Exit(0)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	var p spiritDiagnosticProcess
	started := time.Now()
	err = spiritDiagnosticRunner(&p)(ctx, spiritAudioCommand{Executable: exe, Args: []string{"-test.run=^TestDiagnosticRunnerHonorsCancellation$"}, Env: append(os.Environ(), "SPIRIT_DIAG_TEST_WAIT=1")})
	if err == nil || time.Since(started) > 3*time.Second {
		t.Fatalf("cancellation failed: %v", err)
	}
}
