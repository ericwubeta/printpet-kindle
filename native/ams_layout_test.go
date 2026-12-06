// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestApprovedAMSExamplePlan(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Shanghai")
	now := time.Date(2026, 10, 31, 20, 8, 0, 0, loc)
	s := &printerStore{configured: true, connected: true, name: "拓竹 X2D"}
	s.ingest([]byte(`{"print":{"gcode_state":"RUNNING","subtask_name":"桌面收纳盒","mc_percent":58,"mc_remaining_time":160,"layer_num":168,"total_layer_num":290,"nozzle_temper":210,"nozzle_target_temper":220,"bed_temper":60,"bed_target_temper":60,"chamber_temper":32,"ams":{"tray_now":"0","ams":[{"id":"0","humidity_raw":"22","temp":"29","tray":[{"id":"0","tray_type":"PLA","tray_color":"FFFFFFFF","remain":"62","tray_weight":"1000"},{"id":"1","tray_type":"PETG","tray_color":"000000FF","remain":"35"},{"id":"2","tray_type":"PLA","tray_color":"0000FFFF","remain":"80"},{"id":"3","remain":"-1","tray_weight":"0"}]},{"id":"1","humidity_raw":"28","temp":"27","tray":[{"id":"0","tray_type":"PLA","tray_color":"808080FF","remain":"15"},{"id":"1","tray_type":"PETG","tray_color":"FF8000FF","remain":"-1"},{"id":"2","tray_type":"PLA","tray_color":"FFFFFFFF","remain":"100"},{"id":"3","tray_type":"PLA","tray_color":"FF0000FF","remain":"42"}]}]}}}`))
	s.received = now
	for key := range s.fieldTimes {
		s.fieldTimes[key] = now
	}
	c := exampleConfig()
	c.Style = "ams_eta"
	c.Cities[0].Name = "上海"
	var weather weatherData
	json.Unmarshal([]byte(`{"current":{"time":"2026-10-31T20:00","temperature_2m":20,"weather_code":81}}`), &weather)
	cache := &weatherStore{Records: map[string]weatherRecord{c.Cities[0].ID: {Data: weather, Fetched: now, Signature: signature(c.Cities[0])}}}
	plan := planScreen(c, cache, now, s.view(now))
	found := false
	for _, r := range plan {
		if r.Text == "22:48" {
			found = true
		}
		if r.X < 0 || r.Y < 0 || r.X+r.W > 600 || r.Y+r.H > 800 {
			t.Fatal(r)
		}
	}
	if !found {
		t.Fatal("approved ETA missing")
	}
	if out := os.Getenv("KT3_PREVIEW_OUT"); out != "" {
		result := map[string]any{"sample_data_only": true, "plan": plan}
		b, _ := json.MarshalIndent(result, "", "  ")
		if e := os.WriteFile(out, b, 0644); e != nil {
			t.Fatal(e)
		}
	}
}

func TestAMSStringsZeroEmptyAndUnknown(t *testing.T) {
	s := &printerStore{}
	s.ingest([]byte(`{"print":{"ams":{"tray_now":"0","ams":[{"id":"0","humidity":"2","temp":"29","tray":[{"id":"0","tray_type":"PLA","tray_color":"000000FF","remain":"0","tray_weight":"1000"},{"id":"1","tray_type":"","tray_color":"00000000","remain":"-1","tray_weight":"0"},{"id":"2","tray_type":"PETG","remain":"-1"}]}]}}}`))
	p := s.view(time.Now())
	if len(p.AMS) != 1 {
		t.Fatal(p.AMS)
	}
	u := p.AMS[0]
	a := u.Slots[0]
	if !a.Occupied || !a.Active || a.Percent == nil || *a.Percent != 0 || a.Grams == nil || *a.Grams != 0 || a.ColorName != "#000000" {
		t.Fatal(a)
	}
	if u.Slots[1].Occupied || !u.Slots[1].Known || u.Slots[2].Percent != nil || !u.Slots[2].Occupied || u.Slots[3].Known {
		t.Fatal(u.Slots)
	}
	if u.Humidity != nil || u.HumidityLevel == nil || *u.HumidityLevel != 2 {
		t.Fatal("humidity grade treated as percent")
	}
}

