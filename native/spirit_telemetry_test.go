// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func spiritTimedTestStore(t *testing.T, payload string, at time.Time) *printerStore {
	t.Helper()
	var raw map[string]any
	if err := json.Unmarshal([]byte(payload), &raw); err != nil {
		t.Fatal(err)
	}
	s := &printerStore{raw: raw, fieldTimes: map[string]time.Time{}, received: at, connected: true, configured: true}
	markPrinterTimes(s.fieldTimes, raw, "", at)
	return s
}

func spiritTimedTestPatch(t *testing.T, s *printerStore, payload string, at time.Time) {
	t.Helper()
	var patch map[string]any
	if err := json.Unmarshal([]byte(payload), &patch); err != nil {
		t.Fatal(err)
	}
	markPrinterTimes(s.fieldTimes, patch, "", at)
	s.raw = mergePrinter(s.raw, patch, "").(map[string]any)
	s.received = at
}

func TestSpiritTelemetryParsesFullUint32PrinterErrors(t *testing.T) {
	for _, code := range []uint32{0, 0x03008015, 0x07018011, 0x18FF8011, math.MaxUint32} {
		for _, value := range []any{float64(code), fmt.Sprint(code), fmt.Sprintf("0x%08X", code)} {
			if got := printerPrintError(value); got != code {
				t.Fatalf("%v parsed as %08X want %08X", value, got, code)
			}
		}
	}
	for _, value := range []any{nil, -1.0, 1.5, float64(math.MaxUint32) + 1, math.NaN(), "-1", "0x100000000", "invalid"} {
		if got := printerPrintError(value); got != 0 {
			t.Fatalf("invalid error value %v became %08X", value, got)
		}
	}
	now := time.Now()
	s := spiritTimedTestStore(t, `{"gcode_state":"PAUSE","print_error":"0x18FF8011"}`, now)
	p := s.view(now)
	if p.PrintError != 0x18FF8011 || spiritAction(p) != "runout" {
		t.Fatalf("explicit large runout code lost: %+v", p)
	}
	if numberAt(s.raw, "print_error") != nil {
		t.Fatal("fixture no longer exercises the old numeric ceiling")
	}
}

func TestSpiritTelemetryNumbersExpirePerFieldAtNinetySeconds(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	raw := map[string]any{"nozzle_temper": float64(210), "nozzle_temperature": "209", "bed_temper": float64(60)}
	times := map[string]time.Time{"nozzle_temper": now.Add(-91 * time.Second), "nozzle_temperature": now, "bed_temper": now.Add(-90 * time.Second)}
	if got := timedPrinterNumber(raw, times, now, "nozzle_temper", "nozzle_temperature"); got == nil || *got != 209 {
		t.Fatal("fresh alias did not replace stale primary field")
	}
	if got := timedPrinterNumber(raw, times, now, "bed_temper"); got == nil || *got != 60 {
		t.Fatal("exact 90-second boundary rejected")
	}
	if timedPrinterNumber(raw, times, now.Add(time.Nanosecond), "bed_temper") != nil {
		t.Fatal("over-90-second value remained current")
	}
	times["bed_temper"] = now.Add(time.Second)
	if timedPrinterNumber(raw, times, now, "bed_temper") != nil {
		t.Fatal("future field timestamp accepted")
	}
	delete(times, "bed_temper")
	if timedPrinterNumber(raw, times, now, "bed_temper") != nil {
		t.Fatal("unobserved field treated as fresh")
	}
}

func TestSpiritTelemetryUnrelatedPatchCannotRenewStateOrETA(t *testing.T) {
	now := time.Date(2026, 11, 14, 20, 0, 0, 0, time.UTC)
	s := spiritTimedTestStore(t, `{"gcode_state":"RUNNING","mc_remaining_time":60,"mc_percent":20,"nozzle_temper":200}`, now)
	later := now.Add(65 * time.Second)
	spiritTimedTestPatch(t, s, `{"nozzle_temper":211}`, later)
	p := s.view(later)
	if p.Stale || p.Nozzle == nil || *p.Nozzle != 211 || !p.StateReceived.Equal(now) {
		t.Fatalf("delta changed unrelated state time: %+v", p)
	}
	if got := finishAt(p, later, time.UTC); got != "21:00" {
		t.Fatalf("temperature patch moved ETA: %s", got)
	}
	spiritTimedTestPatch(t, s, `{"bed_temper":60}`, now.Add(91*time.Second))
	p = s.view(now.Add(91 * time.Second))
	if !p.Stale || p.Remaining != nil || p.Progress != nil || p.Bed == nil || *p.Bed != 60 {
		t.Fatalf("old state/values revived by temperature patch: %+v", p)
	}
}

