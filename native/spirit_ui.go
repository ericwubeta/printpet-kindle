// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"time"
)

type spiritUI struct {
	Assets         *spiritAssets
	Preferences    spiritPreferences
	PreferencePath string
	Page           string
	MaterialPage   int
	DevicePage     int
	SelectedDevice string
	DeviceDetails  bool
	DisplayedFleet fleetSnapshot
	Plain          bool
	Monitoring     bool
	Notice         string
	NoticeUntil    time.Time
	Generation     int
	AudioAvailable bool
	AudioStatus    spiritAudioSnapshot
}

func newSpiritUI(a *spiritAssets, path string, audio bool) *spiritUI {
	p, _ := loadSpiritPreferences(path, a)
	return &spiritUI{Assets: a, Preferences: p, PreferencePath: path, Page: "home", AudioAvailable: audio, Monitoring: true}
}
func (u *spiritUI) orientation() string {
	return normalizeOrientation(u.Preferences.Orientation)
}
func (u *spiritUI) isLandscape() bool {
	return isLandscape(u.orientation())
}
func (u *spiritUI) commit(p spiritPreferences) error {
	if err := saveSpiritPreferences(u.PreferencePath, p, u.Assets); err != nil {
		u.Notice = "保存未成功，请重试"
		u.NoticeUntil = time.Now().Add(8 * time.Second)
		u.Generation++
		return err
	}
	u.Preferences = p
	u.Notice = "已保存"
	u.NoticeUntil = time.Now().Add(4 * time.Second)
	u.Generation++
	return nil
}
func materialGroupCount(p printerView) int {
	if p.Stale {
		return 0
	}
	if len(p.External) > 0 {
		return len(p.AMS) + 1
	}
	return len(p.AMS)
}

