// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

func printerPrintError(v any) uint32 {
	switch n := v.(type) {
	case float64:
		if n >= 0 && n <= 4294967295 && n == float64(uint32(n)) {
			return uint32(n)
		}
	case string:
		base := 10
		if strings.HasPrefix(strings.ToLower(n), "0x") {
			n = n[2:]
			base = 16
		}
		if value, err := strconv.ParseUint(n, base, 32); err == nil {
			return uint32(value)
		}
	}
	return 0
}
func markPrinterTimes(times map[string]time.Time, v any, prefix string, now time.Time) {
	if prefix != "" {
		times[prefix] = now
	}
	switch value := v.(type) {
	case map[string]any:
		for key, item := range value {
			path := key
			if prefix != "" {
				path = prefix + "." + key
			}
			markPrinterTimes(times, item, path, now)
		}
	case []any:
		for i, item := range value {
			suffix := fmt.Sprint(i)
			if row, ok := item.(map[string]any); ok {
				if id, ok := row["id"]; ok {
					suffix = fmt.Sprint(id)
				}
			}
			markPrinterTimes(times, item, prefix+"["+suffix+"]", now)
		}
	}
}
func printerFieldFresh(times map[string]time.Time, key string, now time.Time) bool {
	if times == nil {
		return true
	}
	at := times[key]
	return !at.IsZero() && !now.Before(at) && now.Sub(at) <= 90*time.Second
}
func timedPrinterNumber(raw map[string]any, times map[string]time.Time, now time.Time, paths ...string) *float64 {
	for _, path := range paths {
		if printerFieldFresh(times, path, now) {
			if v := numberAt(raw, path); v != nil {
				return v
			}
		}
	}
	return nil
}
func applyAMSFreshness(units []amsUnit, times map[string]time.Time, now time.Time) {
	if times == nil {
		return
	}
	for i := range units {
		unit := &units[i]
		prefix := fmt.Sprintf("ams.ams[%d]", unit.ID)
		if _, ok := times[prefix]; !ok {
			prefix = fmt.Sprintf("ams[%d]", unit.ID)
		}
		if !printerFieldFresh(times, prefix+".humidity_raw", now) {
			unit.Humidity = nil
		}
		if !printerFieldFresh(times, prefix+".humidity", now) {
			unit.HumidityLevel = nil
		}
		if !printerFieldFresh(times, prefix+".temp", now) {
			unit.Temperature = nil
		}
		for j := range unit.Slots {
			slot := &unit.Slots[j]
			if !printerFieldFresh(times, "ams.tray_now", now) {
				slot.Active = false
			}
			tray := fmt.Sprintf("%s.tray[%d]", prefix, slot.ID)
			if !printerFieldFresh(times, tray+".remain", now) {
				slot.Percent = nil
				slot.Grams = nil
			}
			if !printerFieldFresh(times, tray+".tray_weight", now) {
				slot.Grams = nil
			}
			if !printerFieldFresh(times, tray, now) {
				slot.Known = false
				slot.Active = false
				slot.Percent = nil
				slot.Grams = nil
				slot.Material = ""
				slot.ColorName = ""
				slot.Color = ""
			}
		}
	}
}
