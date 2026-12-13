// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"fmt"
	"image"
	"strings"
	"time"
)

const (
	landscapeFooterTop    = 542
	landscapeFooterBottom = 580
)

var (
	landscapeDetailsPrev = image.Rect(20, 474, 210, 526)
	landscapeDetailsNext = image.Rect(590, 474, 780, 526)
	landscapeHomeArtwork = image.Rect(16, 60, 336, 380)
)

func landscapeRoleCardBounds(i int) image.Rectangle {
	x, y := 20+(i%3)*258, 68+(i/3)*220
	return image.Rect(x, y, x+244, y+204)
}

func (u *spiritUI) tapLandscape(p touchPoint, printer printerView) (string, error) {
	w, h := canvasSize(u.orientation())
	if p.X < 0 || p.X >= w || p.Y < 0 || p.Y >= h {
		return "", nil
	}
	if p.Y >= landscapeFooterTop && p.Y < landscapeFooterBottom {
		controls := u.footerControls()
		next := controls[p.X/(w/len(controls))].action
		if next == "exit" || next == "refresh_devices" {
			return next, nil
		}
		u.Page = next
		u.MaterialPage = 0
		u.DeviceDetails = false
		u.Notice = ""
		u.Generation++
		return "navigate", nil
	}
	pt := image.Pt(p.X, p.Y)
	switch u.Page {
	case "home":
		if !u.Plain && pt.In(landscapeHomeArtwork) {
			u.Page = "roles"
			u.Generation++
			return "navigate", nil
		}
	case "devices":
		return u.tapDeviceScreen(p), nil
	case "details":
		count := materialGroupCount(printer)
		if count < 2 {
			return "", nil
		}
		current := min(u.MaterialPage, count-1)
		switch {
		case current > 0 && pt.In(landscapeDetailsPrev):
			u.MaterialPage = current - 1
		case current < count-1 && pt.In(landscapeDetailsNext):
			u.MaterialPage = current + 1
		default:
			return "", nil
		}
		u.Generation++
		return "navigate", nil
	case "roles":
		for i, r := range u.Assets.Roles {
			if pt.In(landscapeRoleCardBounds(i)) {
				prefs := u.Preferences
				prefs.Role = r.ID
				if err := u.commit(prefs); err != nil {
					return "", err
				}
				u.Page = "home"
				return "role_changed", nil
			}
		}
	case "settings":
		prefs := u.Preferences
		switch {
		case pt.In(image.Rect(20, 70, 390, 154)):
			prefs.Orientation = nextOrientation(prefs.Orientation)
		case pt.In(image.Rect(20, 168, 390, 252)):
			if prefs.Art == "scene" {
				prefs.Art = "portrait"
			} else {
				prefs.Art = "scene"
			}
		case pt.In(image.Rect(20, 266, 390, 350)):
			prefs.Motion = !prefs.Motion
		case pt.In(image.Rect(410, 70, 780, 154)):
			if !u.AudioAvailable && !prefs.Sound {
				u.Notice = "音频播放器未就绪"
				u.Generation++
				return "", nil
			}
			prefs.Sound = !prefs.Sound
		case pt.In(image.Rect(410, 168, 494, 236)):
			prefs.Volume = max(0, prefs.Volume-10)
		case pt.In(image.Rect(696, 168, 780, 236)):
			prefs.Volume = min(100, prefs.Volume+10)
		case pt.In(image.Rect(410, 252, 588, 320)):
			return "audio_test", nil
		case pt.In(image.Rect(602, 252, 780, 320)):
			return "audio_stop", nil
		default:
			return "", nil
		}
		if err := u.commit(prefs); err != nil {
			return "", err
		}
		return "settings_changed", nil
	}
	return "", nil
}

