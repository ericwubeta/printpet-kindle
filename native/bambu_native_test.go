// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestIdleAndWaitingRenderNeverSendEmptyTextToFBInk(t *testing.T) {
	c := exampleConfig()
	c.Layout = []module{{ID: "printer", X: 28, Y: 486, W: 544, H: 238, Scale: 1, Visible: true}}
	for _, p := range []printerView{{Name: "X2D", Label: "等待打印机数据", Stale: true}, {Name: "X2D", State: "IDLE", Label: "空闲", Configured: true, Connected: true}} {
		plan := planScreen(c, &weatherStore{Records: map[string]weatherRecord{}}, time.Now(), p)
		calls := 0
		run := func(args ...string) error {
			calls++
			for i, a := range args {
				if a == "--" && (i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "") {
					return errors.New("FBInk: Cannot print an empty string")
				}
			}
			return nil
		}
		if err := drawNativeWithRunner(plan, false, run, "/test/font.ttf"); err != nil {
			t.Fatal(err)
		}
		if calls < 3 {
			t.Fatal("frame was not drawn")
		}
	}
}

func TestPrinterDeltaPreservesStatusAndTemps(t *testing.T) {
	s := &printerStore{configured: true, connected: true}
	s.ingest([]byte(`{"print":{"gcode_state":"RUNNING","mc_percent":42,"nozzle_temper":210,"device":{"ctc":{"info":{"temp":31}}}}}`))
	s.ingest([]byte(`{"print":{"bed_temper":60,"layer_num":23}}`))
	p := s.view(time.Now())
	if p.State != "RUNNING" || p.Progress == nil || *p.Progress != 42 || p.Nozzle == nil || *p.Nozzle != 210 || p.Chamber == nil || *p.Chamber != 31 || p.Bed == nil {
		t.Fatal(p)
	}
}
func TestIdleDoesNotShowOldProgress(t *testing.T) {
	s := &printerStore{}
	s.ingest([]byte(`{"print":{"gcode_state":"IDLE","mc_percent":42,"subtask_name":"old-job"}}`))
	p := s.view(time.Now())
	if p.Progress != nil || p.Job != "" {
		t.Fatal(p)
	}
}
func TestPrinterStaleAndHMSClear(t *testing.T) {
	s := &printerStore{connected: true}
	s.ingest([]byte(`{"print":{"hms":[{"code":123}],"gcode_state":"PAUSE"}}`))
	if len(s.view(time.Now()).HMS) != 1 {
		t.Fatal("missing alarm")
	}
	s.ingest([]byte(`{"print":{"hms":[]}}`))
	s.received = time.Now().Add(-91 * time.Second)
	s.fieldTimes["gcode_state"] = s.received
	p := s.view(time.Now())
	if len(p.HMS) != 0 || !p.Stale {
		t.Fatal(p)
	}
}
func TestMQTTLargePacketAndTruncated(t *testing.T) {
	body := []byte(strings.Repeat("x", 300))
	h, p, e := readMQTT(bufio.NewReader(bytes.NewReader(mqttPacket(0x30, body))))
	if e != nil || h != 0x30 || !bytes.Equal(p, body) {
		t.Fatal(e)
	}
	if _, _, e = readMQTT(bufio.NewReader(bytes.NewReader([]byte{0x30, 5, 0}))); e == nil {
		t.Fatal("truncated packet accepted")
	}
	if _, _, e = readMQTT(bufio.NewReader(bytes.NewReader([]byte{0x30, 0xff, 0xff, 0xff, 0xff}))); e == nil {
		t.Fatal("oversize accepted")
	}
}
func TestPrinterViewContainsNoCredentials(t *testing.T) {
	s := &printerStore{name: "X2D"}
	s.ingest([]byte(`{"print":{"gcode_state":"IDLE","token":"SECRET_TEST_TOKEN","serial":"SECRET_TEST_SERIAL"}}`))
	p := s.view(time.Now())
	if p.Configured || !p.Stale {
		t.Fatal(p)
	}
	b, _ := json.Marshal(p)
	if strings.Contains(string(b), "SECRET_TEST") {
		t.Fatal("private field leaked")
	}
}
func TestPrinterPlanDisplaysLiveTelemetry(t *testing.T) {
	c := exampleConfig()
	c.Layout = []module{{ID: "printer", X: 28, Y: 486, W: 544, H: 238, Scale: 1, Visible: true}}
	v := 42.0
	p := printerView{Name: "X2D", Label: "打印中", State: "RUNNING", Progress: &v, Nozzle: &v}
	plan := planScreen(c, &weatherStore{Records: map[string]weatherRecord{}}, time.Now(), p)
	text := ""
	for _, line := range plan {
		text += line.Text
	}
	if !strings.Contains(text, "42%") || !strings.Contains(text, "喷嘴 42°") {
		t.Fatal(text)
	}
}
