// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const standaloneVersion = "0.7.0-rc1"

type city struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Timezone  string  `json:"timezone"`
}
type module struct {
	ID      string  `json:"id"`
	X       int     `json:"x"`
	Y       int     `json:"y"`
	W       int     `json:"w"`
	H       int     `json:"h"`
	Scale   float64 `json:"scale"`
	Visible bool    `json:"visible"`
}
type screenConfig struct {
	PrinterEnabled bool     `json:"printer_enabled"`
	PrinterModel   string   `json:"printer_model,omitempty"`
	Style          string   `json:"screen_style,omitempty"`
	Orientation    string   `json:"orientation,omitempty"`
	Title          string   `json:"title"`
	Primary        string   `json:"primary_city"`
	Mode           string   `json:"weather_mode"`
	WeatherMinutes int      `json:"weather_minutes"`
	Cities         []city   `json:"cities"`
	Layout         []module `json:"layout"`
}
type weatherData struct {
	Current struct {
		Time        string   `json:"time"`
		Temperature *float64 `json:"temperature_2m"`
		Code        *int     `json:"weather_code"`
		Humidity    *float64 `json:"relative_humidity_2m"`
		Wind        *float64 `json:"wind_speed_10m"`
	} `json:"current"`
}
type weatherRecord struct {
	Data      weatherData `json:"data"`
	Fetched   time.Time   `json:"fetched"`
	Error     string      `json:"error,omitempty"`
	Signature string      `json:"signature"`
}
type weatherStore struct {
	sync.Mutex
	Records    map[string]weatherRecord
	Generation int
}