func (u *spiritUI) planLandscape(c screenConfig, weather *weatherStore, now time.Time, p printerView) []textRun {
	if u.Plain && u.Page == "home" {
		body := planAMSLandscape(c, weather, now, p)
		body = append(body, textRun{16, 583, 420, 15, 11, "天气 Open-Meteo CC BY 4.0", ""})
		return u.appendFooter(body)
	}
	var out []textRun
	text := func(x, y, w, h, size int, value string) {
		if strings.TrimSpace(value) != "" {
			out = append(out, textRun{x, y, w, h, size, fitRunes(value, size, w), ""})
		}
	}
	rect := func(x, y, w, h int, black bool) {
		if w <= 0 || h <= 0 {
			return
		}
		kind := "white"
		if black {
			kind = "black"
		}
		out = append(out, textRun{x, y, w, h, 0, "", kind})
	}
	box := func(x, y, w, h int, selected bool) {
		b := 1
		if selected {
			b = 3
		}
		rect(x, y, w, h, true)
		rect(x+b, y+b, w-2*b, h-2*b, false)
	}
	bar := func(x, y, w, h int, pct *float64) {
		rect(x, y, w, h, true)
		rect(x+1, y+1, w-2, h-2, false)
		if pct != nil && *pct > 0 {
			fill := int(float64(w-4) * min(100, *pct) / 100)
			if fill > 0 {
				rect(x+2, y+2, fill, max(1, h-4), true)
			}
		}
	}
	artwork := func(path string, x, y, w, h int) {
		if path != "" {
			out = append(out, textRun{x, y, w, h, 0, path, "image"})
		}
	}
	pair := func(a, b *float64) string {
		value := "—"
		if a != nil {
			value = fmt.Sprintf("%.0f", *a)
		}
		if b != nil {
			return value + fmt.Sprintf("/%.0f°", *b)
		}
		if a != nil {
			return value + "°"
		}
		return value
	}
	wrapped := func(x, y, w, h, size int, value string, lines int) {
		for i := 0; i < lines && value != ""; i++ {
			part := fitRunes(value, size, w)
			if strings.HasSuffix(part, "…") && i < lines-1 {
				part = strings.TrimSuffix(part, "…")
				text(x, y+i*h, w, h, size, part)
				value = string([]rune(value)[len([]rune(part)):])
			} else {
				text(x, y+i*h, w, h, size, value)
				break
			}
		}
	}
	footer := func() {
		out = u.appendFooter(out)
		if u.Page == "details" {
			return
		}
		text(16, 583, 420, 15, 11, "天气 Open-Meteo CC BY 4.0")
		fresh := "等待打印数据"
		if !p.Received.IsZero() {
			fresh = "数据 " + p.Received.Format("15:04:05")
		}
		if p.Stale {
			fresh = "非实时 · " + fresh
		}
		text(516, 583, 268, 15, 11, fresh)
	}
	slotCard := func(slot amsSlot, x, y, width, height int, compact bool) {
		selected := slot.Active && !p.Stale && p.State == "RUNNING"
		box(x, y, width, height, selected)
		labelSize, matSize, colorSize, pctSize := 20, 16, 17, 16
		if compact {
			labelSize, matSize, colorSize, pctSize = 18, 14, 15, 14
		}
		if selected {
			badgeWidth := 42
			if slot.ID >= externalSpoolFirstID {
				badgeWidth = min(width-4, 84)
			}
			rect(x, y, badgeWidth, 26, true)
			out = append(out, textRun{x + 6, y + 2, badgeWidth - 8, 24, labelSize, slot.Label, "white-text"})
		} else {
			text(x+6, y+2, width-12, 24, labelSize, slot.Label)
		}
		material := slot.Material
		if !slot.Known {
			material = "未上报"
		} else if !slot.Occupied {
			material = "空槽"
		}
		text(x+6, y+30, width-12, 22, matSize, material)
		if slot.Occupied {
			text(x+6, y+54, width-12, 22, colorSize, slot.ColorName)
		}
		pct := "—"
		if slot.Percent != nil {
			pct = fmt.Sprintf("%.0f%%", *slot.Percent)
		}
		if slot.Grams != nil {
			pct += fmt.Sprintf(" 约%.0fg", *slot.Grams)
		}
		text(x+6, y+78, width-12, 22, pctSize, pct)
		if slot.Occupied {
			barY := y + height - 8
			rect(x+6, barY, width-12, 3, false)
			if slot.Percent != nil && *slot.Percent > 0 {
				rect(x+6, barY, int(float64(width-12)*min(100, *slot.Percent)/100), 3, true)
			}
		}
	}
	amsRow := func(unit amsUnit, x, y, totalW, cardH int, compact bool) {
		text(x, y, 120, 24, 18, fmt.Sprintf("AMS %d", unit.ID+1))
		humidity := "湿度 —"
		if unit.Humidity != nil {
			humidity = fmt.Sprintf("湿度%.0f%%", *unit.Humidity)
		} else if unit.HumidityLevel != nil {
			humidity = fmt.Sprintf("湿度档%.0f", *unit.HumidityLevel)
		}
		text(x+124, y+2, totalW-124, 22, 16, humidity+" 仓温"+pair(unit.Temperature, nil))
		gap := 6
		if !compact {
			gap = 10
		}
		cardW := (totalW - 3*gap) / 4
		for j, slot := range unit.Slots {
			slotCard(slot, x+j*(cardW+gap), y+26, cardW, cardH, compact)
		}
	}
	externalRow := func(x, y, totalW, cardH int, compact bool) {
		text(x, y, totalW, 24, 18, "外置料筒")
		gap := 8
		n := max(1, len(p.External))
		cardW := (totalW - (n-1)*gap) / n
		for j, slot := range p.External {
			slotCard(slot, x+j*(cardW+gap), y+26, cardW, cardH, compact)
		}
	}

	if u.Page == "roles" {
		text(20, 14, 200, 40, 30, "选择角色")
		text(230, 22, 550, 28, 20, "当前："+u.Assets.role(u.Preferences.Role).Name)
		for i, r := range u.Assets.Roles {
			b := landscapeRoleCardBounds(i)
			box(b.Min.X, b.Min.Y, b.Dx(), b.Dy(), r.ID == u.Preferences.Role)
			if path, err := spiritAssetPath(u.Assets.Root, r.Portrait); err == nil {
				artwork(path, b.Min.X+8, b.Min.Y+14, 96, 176)
			}
			text(b.Min.X+110, b.Min.Y+58, b.Dx()-116, 32, 19, r.Name)
			if r.ID == u.Preferences.Role {
				text(b.Min.X+110, b.Min.Y+104, b.Dx()-116, 28, 17, "已选")
			}
		}
		text(20, 504, 760, 28, 17, u.Notice)
		footer()
		return out
	}

	if u.Page == "settings" {
		text(20, 14, 220, 40, 30, "显示与声音")
		text(256, 22, 524, 28, 20, "当前角色："+u.Assets.role(u.Preferences.Role).Name)
		mode := "状态场景"
		if u.Preferences.Art == "portrait" {
			mode = "大幅立绘"
		}
		motion := "关闭"
		if u.Preferences.Motion {
			motion = "开启"
		}
		sound := "关闭"
		if u.Preferences.Sound {
			sound = "开启"
		}
		// Left column: display & orientation settings.
		for _, row := range []struct {
			y                  int
			label, value, hint string
		}{
			{70, "屏幕方向", orientationLabel(u.Preferences.Orientation) + " ›", orientationHint(u.Preferences.Orientation) + " · 点此切换"},
			{168, "形象", mode, "告警时使用对应状态动作"},
			{266, "低频动作", motion, "状态场景每30秒换一帧"},
		} {
			box(20, row.y, 370, 84, false)
			text(36, row.y+10, 170, 30, 22, row.label)
			text(218, row.y+12, 158, 28, 20, row.value)
			text(36, row.y+48, 338, 24, 15, row.hint)
		}
		text(20, 372, 370, 26, 17, u.Notice)
		text(20, 408, 370, 24, 15, "横屏适合侧插充电线常亮摆放")
		text(20, 440, 370, 24, 15, "长按屏幕2秒可随时退出回书库")

		// Right column: sound settings.
		box(410, 70, 370, 84, false)
		text(426, 80, 170, 30, 22, "角色语音")
		text(648, 82, 116, 28, 20, sound)
		text(426, 118, 338, 24, 15, "需要外接蓝牙音箱或耳机")

		box(410, 168, 84, 68, false)
		text(438, 182, 36, 40, 32, "－")
		text(516, 188, 164, 34, 24, fmt.Sprintf("音量 %d%%", u.Preferences.Volume))
		box(696, 168, 84, 68, false)
		text(722, 182, 36, 40, 32, "＋")

		box(410, 252, 178, 68, false)
		text(428, 272, 148, 30, 21, "试听打印语音")
		box(602, 252, 178, 68, false)
		text(638, 272, 112, 30, 21, "停止播放")

		status := "先在系统设置配对蓝牙音箱"
		if !u.AudioAvailable {
			status = "音频播放器未就绪"
		}
		switch u.AudioStatus.Status {
		case "playing":
			status = "正在尝试播放"
		case "completed":
			status = "播放已结束，请确认是否听到"
		case "failed", "timeout":
			status = "播放未成功，请检查蓝牙和音频"
		case "stopped":
			status = "已停止播放"
		}
		wrapped(410, 340, 370, 26, 17, status, 3)
		footer()
		return out
	}

	primary := c.Cities[0]
	for _, city := range c.Cities {
		if city.ID == c.Primary {
			primary = city
		}
	}
	loc, err := time.LoadLocation(primary.Timezone)
	if err != nil {
		loc = time.UTC
	}
	clock := now.In(loc)

	if u.Page == "details" {
		title := "打印详情"
		if u.DeviceDetails && p.Name != "" {
			title = p.Name
		}
		text(20, 14, 340, 40, 30, title)
		text(370, 20, 190, 32, 22, spiritStatusLabel(p))
		updated := "状态未上报"
		if !p.StateReceived.IsZero() {
			updated = "状态更新 " + p.StateReceived.In(loc).Format("01/02 15:04")
		}
		text(568, 24, 212, 24, 16, updated)
		rect(20, 58, 760, 1, true)

		job := p.Job
		if p.Stale {
			job = p.Error
			if job == "" {
				job = "等待打印机上报"
			}
		} else if job == "" {
			job = "暂无任务"
		}
		wrapped(20, 66, 420, 28, 21, job, 2)
		progress, layers := "—", "层数 —"
		if !p.Stale {
			if p.State == "FINISH" {
				progress = "100%"
			} else if p.Progress != nil && *p.Progress >= 0 && *p.Progress <= 100 {
				progress = fmt.Sprintf("%.0f%%", *p.Progress)
			}
			if p.Layer != nil && p.TotalLayers != nil {
				layers = fmt.Sprintf("%.0f / %.0f 层", *p.Layer, *p.TotalLayers)
			}
		}
		text(20, 128, 166, 62, 46, progress)
		text(194, 134, 246, 28, 20, "预计完成 "+finishAt(p, now, loc))
		text(194, 168, 246, 26, 18, layers)

		for i, reading := range []struct {
			name            string
			current, target *float64
		}{{"喷嘴", p.Nozzle, p.NozzleTarget}, {"热床", p.Bed, p.BedTarget}, {"腔温", p.Chamber, nil}} {
			y := 66 + i*50
			box(460, y, 320, 42, false)
			text(476, y+10, 96, 24, 19, reading.name)
			value := "—"
			if !p.Stale {
				value = pair(reading.current, reading.target)
			}
			text(584, y+8, 184, 28, 22, value)
		}

		if !p.Stale {
			alertY := 214
			if p.PrintError != 0 {
				text(20, alertY, 760, 24, 17, fmt.Sprintf("错误代码 %08X", p.PrintError))
				alertY += 24
			}
			if len(p.HMS) > 0 {
				text(20, alertY, 760, 24, 17, "告警 "+strings.Join(p.HMS, " "))
			}
		}
		rect(20, 266, 760, 1, true)

		count := materialGroupCount(p)
		if count == 0 {
			text(20, 340, 760, 32, 22, "等待耗材数据")
		} else {
			page := min(u.MaterialPage, count-1)
			if page < len(p.AMS) {
				amsRow(p.AMS[page], 20, 274, 760, 114, false)
			} else {
				externalRow(20, 274, 760, 114, false)
			}
			if page > 0 {
				box(landscapeDetailsPrev.Min.X, landscapeDetailsPrev.Min.Y, landscapeDetailsPrev.Dx(), landscapeDetailsPrev.Dy(), false)
				text(landscapeDetailsPrev.Min.X+60, landscapeDetailsPrev.Min.Y+13, 100, 28, 21, "上一组")
			}
			if count > 1 {
				text(350, 488, 100, 28, 20, fmt.Sprintf("%d / %d", page+1, count))
			}
			if page+1 < count {
				box(landscapeDetailsNext.Min.X, landscapeDetailsNext.Min.Y, landscapeDetailsNext.Dx(), landscapeDetailsNext.Dy(), false)
				text(landscapeDetailsNext.Min.X+60, landscapeDetailsNext.Min.Y+13, 100, 28, 21, "下一组")
			}
		}
		footer()
		return out
	}

	// Landscape Spirit Home (800x600):
	// Top bar: clock, date, weather, printer model.
	text(20, 10, 116, 40, 32, clock.Format("15:04"))
	text(142, 18, 196, 28, 19, clock.Format("01月02日 ")+[]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[clock.Weekday()])
	wv := primary.Name + " 等待天气"
	wr := weather.view(primary)
	if wr.Data.Current.Temperature != nil && wr.Data.Current.Code != nil {
		wv = fmt.Sprintf("%s %.0f° %s", primary.Name, *wr.Data.Current.Temperature, weatherLabel(*wr.Data.Current.Code))
		if staleWeather(wr, now, c.WeatherMinutes) {
			wv += " 缓存"
		}
	}
	text(344, 18, 224, 28, 18, wv)
	model := c.PrinterModel
	if model == "" || u.SelectedDevice != "" {
		model = p.Name
	}
	if model == "" {
		model = "打印机"
	}
	text(576, 18, 204, 28, 19, model)
	rect(20, 54, 760, 1, true)

	// Left column: Spirit artwork + status card + temperatures / warnings.
	if path, err := u.artwork(p, c, now); err == nil {
		artwork(path, landscapeHomeArtwork.Min.X, landscapeHomeArtwork.Min.Y, landscapeHomeArtwork.Dx(), landscapeHomeArtwork.Dy())
	}
	label := spiritStatusLabel(p)
	remaining := "等待新任务"
	if p.Stale {
		remaining = "等待最新数据"
	} else if p.State == "RUNNING" && p.Remaining != nil {
		remaining = fmt.Sprintf("还需约%.0f分钟", *p.Remaining)
	} else if p.State == "FINISH" {
		remaining = "看看新作品吧"
	} else if p.State == "PAUSE" || p.State == "FAILED" {
		remaining = "请检查打印机"
	}
	job := p.Job
	if p.Stale {
		job = "等待最新任务"
	} else if job == "" {
		job = "等待新任务"
	}
	box(20, 386, 316, 70, false)
	text(32, 394, 128, 26, 20, label)
	text(166, 396, 160, 24, 17, remaining)
	text(32, 424, 292, 26, 18, job)

	warning := ""
	if p.Stale {
		warning = "等待连接和最新数据"
	} else if p.State == "PAUSE" {
		warning = "暂停原因未上报，请查看打印机"
		if spiritAction(p) == "runout" {
			warning = "缺料，请查看当前料槽"
		}
	}
	if p.State == "FAILED" && !p.Stale {
		warning = fmt.Sprintf("打印失败 代码 %08X", p.PrintError)
	}
	if len(p.HMS) > 0 && !p.Stale {
		warning = "告警 " + strings.Join(p.HMS, " ")
	}
	if p.Error != "" {
		warning = p.Error
	}
	if u.Notice != "" {
		warning = u.Notice
	}
	if warning != "" {
		wrapped(20, 466, 316, 26, 17, warning, 2)
	} else {
		text(20, 468, 316, 26, 18, "喷嘴 "+pair(p.Nozzle, p.NozzleTarget)+"  热床 "+pair(p.Bed, p.BedTarget))
		text(20, 498, 316, 26, 18, "腔温 "+pair(p.Chamber, nil)+"  "+orientationLabel(u.orientation()))
	}

	// Right column: large progress, ETA, progress bar, active spool, and up to 2 AMS rows.
	progress := "—"
	size := 56
	var barPct *float64
	if !p.Stale {
		if p.State == "FINISH" {
			progress = "100%"
			full := 100.0
			barPct = &full
		} else if p.State == "RUNNING" || p.State == "PAUSE" {
			if p.Progress != nil {
				progress = fmt.Sprintf("%.0f%%", *p.Progress)
				barPct = p.Progress
			}
		} else if p.State == "IDLE" {
			progress = "待命"
			size = 36
		} else if p.State == "FAILED" {
			progress = "请检查"
			size = 32
		}
	}
	text(352, 62, 188, 72, size, progress)
	eta := finishAt(p, now, loc)
	etaTitle := "预计完成"
	if strings.Contains(eta, " ") {
		parts := strings.SplitN(eta, " ", 2)
		etaTitle = "预计完成 " + parts[0]
		eta = parts[1]
	}
	text(548, 68, 232, 24, 16, etaTitle)
	text(548, 94, 232, 44, 34, eta)
	bar(352, 144, 428, 10, barPct)

	active := "当前未送料"
	if !p.Stale && p.State == "RUNNING" {
		active = "当前槽未上报"
		for _, unit := range p.AMS {
			for _, sl := range unit.Slots {
				if sl.Active {
					active = "当前送料 " + sl.Label
				}
			}
		}
		for _, spool := range p.External {
			if spool.Active {
				active = "当前送料 " + spool.Label
			}
		}
	}
	text(352, 162, 226, 24, 17, active)
	if !p.Stale && p.Layer != nil && p.TotalLayers != nil {
		text(584, 162, 196, 24, 17, fmt.Sprintf("层数 %.0f/%.0f", *p.Layer, *p.TotalLayers))
	} else {
		text(584, 162, 196, 24, 16, orientationLabel(u.orientation()))
	}
	rect(352, 192, 428, 1, true)

	units := p.AMS
	offset := 0
	if len(units) > 2 {
		offset = int(now.Unix()/60) % ((len(units) + 1) / 2) * 2
	}
	if len(units) == 0 {
		if !p.Stale && len(p.External) > 0 {
			externalRow(352, 200, 428, 120, true)
		} else {
			text(352, 250, 428, 32, 22, "等待耗材数据")
		}
	}
	for k := 0; k < 2 && offset+k < len(units); k++ {
		amsRow(units[offset+k], 352, 200+k*158, 428, 118, true)
	}
	footer()
	return out
}

