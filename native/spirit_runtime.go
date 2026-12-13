// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type spiritTouchEvent struct {
	At   time.Time
	Tap  *touchTap
	Exit bool
	Err  error
}

func readSpiritTouches(ctx context.Context, d *spiritTouchDevice, events chan<- spiritTouchEvent) {
	defer d.file.Close()
	started := time.Now()
	tracker := newTouchTracker(d.cal, 0)
	send := func(event spiritTouchEvent) bool {
		event.At = time.Now()
		select {
		case events <- event:
			return true
		case <-ctx.Done():
			return false
		}
	}
	for {
		if ctx.Err() != nil {
			return
		}
		now := time.Since(started)
		if tracker.down() && tracker.contact.active && tracker.contact.started >= touchArmDelay && now-tracker.contact.started >= 2*time.Second {
			send(spiritTouchEvent{Exit: true})
			return
		}
		event, err := d.next()
		if spiritTouchWouldBlock(err) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
			continue
		}
		if err != nil {
			send(spiritTouchEvent{Err: errors.New("touchscreen reader stopped")})
			return
		}
		// Kernel ABS values are authoritative even when an unchanged axis is omitted
		// from a fresh contact. Never reuse coordinates from our previous tap cache.
		starts := (event.Type == 1 && event.Code == 330 && event.Value == 1) || (event.Type == 3 && event.Code == 57 && event.Value >= 0)
		if starts && !tracker.down() {
			if x, y, err := d.sampleAxes(); err == nil {
				tracker.Feed(x, now)
				tracker.Feed(y, now)
			}
		}
		if tap, ok := tracker.Feed(event, now); ok {
			copy := tap
			if !send(spiritTouchEvent{Tap: &copy}) {
				return
			}
		}
	}
}
func probeSpiritTouch(args []string) error {
	f := flag.NewFlagSet("touch-probe", flag.ContinueOnError)
	device := f.String("device", "", "input event device")
	out := f.String("out", "", "optional result path")
	if err := f.Parse(args); err != nil {
		return err
	}
	d, err := openSpiritTouch(*device)
	if err != nil {
		return err
	}
	defer d.file.Close()
	result := map[string]any{"absolute_ranges_verified": true, "x_min": d.cal.MinX, "x_max": d.cal.MaxX, "y_min": d.cal.MinY, "y_max": d.cal.MaxY, "coordinates_logged": false, "input_grabbed": false}
	if *out != "" {
		return writeJSON(*out, result)
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
func probeSpiritAudio(args []string) error {
	f := flag.NewFlagSet("audio-probe", flag.ContinueOnError)
	base := f.String("base", "", "candidate directory")
	out := f.String("out", "", "result path")
	if err := f.Parse(args); err != nil {
		return err
	}
	b := detectSpiritAudioBackendAt(*base)
	result := map[string]any{"player_detected": b.Executable != "", "backend": b.Kind, "bluetooth_output_verified": false, "default_sound_enabled": false, "physical_playback": "not_tested"}
	if *out != "" {
		return writeJSON(*out, result)
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
func closeSpiritAudio(player *spiritAudioPlayer) {
	player.Stop()
	player.mu.Lock()
	done := player.done
	player.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
}
func runSpiritScreen(ctx context.Context, c screenConfig, store *weatherStore, fleet *printerFleet, base, root, device, ready, exitMarker string) error {
	var assets *spiritAssets
	if root != "" {
		var assetError error
		assets, assetError = loadSpiritAssets(root)
		if os.IsNotExist(assetError) {
			c.Style = "ams_eta"
		} else if assetError != nil {
			return fmt.Errorf("character assets: %w", assetError)
		}
	}
	touch, err := openSpiritTouch(device)
	if err != nil {
		return err
	}
	events := make(chan spiritTouchEvent, 8)
	go readSpiritTouches(ctx, touch, events)
	if ready != "" {
		if err = os.WriteFile(ready, []byte("coordinates_verified; hold_two_seconds_exit\n"), 0644); err != nil {
			return err
		}
	}
	var backend spiritAudioBackend
	ui := &spiritUI{Page: "home", Plain: true}
	if assets != nil {
		backend = detectSpiritAudioBackendAt(base)
		ui = newSpiritUI(assets, spiritPreferencePath(base), backend.Executable != "")
	} else {
		ui.Preferences.Orientation = normalizeOrientation(c.Orientation)
	}
	ui.Monitoring = c.PrinterEnabled
	player := newSpiritAudioPlayer(backend)
	defer closeSpiritAudio(player)
	var voiceLatch spiritVoiceLatch
	activeSerial := ""
	lastKey := ""
	lastOrientation := ""
	acceptTapsAfter := time.Time{}
	var displayedPrinter printerView
	renders := 0
	play := func(event string) {
		path, e := ui.voice(event)
		if e != nil {
			ui.Notice = "该角色语音未就绪"
			ui.Generation++
			return
		}
		if e = player.Play(ctx, path, ui.Preferences.Volume); e != nil {
			ui.Notice = "语音未能开始，请检查蓝牙"
			ui.Generation++
		}
	}
	exit := func() error {
		if exitMarker != "" {
			if e := os.WriteFile(exitMarker, []byte("user_exit\n"), 0644); e != nil {
				return e
			}
		}
		return nil
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		now := time.Now()
		if ui.Notice != "" && !ui.NoticeUntil.IsZero() && now.After(ui.NoticeUntil) {
			ui.Notice = ""
			ui.NoticeUntil = time.Time{}
			ui.Generation++
		}
		snapshot := fleet.snapshot()
		printer, selected := snapshot.active(ui.SelectedDevice)
		if ui.SelectedDevice != "" && printer.Serial != ui.SelectedDevice {
			ui.SelectedDevice = ""
			ui.MaterialPage = 0
		}
		pv := printerView{Stale: true}
		renderConfig := c
		if selected >= 0 {
			pv = printer.store.view(now)
			pv.Name = printer.Name
			if selected > 0 {
				renderConfig.PrinterModel = printer.Model
			}
		}
		if printer.Serial != activeSerial {
			if activeSerial != "" {
				player.Stop()
			}
			activeSerial = printer.Serial
			voiceLatch = spiritVoiceLatch{}
		}
		if event := voiceLatch.observe(pv); event != "" && ui.Preferences.Sound {
			play(event)
		}
		store.Lock()
		generation := store.Generation
		store.Unlock()
		ui.AudioStatus = player.Snapshot()
		var overview []printerView
		orientation := ui.orientation()
		key := fmt.Sprintf("%d/%d/%s/%s/%d/%s/%s/%s/%t/%t/%t/%08X/%s/%v/%s", now.Unix()/30, generation, orientation, ui.Page, ui.Generation, ui.Preferences.Role, activeSerial, pv.State, pv.Stale, pv.Connected, pv.Configured, pv.PrintError, pv.Error, pv.HMS, ui.AudioStatus.Status)
		if ui.Page == "devices" {
			key = fmt.Sprintf("%d/%s/devices/%d/%d/%s/%s", now.Unix()/30, orientation, ui.Generation, snapshot.total, snapshot.notice, activeSerial)
			start, end := ui.deviceWindow(len(snapshot.printers))
			for i, entry := range snapshot.printers {
				view := entry.store.snapshotView(now, false)
				overview = append(overview, view)
				if i >= start && i < end {
					key += fmt.Sprintf("/%s/%s/%s/%s/%t/%08X", entry.Serial, entry.Name, view.State, view.Error, view.Stale, view.PrintError)
				}
			}
		} else if ui.Page != "home" && ui.Page != "details" {
			key = fmt.Sprintf("%s/%s/%d/%s/%s", orientation, ui.Page, ui.Generation, ui.Preferences.Role, ui.AudioStatus.Status)
		}
		if key != lastKey {
			var plan []textRun
			renderFont := resolveRenderFont(base)
			renderOrientation := orientation
			if isLandscape(renderOrientation) {
				if _, fontErr := loadCachedFont(renderFont); fontErr != nil {
					fmt.Printf("PRINTPET_LANDSCAPE_FONT_UNAVAILABLE font=%s err=%v fallback=portrait\n", renderFont, fontErr)
					renderOrientation = orientationPortrait
					renderFont = "/var/local/font/mnt/zh-Hans_font/fonts/STYuanMedium.ttf"
					ui.Preferences.Orientation = orientationPortrait
					ui.Notice = "缺少横屏字体 font.ttf，已自动回退竖屏"
					ui.NoticeUntil = now.Add(8 * time.Second)
				}
			}
			if ui.Page == "devices" {
				plan = ui.planDevices(snapshot, overview)
			} else {
				plan = ui.plan(renderConfig, store, now, pv)
			}
			flash := renders%10 == 0 || (lastOrientation != "" && lastOrientation != renderOrientation)
			if err = drawNativeWithOrientation(ctx, "/var/local/kmc/bin/fbink", renderFont, plan, renderOrientation, flash); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
			renders++
			displayedPrinter = pv
			ui.DisplayedFleet = snapshot
			acceptTapsAfter = time.Now().Add(100 * time.Millisecond)
			lastKey = key
			lastOrientation = renderOrientation
			fresh := 0
			primaryFresh := false
			for i, device := range snapshot.printers {
				if !device.store.snapshotView(now, false).Stale {
					fresh++
					primaryFresh = primaryFresh || i == 0
				}
			}
			deviceStart, _ := ui.deviceWindow(len(snapshot.printers))
			status := map[string]any{
				"version": standaloneVersion, "mode": "printpet-native", "orientation": renderOrientation, "at": now.Format(time.RFC3339),
				"renders": renders, "role": ui.Preferences.Role, "page": ui.Page, "motion": ui.Preferences.Motion,
				"sound": ui.Preferences.Sound, "audio": ui.AudioStatus, "printer": pv,
				"fleet": map[string]any{"count": len(snapshot.printers), "available": snapshot.total, "fresh": fresh,
					"primary_fresh": primaryFresh, "selected": selected + 1, "page": deviceStart/printerCardsPerPage + 1,
					"directory_available": len(snapshot.printers) > 0 && snapshot.notice == ""},
			}
			if err = writeJSON(filepath.Join(base, "screen-status.json"), status); err != nil {
				return err
			}
			fmt.Printf("PRINTPET_RENDER version=%s renders=%d orientation=%s role=%s page=%s printers=%d selected=%d device_page=%d\n",
				standaloneVersion, renders, renderOrientation, ui.Preferences.Role, ui.Page, len(snapshot.printers), selected+1, deviceStart/printerCardsPerPage+1)
		}
		select {
		case <-ctx.Done():
			return nil
		case event := <-events:
			if event.Err != nil {
				return event.Err
			}
			if event.Exit {
				return exit()
			}
			if event.Tap != nil {
				if event.At.Before(acceptTapsAfter) {
					continue
				}
				logicalPoint := mapPhysicalTouchToLogical(event.Tap.Point, ui.orientation())
				command, e := ui.tap(logicalPoint, displayedPrinter)
				if e != nil {
					continue
				}
				switch command {
				case "exit":
					return exit()
				case "refresh_devices":
					ui.Notice = "正在刷新设备"
					if !fleet.requestRefresh(time.Now()) {
						ui.Notice = "请稍后再刷新"
					}
					ui.NoticeUntil = time.Now().Add(5 * time.Second)
					ui.Generation++
				case "role_changed", "settings_changed":
					player.Stop()
					if command == "role_changed" && ui.Preferences.Sound {
						action := spiritAction(pv)
						if action != "idle" && !pv.Stale {
							play(action)
						}
					}
				case "audio_test":
					play("printing")
				case "audio_stop":
					player.Stop()
					ui.Notice = "已停止播放"
					ui.Generation++
				}
			}
		case <-ticker.C:
		}
	}
}
