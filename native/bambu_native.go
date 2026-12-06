// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
// MQTT status flow adapted from ai-passport-bambu-monitor (MIT).
// Copyright (c) 2026 FoloToy; Copyright (c) 2026 EricWU.
// Original MIT notice: third_party/licenses/AI-Passport-MIT.txt.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type printerCredentials struct {
	Username string `json:"username"`
	Token    string `json:"token"`
	Serial   string `json:"serial"`
	Region   string `json:"region"`
	Name     string `json:"name"`
}

func readPrinterCredentials(path string) (printerCredentials, error) {
	var c printerCredentials
	b, e := os.ReadFile(path)
	if e != nil {
		return c, errors.New("printer credentials unavailable")
	}
	if json.Unmarshal(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), &c) != nil || c.Username == "" || c.Token == "" || c.Serial == "" || (c.Region != "china" && c.Region != "global") {
		return c, errors.New("printer credentials invalid")
	}
	return c, nil
}

type printerView struct {
	PrintError        uint32    `json:"print_error,omitempty"`
	StateReceived     time.Time `json:"state_received,omitempty"`
	RemainingReceived time.Time `json:"remaining_received,omitempty"`
	Name              string    `json:"name"`
	Configured        bool      `json:"configured"`
	Connected         bool      `json:"connected"`
	Stale             bool      `json:"stale"`
	Error             string    `json:"error,omitempty"`
	State             string    `json:"state"`
	Label             string    `json:"label"`
	Received          time.Time `json:"received"`
	Progress          *float64  `json:"progress"`
	Remaining         *float64  `json:"remaining"`
	Layer             *float64  `json:"layer"`
	TotalLayers       *float64  `json:"total_layers"`
	Nozzle            *float64  `json:"nozzle"`
	Bed               *float64  `json:"bed"`
	Chamber           *float64  `json:"chamber"`
	Job               string    `json:"job"`
	HMS               []string  `json:"hms"`
	AMS               []amsUnit `json:"ams"`
	External          []amsSlot `json:"external_spools,omitempty"`
	NozzleTarget      *float64  `json:"nozzle_target"`
	BedTarget         *float64  `json:"bed_target"`
}
type printerStore struct {
	sync.Mutex
	raw                   map[string]any
	received              time.Time
	connected, configured bool
	name, err             string
	fieldTimes            map[string]time.Time
}

func numberAt(m map[string]any, paths ...string) *float64 {
	for _, p := range paths {
		var v any = m
		for _, k := range strings.Split(p, ".") {
			d, ok := v.(map[string]any)
			if !ok {
				v = nil
				break
			}
			v = d[k]
		}
		if n, ok := v.(float64); ok && n > -1e6 && n < 1e6 {
			return &n
		}
		if str, ok := v.(string); ok {
			if n, e := strconv.ParseFloat(str, 64); e == nil && n > -1e6 && n < 1e6 {
				return &n
			}
		}
	}
	return nil
}
func cleanPrinter(v any) string {
	s, _ := v.(string)
	s = strings.Map(func(r rune) rune {
		if r < 32 {
			return -1
		}
		return r
	}, s)
	r := []rune(s)
	if len(r) > 80 {
		s = string(r[:80])
	}
	return s
}
func mergePrinter(old, patch any, key string) any {
	if p, ok := patch.(map[string]any); ok {
		o, _ := old.(map[string]any)
		if o == nil || ((key == "vt_tray" || key == "vir_slot") && externalSpoolChanged(o, p)) {
			o = map[string]any{}
		}
		for k, v := range p {
			o[k] = mergePrinter(o[k], v, k)
		}
		return o
	}
	if p, ok := patch.([]any); ok && (key == "ams" || key == "tray" || key == "vir_slot") && len(p) > 0 {
		o, _ := old.([]any)
		for _, v := range p {
			m, ok := v.(map[string]any)
			if !ok {
				return p
			}
			id, ok := m["id"]
			if !ok {
				return p
			}
			found := false
			for i, a := range o {
				am, ok := a.(map[string]any)
				if ok && fmt.Sprint(am["id"]) == fmt.Sprint(id) {
					o[i] = mergePrinter(am, m, key)
					found = true
					break
				}
			}
			if !found {
				o = append(o, m)
			}
		}
		return o
	}
	return patch
}
func (s *printerStore) ingest(payload []byte) bool {
	var d map[string]any
	if json.Unmarshal(payload, &d) != nil {
		return false
	}
	p, ok := d["print"].(map[string]any)
	if !ok {
		return false
	}
	normalizeVirtualSpoolReport(p)
	s.Lock()
	if s.fieldTimes == nil {
		s.fieldTimes = map[string]time.Time{}
	}
	if cleanPrinter(p["gcode_state"]) == "RUNNING" && cleanPrinter(s.raw["gcode_state"]) != "RUNNING" {
		if _, present := p["print_error"]; !present {
			delete(s.fieldTimes, "print_error")
		}
	}
	markPrinterTimes(s.fieldTimes, p, "", time.Now())
	s.raw = mergePrinter(s.raw, p, "").(map[string]any)
	s.received = time.Now()
	s.Unlock()
	return true
}