func signature(c city) string {
	return fmt.Sprintf("%.6f/%.6f/%s", c.Latitude, c.Longitude, c.Timezone)
}
func validateScreen(c screenConfig) error {
	if len(c.Cities) < 1 || len(c.Cities) > 8 || c.WeatherMinutes < 30 || c.WeatherMinutes > 180 {
		return errors.New("invalid cities or weather interval")
	}
	if c.Style != "" && c.Style != "legacy" && c.Style != "ams_eta" {
		return errors.New("invalid screen style")
	}
	if !validOrientation(c.Orientation) {
		return errors.New("invalid screen orientation")
	}
	if c.Mode != "single" && c.Mode != "rotate" && c.Mode != "list" {
		return errors.New("invalid weather mode")
	}
	found := false
	ids := map[string]bool{}
	for _, v := range c.Cities {
		if v.ID == "" || ids[v.ID] || len([]rune(v.Name)) > 80 || math.IsNaN(v.Latitude) || math.IsNaN(v.Longitude) || math.Abs(v.Latitude) > 90 || math.Abs(v.Longitude) > 180 {
			return errors.New("invalid city")
		}
		ids[v.ID] = true
		if _, e := time.LoadLocation(v.Timezone); e != nil {
			return e
		}
		found = found || v.ID == c.Primary
	}
	if !found {
		return errors.New("missing primary city")
	}
	for _, m := range c.Layout {
		if m.X < 0 || m.Y < 0 || m.W < 160 || m.H < 80 || m.X+m.W > 600 || m.Y+m.H > 732 || m.Scale < 0.65 || m.Scale > 1.5 {
			return errors.New("invalid layout")
		}
	}
	return nil
}
func fetchWeather(ctx context.Context, client *http.Client, c city) (weatherData, error) {
	q := url.Values{"latitude": {strconv.FormatFloat(c.Latitude, 'f', 6, 64)}, "longitude": {strconv.FormatFloat(c.Longitude, 'f', 6, 64)}, "timezone": {c.Timezone}, "current": {"temperature_2m,weather_code,relative_humidity_2m,wind_speed_10m"}}
	req, e := http.NewRequestWithContext(ctx, "GET", "https://api.open-meteo.com/v1/forecast?"+q.Encode(), nil)
	if e != nil {
		return weatherData{}, e
	}
	resp, e := client.Do(req)
	if e != nil {
		// Kindle's existing curl is a verified TLS client; keep normal CA validation.
		if runtime.GOOS == "linux" {
			cmd := exec.CommandContext(ctx, "/usr/bin/curl", "-f", "-sS", "--connect-timeout", "5", "--max-time", "18", req.URL.String())
			payload, curlErr := cmd.Output()
			if curlErr == nil && len(payload) <= 262144 {
				var data weatherData
				if err := json.Unmarshal(payload, &data); err == nil && data.Current.Temperature != nil && data.Current.Code != nil && data.Current.Time != "" {
					fmt.Printf("DIRECT_WEATHER_TRANSPORT=curl verified_tls=1 go_error=%v\n", e)
					return data, nil
				}
			}
		}
		return weatherData{}, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return weatherData{}, fmt.Errorf("weather HTTP %d", resp.StatusCode)
	}
	var data weatherData
	e = json.NewDecoder(io.LimitReader(resp.Body, 262144)).Decode(&data)
	if e == nil && (data.Current.Temperature == nil || data.Current.Code == nil || data.Current.Time == "") {
		e = errors.New("incomplete weather")
	}
	return data, e
}
func staleWeather(r weatherRecord, now time.Time, minutes int) bool {
	return r.Fetched.IsZero() || r.Error != "" || now.Sub(r.Fetched) > time.Duration(minutes)*time.Minute+2*time.Minute
}
func (s *weatherStore) view(c city) weatherRecord {
	s.Lock()
	defer s.Unlock()
	r := s.Records[c.ID]
	if r.Signature != signature(c) {
		return weatherRecord{}
	}
	return r
}
func (s *weatherStore) worker(ctx context.Context, c screenConfig, cache string) {
	client := &http.Client{Timeout: 15 * time.Second}
	next := map[string]time.Time{}
	for {
		for _, v := range c.Cities {
			if ctx.Err() != nil {
				return
			}
			r := s.view(v)
			due := next[v.ID]
			if due.IsZero() && !r.Fetched.IsZero() {
				due = r.Fetched.Add(time.Duration(c.WeatherMinutes) * time.Minute)
			}
			if time.Now().Before(due) {
				continue
			}
			data, e := fetchWeather(ctx, client, v)
			now := time.Now()
			next[v.ID] = now.Add(30 * time.Second)
			if e == nil {
				r = weatherRecord{Data: data, Fetched: now, Signature: signature(v)}
				next[v.ID] = now.Add(time.Duration(c.WeatherMinutes) * time.Minute)
				fmt.Printf("DIRECT_WEATHER_OK city=%s fetched=%s\n", v.ID, now.Format(time.RFC3339))
			} else {
				r.Error = e.Error()
				r.Signature = signature(v)
				fmt.Printf("DIRECT_WEATHER_ERROR city=%s error=%v\n", v.ID, e)
			}
			s.Lock()
			s.Records[v.ID] = r
			s.Generation++
			saved := make(map[string]weatherRecord, len(s.Records))
			for k, v := range s.Records {
				saved[k] = v
			}
			s.Unlock()
			if e == nil {
				if er := writeJSON(cache, saved); er != nil {
					fmt.Println("CACHE_WRITE_ERROR", er)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

type textRun struct {
	X, Y, W, H, Size int
	Text             string
	Kind             string `json:"kind,omitempty"`
}

func weatherLabel(code int) string {
	switch {
	case code == 0:
		return "晴"
	case code <= 2:
		return "多云"
	case code == 3:
		return "阴"
	case code <= 48:
		return "雾"
	case code <= 57:
		return "毛毛雨"
	case code <= 67:
		return "雨"
	case code <= 77:
		return "雪"
	case code <= 82:
		return "阵雨"
	case code <= 86:
		return "阵雪"
	default:
		return "雷雨"
	}
}
func planScreen(c screenConfig, s *weatherStore, now time.Time, printers ...printerView) []textRun {
	if c.Style == "ams_eta" {
		p := printerView{Name: "拓竹 X2D", Stale: true, Label: "等待数据"}
		if len(printers) > 0 {
			p = printers[0]
		}
		return planAMS(c, s, now, p)
	}
	primary := c.Cities[0]
	for _, v := range c.Cities {
		if v.ID == c.Primary {
			primary = v
		}
	}
	if c.Mode == "rotate" {
		primary = c.Cities[(now.Unix()/60)%int64(len(c.Cities))]
	}
	var out []textRun
	for _, m := range c.Layout {
		if !m.Visible {
			continue
		}
		add := func(y, size int, text string) {
			top := m.Y + int(float64(y)*float64(m.H)/238)
			h := int(float64(size) * m.Scale * 1.5)
			if top+h > m.Y+m.H {
				h = m.Y + m.H - top
			}
			if h > 0 {
				out = append(out, textRun{m.X, top, m.W, h, int(float64(size) * m.Scale), text, ""})
			}
		}
		loc, _ := time.LoadLocation(primary.Timezone)
		clock := now.In(loc)
		switch m.ID {
		case "date":
			add(0, 22, c.Title+" · 独立 Wi-Fi")
			add(58, 66, clock.Format("15:04"))
			add(160, 24, clock.Format("2006年01月02日")+" "+[]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[clock.Weekday()])
		case "weather":
			selected := []city{primary}
			if c.Mode == "list" {
				selected = c.Cities
				if len(selected) > 3 {
					selected = selected[:3]
				}
			}
			for i, v := range selected {
				r := s.view(v)
				y := i * 72
				add(y, 22, v.Name)
				if r.Data.Current.Temperature == nil || r.Data.Current.Code == nil {
					add(y+30, 22, "等待联网获取天气")
					continue
				}
				label := fmt.Sprintf("%.1f°C  %s", *r.Data.Current.Temperature, weatherLabel(*r.Data.Current.Code))
				if staleWeather(r, now, c.WeatherMinutes) {
					label += "（缓存 / 待更新）"
				}
				add(y+30, 28, label)
			}
			if c.Mode != "list" {
				r := s.view(primary)
				if !r.Fetched.IsZero() {
					add(110, 19, "获取 "+r.Fetched.In(loc).Format("01-02 15:04")+" · 每30分钟更新")
					add(148, 18, "模型 "+r.Data.Current.Time)
				}
				if r.Error != "" {
					add(190, 18, "网络暂不可达，自动重试")
				}
			}
		case "world":
			for i, v := range c.Cities {
				if i >= 4 {
					break
				}
				tz, _ := time.LoadLocation(v.Timezone)
				add(i*52, 23, v.Name+"  "+now.In(tz).Format("01/02 15:04"))
			}
		case "printer":
			p := printerView{Name: "拓竹 X2D", Stale: true, Label: "等待连接"}
			if len(printers) > 0 {
				p = printers[0]
			}
			add(0, 23, p.Name+" · 独立云连接")
			label := p.Label
			if p.Stale {
				label += "（离线 / 等待新数据）"
			}
			add(33, 24, label)
			progress := "等待打印任务"
			if p.State == "FINISH" {
				progress = "任务已完成"
			}
			if p.Progress != nil {
				progress = fmt.Sprintf("进度 %.0f%%", *p.Progress)
				if p.Remaining != nil {
					progress += fmt.Sprintf(" · 剩余 %.0f 分钟", *p.Remaining)
				}
			}
			add(70, 21, progress)
			temp := func(v *float64) string {
				if v == nil {
					return "--"
				}
				return fmt.Sprintf("%.0f°", *v)
			}
			add(106, 20, "喷嘴 "+temp(p.Nozzle)+"  热床 "+temp(p.Bed)+"  腔温 "+temp(p.Chamber))
			detail := p.Job
			if p.Error != "" {
				detail = p.Error
			}
			if len(p.HMS) > 0 {
				detail = "告警 " + strings.Join(p.HMS, " ")
			}
			add(142, 18, detail)
			if p.Layer != nil && p.TotalLayers != nil {
				add(175, 18, fmt.Sprintf("层数 %.0f / %.0f", *p.Layer, *p.TotalLayers))
			}
			if !p.Received.IsZero() {
				add(210, 15, "数据 "+p.Received.In(loc).Format("15:04:05")+" · 仅监控")
			}
		}
	}
	out = append(out, textRun{28, 746, 544, 28, 18, "轻触退出回 Kindle · 无定时上限", ""}, textRun{28, 780, 544, 20, 12, "open-meteo.com · CC BY 4.0", ""})
	return out
}
func drawNative(ctx context.Context, fbink, font string, plan []textRun, flash bool) error {
	return drawNativeWithOrientation(ctx, fbink, font, plan, orientationPortrait, flash)
}
func drawNativeWithOrientation(ctx context.Context, fbink, font string, plan []textRun, orientation string, flash bool) error {
	run := func(args ...string) error {
		c, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(c, fbink, args...)
		output, e := cmd.CombinedOutput()
		if e != nil {
			return fmt.Errorf("fbink %v: %w %s", args, e, output)
		}
		return nil
	}
	return drawNativeWithRunnerAndOrientation(plan, orientation, flash, run, font)
}
func drawNativeWithRunner(plan []textRun, flash bool, run func(...string) error, font string) error {
	return drawNativeWithRunnerAndOrientation(plan, orientationPortrait, flash, run, font)
}
func drawNativeWithRunnerAndOrientation(plan []textRun, orientation string, flash bool, run func(...string) error, font string) error {
	orientation = normalizeOrientation(orientation)
	useFullFrame := isLandscape(orientation)
	if !useFullFrame && font != "" {
		if _, err := loadCachedFont(font); err == nil {
			useFullFrame = true
		}
	}
	if useFullFrame {
		logical, err := renderFrame(plan, orientation, font)
		if err != nil {
			return err
		}
		physical := rotateCanvasToPhysical(logical, orientation)
		file, e := os.CreateTemp("", "kt3-layout-*.png")
		if e != nil {
			return e
		}
		path := file.Name()
		defer os.Remove(path)
		e = png.Encode(file, physical)
		closeErr := file.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
		if e = run("-q", "-b", "-g", "file="+path); e != nil {
			return e
		}
		args := []string{"-q", "--refresh"}
		if flash {
			args = append(args, "-f")
		}
		return run(args...)
	}

	canvas := image.NewGray(image.Rect(0, 0, 600, 800))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.Gray{255}), image.Point{}, draw.Src)
	for _, t := range plan {
		if t.Kind == "image" {
			if e := paintSpiritImage(canvas, t); e != nil {
				return e
			}
			continue
		}
		if t.Kind == "black" || t.Kind == "white" {
			c := color.Gray{0}
			if t.Kind == "white" {
				c.Y = 255
			}
			draw.Draw(canvas, image.Rect(t.X, t.Y, t.X+t.W, t.Y+t.H), image.NewUniform(c), image.Point{}, draw.Src)
		}
	}
	file, e := os.CreateTemp("", "kt3-layout-*.png")
	if e != nil {
		return e
	}
	path := file.Name()
	defer os.Remove(path)
	e = png.Encode(file, canvas)
	closeErr := file.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	if e = run("-q", "-b", "-g", "file="+path); e != nil {
		return e
	}

	for _, t := range plan {
		if t.Kind == "black" || t.Kind == "white" || t.Kind == "image" {
			continue
		}
		if strings.TrimSpace(t.Text) == "" {
			continue
		}
		params := fmt.Sprintf("regular=%s,px=%d,left=%d,top=%d,right=%d,bottom=%d", font, t.Size, t.X, t.Y, 600-t.X-t.W, 800-t.Y-t.H)
		args := []string{"-q", "-b", "-O", "-C", "BLACK", "-t", params}
		if t.Kind == "white-text" {
			args[4] = "WHITE"
		}
		args = append(args, "--", t.Text)
		if e := run(args...); e != nil {
			return e
		}
	}
	args := []string{"-q", "--refresh"}
	if flash {
		args = append(args, "-f")
	}
	return run(args...)
}
func screen(args []string) error {
	f := flag.NewFlagSet("screen", flag.ContinueOnError)
	config := f.String("config", "", "layout JSON")
	base := f.String("base", "", "cache/log folder")
	spirits := f.String("spirits", "", "optional character pack; a missing pack uses the basic AMS screen")
	touchDevice := f.String("touch-device", "", "verified absolute touchscreen")
	touchReady := f.String("touch-ready", "", "touch reader readiness marker")
	uiExit := f.String("ui-exit", "", "explicit user exit marker")
	printerMode := f.Bool("printer-mode", false, "report the configured printer mode for the launcher")
	dry := f.Bool("dry-run", false, "output planned text without framebuffer writes")
	if e := f.Parse(args); e != nil {
		return e
	}
	b, e := os.ReadFile(*config)
	if e != nil {
		return e
	}
	var c screenConfig
	if e = json.Unmarshal(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), &c); e != nil {
		return e
	}
	if e = validateScreen(c); e != nil {
		return e
	}
	if *printerMode {
		if c.PrinterEnabled {
			fmt.Println("fleet")
		} else {
			fmt.Println("weather")
		}
		return nil
	}
	if *base == "" {
		return errors.New("base required")
	}
	if e = os.MkdirAll(*base, 0755); e != nil {
		return e
	}
	store := &weatherStore{Records: map[string]weatherRecord{}}
	cache := filepath.Join(*base, "weather-cache.json")
	if b, e := os.ReadFile(cache); e == nil {
		_ = json.Unmarshal(b, &store.Records)
		if store.Records == nil {
			store.Records = map[string]weatherRecord{}
		}
	}
	if *dry {
		if *spirits != "" {
			a, err := loadSpiritAssets(*spirits)
			if os.IsNotExist(err) {
				c.Style = "ams_eta"
				return json.NewEncoder(os.Stdout).Encode(planScreen(c, store, time.Now()))
			}
			if err != nil {
				return err
			}
			ui := newSpiritUI(a, spiritPreferencePath(*base), false)
			ui.Monitoring = c.PrinterEnabled
			return json.NewEncoder(os.Stdout).Encode(ui.plan(c, store, time.Now(), printerView{Stale: true}))
		}
		if c.PrinterEnabled && *touchDevice != "" {
			ui := &spiritUI{Page: "home", Plain: true, Monitoring: true}
			return json.NewEncoder(os.Stdout).Encode(ui.plan(c, store, time.Now(), printerView{Stale: true}))
		}
		return json.NewEncoder(os.Stdout).Encode(planScreen(c, store, time.Now()))
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go store.worker(ctx, c, cache)
	const credentialPath = "/var/local/kt3-standalone/bambu.json"
	if *spirits != "" || (c.PrinterEnabled && *touchDevice != "") {
		fleet := newPrinterFleet()
		if c.PrinterEnabled {
			go fleet.worker(ctx, credentialPath)
		}
		return runSpiritScreen(ctx, c, store, fleet, *base, *spirits, *touchDevice, *touchReady, *uiExit)
	}
	printer := &printerStore{name: "拓竹打印机"}
	if c.PrinterEnabled {
		go printer.worker(ctx, credentialPath)
	}
	lastKey := ""
	renders := 0
	for {
		now := time.Now()
		store.Lock()
		generation := store.Generation
		store.Unlock()
		pv := printer.view(now)
		key := fmt.Sprintf("%d/%d/%d/%s/%t/%s/%v", now.Unix()/60, generation, now.Unix()/30, pv.State, pv.Stale, pv.Error, pv.HMS)
		if key != lastKey {
			if e = drawNative(ctx, "/var/local/kmc/bin/fbink", "/var/local/font/mnt/zh-Hans_font/fonts/STYuanMedium.ttf", planScreen(c, store, now, pv), renders%10 == 0); e != nil {
				if ctx.Err() != nil {
					return nil
				}
				return e
			}
			renders++
			lastKey = key
			status := map[string]any{"version": standaloneVersion, "mode": "independent", "at": now.Format(time.RFC3339), "renders": renders, "weather": map[string]weatherRecord{}}
			status["printer"] = pv
			snapshot := status["weather"].(map[string]weatherRecord)
			for _, v := range c.Cities {
				snapshot[v.ID] = store.view(v)
			}
			if e = writeJSON(filepath.Join(*base, "screen-status.json"), status); e != nil {
				return e
			}
			fmt.Printf("STANDALONE_RENDER version=%s renders=%d at=%s\n", standaloneVersion, renders, now.Format(time.RFC3339))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}
