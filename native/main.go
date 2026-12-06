// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
// Small static ARM runtime check and non-grabbing, press-only touchscreen reader.
package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"time"
	_ "time/tzdata"
)

const build = standaloneVersion

type inputEvent struct {
	Type  uint16 `json:"type"`
	Code  uint16 `json:"code"`
	Value int32  `json:"value"`
}

// KT3 uses the 32-bit little-endian Linux input_event ABI (16 bytes).
func readEvent(r io.Reader) (inputEvent, error) {
	var b [16]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return inputEvent{}, err
	}
	return inputEvent{binary.LittleEndian.Uint16(b[8:10]), binary.LittleEndian.Uint16(b[10:12]), int32(binary.LittleEndian.Uint32(b[12:16]))}, nil
}

func isPress(e inputEvent) bool {
	return (e.Type == 1 && e.Code == 330 && e.Value == 1) ||
		(e.Type == 3 && e.Code == 57 && e.Value >= 0) ||
		(e.Type == 3 && (e.Code == 24 || e.Code == 58) && e.Value > 0)
}

func waitPress(r io.Reader, armed func() bool) (inputEvent, int, error) {
	ignored := 0
	for {
		e, err := readEvent(r)
		if err != nil {
			return inputEvent{}, ignored, err
		}
		if isPress(e) && armed() {
			return e, ignored, nil
		}
		ignored++
	}
}

func writeJSON(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", append(data, '\n'), 0644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func touch(args []string) error {
	f := flag.NewFlagSet("touch", flag.ContinueOnError)
	device := f.String("device", "", "touchscreen event device")
	marker := f.String("marker", "", "confirmed press JSON")
	ready := f.String("ready", "", "opened device marker")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *device == "" || *marker == "" || *ready == "" {
		return errors.New("device, marker, ready required")
	}
	input, err := os.Open(*device) // No EVIOCGRAB: the Kindle retains its own input reader.
	if err != nil {
		return err
	}
	defer input.Close()
	until := time.Now().Add(time.Second) // Let the launch gesture finish before accepting a new press.
	if err = os.WriteFile(*ready, []byte(build+"\n"), 0644); err != nil {
		return err
	}
	fmt.Printf("TOUCH_READER_READY build=%s device=%s arm_delay_ms=1000\n", build, *device)
	event, ignored, err := waitPress(input, func() bool { return !time.Now().Before(until) })
	if err != nil {
		return err
	}
	fmt.Printf("TOUCH_PRESS type=%d code=%d value=%d ignored=%d\n", event.Type, event.Code, event.Value, ignored)
	return writeJSON(*marker, map[string]any{"type": event.Type, "code": event.Code, "value": event.Value, "ignored": ignored, "build": build})
}

func probe(args []string) error {
	f := flag.NewFlagSet("probe", flag.ContinueOnError)
	output := f.String("out", "", "probe result JSON")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *output == "" {
		return errors.New("out required")
	}
	result := map[string]any{"build": build, "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH, "https_ok": false}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return err
	}
	result["shanghai_time"] = time.Now().In(loc).Format(time.RFC3339)
	client := &http.Client{Timeout: 15 * time.Second}
	response, err := client.Get("https://api.open-meteo.com/v1/forecast?latitude=31.2304&longitude=121.4737&current=temperature_2m,weather_code&timezone=Asia%2FShanghai")
	if err == nil {
		defer response.Body.Close()
		result["http_status"] = response.StatusCode
		result["tls_verified"] = response.TLS != nil && len(response.TLS.VerifiedChains) > 0
		var weather struct {
			Current map[string]any `json:"current"`
		}
		err = json.NewDecoder(io.LimitReader(response.Body, 65536)).Decode(&weather)
		if err == nil && response.StatusCode == 200 && len(weather.Current) > 0 {
			result["current"] = weather.Current
			result["https_ok"] = result["tls_verified"]
		}
	}
	if err != nil {
		result["error"] = err.Error()
	}
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	result["heap_bytes"] = stats.Alloc
	result["runtime_reserved_bytes"] = stats.Sys
	if err := writeJSON(*output, result); err != nil {
		return err
	}
	fmt.Printf("RUNTIME_PROBE build=%s os=%s arch=%s https_ok=%v\n", build, runtime.GOOS, runtime.GOARCH, result["https_ok"])
	if result["https_ok"] != true {
		return errors.New("native HTTPS probe failed; see local report")
	}
	return nil
}

func main() {
	var err error
	if len(os.Args) < 2 {
		err = errors.New("expected about, touch, probe, screen, asset-build, touch-probe, audio-probe, audio-diagnose, or bambu-check")
	} else {
		switch os.Args[1] {
		case "about":
			fmt.Println("PrintPet Kindle " + standaloneVersion + " | Copyright 2026 EricWU and contributors | AGPL-3.0-only | No warranty. See LICENSE and THIRD_PARTY_NOTICES.md in the corresponding source package.")
		case "touch":
			err = touch(os.Args[2:])
		case "probe":
			err = probe(os.Args[2:])
		case "screen":
			err = screen(os.Args[2:])
		case "asset-build":
			err = buildSpiritAssets(os.Args[2:])
		case "touch-probe":
			err = probeSpiritTouch(os.Args[2:])
		case "audio-probe":
			err = probeSpiritAudio(os.Args[2:])
		case "audio-diagnose":
			err = diagnoseSpiritAudio(os.Args[2:])
		case "bambu-check":
			err = printerCheck(os.Args[2:])
		default:
			err = errors.New("unknown operation")
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