func TestSpiritTelemetryStaleRunoutCodeCannotExplainFreshPause(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	s := spiritTimedTestStore(t, `{"gcode_state":"PAUSE","print_error":"0x03008015"}`, now)
	spiritTimedTestPatch(t, s, `{"gcode_state":"PAUSE"}`, now.Add(91*time.Second))
	p := s.view(now.Add(91 * time.Second))
	if p.Stale || p.PrintError != 0 || spiritAction(p) != "paused" {
		t.Fatalf("expired error invented a fresh pause cause: %+v", p)
	}
}

func TestSpiritTelemetryAMSFreshnessUsesIDsAndIndividualFieldTimes(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	s := spiritTimedTestStore(t, `{"gcode_state":"RUNNING","ams":{"tray_now":"30","ams":[{"id":"7","humidity_raw":"24","humidity":"2","temp":"29","tray":[{"id":"2","tray_type":"PLA","tray_color":"FFFFFFFF","remain":"62","tray_weight":"1000"}]},{"id":"3","humidity_raw":"22","temp":"28","tray":[{"id":"1","tray_type":"PETG","tray_color":"000000FF","remain":"20","tray_weight":"1000"}]}]}}`, now)
	if _, ok := s.fieldTimes["ams.ams[7].tray[2].remain"]; !ok {
		t.Fatal("tray timestamps use array positions instead of actual IDs")
	}
	if _, wrong := s.fieldTimes["ams.ams[0].tray[0].remain"]; wrong {
		t.Fatal("invented array-index timestamp")
	}
	later := now.Add(100 * time.Second)
	spiritTimedTestPatch(t, s, `{"gcode_state":"RUNNING","ams":{"ams":[{"id":"7","humidity_raw":"32","tray":[{"id":"2","remain":"60"}]}]}}`, later)
	p := s.view(later)
	if len(p.AMS) != 2 || p.AMS[0].ID != 3 || p.AMS[1].ID != 7 {
		t.Fatalf("noncontinuous IDs lost: %+v", p.AMS)
	}
	old, fresh := p.AMS[0], p.AMS[1]
	if old.Humidity != nil || old.Temperature != nil || old.Slots[1].Known || old.Slots[1].Percent != nil {
		t.Fatal("patch to unit 7 refreshed unit 3")
	}
	slot := fresh.Slots[2]
	if slot.Label != "B3" || slot.Percent == nil || *slot.Percent != 60 || slot.Grams != nil || slot.Active {
		t.Fatalf("fresh remain borrowed stale weight or active slot: %+v", slot)
	}
	if fresh.Humidity == nil || *fresh.Humidity != 32 || fresh.HumidityLevel != nil || fresh.Temperature != nil {
		t.Fatalf("AMS fields shared freshness: %+v", fresh)
	}
	spiritTimedTestPatch(t, s, `{"ams":{"tray_now":"30","ams":[{"id":"7","tray":[{"id":"2","tray_weight":"1000"}]}]}}`, later)
	slot = s.view(later).AMS[1].Slots[2]
	if !slot.Active || slot.Grams == nil || *slot.Grams != 600 {
		t.Fatalf("fresh weight/current slot did not recover: %+v", slot)
	}
}

func TestSpiritTelemetryLegacyAMSArrayFreshnessAlsoUsesActualIDs(t *testing.T) {
	now := time.Now()
	s := spiritTimedTestStore(t, `{"ams":[{"id":"5","humidity_raw":"26","temp":"30","tray":[{"id":"3","tray_type":"PLA","remain":"50","tray_weight":"1000"}]}]}`, now)
	units := readAMS(s.raw)
	applyAMSFreshness(units, s.fieldTimes, now)
	if len(units) != 1 || units[0].ID != 5 || units[0].Slots[3].Percent == nil || *units[0].Slots[3].Percent != 50 {
		t.Fatalf("legacy array lost fresh ID-bound data: %+v", units)
	}
	applyAMSFreshness(units, s.fieldTimes, now.Add(91*time.Second))
	if units[0].Humidity != nil || units[0].Temperature != nil || units[0].Slots[3].Percent != nil || units[0].Slots[3].Known {
		t.Fatal("legacy AMS values failed to expire")
	}
	for key := range s.fieldTimes {
		if strings.Contains(key, "ams[0]") {
			t.Fatal("legacy unit was mapped by array position")
		}
	}
}