func TestSlotPercentAndEstimatedGramsAreBothVisible(t *testing.T) {
	c := exampleConfig()
	c.Style = "ams_eta"
	cache := &weatherStore{Records: map[string]weatherRecord{}}
	for _, v := range []struct {
		pct, weight float64
		want        string
	}{{1, 1000, "1% 约10g"}, {100, 1000, "100% 约1000g"}, {0, 1000, "0% 约0g"}, {100, 5000, "100% 约5000g"}, {62, 0, "62%"}} {
		s := &printerStore{}
		b, _ := json.Marshal(map[string]any{"print": map[string]any{"ams": map[string]any{"ams": []any{map[string]any{"id": 0, "tray": []any{map[string]any{"id": 0, "tray_type": "PLA", "remain": v.pct, "tray_weight": v.weight}}}}}}})
		s.ingest(b)
		plan := planScreen(c, cache, time.Now(), s.view(time.Now()))
		found := false
		for _, r := range plan {
			if r.Text == v.want {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing or truncated %s", v.want)
		}
	}
}
func TestAMSIncrementalAndActualIDs(t *testing.T) {
	s := &printerStore{}
	s.ingest([]byte(`{"print":{"ams":{"tray_now":5,"ams":[{"id":"1","tray":[{"id":"1","tray_type":"PLA","remain":"62","tray_weight":"1000"}]},{"id":"0","tray":[]}]}}}`))
	s.ingest([]byte(`{"print":{"ams":{"ams":[{"id":"1","humidity_raw":"32","tray":[{"id":"1","remain":"61"}]}]}}}`))
	u := s.view(time.Now()).AMS
	if len(u) != 2 || u[0].ID != 0 || u[1].Slots[1].Label != "B2" || !u[1].Slots[1].Active || u[1].Slots[1].Material != "PLA" || *u[1].Slots[1].Grams != 610 || *u[1].Humidity != 32 {
		t.Fatal(u)
	}
}
func TestAMSSpecialActiveDoesNotGuess(t *testing.T) {
	s := &printerStore{}
	s.ingest([]byte(`{"print":{"ams":{"tray_now":"255","ams":[{"id":"0","tray":[{"id":"0","tray_type":"PLA"}]}]}}}`))
	if s.view(time.Now()).AMS[0].Slots[0].Active {
		t.Fatal("guessed active slot")
	}
}
func TestFinishTimeUsesReportAnchorAndDate(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Shanghai")
	now := time.Date(2026, 10, 31, 23, 40, 0, 0, loc)
	minutes := 40.0
	p := printerView{State: "RUNNING", Received: now, Remaining: &minutes}
	if finishAt(p, now, loc) != "11/01 00:20" || finishAt(p, now.Add(20*time.Second), loc) != "11/01 00:20" {
		t.Fatal("ETA drift or date error")
	}
	for _, state := range []string{"PAUSE", "IDLE", "FAILED", "FINISH"} {
		p.State = state
		if finishAt(p, now, loc) != "—" {
			t.Fatal(state)
		}
	}
	p.State = "RUNNING"
	p.Stale = true
	if finishAt(p, now, loc) != "—" {
		t.Fatal("stale ETA shown")
	}
}
func TestAMSLayoutBoundsAndNoEmptyCommands(t *testing.T) {
	c := exampleConfig()
	c.Style = "ams_eta"
	s := &weatherStore{Records: map[string]weatherRecord{}}
	for _, p := range []printerView{{Name: "拓竹 X2D", Stale: true}, {Name: "拓竹 X2D", State: "IDLE", Label: "空闲"}} {
		plan := planScreen(c, s, time.Now(), p)
		for _, r := range plan {
			if r.X < 0 || r.Y < 0 || r.X+r.W > 600 || r.Y+r.H > 800 {
				t.Fatal(r)
			}
		}
		if e := drawNativeWithRunner(plan, false, func(args ...string) error {
			for i, a := range args {
				if a == "--" && (i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "") {
					t.Fatal("blank FBInk text")
				}
			}
			return nil
		}, "font.ttf"); e != nil {
			t.Fatal(e)
		}
	}
}
func TestColorAndAMSViewExcludePrivateFields(t *testing.T) {
	s := &printerStore{}
	s.ingest([]byte(`{"print":{"ams":{"ams":[{"id":0,"token":"PRIVATE_SENTINEL","tray":[{"id":0,"tray_type":"PLA","serial":"PRIVATE_SENTINEL"}]}]}}}`))
	b, _ := json.Marshal(s.view(time.Now()))
	if strings.Contains(string(b), "PRIVATE_SENTINEL") {
		t.Fatal("private AMS fields leaked")
	}
}

func TestIdleAndOfflineDoNotHighlightFeeding(t *testing.T) {
	c := exampleConfig()
	c.Style = "ams_eta"
	s := &weatherStore{Records: map[string]weatherRecord{}}
	for _, p := range []printerView{{State: "IDLE", AMS: []amsUnit{{Slots: []amsSlot{{Label: "A1", Active: true, Known: true, Occupied: true}}}}}, {State: "RUNNING", Stale: true, AMS: []amsUnit{{Slots: []amsSlot{{Label: "A1", Active: true}}}}}} {
		for _, r := range planScreen(c, s, time.Now(), p) {
			if r.Kind == "white-text" {
				t.Fatal("idle or stale feeding highlighted")
			}
		}
	}
}