// planAMSLandscape renders a clean 800x600 fallback Core AMS dashboard when running
// without a Spirit character pack in landscape mode.
func planAMSLandscape(c screenConfig, s *weatherStore, now time.Time, p printerView) []textRun {
	primary := c.Cities[0]
	for _, v := range c.Cities {
		if v.ID == c.Primary {
			primary = v
		}
	}
	if c.Mode == "rotate" {
		primary = c.Cities[(now.Unix()/60)%int64(len(c.Cities))]
	}
	loc, err := time.LoadLocation(primary.Timezone)
	if err != nil {
		loc = time.UTC
	}
	clock := now.In(loc)
	var out []textRun
	text := func(x, y, w, h, size int, v string) {
		if strings.TrimSpace(v) != "" {
			out = append(out, textRun{x, y, w, h, size, fitRunes(v, size, w), ""})
		}
	}
	rect := func(x, y, w, h int, kind string) {
		if w > 0 && h > 0 {
			out = append(out, textRun{x, y, w, h, 0, "", kind})
		}
	}
	box := func(x, y, w, h int, thick bool) {
		b := 1
		if thick {
			b = 3
		}
		rect(x, y, w, h, "black")
		rect(x+b, y+b, w-2*b, h-2*b, "white")
	}
	text(20, 12, 120, 42, 34, clock.Format("15:04"))
	text(146, 20, 210, 28, 20, clock.Format("01月02日 ")+[]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[clock.Weekday()])
	wr := s.view(primary)
	wv := primary.Name + " 等待天气"
	if wr.Data.Current.Temperature != nil && wr.Data.Current.Code != nil {
		wv = fmt.Sprintf("%s %.0f° %s", primary.Name, *wr.Data.Current.Temperature, weatherLabel(*wr.Data.Current.Code))
	}
	text(366, 20, 210, 28, 19, wv)
	text(584, 20, 196, 28, 20, p.Name)
	rect(20, 58, 760, 2, "black")

	label := p.Label
	if label == "" {
		label = "等待数据"
	}
	if p.Stale {
		label = "离线 · 旧数据"
	}
	job := p.Job
	if job == "" {
		job = "等待打印任务"
	}
	text(20, 72, 540, 32, 24, job)
	text(576, 74, 204, 30, 22, label)

	progress := "—"
	if p.Progress != nil {
		progress = fmt.Sprintf("%.0f%%", *p.Progress)
	}
	text(20, 112, 190, 76, 58, progress)
	text(226, 118, 220, 26, 18, "预计完成")
	text(226, 146, 220, 44, 34, finishAt(p, now, loc))
	temp := func(v, target *float64) string {
		if v == nil {
			return "—"
		}
		if target != nil {
			return fmt.Sprintf("%.0f/%.0f°", *v, *target)
		}
		return fmt.Sprintf("%.0f°", *v)
	}
	text(466, 120, 314, 26, 19, "喷嘴 "+temp(p.Nozzle, p.NozzleTarget)+"  热床 "+temp(p.Bed, p.BedTarget))
	rem := "剩余 —"
	if p.Remaining != nil {
		rem = fmt.Sprintf("剩余 %.0f 分钟", *p.Remaining)
	}
	if p.Layer != nil && p.TotalLayers != nil {
		rem += fmt.Sprintf(" · %.0f/%.0f层", *p.Layer, *p.TotalLayers)
	}
	text(466, 152, 314, 26, 18, rem)
	rect(20, 198, 760, 10, "black")
	rect(21, 199, 758, 8, "white")
	if p.Progress != nil && *p.Progress > 0 {
		rect(22, 200, int(756*min(100, *p.Progress)/100), 6, "black")
	}

	units := p.AMS
	if len(units) == 0 {
		text(20, 250, 760, 32, 22, "等待耗材数据")
		return out
	}
	for k := 0; k < 2 && k < len(units); k++ {
		unit := units[k]
		y := 222 + k*156
		text(20, y, 160, 24, 19, fmt.Sprintf("AMS %d", unit.ID+1))
		for j, slot := range unit.Slots {
			sx := 20 + j*192
			selected := slot.Active && !p.Stale && p.State == "RUNNING"
			box(sx, y+28, 182, 110, selected)
			text(sx+8, y+34, 166, 24, 19, slot.Label)
			mat := slot.Material
			if !slot.Occupied {
				mat = "空槽"
			}
			text(sx+8, y+60, 166, 22, 16, mat)
			if slot.Occupied {
				text(sx+8, y+84, 166, 22, 16, slot.ColorName)
			}
		}
	}
	return out
}
