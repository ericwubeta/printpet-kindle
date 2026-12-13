// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"fmt"
	"image"
)

const printerCardsPerPage = 4

var previousPrinterPage = image.Rect(24, 655, 208, 709)
var nextPrinterPage = image.Rect(392, 655, 576, 709)
var landscapePreviousPrinterPage = image.Rect(20, 476, 200, 526)
var landscapeNextPrinterPage = image.Rect(600, 476, 780, 526)

type spiritControl struct {
	label, action string
}

func (u *spiritUI) footerControls() []spiritControl {
	switch u.Page {
	case "home":
		if u.Plain {
			if u.Monitoring {
				return []spiritControl{{"设备", "devices"}, {"详情", "details"}, {"退出", "exit"}}
			}
			return []spiritControl{{"退出", "exit"}}
		}
		if !u.Monitoring {
			return []spiritControl{{"角色", "roles"}, {"设置", "settings"}, {"退出", "exit"}}
		}
		return []spiritControl{{"角色", "roles"}, {"设置", "settings"}, {"设备", "devices"}, {"详情", "details"}, {"退出", "exit"}}
	case "devices":
		return []spiritControl{{"返回", "home"}, {"刷新", "refresh_devices"}, {"退出", "exit"}}
	case "settings":
		return []spiritControl{{"返回", "home"}, {"角色", "roles"}, {"退出", "exit"}}
	case "details":
		if u.Plain {
			if u.DeviceDetails {
				return []spiritControl{{"返回", "devices"}, {"首页", "home"}, {"退出", "exit"}}
			}
			return []spiritControl{{"返回", "home"}, {"设备", "devices"}, {"退出", "exit"}}
		}
		if u.DeviceDetails {
			return []spiritControl{{"返回", "devices"}, {"设置", "settings"}, {"退出", "exit"}}
		}
	}
	return []spiritControl{{"返回", "home"}, {"设置", "settings"}, {"退出", "exit"}}
}

func appendSpiritFrame(out []textRun, bounds image.Rectangle, border int) []textRun {
	inner := bounds.Inset(border)
	return append(out,
		textRun{bounds.Min.X, bounds.Min.Y, bounds.Dx(), bounds.Dy(), 0, "", "black"},
		textRun{inner.Min.X, inner.Min.Y, inner.Dx(), inner.Dy(), 0, "", "white"},
	)
}

func (u *spiritUI) appendFooter(out []textRun) []textRun {
	controls := u.footerControls()
	screenW := physicalScreenWidth
	top, bottom, textY := 748, 782, 752
	if u.isLandscape() {
		screenW = physicalScreenHeight
		top, bottom, textY = 544, 578, 548
	}
	width := screenW / len(controls)
	for i, control := range controls {
		x := i * width
		out = appendSpiritFrame(out, image.Rect(x+8, top, x+width-8, bottom), 1)
		out = append(out, textRun{x + (width-38)/2, textY, 48, 28, 19, control.label, ""})
	}
	return out
}

func (u *spiritUI) deviceWindow(count int) (start, end int) {
	page := min(u.DevicePage, max(0, (count-1)/printerCardsPerPage))
	start = page * printerCardsPerPage
	return start, min(start+printerCardsPerPage, count)
}

func printerCardBounds(index, count int) image.Rectangle {
	return printerCardBoundsFor(index, count, false)
}

func printerCardBoundsFor(index, count int, landscape bool) image.Rectangle {
	if landscape {
		if count == 1 {
			return image.Rect(20, 84, 780, 310)
		}
		x, y := 20+(index%2)*390, 82+(index/2)*196
		return image.Rect(x, y, x+370, y+182)
	}
	if count == 1 {
		return image.Rect(24, 108, 576, 348)
	}
	x, y := 24+(index%2)*288, 108+(index/2)*254
	return image.Rect(x, y, x+264, y+232)
}

func printerPageButtons(landscape bool) (prev, next image.Rectangle) {
	if landscape {
		return landscapePreviousPrinterPage, landscapeNextPrinterPage
	}
	return previousPrinterPage, nextPrinterPage
}

func (u *spiritUI) tapDeviceScreen(p touchPoint) string {
	devices := u.DisplayedFleet.printers
	start, end := u.deviceWindow(len(devices))
	point := image.Pt(p.X, p.Y)
	landscape := u.isLandscape()
	prevBtn, nextBtn := printerPageButtons(landscape)
	switch {
	case start > 0 && point.In(prevBtn):
		u.DevicePage = start/printerCardsPerPage - 1
	case end < len(devices) && point.In(nextBtn):
		u.DevicePage = start/printerCardsPerPage + 1
	default:
		for index, printer := range devices[start:end] {
			if point.In(printerCardBoundsFor(index, end-start, landscape)) {
				u.SelectedDevice = printer.Serial
				u.DeviceDetails = true
				u.MaterialPage = 0
				u.Page = "details"
				u.Notice = ""
				u.Generation++
				return "printer_changed"
			}
		}
		return ""
	}
	u.Generation++
	return "navigate"
}