func (u *spiritUI) tap(p touchPoint, printer printerView) (string, error) {
	if u.isLandscape() {
		return u.tapLandscape(p, printer)
	}
	if p.X < 0 || p.X >= 600 || p.Y < 0 || p.Y >= 800 {
		return "", nil
	}
	if p.Y >= 746 && p.Y < 784 {
		controls := u.footerControls()
		next := controls[p.X/(600/len(controls))].action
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
	switch u.Page {
	case "home":
		if !u.Plain && p.X < 378 && p.Y >= 100 && p.Y < 475 {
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
		case current > 0 && image.Pt(p.X, p.Y).In(image.Rect(24, 650, 224, 707)):
			u.MaterialPage = current - 1
		case current < count-1 && image.Pt(p.X, p.Y).In(image.Rect(376, 650, 576, 707)):
			u.MaterialPage = current + 1
		default:
			return "", nil
		}
		u.Generation++
		return "navigate", nil
	case "roles":
		for i, r := range u.Assets.Roles {
			x, y := 24+(i%2)*288, 110+(i/2)*200
			if image.Pt(p.X, p.Y).In(image.Rect(x, y, x+264, y+176)) {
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
		if p.X >= 24 && p.X < 576 {
			switch {
			case p.Y >= 136 && p.Y < 210:
				if prefs.Art == "scene" {
					prefs.Art = "portrait"
				} else {
					prefs.Art = "scene"
				}
			case p.Y >= 226 && p.Y < 300:
				prefs.Motion = !prefs.Motion
			case p.Y >= 316 && p.Y < 390:
				if !u.AudioAvailable && !prefs.Sound {
					u.Notice = "音频播放器未就绪"
					u.Generation++
					return "", nil
				}
				prefs.Sound = !prefs.Sound
			case p.Y >= 410 && p.Y < 474 && p.X < 132:
				prefs.Volume = max(0, prefs.Volume-10)
			case p.Y >= 410 && p.Y < 474 && p.X >= 468:
				prefs.Volume = min(100, prefs.Volume+10)
			case p.Y >= 506 && p.Y < 570 && p.X < 300:
				return "audio_test", nil
			case p.Y >= 506 && p.Y < 570 && p.X >= 300:
				return "audio_stop", nil
			case p.Y >= 586 && p.Y < 654:
				prefs.Orientation = nextOrientation(prefs.Orientation)
			default:
				return "", nil
			}
			if err := u.commit(prefs); err != nil {
				return "", err
			}
			return "settings_changed", nil
		}
	}
	return "", nil
}
func spiritFamily(model string) string {
	switch model {
	case "A1", "A1 mini", "A2L", "N1", "N2S", "N9":
		return "a_open"
	case "P1S", "P2S", "X1", "X1 Carbon", "X1C", "X1E", "X2D", "H2D", "H2D Pro", "H2S", "H2C", "H3C":
		return "enclosed"
	}
	return "universal"
}
func spiritAction(p printerView) string {
	if p.Stale {
		return "idle"
	}
	switch p.State {
	case "RUNNING":
		return "printing"
	case "PAUSE":
		if spiritRunoutCode(p.PrintError) {
			return "runout"
		}
		return "paused"
	case "FAILED":
		return "failed"
	case "FINISH":
		return "completed"
	}
	return "idle"
}
func spiritRunoutCode(code uint32) bool {
	switch code {
	case 0x03008015, 0x07008011, 0x07018011, 0x07028011, 0x07038011, 0x07FE8011, 0x07FF8011, 0x12008011, 0x12018011, 0x12028011, 0x12038011, 0x12FF8011, 0x18008011, 0x18018011, 0x18028011, 0x18038011, 0x18048011, 0x18058011, 0x18068011, 0x18078011, 0x18FE8011, 0x18FF8011:
		return true
	}
	return false
}
func spiritStatusLabel(p printerView) string {
	if p.Stale {
		if !p.Configured {
			return "等待配置"
		}
		if p.Error != "" {
			return "连接待恢复"
		}
		if !p.Connected {
			return "离线"
		}
		if p.StateReceived.IsZero() {
			return "等待数据"
		}
		return "数据过期"
	}
	switch spiritAction(p) {
	case "runout":
		return "缺料"
	case "failed":
		return "打印失败"
	case "completed":
		return "打印完成"
	}
	if p.Label != "" {
		return p.Label
	}
	return "等待状态"
}
func spiritFrame(p printerView, prefs spiritPreferences, now time.Time) int {
	if !prefs.Motion {
		return 0
	}
	action := spiritAction(p)
	if p.Stale || action == "completed" || action == "failed" || action == "runout" {
		return 0
	}
	return int(now.Unix()/30) % 2
}
func (u *spiritUI) artwork(p printerView, c screenConfig, now time.Time) (string, error) {
	role := u.Assets.role(u.Preferences.Role)
	action := spiritAction(p)
	if u.Preferences.Art == "portrait" && !p.Stale && (action == "idle" || action == "printing" || action == "completed") {
		return spiritAssetPath(u.Assets.Root, role.Portrait)
	}
	family := spiritFamily(c.PrinterModel)
	frames := role.Scenes[family][action]
	if len(frames) == 0 {
		frames = role.Scenes["universal"][action]
	}
	if len(frames) == 0 {
		frames = role.Scenes[family]["idle"]
	}
	if len(frames) == 0 {
		frames = role.Scenes["universal"]["idle"]
	}
	if len(frames) == 0 {
		return spiritAssetPath(u.Assets.Root, role.Portrait)
	}
	frame := spiritFrame(p, u.Preferences, now) % len(frames)
	return spiritAssetPath(u.Assets.Root, frames[frame])
}
func (u *spiritUI) voice(event string) (string, error) {
	r := u.Assets.role(u.Preferences.Role)
	return spiritAssetPath(u.Assets.Root, r.Voices[event])
}
func (u *spiritUI) plan(c screenConfig, weather *weatherStore, now time.Time, p printerView) []textRun {
	if u.isLandscape() {
		return u.planLandscape(c, weather, now, p)
	}
	if u.Plain && u.Page == "home" {
		legacy := planScreen(c, weather, now, p)
		body := legacy[:0]
		for _, run := range legacy {
			if run.Y+run.H <= 745 {
				body = append(body, run)
			}
		}
		body = append(body, textRun{12, 786, 345, 13, 9, "Open-Meteo CC BY 4.0", ""})
		return u.appendFooter(body)
	}
	var out []textRun
	text := func(x, y, w, h, size int, value string) {
		if strings.TrimSpace(value) != "" {
			out = append(out, textRun{x, y, w, h, size, fitRunes(value, size, w), ""})
		}
	}
	rect := func(x, y, w, h int, black bool) {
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
		text(12, 786, 345, 13, 9, "天气 Open-Meteo CC BY 4.0")
		fresh := "等待打印数据"
		if !p.Received.IsZero() {
			fresh = "数据 " + p.Received.Format("15:04:05")
		}
		if p.Stale {
			fresh = "非实时 · " + fresh
		}
		text(360, 784, 228, 16, 11, fresh)
	}
	slotCard := func(slot amsSlot, x, y, width int) {
		selected := slot.Active && !p.Stale && p.State == "RUNNING"
		box(x, y, width, 100, selected)
		if selected {
			badgeWidth := 44
			if slot.ID >= externalSpoolFirstID {
				badgeWidth = 90
			}
			rect(x, y, badgeWidth, 29, true)
			out = append(out, textRun{x + 7, y + 1, badgeWidth - 8, 28, 20, slot.Label, "white-text"})
		} else {
			text(x+7, y+1, width-14, 28, 20, slot.Label)
		}
		material := slot.Material
		if !slot.Known {
			material = "未上报"
		} else if !slot.Occupied {
			material = "空槽"
		}
		text(x+7, y+29, width-14, 22, 16, material)
		if slot.Occupied {
			text(x+7, y+51, width-14, 23, 17, slot.ColorName)
		}
		pct := "—"
		if slot.Percent != nil {
			pct = fmt.Sprintf("%.0f%%", *slot.Percent)
		}
		if slot.Grams != nil {
			pct += fmt.Sprintf(" 约%.0fg", *slot.Grams)
		}
		text(x+7, y+74, width-14, 21, 16, pct)
		if slot.Occupied {
			rect(x+7, y+96, width-14, 3, false)
			if slot.Percent != nil && *slot.Percent > 0 {
				rect(x+7, y+96, int(float64(width-14)*min(100, *slot.Percent)/100), 3, true)
			}
		}
	}
	amsRow := func(unit amsUnit, y int) {
		text(24, y, 165, 25, 19, fmt.Sprintf("AMS %d", unit.ID+1))
		humidity := "湿度 —"
		if unit.Humidity != nil {
			humidity = fmt.Sprintf("湿度%.0f%%", *unit.Humidity)
		} else if unit.HumidityLevel != nil {
			humidity = fmt.Sprintf("湿度档%.0f", *unit.HumidityLevel)
		}
		text(210, y+3, 366, 23, 16, humidity+" 仓温"+pair(unit.Temperature, nil))
		for j, slot := range unit.Slots {
			slotCard(slot, 24+j*140, y+29, 132)
		}
	}
	externalRow := func(y int) {
		text(24, y, 552, 25, 19, "外置料筒")
		width := 560 / len(p.External)
		for j, slot := range p.External {
			slotCard(slot, 24+j*width, y+29, width-8)
		}
	}
	if u.Page == "roles" {
		text(24, 24, 552, 48, 32, "选择角色")
		text(24, 79, 552, 28, 19, "当前："+u.Assets.role(u.Preferences.Role).Name)
		for i, r := range u.Assets.Roles {
			x, y := 24+(i%2)*288, 110+(i/2)*200
			box(x, y, 264, 176, r.ID == u.Preferences.Role)
			if path, err := spiritAssetPath(u.Assets.Root, r.Portrait); err == nil {
				artwork(path, x+8, y+13, 94, 148)
			}
			text(x+110, y+49, 145, 35, 22, r.Name)
			if r.ID == u.Preferences.Role {
				text(x+110, y+99, 145, 28, 18, "已选")
			}
		}
		text(24, 709, 552, 29, 18, u.Notice)
		footer()
		return out
	}
	if u.Page == "settings" {
		text(24, 24, 552, 48, 32, "显示与声音")
		text(24, 82, 552, 30, 20, "当前角色："+u.Assets.role(u.Preferences.Role).Name)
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
		for _, row := range []struct {
			y                  int
			label, value, hint string
		}{{136, "形象", mode, "告警时使用对应状态动作"}, {226, "低频动作", motion, "状态场景每30秒换一帧"}, {316, "角色语音", sound, "需要外接蓝牙音箱或耳机"}} {
			box(24, row.y, 552, 74, false)
			text(40, row.y+7, 275, 31, 22, row.label)
			text(410, row.y+8, 148, 31, 22, row.value)
			text(40, row.y+42, 510, 25, 16, row.hint)
		}
		box(24, 410, 108, 64, false)
		text(62, 422, 70, 42, 32, "－")
		text(177, 425, 275, 36, 26, fmt.Sprintf("音量 %d%%", u.Preferences.Volume))
		box(468, 410, 108, 64, false)
		text(504, 422, 65, 42, 32, "＋")
		box(24, 506, 264, 64, false)
		text(41, 523, 230, 36, 22, "试听打印语音")
		box(312, 506, 264, 64, false)
		text(347, 523, 200, 36, 22, "停止播放")
		box(24, 586, 552, 68, false)
		text(40, 593, 180, 30, 22, "屏幕方向")
		text(340, 594, 220, 30, 21, orientationLabel(u.Preferences.Orientation)+" ›")
		text(40, 625, 516, 24, 15, "点此循环切换：竖屏 / 横屏(左充) / 横屏(右充)")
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
		text(24, 662, 552, 24, 17, status)
		text(24, 689, 552, 24, 17, u.Notice)
		text(24, 716, 552, 24, 16, "长按屏幕2秒可退出")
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
		text(24, 24, 306, 46, 32, title)
		text(350, 32, 226, 36, 24, spiritStatusLabel(p))
		updated := "状态未上报"
		if !p.StateReceived.IsZero() {
			updated = "状态更新 " + p.StateReceived.In(loc).Format("01/02 15:04")
		}
		text(24, 78, 552, 27, 18, updated)
		rect(24, 118, 552, 1, true)
		job := p.Job
		if p.Stale {
			job = p.Error
			if job == "" {
				job = "等待打印机上报"
			}
		} else if job == "" {
			job = "暂无任务"
		}
		wrapped(24, 136, 552, 33, 23, job, 2)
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
		text(24, 205, 180, 69, 46, progress)
		text(215, 217, 361, 31, 22, "预计完成 "+finishAt(p, now, loc))
		text(215, 252, 361, 28, 19, layers)
		for i, reading := range []struct {
			name            string
			current, target *float64
		}{{"喷嘴", p.Nozzle, p.NozzleTarget}, {"热床", p.Bed, p.BedTarget}, {"腔温", p.Chamber, nil}} {
			x := 24 + i*188
			box(x, 303, 176, 86, false)
			text(x+12, 313, 152, 27, 19, reading.name)
			value := "—"
			if !p.Stale {
				value = pair(reading.current, reading.target)
			}
			text(x+12, 344, 152, 34, 25, value)
		}
		if !p.Stale {
			if p.PrintError != 0 {
				text(24, 402, 552, 25, 18, fmt.Sprintf("错误代码 %08X", p.PrintError))
			}
			if len(p.HMS) > 0 {
				wrapped(24, 429, 552, 22, 17, "告警 "+strings.Join(p.HMS, " "), 2)
			}
		}
		count := materialGroupCount(p)
		if count == 0 {
			text(24, 524, 552, 37, 22, "等待耗材数据")
		} else {
			page := min(u.MaterialPage, count-1)
			if page < len(p.AMS) {
				amsRow(p.AMS[page], 480)
			} else {
				externalRow(480)
			}
			if page > 0 {
				box(24, 650, 200, 57, false)
				text(91, 663, 115, 31, 21, "上一组")
			}
			if page+1 < count {
				box(376, 650, 200, 57, false)
				text(443, 663, 115, 31, 21, "下一组")
			}
		}
		footer()
		return out
	}
	text(24, 15, 120, 49, 30, clock.Format("15:04"))
	text(154, 27, 220, 31, 18, clock.Format("01月02日 ")+[]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[clock.Weekday()])
	wv := primary.Name + " 等待天气"
	wr := weather.view(primary)
	if wr.Data.Current.Temperature != nil && wr.Data.Current.Code != nil {
		wv = fmt.Sprintf("%s %.0f° %s", primary.Name, *wr.Data.Current.Temperature, weatherLabel(*wr.Data.Current.Code))
		if staleWeather(wr, now, c.WeatherMinutes) {
			wv += " 缓存"
		}
	}
	text(404, 28, 172, 31, 17, wv)
	rect(24, 66, 552, 1, true)
	model := c.PrinterModel
	if model == "" || u.SelectedDevice != "" {
		model = p.Name
	}
	if model == "" {
		model = "打印机"
	}
	text(24, 76, 340, 26, 20, model)
	if path, err := u.artwork(p, c, now); err == nil {
		artwork(path, 4, 102, 374, 372)
	}
	label := spiritStatusLabel(p)
	box(378, 82, 198, 77, false)
	text(393, 94, 168, 28, 18, label)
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
	text(393, 124, 168, 28, 17, remaining)
	progress := "—"
	size := 48
	if !p.Stale {
		if p.State == "FINISH" {
			progress = "100%"
		} else if p.State == "RUNNING" || p.State == "PAUSE" {
			if p.Progress != nil {
				progress = fmt.Sprintf("%.0f%%", *p.Progress)
			}
		} else if p.State == "IDLE" {
			progress = "待命"
			size = 34
		} else if p.State == "FAILED" {
			progress = "请检查"
			size = 30
		}
	}
	text(390, 177, 186, 67, size, progress)
	eta := finishAt(p, now, loc)
	text(390, 248, 186, 25, 16, "预计完成")
	if strings.Contains(eta, " ") {
		parts := strings.SplitN(eta, " ", 2)
		text(390, 248, 186, 25, 15, "预计完成 "+parts[0])
		eta = parts[1]
	}
	text(389, 278, 187, 44, 32, eta)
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
	text(390, 322, 186, 24, 17, active)
	if !p.Stale && p.Layer != nil && p.TotalLayers != nil {
		text(390, 348, 186, 23, 16, fmt.Sprintf("%.0f/%.0f层", *p.Layer, *p.TotalLayers))
	}
	job := p.Job
	if p.Stale {
		job = "等待最新任务"
	} else if job == "" {
		job = "等待新任务"
	}
	wrapped(390, 376, 186, 23, 18, job, 2)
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
		wrapped(390, 428, 186, 22, 17, warning, 2)
	} else {
		text(390, 428, 186, 22, 17, "喷嘴 "+pair(p.Nozzle, p.NozzleTarget))
		text(390, 451, 186, 23, 16, "床 "+pair(p.Bed, p.BedTarget)+" 腔 "+pair(p.Chamber, nil))
	}
	units := p.AMS
	offset := 0
	if len(units) > 2 {
		offset = int(now.Unix()/60) % ((len(units) + 1) / 2) * 2
	}
	if len(units) == 0 {
		if !p.Stale && len(p.External) > 0 {
			externalRow(477)
		} else {
			text(24, 537, 552, 35, 24, "等待耗材数据")
		}
	}
	for k := 0; k < 2 && offset+k < len(units); k++ {
		amsRow(units[offset+k], 477+k*138)
	}
	footer()
	return out
}

type spiritVoiceLatch struct {
	initialized bool
	action, job string
}

func (l *spiritVoiceLatch) observe(p printerView) string {
	if p.Stale {
		return ""
	}
	action := spiritAction(p)
	if !l.initialized {
		l.initialized = true
		l.action = action
		l.job = p.Job
		return ""
	}
	changed := action != l.action || (action == "printing" && p.Job != "" && p.Job != l.job)
	l.action = action
	l.job = p.Job
	if changed && action != "idle" {
		return action
	}
	return ""
}
func spiritPreferencePath(base string) string { return filepath.Join(base, "preferences.json") }
