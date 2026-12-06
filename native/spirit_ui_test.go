// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func spiritSixRoleTestAssets(t *testing.T) *spiritAssets {
	t.Helper()
	root := t.TempDir()
	// UI planning validates references but deliberately does not decode artwork.
	if err := os.WriteFile(filepath.Join(root, "portrait.png"), []byte("UI fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	a := &spiritAssets{Version: 1, Root: root}
	for i, id := range []string{"fish", "claude", "white", "black", "furina", "hutao"} {
		r := spiritRole{ID: id, Name: []string{"大肥鱼", "Claude Code", "Codex 白", "Codex 黑", "芙宁娜", "胡桃"}[i], Portrait: "portrait.png", Scenes: map[string]map[string][]string{}}
		for _, family := range []string{"universal", "a_open", "enclosed"} {
			r.Scenes[family] = map[string][]string{}
			for _, state := range []string{"idle", "printing", "paused", "runout", "failed", "completed"} {
				r.Scenes[family][state] = []string{"portrait.png"}
			}
		}
		a.Roles = append(a.Roles, r)
	}
	return a
}

func spiritPlanText(plan []textRun) string {
	var b strings.Builder
	for _, run := range plan {
		if run.Kind != "image" {
			b.WriteString(run.Text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func spiritTestNumber(v float64) *float64 { return &v }

func spiritUITestPrinter(now time.Time) printerView {
	p := printerView{Name: "X2D", Configured: true, Connected: true, State: "RUNNING", Label: "打印中", Received: now, StateReceived: now, Job: "桌面收纳盒",
		Progress: spiritTestNumber(58), Remaining: spiritTestNumber(160), Layer: spiritTestNumber(168), TotalLayers: spiritTestNumber(290),
		Nozzle: spiritTestNumber(210), NozzleTarget: spiritTestNumber(220), Bed: spiritTestNumber(60), BedTarget: spiritTestNumber(60), Chamber: spiritTestNumber(32)}
	for i := 0; i < 2; i++ {
		u := amsUnit{ID: i, Humidity: spiritTestNumber(22), Temperature: spiritTestNumber(29)}
		for j := 0; j < 4; j++ {
			u.Slots = append(u.Slots, amsSlot{ID: j, Label: fmt.Sprintf("%c%d", 'A'+i, j+1), Material: "PLA Basic", ColorName: "玉石白", Known: true, Occupied: true, Active: i == 0 && j == 0, Percent: spiritTestNumber(62), Grams: spiritTestNumber(620)})
		}
		p.AMS = append(p.AMS, u)
	}
	return p
}

func TestSpiritUISixRoleSelectionPersistsAndReturnsHome(t *testing.T) {
	a := spiritSixRoleTestAssets(t)
	path := filepath.Join(t.TempDir(), "preferences.json")
	u := newSpiritUI(a, path, true)
	for i, role := range a.Roles {
		if action, err := u.tap(touchPoint{150, 250}, printerView{}); err != nil || action != "navigate" || u.Page != "roles" {
			t.Fatalf("open picker: %q %v page=%s", action, err, u.Page)
		}
		point := touchPoint{24 + (i%2)*288 + 132, 110 + (i/2)*200 + 88}
		if action, err := u.tap(point, printerView{}); err != nil || action != "role_changed" || u.Preferences.Role != role.ID || u.Page != "home" {
			t.Fatalf("select %s: action=%s err=%v page=%s role=%s", role.ID, action, err, u.Page, u.Preferences.Role)
		}
		u = newSpiritUI(a, path, true)
		if u.Preferences.Role != role.ID || u.Page != "home" {
			t.Fatalf("selection did not survive restart: %+v", u.Preferences)
		}
	}
}

func TestSpiritUISaveFailurePreservesOldPreferenceAndPage(t *testing.T) {
	a := spiritSixRoleTestAssets(t)
	path := filepath.Join(t.TempDir(), "preferences.json")
	u := newSpiritUI(a, path, true)
	if err := saveSpiritPreferences(path, u.Preferences, a); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := u.Preferences
	u.PreferencePath = filepath.Join(path, "blocked-child.json") // Parent is an existing file.
	u.Page = "roles"
	if action, err := u.tap(touchPoint{60, 150}, printerView{}); err == nil || action != "" || u.Preferences != old || u.Page != "roles" {
		t.Fatalf("failed role save committed in memory: action=%q err=%v prefs=%+v page=%s", action, err, u.Preferences, u.Page)
	}
	u.Page = "settings"
	if _, err := u.tap(touchPoint{100, 250}, printerView{}); err == nil || u.Preferences != old || u.Page != "settings" {
		t.Fatal("failed settings save changed in-memory preferences")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed UI commit damaged saved preferences")
	}
	if !strings.Contains(u.Notice, "保存未成功") {
		t.Fatal("save failure was not visible")
	}
}

func TestSpiritUIHitBoundariesDoNotAccidentallyExitOrSelect(t *testing.T) {
	a := spiritSixRoleTestAssets(t)
	for _, tc := range []struct {
		name, page, action, next string
		point                    touchPoint
	}{
		{"negative", "home", "", "home", touchPoint{-1, 760}},
		{"outside-right", "home", "", "home", touchPoint{600, 760}},
		{"outside-bottom", "home", "", "home", touchPoint{450, 800}},
		{"ordinary-header", "home", "", "home", touchPoint{450, 40}},
		{"above-footer", "home", "", "home", touchPoint{450, 745}},
		{"below-footer", "home", "", "home", touchPoint{450, 784}},
		{"footer-left", "home", "navigate", "roles", touchPoint{119, 746}},
		{"footer-settings-start", "home", "navigate", "settings", touchPoint{120, 746}},
		{"footer-settings-end", "home", "navigate", "settings", touchPoint{239, 783}},
		{"footer-devices-start", "home", "navigate", "devices", touchPoint{240, 746}},
		{"footer-devices-end", "home", "navigate", "devices", touchPoint{359, 783}},
		{"footer-details-start", "home", "navigate", "details", touchPoint{360, 746}},
		{"footer-details-end", "home", "navigate", "details", touchPoint{479, 783}},
		{"footer-exit-start", "home", "exit", "home", touchPoint{480, 746}},
		{"footer-exit-end", "home", "exit", "home", touchPoint{599, 783}},
		{"details-return", "details", "navigate", "home", touchPoint{100, 760}},
		{"details-exit", "details", "exit", "details", touchPoint{500, 760}},
		{"role-card-left-margin", "roles", "", "roles", touchPoint{23, 150}},
		{"role-card-right-edge", "roles", "", "roles", touchPoint{288, 150}},
		{"role-card-bottom-edge", "roles", "", "roles", touchPoint{60, 286}},
		{"role-card-row-gap", "roles", "", "roles", touchPoint{60, 300}},
		{"settings-row-margin", "settings", "", "settings", touchPoint{23, 150}},
		{"settings-row-gap", "settings", "", "settings", touchPoint{100, 210}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := newSpiritUI(a, filepath.Join(t.TempDir(), "preferences.json"), true)
			u.Page = tc.page
			before := u.Preferences
			action, err := u.tap(tc.point, printerView{})
			if err != nil || action != tc.action || u.Page != tc.next || u.Preferences != before {
				t.Fatalf("action=%q err=%v page=%s prefs=%+v", action, err, u.Page, u.Preferences)
			}
		})
	}
}

func TestSpiritUISettingsToggleVolumeAndAudition(t *testing.T) {
	a := spiritSixRoleTestAssets(t)
	path := filepath.Join(t.TempDir(), "preferences.json")
	u := newSpiritUI(a, path, true)
	u.Page = "settings"
	for _, p := range []touchPoint{{100, 150}, {100, 250}, {100, 350}, {500, 440}} {
		if action, err := u.tap(p, printerView{}); err != nil || action != "settings_changed" {
			t.Fatalf("settings action=%q err=%v", action, err)
		}
	}
	if u.Preferences.Art != "portrait" || u.Preferences.Motion || !u.Preferences.Sound || u.Preferences.Volume != 45 {
		t.Fatalf("unexpected toggles: %+v", u.Preferences)
	}
	u.Preferences.Volume = 100
	if _, err := u.tap(touchPoint{500, 440}, printerView{}); err != nil || u.Preferences.Volume != 100 {
		t.Fatal("volume exceeded 100")
	}
	u.Preferences.Volume = 0
	if _, err := u.tap(touchPoint{70, 440}, printerView{}); err != nil || u.Preferences.Volume != 0 {
		t.Fatal("volume became negative")
	}
	if got, ok := loadSpiritPreferences(path, a); !ok || got != u.Preferences {
		t.Fatal("settings changes were not persisted")
	}
	for _, tc := range []struct {
		point  touchPoint
		action string
	}{{touchPoint{100, 530}, "audio_test"}, {touchPoint{400, 530}, "audio_stop"}} {
		if action, err := u.tap(tc.point, printerView{}); err != nil || action != tc.action {
			t.Fatalf("audition action=%q err=%v", action, err)
		}
	}
}

func TestSpiritUISoundUnavailableCannotEnableButCanDisable(t *testing.T) {
	a := spiritSixRoleTestAssets(t)
	path := filepath.Join(t.TempDir(), "preferences.json")
	u := newSpiritUI(a, path, false)
	u.Page = "settings"
	if _, err := u.tap(touchPoint{100, 350}, printerView{}); err != nil || u.Preferences.Sound || !strings.Contains(u.Notice, "未就绪") {
		t.Fatal("unavailable audio backend enabled sound")
	}
	p := u.Preferences
	p.Sound = true // A preference retained from a previous working audio backend.
	if err := saveSpiritPreferences(path, p, a); err != nil {
		t.Fatal(err)
	}
	u = newSpiritUI(a, path, false)
	u.Page = "settings"
	if action, err := u.tap(touchPoint{100, 350}, printerView{}); err != nil || action != "settings_changed" || u.Preferences.Sound {
		t.Fatalf("unavailable backend prevented switching sound off: %q %v %+v", action, err, u.Preferences)
	}
}

func TestSpiritUIPlansStayWithinCanvasAndKeepAMSMaterialColor(t *testing.T) {
	a := spiritSixRoleTestAssets(t)
	u := newSpiritUI(a, filepath.Join(t.TempDir(), "preferences.json"), true)
	c := exampleConfig()
	c.PrinterModel = "X2D"
	now := time.Date(2026, 11, 14, 20, 8, 0, 0, time.UTC)
	weather := &weatherStore{Records: map[string]weatherRecord{}}
	for _, tc := range []struct {
		state, label string
		stale        bool
		code         uint32
	}{
		{"RUNNING", "打印中", false, 0}, {"IDLE", "空闲", false, 0}, {"PAUSE", "已暂停", false, 0},
		{"PAUSE", "缺料", false, 0x03008015}, {"FAILED", "打印失败", false, 0}, {"FINISH", "打印完成", false, 0},
		{"RUNNING", "数据过期", true, 0},
	} {
		for _, page := range []string{"home", "details", "roles", "settings"} {
			u.Page = page
			p := spiritUITestPrinter(now)
			p.State, p.Stale, p.PrintError = tc.state, tc.stale, tc.code
			if tc.state == "IDLE" {
				p.Label = "空闲"
			}
			if tc.state == "PAUSE" {
				p.Label = "已暂停"
			}
			plan := u.plan(c, weather, now, p)
			for _, run := range plan {
				if run.X < 0 || run.Y < 0 || run.W < 1 || run.H < 1 || run.X+run.W > 600 || run.Y+run.H > 800 {
					t.Fatalf("%s/%s off canvas: %+v", tc.state, page, run)
				}
			}
			text := spiritPlanText(plan)
			if page == "home" {
				for _, want := range []string{tc.label, "PLA Basic", "玉石白", "62% 约620g", "A1", "B4"} {
					if !strings.Contains(text, want) {
						t.Fatalf("%s missing %q: %s", tc.state, want, text)
					}
				}
				images := 0
				for _, run := range plan {
					if run.Kind == "image" {
						images++
					}
				}
				if images != 1 {
					t.Fatal("home must have one primary character")
				}
			} else if page == "roles" {
				for _, role := range a.Roles {
					if !strings.Contains(text, role.Name) {
						t.Fatalf("role picker missing %s", role.Name)
					}
				}
			}
		}
	}
}

func TestSpiritVoiceLatchStartupAndReconnectDoNotRepeatFinish(t *testing.T) {
	for _, state := range []string{"IDLE", "RUNNING", "FINISH"} {
		var latch spiritVoiceLatch
		if got := latch.observe(printerView{State: state, Job: "existing"}); got != "" {
			t.Fatalf("startup unexpectedly spoke %q", got)
		}
	}
	var latch spiritVoiceLatch
	p := printerView{State: "RUNNING", Job: "box"}
	latch.observe(p)
	p.State = "FINISH"
	if got := latch.observe(p); got != "completed" {
		t.Fatalf("completion event=%q", got)
	}
	p.Stale = true
	if got := latch.observe(p); got != "" {
		t.Fatalf("stale completion spoke %q", got)
	}
	p.Stale = false
	if got := latch.observe(p); got != "" {
		t.Fatalf("reconnect repeated finish %q", got)
	}
	p.State, p.Job = "RUNNING", "second-box"
	if got := latch.observe(p); got != "printing" {
		t.Fatalf("new print event=%q", got)
	}
	if got := latch.observe(p); got != "" {
		t.Fatal("unchanged printing repeated")
	}
	p.State = "PAUSE"
	if got := latch.observe(p); got != "paused" {
		t.Fatalf("pause event=%q", got)
	}
	p.PrintError = 0x03008015
	if got := latch.observe(p); got != "runout" {
		t.Fatalf("explicit runout event=%q", got)
	}
}

func TestSpiritDetailsShowsFreshStatusAndLetsUserBrowseMaterialGroups(t *testing.T) {
	u := newSpiritUI(spiritSixRoleTestAssets(t), filepath.Join(t.TempDir(), "preferences.json"), true)
	c := exampleConfig()
	now := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)
	weather := &weatherStore{Records: map[string]weatherRecord{}}
	p := spiritUITestPrinter(now)
	p.HMS = []string{"05004001"}
	p.External = []amsSlot{{ID: 254, Label: "外置", Material: "PETG HF", Known: true, Occupied: true, ColorName: "黑色"}}
	u.tap(touchPoint{375, 765}, p)
	first := spiritPlanText(u.plan(c, weather, now, p))
	for _, want := range []string{"打印详情", "状态更新", "桌面收纳盒", "58%", "210/220°", "05004001", "AMS 1", "下一组"} {
		if !strings.Contains(first, want) {
			t.Fatalf("printer details missing %q: %s", want, first)
		}
	}
	next, previous := touchPoint{475, 680}, touchPoint{125, 680}
	for _, want := range []string{"AMS 2", "外置料筒"} {
		if action, _ := u.tap(next, p); action != "navigate" || !strings.Contains(spiritPlanText(u.plan(c, weather, now, p)), want) {
			t.Fatalf("next group did not show %q", want)
		}
	}
	if action, _ := u.tap(next, p); action != "" {
		t.Fatal("next button remained active after the last group")
	}
	if action, _ := u.tap(previous, p); action != "navigate" || u.MaterialPage != 1 {
		t.Fatal("previous group was unreachable")
	}
	p.Stale = true
	stale := spiritPlanText(u.plan(c, weather, now, p))
	if !strings.Contains(stale, "状态更新") || !strings.Contains(stale, "数据过期") {
		t.Fatalf("stale state or its timestamp was hidden: %s", stale)
	}
	for _, old := range []string{"桌面收纳盒", "58%", "210/220°", "05004001", "PLA Basic", "下一组", "上一组"} {
		if strings.Contains(stale, old) {
			t.Fatalf("stale details still show %q: %s", old, stale)
		}
	}
	if action, _ := u.tap(previous, p); action != "" {
		t.Fatal("stale details still respond to navigation")
	}
}