var printerStateLabels = map[string]string{
	"RUNNING": "打印中", "PAUSE": "已暂停", "FINISH": "已完成", "FAILED": "打印失败",
	"IDLE": "空闲", "PREPARE": "准备中", "SLICING": "切片中", "INIT": "初始化",
}

func (s *printerStore) view(now time.Time) printerView {
	return s.snapshotView(now, true)
}

func (s *printerStore) snapshotView(now time.Time, details bool) printerView {
	s.Lock()
	defer s.Unlock()
	raw := s.raw
	state := cleanPrinter(raw["gcode_state"])
	label := printerStateLabels[state]
	if label == "" {
		label = "等待打印机数据"
	}
	stateTime := s.received
	if s.fieldTimes != nil {
		stateTime = s.fieldTimes["gcode_state"]
	}
	values := func(paths ...string) *float64 { return timedPrinterNumber(raw, s.fieldTimes, now, paths...) }
	p := printerView{Name: s.name, Configured: s.configured, Connected: s.connected, Stale: !s.connected || stateTime.IsZero() || now.Before(stateTime) || now.Sub(stateTime) > 90*time.Second, Error: s.err, State: state, Label: label, Received: s.received, StateReceived: stateTime, PrintError: printerPrintError(raw["print_error"])}
	if !printerFieldFresh(s.fieldTimes, "print_error", now) {
		p.PrintError = 0
	}
	p.RemainingReceived = s.received
	if s.fieldTimes != nil {
		p.RemainingReceived = s.fieldTimes["mc_remaining_time"]
	}
	if state == "RUNNING" || state == "PAUSE" || state == "PREPARE" || state == "SLICING" || state == "INIT" {
		p.Progress = values("mc_percent")
		p.Remaining = values("mc_remaining_time")
		p.Layer = values("layer_num")
		p.TotalLayers = values("total_layer_num")
	}
	if !details {
		return p
	}
	p.Nozzle = values("nozzle_temper", "nozzle_temperature")
	p.Bed = values("bed_temper", "bed_temperature")
	p.Chamber = values("device.ctc.info.temp", "ctc_info.temp", "chamber_temper", "chamber_temperature")
	p.AMS = readAMS(raw)
	applyAMSFreshness(p.AMS, s.fieldTimes, now)
	p.External = readExternalSpools(raw, s.fieldTimes, now)
	p.NozzleTarget = values("nozzle_target_temper", "nozzle_target_temperature")
	p.BedTarget = values("bed_target_temper", "bed_target_temperature")
	p.HMS = []string{}
	if state != "IDLE" {
		p.Job = cleanPrinter(raw["subtask_name"])
		if p.Job == "" {
			p.Job = cleanPrinter(raw["gcode_file"])
		}
	}
	if h, ok := raw["hms"].([]any); ok && printerFieldFresh(s.fieldTimes, "hms", now) {
		for _, v := range h {
			m, ok := v.(map[string]any)
			if !ok {
				continue
			}
			for _, key := range []string{"code", "ecode", "hms_code"} {
				if code, ok := m[key]; ok && fmt.Sprint(code) != "0" && fmt.Sprint(code) != "00000000" {
					p.HMS = append(p.HMS, fmt.Sprint(code))
					break
				}
			}
			if len(p.HMS) == 4 {
				break
			}
		}
	}
	return p
}
func (s *printerStore) setConnection(on bool, err string) {
	s.Lock()
	s.connected = on
	s.err = err
	s.Unlock()
}
func mqttString(s string) []byte {
	b := []byte(s)
	return append([]byte{byte(len(b) >> 8), byte(len(b))}, b...)
}
func mqttPacket(header byte, body []byte) []byte {
	b := []byte{header}
	n := len(body)
	for {
		digit := byte(n % 128)
		n /= 128
		if n > 0 {
			digit |= 128
		}
		b = append(b, digit)
		if n == 0 {
			break
		}
	}
	return append(b, body...)
}
func readMQTT(r *bufio.Reader) (byte, []byte, error) {
	h, e := r.ReadByte()
	if e != nil {
		return 0, nil, e
	}
	length, mult := 0, 1
	for i := 0; i < 4; i++ {
		b, e := r.ReadByte()
		if e != nil {
			return 0, nil, e
		}
		length += int(b&127) * mult
		if length > 262144 {
			return 0, nil, errors.New("MQTT packet too large")
		}
		if b&128 == 0 {
			p := make([]byte, length)
			_, e = io.ReadFull(r, p)
			return h, p, e
		}
		mult *= 128
	}
	return 0, nil, errors.New("invalid MQTT length")
}