func (u *spiritUI) planDevices(fleet fleetSnapshot, views []printerView) []textRun {
	var out []textRun
	text := func(x, y, w, h, size int, value string) {
		if value != "" {
			out = append(out, textRun{x, y, w, h, size, fitRunes(value, size, w), ""})
		}
	}
	landscape := u.isLandscape()
	count := len(fleet.printers)
	if landscape {
		text(20, 14, 240, 40, 30, "打印机")
		if count > 0 {
			label := fmt.Sprintf("%d 台", count)
			if fleet.total > count {
				label = fmt.Sprintf("监控 %d 台 · 共 %d 台", count, fleet.total)
			}
			text(560, 22, 220, 28, 19, label)
		}
		text(20, 54, 760, 22, 15, fleet.notice)
	} else {
		text(24, 24, 310, 48, 32, "打印机")
		if count > 0 {
			label := fmt.Sprintf("%d 台", count)
			if fleet.total > count {
				label = fmt.Sprintf("监控 %d 台 · 共 %d 台", count, fleet.total)
			}
			text(344, 38, 232, 29, 19, label)
		}
		text(24, 76, 552, 25, 16, fleet.notice)
	}
	start, end := u.deviceWindow(count)
	_, selected := fleet.active(u.SelectedDevice)
	names := make(map[string]int, count)
	for _, printer := range fleet.printers {
		names[printer.Name]++
	}
	for i := start; i < end; i++ {
		printer, p := fleet.printers[i], views[i]
		bounds := printerCardBoundsFor(i-start, end-start, landscape)
		border := 1
		if i == selected {
			border = 3
		}
		out = appendSpiritFrame(out, bounds, border)
		label := spiritStatusLabel(p)
		if p.Stale && p.Error == "云端拒绝订阅此设备" {
			label = "订阅被拒绝"
		}
		progress := "—"
		if !p.Stale {
			if p.State == "FINISH" {
				progress = "100%"
			} else if p.Progress != nil && *p.Progress >= 0 && *p.Progress <= 100 {
				progress = fmt.Sprintf("%.0f%%", *p.Progress)
			}
		}
		if landscape {
			x, y, w := bounds.Min.X+16, bounds.Min.Y, bounds.Dx()-32
			leftW := max(160, w-130)
			text(x, y+14, leftW, 32, 22, printer.Name)
			if names[printer.Name] > 1 && len(printer.Serial) > 4 {
				text(x, y+48, leftW, 22, 15, "尾号 "+printer.Serial[len(printer.Serial)-4:])
			}
			text(x, y+78, leftW, 28, 20, label)
			if !p.Stale && p.State == "RUNNING" && p.Remaining != nil && *p.Remaining >= 0 {
				text(x, y+116, leftW, 24, 17, fmt.Sprintf("剩余约 %.0f 分钟", *p.Remaining))
			}
			if !p.Stale && p.Job != "" {
				text(x, y+146, w, 24, 16, p.Job)
			}
			text(bounds.Max.X-138, y+52, 122, 58, 42, progress)
		} else {
			x, y, w := bounds.Min.X+15, bounds.Min.Y, bounds.Dx()-30
			text(x, y+15, w, 33, 23, printer.Name)
			if names[printer.Name] > 1 && len(printer.Serial) > 4 {
				text(x, y+52, w, 24, 16, "尾号 "+printer.Serial[len(printer.Serial)-4:])
			}
			text(x, y+84, w, 29, 21, label)
			text(x, y+118, w, 66, 43, progress)
			if !p.Stale && p.State == "RUNNING" && p.Remaining != nil && *p.Remaining >= 0 {
				text(x, y+191, w, 26, 17, fmt.Sprintf("剩余约 %.0f 分钟", *p.Remaining))
			}
		}
	}
	prevBtn, nextBtn := printerPageButtons(landscape)
	if start > 0 {
		out = appendSpiritFrame(out, prevBtn, 1)
		text(prevBtn.Min.X+54, prevBtn.Min.Y+13, 100, 31, 21, "上一页")
	}
	if end < count {
		out = appendSpiritFrame(out, nextBtn, 1)
		text(nextBtn.Min.X+54, nextBtn.Min.Y+13, 100, 31, 21, "下一页")
	}
	if count > printerCardsPerPage {
		if landscape {
			text(350, 488, 100, 28, 20, fmt.Sprintf("%d / %d", start/printerCardsPerPage+1, (count+printerCardsPerPage-1)/printerCardsPerPage))
		} else {
			text(274, 668, 100, 31, 20, fmt.Sprintf("%d / %d", start/printerCardsPerPage+1, (count+printerCardsPerPage-1)/printerCardsPerPage))
		}
	}
	if landscape {
		text(20, 526, 760, 16, 13, u.Notice)
	} else {
		text(24, 719, 552, 24, 16, u.Notice)
	}
	return u.appendFooter(out)
}
