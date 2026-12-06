// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
)

const spiritDiagnosticOutputLimit = 8192

type spiritDiagnosticWAV struct {
	Valid           bool    `json:"valid"`
	Format          string  `json:"format,omitempty"`
	Channels        uint16  `json:"channels,omitempty"`
	SampleRate      uint32  `json:"sample_rate,omitempty"`
	BitsPerSample   uint16  `json:"bits_per_sample,omitempty"`
	DataBytes       uint32  `json:"data_bytes,omitempty"`
	DurationSeconds float64 `json:"duration_seconds,omitempty"`
}

type spiritDiagnosticProcess struct {
	Started   bool   `json:"started"`
	ExitCode  *int   `json:"exit_code,omitempty"`
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	Truncated bool   `json:"truncated"`
}

type spiritDiagnosticReport struct {
	PlaybackFormat  string                  `json:"playback_format"`
	Version         int                     `json:"version"`
	BackendKind     string                  `json:"backend_kind"`
	Executable      string                  `json:"executable,omitempty"`
	Legacy          bool                    `json:"legacy"`
	PlayerDetected  bool                    `json:"player_detected"`
	Role            string                  `json:"role,omitempty"`
	Volume          int                     `json:"volume"`
	SoundPreference bool                    `json:"sound_preference"`
	WAV             spiritDiagnosticWAV     `json:"wav"`
	Process         spiritDiagnosticProcess `json:"process"`
	Status          string                  `json:"status"`
	Error           string                  `json:"error,omitempty"`
	Heard           string                  `json:"heard"`
}

// Total across both streams is bounded; always report writes as consumed so
// the child cannot block after the diagnostic buffer fills.
type spiritDiagnosticBuffer struct {
	mu        sync.Mutex
	used      int
	stdout    []byte
	stderr    []byte
	truncated bool
}
type spiritDiagnosticWriter struct {
	buffer *spiritDiagnosticBuffer
	stderr bool
}

func (w spiritDiagnosticWriter) Write(p []byte) (int, error) {
	w.buffer.mu.Lock()
	defer w.buffer.mu.Unlock()
	limit, present := 1024, len(w.buffer.stdout)
	if w.stderr {
		limit, present = spiritDiagnosticOutputLimit-1024, len(w.buffer.stderr)
	}
	n := min(len(p), limit-present)
	if w.stderr {
		w.buffer.stderr = append(w.buffer.stderr, p[:n]...)
	} else {
		w.buffer.stdout = append(w.buffer.stdout, p[:n]...)
	}
	w.buffer.used += n
	if n != len(p) {
		w.buffer.truncated = true
	}
	return len(p), nil
}

func spiritDiagnosticRunner(result *spiritDiagnosticProcess) spiritAudioRunner {
	return func(ctx context.Context, spec spiritAudioCommand) error {
		buf := &spiritDiagnosticBuffer{}
		cmd := exec.CommandContext(ctx, spec.Executable, spec.Args...)
		cmd.Env, cmd.Dir = spec.Env, spec.Dir
		cmd.Stdout = spiritDiagnosticWriter{buffer: buf}
		cmd.Stderr = spiritDiagnosticWriter{buffer: buf, stderr: true}
		if runtime.GOOS == "linux" {
			cmd.Cancel = func() error {
				if cmd.Process == nil {
					return os.ErrProcessDone
				}
				return cmd.Process.Signal(syscall.SIGTERM)
			}
			cmd.WaitDelay = 2 * time.Second
		}
		err := cmd.Start()
		if err == nil {
			result.Started = true
			err = cmd.Wait()
			if cmd.ProcessState != nil {
				code := cmd.ProcessState.ExitCode()
				result.ExitCode = &code
			}
		}
		buf.mu.Lock()
		result.Stdout, result.Stderr, result.Truncated = string(buf.stdout), string(buf.stderr), buf.truncated
		buf.mu.Unlock()
		return err
	}
}

