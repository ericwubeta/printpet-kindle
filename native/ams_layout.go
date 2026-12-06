// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type amsSlot struct {
	ID          int      `json:"id"`
	Label       string   `json:"label"`
	Material    string   `json:"material"`
	Color       string   `json:"color"`
	ColorName   string   `json:"color_name"`
	ColorSource string   `json:"color_source"`
	FilamentID  string   `json:"filament_id"`
	Known       bool     `json:"known"`
	Occupied    bool     `json:"occupied"`
	Active      bool     `json:"active"`
	Percent     *float64 `json:"percent"`
	Grams       *float64 `json:"estimated_grams"`
}
type amsUnit struct {
	ID            int       `json:"id"`
	Humidity      *float64  `json:"humidity"`
	HumidityLevel *float64  `json:"humidity_level"`
	Temperature   *float64  `json:"temperature"`
	Slots         []amsSlot `json:"slots"`
}

func readAMS(raw map[string]any) []amsUnit {
	obj, _ := raw["ams"].(map[string]any)
	list, _ := obj["ams"].([]any)
	if list == nil {
		list, _ = raw["ams"].([]any)
	}
	active := numberAt(obj, "tray_now")
	var out []amsUnit
	for _, value := range list {
		u, ok := value.(map[string]any)
		if !ok {
			continue
		}
		id := numberAt(u, "id")
		if id == nil || *id < 0 || *id > 255 || *id != math.Trunc(*id) {
			continue
		}
		unit := amsUnit{ID: int(*id), Humidity: numberAt(u, "humidity_raw"), HumidityLevel: numberAt(u, "humidity"), Temperature: numberAt(u, "temp")}
		if unit.Humidity != nil && (*unit.Humidity < 0 || *unit.Humidity > 100) {
			unit.Humidity = nil
		}
		if unit.HumidityLevel != nil && *unit.HumidityLevel < 1 {
			unit.HumidityLevel = nil
		}
		for i := 0; i < 4; i++ {
			unit.Slots = append(unit.Slots, amsSlot{ID: i})
		}
		trays, _ := u["tray"].([]any)
		for _, val := range trays {
			t, ok := val.(map[string]any)
			if !ok {
				continue
			}
			slotID := numberAt(t, "id")
			if slotID == nil || *slotID < 0 || *slotID > 3 || *slotID != math.Trunc(*slotID) {
				continue
			}
			sl := decodeTray(t, int(*slotID))
			sl.Active = active != nil && *active >= 0 && *active < 64 && int(*active) == unit.ID*4+sl.ID
			unit.Slots[sl.ID] = sl
		}
		out = append(out, unit)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	for i := range out {
		for j := range out[i].Slots {
			out[i].Slots[j].Label = fmt.Sprintf("%c%d", 'A'+rune(i%26), j+1)
		}
	}
	return out
}

func decodeTray(raw map[string]any, id int) amsSlot {
	slot := amsSlot{ID: id}
	slot.Material = cleanPrinter(raw["tray_type"])
	if slot.Material == "" {
		slot.Material = cleanPrinter(raw["tray_id_name"])
	}
	slot.Color = normalizeRGBA(cleanPrinter(raw["tray_color"]))
	visible := len(slot.Color) == 8 && slot.Color[6:] != "00"
	slot.FilamentID = cleanPrinter(raw["tray_info_idx"])
	cols, _ := raw["cols"].([]any)
	var catalogMaterial string
	slot.ColorName, catalogMaterial, slot.ColorSource = filamentColor(slot.FilamentID, slot.Color, cols)
	if brand := cleanPrinter(raw["tray_sub_brands"]); brand != "" {
		slot.Material = brand
	} else if catalogMaterial != "" {
		slot.Material = catalogMaterial
	}
	pct := numberAt(raw, "remain")
	weight := numberAt(raw, "tray_weight")
	_, hasRemain := raw["remain"]
	_, hasWeight := raw["tray_weight"]
	_, hasMaterial := raw["tray_type"]
	_, hasName := raw["tray_id_name"]
	_, hasColor := raw["tray_color"]
	slot.Known = hasRemain || hasWeight || hasMaterial || hasName || hasColor
	slot.Occupied = slot.Material != "" || visible || (weight != nil && *weight > 0) || (pct != nil && *pct >= 0)
	if slot.Occupied && pct != nil && *pct >= 0 && *pct <= 100 {
		slot.Percent = pct
		if weight != nil && *weight > 0 {
			grams := math.Round(*weight * *pct / 100)
			slot.Grams = &grams
		}
	}
	return slot
}
func finishAt(p printerView, now time.Time, loc *time.Location) string {
	if p.State != "RUNNING" || p.Stale || p.Remaining == nil || *p.Remaining < 0 || p.Received.IsZero() {
		return "—"
	}
	anchor := p.RemainingReceived
	if anchor.IsZero() {
		anchor = p.Received
	}
	end := anchor.Add(time.Duration(*p.Remaining*60)*time.Second + 30*time.Second).In(loc)
	if end.Format("2006-01-02") != now.In(loc).Format("2006-01-02") {
		return end.Format("01/02 15:04")
	}
	return end.Format("15:04")
}
func fitRunes(s string, px, w int) string {
	full := 0.0
	for _, r := range s {
		if r < 128 {
			full += float64(px) * .58
		} else {
			full += float64(px)
		}
	}
	if full <= float64(w) {
		return s
	}
	width := 0.0
	var out []rune
	for _, r := range s {
		a := float64(px)
		if r < 128 {
			a *= .58
		}
		if width+a > float64(w-px) {
			return string(out) + "…"
		}
		out = append(out, r)
		width += a
	}
	return s
}
func planAMS(c screenConfig, s *weatherStore, now time.Time, p printerView) []textRun {
	primary := c.Cities[0]
	for _, v := range c.Cities {
		if v.ID == c.Primary {
			primary = v
		}
	}
	if c.Mode == "rotate" {
		primary = c.Cities[(now.Unix()/60)%int64(len(c.Cities))]
	}
	loc, _ := time.LoadLocation(primary.Timezone)
	clock := now.In(loc)
	var out []textRun
	text := func(x, y, w, h, size int, v string) {
		out = append(out, textRun{x, y, w, h, size, fitRunes(v, size, w), ""})
	}
	rect := func(x, y, w, h int, kind string) {
		if w > 0 && h > 0 {
			out = append(out, textRun{x, y, w, h, 0, "", kind})
		}
	}
	line := func(y int) { rect(24, y, 552, 2, "black") }
	bar := func(x, y, w, h int, pct *float64) {
		rect(x, y, w, h, "black")
		rect(x+1, y+1, w-2, h-2, "white")
		if pct != nil && *pct > 0 {
			rect(x+2, y+2, int(float64(w-4)*min(100, *pct)/100), max(1, h-4), "black")
		}
	}
	text(24, 14, 135, 55, 38, clock.Format("15:04"))
	text(165, 24, 206, 32, 20, clock.Format("01月02日 ")+[]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[clock.Weekday()])
	weather := s.view(primary)
	wv := primary.Name + " 等待天气"
	if weather.Data.Current.Temperature != nil && weather.Data.Current.Code != nil {
		wv = fmt.Sprintf("%s %.0f° %s", primary.Name, *weather.Data.Current.Temperature, weatherLabel(*weather.Data.Current.Code))
		if staleWeather(weather, now, c.WeatherMinutes) {
			wv += " 缓存"
		}
	}
	text(378, 25, 198, 40, 18, wv)
	line(76)
	label := p.Label
	if label == "" {
		label = "等待数据"
	}
	if p.Stale {
		label = "离线 · 旧数据"
	}
	text(24, 94, 310, 44, 31, p.Name)
	text(380, 102, 196, 38, 24, label)
	job := p.Job
	if job == "" {
		job = "等待打印任务"
	}
	text(24, 142, 552, 38, 24, job)
	progress := "—"
	if p.Progress != nil {
		progress = fmt.Sprintf("%.0f%%", *p.Progress)
	}
	text(24, 181, 208, 96, 64, progress)
	text(257, 184, 319, 29, 18, "预计完成")
	text(255, 212, 321, 53, 34, finishAt(p, now, loc))
	remaining := "剩余 —"
	if p.Remaining != nil {
		remaining = fmt.Sprintf("剩余 %.0f 分钟", *p.Remaining)
	}
	if p.Layer != nil && p.TotalLayers != nil {
		remaining += fmt.Sprintf("  %.0f/%.0f层", *p.Layer, *p.TotalLayers)
	}
	text(257, 267, 319, 30, 18, remaining)
	bar(24, 300, 552, 10, p.Progress)
	temp := func(v, target *float64) string {
		if v == nil {
			return "—"
		}
		a := fmt.Sprintf("%.0f°", *v)
		if target != nil {
			a = fmt.Sprintf("%.0f/%.0f°", *v, *target)
		}
		return a
	}
	text(24, 323, 552, 31, 20, "喷嘴 "+temp(p.Nozzle, p.NozzleTarget)+"  热床 "+temp(p.Bed, p.BedTarget)+"  腔温 "+temp(p.Chamber, nil))
	line(360)
	units := p.AMS
	pages := (len(units) + 1) / 2
	offset := 0
	if pages > 1 {
		offset = int(now.Unix()/60) % pages * 2
	}
	if len(units) == 0 {
		text(24, 401, 552, 40, 24, "等待 AMS 数据")
	}
	active := "当前未送料"
	activeNow := p.State == "RUNNING" && !p.Stale
	for _, u := range units {
		for _, sl := range u.Slots {
			if sl.Active && activeNow {
				active = "当前 " + sl.Label + " · " + sl.Material + " " + sl.ColorName
				if sl.Grams != nil {
					active += fmt.Sprintf(" · 约%.0fg", *sl.Grams)
				}
			}
		}
	}
	for k := 0; k < 2 && offset+k < len(units); k++ {
		u := units[offset+k]
		y := 376 + k*151
		text(24, y, 165, 31, 22, fmt.Sprintf("AMS %d", u.ID+1))
		hum := "湿度未上报"
		if u.Humidity != nil {
			hum = fmt.Sprintf("湿度%.0f%%", *u.Humidity)
		} else if u.HumidityLevel != nil {
			hum = fmt.Sprintf("湿度档%.0f", *u.HumidityLevel)
		}
		text(210, y+3, 360, 29, 18, hum+"  仓温"+temp(u.Temperature, nil))
		for j, sl := range u.Slots {
			sl.Active = sl.Active && activeNow
			x := 24 + j*140
			yy := y + 36
			rect(x, yy, 132, 100, "black")
			border := 1
			if sl.Active {
				border = 3
			}
			rect(x+border, yy+border, 132-border*2, 100-border*2, "white")
			if sl.Active {
				rect(x, yy, 44, 29, "black")
				out = append(out, textRun{x + 5, yy + 1, 37, 29, 20, sl.Label, "white-text"})
			} else {
				text(x+7, yy+1, 119, 29, 20, sl.Label)
			}
			mat := sl.Material
			if !sl.Known {
				mat = "未上报"
			} else if !sl.Occupied {
				mat = "空槽"
			}
			text(x+7, yy+29, 118, 22, 16, strings.TrimSpace(mat))
			if sl.Occupied {
				text(x+7, yy+51, 118, 23, 17, sl.ColorName)
			}
			pct := "—"
			if sl.Percent != nil {
				pct = fmt.Sprintf("%.0f%%", *sl.Percent)
			}
			if sl.Grams != nil {
				pct += fmt.Sprintf(" 约%.0fg", *sl.Grams)
			}
			text(x+7, yy+74, 118, 21, 16, pct)
			if sl.Occupied {
				bar(x+7, yy+96, 118, 3, sl.Percent)
			}
		}
	}
	if p.Error != "" {
		active = p.Error
	}
	if len(p.HMS) > 0 {
		active = "告警 " + strings.Join(p.HMS, " ")
	}
	text(24, 692, 552, 37, 21, active)
	line(749)
	text(24, 758, 170, 30, 18, "轻触退出")
	fresh := "等待数据"
	if !p.Received.IsZero() {
		fresh = "数据 " + p.Received.In(loc).Format("15:04:05")
	}
	if p.Stale {
		fresh = "离线 · 保留旧值"
	}
	text(365, 759, 211, 26, 15, fresh)
	text(24, 784, 300, 15, 10, "open-meteo.com CC BY 4.0")
	return out
}