var errPrinterAuth = errors.New("printer authentication rejected")
var errPrinterSubscription = errors.New("printer subscription rejected")

func (s *printerStore) session(ctx context.Context, c printerCredentials, once bool) error {
	printer := fleetPrinter{cloudPrinter: cloudPrinter{Serial: c.Serial}, store: s}
	return dialPrinterSession(ctx, c, []fleetPrinter{printer}, once)
}

func dialPrinterSession(ctx context.Context, c printerCredentials, printers []fleetPrinter, once bool) error {
	host := "cn.mqtt.bambulab.com"
	if c.Region == "global" {
		host = "us.mqtt.bambulab.com"
	}
	dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: 12 * time.Second}, Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
	conn, e := dialer.DialContext(ctx, "tcp", host+":8883")
	if e != nil {
		return e
	}
	return runPrinterSession(ctx, conn, c, printers, once)
}

func runPrinterSession(ctx context.Context, conn net.Conn, c printerCredentials, printers []fleetPrinter, once bool) error {
	defer conn.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	var lock sync.Mutex
	send := func(h byte, p []byte) error {
		lock.Lock()
		defer lock.Unlock()
		if e := conn.SetWriteDeadline(time.Now().Add(10 * time.Second)); e != nil {
			return e
		}
		packet := mqttPacket(h, p)
		n, e := conn.Write(packet)
		if e == nil && n != len(packet) {
			e = io.ErrShortWrite
		}
		return e
	}
	var random [6]byte
	if _, e := rand.Read(random[:]); e != nil {
		return e
	}
	connect := append(mqttString("MQTT"), 4, 0xc2, 0, 60)
	connect = append(connect, mqttString("bbl_kt3_"+hex.EncodeToString(random[:]))...)
	connect = append(connect, mqttString(c.Username)...)
	connect = append(connect, mqttString(c.Token)...)
	if e := send(0x10, connect); e != nil {
		return e
	}
	r := bufio.NewReader(conn)
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	h, p, e := readMQTT(r)
	if e != nil {
		return e
	}
	if h != 0x20 || len(p) != 2 {
		return errors.New("invalid MQTT CONNACK")
	}
	if p[1] == 4 || p[1] == 5 {
		return errPrinterAuth
	}
	if p[1] != 0 {
		return errors.New("MQTT connection rejected")
	}
	routes := make(map[string]*printerStore, len(printers))
	for _, printer := range printers {
		if !validPrinterSerial(printer.Serial) {
			return errors.New("invalid printer identifier")
		}
		routes["device/"+printer.Serial+"/report"] = printer.store
	}
	route := func(header byte, packet []byte) (*printerStore, error) {
		if len(packet) < 2 {
			return nil, errors.New("invalid MQTT publish")
		}
		offset := 2 + int(binary.BigEndian.Uint16(packet))
		if offset > len(packet) || offset == 2 {
			return nil, errors.New("invalid MQTT topic")
		}
		topic := string(packet[2:offset])
		switch (header >> 1) & 3 {
		case 1:
			if offset+2 > len(packet) {
				return nil, errors.New("invalid MQTT packet id")
			}
			if err := send(0x40, packet[offset:offset+2]); err != nil {
				return nil, err
			}
			offset += 2
		case 0:
		default:
			return nil, errors.New("unsupported MQTT QoS")
		}
		if store := routes[topic]; store != nil && store.ingest(packet[offset:]) {
			return store, nil
		}
		return nil, nil
	}

	// The cloud broker accepts individual subscriptions on the same session.
	// Retained reports can arrive before their acknowledgement.
	started := time.Now()
	_ = conn.SetReadDeadline(started.Add(18 * time.Second))
	accepted := make([]fleetPrinter, 0, len(printers))
	for i, printer := range printers {
		report := "device/" + printer.Serial + "/report"
		id := uint16(i + 1)
		sub := append(binary.BigEndian.AppendUint16(nil, id), mqttString(report)...)
		if err := send(0x82, append(sub, 0)); err != nil {
			return err
		}
		for {
			header, packet, err := readMQTT(r)
			if err != nil {
				return err
			}
			if header>>4 == 3 {
				if _, err = route(header, packet); err != nil {
					return err
				}
				continue
			}
			if header != 0x90 || len(packet) != 3 || binary.BigEndian.Uint16(packet) != id {
				return errors.New("invalid MQTT SUBACK")
			}
			if packet[2] == 0x80 {
				printer.store.setConnection(false, "云端拒绝订阅此设备")
				delete(routes, report)
			} else if packet[2] == 0 {
				printer.store.setConnection(true, "")
				accepted = append(accepted, printer)
			} else {
				return errors.New("invalid MQTT subscription result")
			}
			break
		}
	}
	if len(accepted) == 0 {
		return errPrinterSubscription
	}
	fmt.Printf("BAMBU_MQTT_SUBSCRIBED tls_verified=1 printers=%d\n", len(accepted))
	// The only application-level publication is this fixed status request.
	query := func(printer fleetPrinter) error {
		return send(0x30, append(mqttString("device/"+printer.Serial+"/request"), []byte(`{"pushing":{"command":"pushall"}}`)...))
	}
	if e = query(accepted[0]); e != nil {
		return e
	}
	reportReady := func(store *printerStore) bool {
		p := store.view(time.Now())
		return !p.Received.Before(started) && (p.State != "" || p.Nozzle != nil || p.Bed != nil)
	}
	if once && reportReady(accepted[0].store) {
		return nil
	}
	go func() {
		refresh := time.NewTicker(30 * time.Second / time.Duration(len(accepted)))
		defer refresh.Stop()
		ping := time.NewTicker(30 * time.Second)
		defer ping.Stop()
		next := 1 % len(accepted)
		for {
			select {
			case <-ctx.Done():
				return
			case <-refresh.C:
				if query(accepted[next]) != nil {
					cancel()
					return
				}
				next = (next + 1) % len(accepted)
			case <-ping.C:
				if send(0xc0, nil) != nil {
					cancel()
					return
				}
			}
		}
	}()
	for {
		_ = conn.SetReadDeadline(time.Now().Add(100 * time.Second))
		h, p, e = readMQTT(r)
		if e != nil {
			return e
		}
		switch h >> 4 {
		case 3:
			store, err := route(h, p)
			if err != nil {
				return err
			}
			if once && store != nil && reportReady(store) {
				return nil
			}
		case 14:
			return errors.New("MQTT disconnected")
		}
	}
}
func (s *printerStore) worker(ctx context.Context, path string) {
	for {
		c, e := readPrinterCredentials(path)
		if e == nil {
			s.Lock()
			s.configured = true
			s.name = c.Name
			s.Unlock()
			e = s.session(ctx, c, false)
		}
		if ctx.Err() != nil {
			return
		}
		label := printerConnectionError(e)
		s.setConnection(false, label)
		fmt.Println("BAMBU_CONNECTION_ERROR", label)
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}

func printerConnectionError(err error) string {
	switch {
	case errors.Is(err, errPrinterAuth):
		return "拓竹登录失效，请更新凭据"
	case errors.Is(err, errPrinterSubscription):
		return "云端拒绝订阅，请检查账号中的设备"
	default:
		return "云连接暂不可用，自动重试"
	}
}
func printerCheck(args []string) error {
	f := flag.NewFlagSet("bambu-check", flag.ContinueOnError)
	path := f.String("credential", "", "private credentials file")
	out := f.String("out", "", "redacted result")
	if e := f.Parse(args); e != nil {
		return e
	}
	c, e := readPrinterCredentials(*path)
	if e != nil {
		return e
	}
	s := &printerStore{configured: true, name: c.Name}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	e = s.session(ctx, c, true)
	if e != nil {
		return errors.New("printer check failed: connection or authentication")
	}
	v := s.view(time.Now())
	if e = writeJSON(*out, v); e != nil {
		return e
	}
	fmt.Printf("BAMBU_CHECK_OK connected=%v state=%s\n", v.Connected, v.State)
	return nil
}