// Call only after validateSpiritWAV succeeded.
func inspectSpiritDiagnosticWAV(path string) (spiritDiagnosticWAV, error) {
	var result spiritDiagnosticWAV
	if err := validateSpiritWAV(path); err != nil {
		return result, err
	}
	f, err := os.Open(path)
	if err != nil {
		return result, errors.New("WAV inspection failed")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return result, errors.New("WAV inspection failed")
	}
	var align, rate uint32
	for pos := int64(12); pos < info.Size(); {
		var h [8]byte
		if _, err = f.ReadAt(h[:], pos); err != nil {
			return result, errors.New("WAV inspection failed")
		}
		size := binary.LittleEndian.Uint32(h[4:])
		start := pos + 8
		switch string(h[:4]) {
		case "fmt ":
			var b [16]byte
			if _, err = f.ReadAt(b[:], start); err != nil {
				return result, errors.New("WAV inspection failed")
			}
			result.Channels = binary.LittleEndian.Uint16(b[2:4])
			result.SampleRate = binary.LittleEndian.Uint32(b[4:8])
			rate = binary.LittleEndian.Uint32(b[8:12])
			align = uint32(binary.LittleEndian.Uint16(b[12:14]))
			result.BitsPerSample = binary.LittleEndian.Uint16(b[14:16])
		case "data":
			result.DataBytes = size
		}
		pos = start + int64(size) + int64(size%2)
	}
	if rate == 0 || align == 0 {
		return spiritDiagnosticWAV{}, errors.New("WAV inspection failed")
	}
	result.Valid = true
	result.Format = "PCM16"
	result.DurationSeconds = float64(result.DataBytes) / float64(rate)
	return result, nil
}

// diagnoseSpiritAudio never falls back to KinAMP; output must be a new file.
// A completed process does not establish that the user heard audio.
func diagnoseSpiritAudio(args []string) error {
	f := flag.NewFlagSet("audio-diagnose", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	base := f.String("base", "", "candidate directory")
	out := f.String("out", "", "new private report path")
	if err := f.Parse(args); err != nil {
		return errors.New("invalid diagnostic arguments")
	}
	if *base == "" || *out == "" || f.NArg() != 0 {
		return errors.New("base and out are required")
	}
	reportFile, err := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("cannot create private diagnostic report")
	}
	defer reportFile.Close()
	report := spiritDiagnosticReport{Version: 1, BackendKind: "gstreamer", Status: "failed", Heard: "not_verified"}
	diagnosticErr := runSpiritAudioDiagnosis(*base, &report, detectSpiritAudioBackend(), nil)
	if err = json.NewEncoder(reportFile).Encode(report); err != nil {
		return errors.New("cannot write diagnostic report")
	}
	if err = reportFile.Sync(); err != nil {
		return errors.New("cannot sync diagnostic report")
	}
	if diagnosticErr != nil {
		return errors.New("audio diagnostic failed; see private report")
	}
	return nil
}

func runSpiritAudioDiagnosis(base string, report *spiritDiagnosticReport, backend spiritAudioBackend, runner spiritAudioRunner) error {
	fail := func(message string) error {
		report.Error = message
		report.Status = "failed"
		return errors.New(message)
	}
	report.Executable, report.Legacy, report.PlayerDetected = backend.Executable, backend.Legacy, backend.Executable != ""
	root := filepath.Join(base, "spirits")
	assets, err := loadSpiritAssets(root)
	if err != nil {
		return fail("character assets unavailable or invalid")
	}
	prefs, ok := loadSpiritPreferences(spiritPreferencePath(base), assets)
	if !ok {
		return fail("preferences unavailable or invalid")
	}
	report.Role, report.Volume, report.SoundPreference = prefs.Role, prefs.Volume, prefs.Sound
	report.PlaybackFormat = "PCM16LE stereo44100 FIFO stream on Linux, software volume; no wavparse/audio-convert/resample/volume plugins"
	path, err := spiritAssetPath(root, assets.role(prefs.Role).Voices["printing"])
	if err != nil {
		return fail("printing voice unavailable")
	}
	report.WAV, err = inspectSpiritDiagnosticWAV(path)
	if err != nil {
		return fail("invalid or unsupported WAV")
	}
	if backend.Executable == "" {
		return fail("system GStreamer unavailable")
	}
	if backend.Kind == "kinamp" {
		return fail("system GStreamer unavailable")
	}
	if runner == nil {
		runner = spiritDiagnosticRunner(&report.Process)
	}
	player := newSpiritAudioPlayerWithRunner(backend, runner, 20*time.Second)
	if err = player.Play(context.WithValue(context.Background(), spiritPCMTraceKey{}, true), path, prefs.Volume); err != nil {
		return fail("audio could not start")
	}
	player.mu.Lock()
	done := player.done
	player.mu.Unlock()
	if done != nil {
		<-done
	}
	s := player.Snapshot()
	report.Status = s.Status
	report.Error = s.Error
	if s.Status != "completed" {
		return errors.New("audio playback failed")
	}
	return nil
}
