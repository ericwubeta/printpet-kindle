// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"encoding/binary"
	"errors"
	"time"
)

const (
	touchArmDelay       = time.Second
	touchMaxTapDuration = 800 * time.Millisecond
	touchMaxMovement    = 24 // Screen pixels, measured from the first complete position.
	touchScreenWidth    = 600
	touchScreenHeight   = 800
)

// These are device ABS ranges, not presumed screen-pixel coordinates. X and Y
// must describe the same coordinate source (MT positions or legacy ABS axes).
type touchCalibration struct {
	MinX, MaxX, MinY, MaxY int32
}

type touchPoint struct{ X, Y int }

type touchTap struct {
	Point    touchPoint
	Duration time.Duration
}

func (c touchCalibration) valid() bool {
	return c.MaxX > c.MinX && c.MaxY > c.MinY
}

func (c touchCalibration) normalize(x, y int32) (touchPoint, bool) {
	if !c.valid() || x < c.MinX || x > c.MaxX || y < c.MinY || y > c.MaxY {
		return touchPoint{}, false
	}
	scale := func(value, lo, hi int32, extent int) int {
		span := int64(hi) - int64(lo)
		return int(((int64(value)-int64(lo))*int64(extent-1) + span/2) / span)
	}
	return touchPoint{scale(x, c.MinX, c.MaxX, touchScreenWidth), scale(y, c.MinY, c.MaxY, touchScreenHeight)}, true
}

// Linux struct input_absinfo is six little-endian signed 32-bit words on KT3.
// The decoder is intentionally platform-independent; ioctl and range discovery
// belong to the device reader, so Windows host tests never import Linux syscalls.
type touchABSInfo struct {
	Value, Minimum, Maximum, Fuzz, Flat, Resolution int32
}

func decodeTouchABSInfo(data []byte) (touchABSInfo, error) {
	if len(data) < 24 {
		return touchABSInfo{}, errors.New("short input_absinfo")
	}
	word := func(offset int) int32 { return int32(binary.LittleEndian.Uint32(data[offset : offset+4])) }
	return touchABSInfo{word(0), word(4), word(8), word(12), word(16), word(20)}, nil
}

type touchAxes struct {
	x, y         int32
	haveX, haveY bool
}

func (a *touchAxes) update(xAxis bool, value int32) {
	if xAxis {
		a.x, a.haveX = value, true
	} else {
		a.y, a.haveY = value, true
	}
}

type touchContact struct {
	active, ended, cancelled bool
	started                  time.Duration
	slot                     int32
	single, mt               touchAxes
	mtSeen                   bool
	haveSample               bool
	first, last              touchPoint
}

// Feed must be called serially, with monotonic elapsed times. One successful tap
// is emitted only on SYN_REPORT after release. The first second and every touch
// begun during it are suppressed in full, including a launch finger held longer.
// A new contact must provide both axes during that contact or before its press
// in the same report frame; previous contacts' coordinates are never reused.
type touchTracker struct {
	cal             touchCalibration
	armAt           time.Duration
	lastTime        time.Duration
	haveTime        bool
	buttonDown      bool
	slot            int32
	tracking        map[int32]int32
	frameSingle     touchAxes
	frameMT         map[int32]touchAxes
	frameContacts   int
	contact         touchContact
	dropping        bool
	dropSawRelease  bool
	blockedUntilUp  bool
	releaseObserved bool
}

func newTouchTracker(cal touchCalibration, startedAt time.Duration) *touchTracker {
	return &touchTracker{
		cal: cal, armAt: startedAt + touchArmDelay,
		tracking: make(map[int32]int32), frameMT: make(map[int32]touchAxes),
	}
}

func (t *touchTracker) down() bool { return t.buttonDown || len(t.tracking) > 0 }

func (t *touchTracker) begin(now time.Duration) {
	if t.blockedUntilUp {
		return
	}
	if t.contact.active {
		// A release and another press without an intervening report is ambiguous.
		t.contact.cancelled, t.contact.ended = true, false
		return
	}
	mt := t.frameMT[t.slot]
	t.contact = touchContact{
		active: true, cancelled: now < t.armAt, started: now, slot: t.slot,
		single: t.frameSingle, mt: mt, mtSeen: mt.haveX || mt.haveY,
	}
}

func (t *touchTracker) finishIfUp() {
	if !t.down() && t.contact.active {
		t.contact.ended = true
	}
}

func (t *touchTracker) cancel() {
	if t.contact.active {
		t.contact.cancelled = true
	}
}

func (t *touchTracker) clearFrame() {
	t.frameSingle = touchAxes{}
	clear(t.frameMT)
	t.frameContacts = 0
	t.releaseObserved = false
}

func (t *touchTracker) sample() {
	c := &t.contact
	a := c.single
	if c.mtSeen {
		a = c.mt // Never mix one MT axis with one legacy axis.
	}
	if !a.haveX || !a.haveY {
		return
	}
	p, ok := t.cal.normalize(a.x, a.y)
	if !ok {
		c.cancelled = true
		return
	}
	if !c.haveSample {
		c.first, c.haveSample = p, true
	}
	dx, dy := p.X-c.first.X, p.Y-c.first.Y
	if dx*dx+dy*dy > touchMaxMovement*touchMaxMovement {
		c.cancelled = true
	}
	c.last = p
}

func (t *touchTracker) Feed(e inputEvent, now time.Duration) (touchTap, bool) {
	if t.tracking == nil {
		t.tracking = make(map[int32]int32)
		t.frameMT = make(map[int32]touchAxes)
	}
	if now < 0 || (t.haveTime && now < t.lastTime) {
		t.cancel()
		t.blockedUntilUp = true
	}
	t.lastTime, t.haveTime = now, true
	if e.Type == 0 && e.Code == 3 { // SYN_DROPPED: no event in this batch may make a tap.
		t.contact = touchContact{}
		t.buttonDown = false
		clear(t.tracking)
		t.clearFrame()
		t.dropping, t.dropSawRelease, t.blockedUntilUp = true, false, true
		return touchTap{}, false
	}
	if t.dropping {
		if (e.Type == 1 && e.Code == 330 && e.Value == 0) || (e.Type == 3 && e.Code == 57 && e.Value == -1) {
			t.dropSawRelease = true
		}
		if e.Type == 0 && e.Code == 0 {
			t.dropping = false
			t.blockedUntilUp = !t.dropSawRelease
			t.clearFrame()
		}
		return touchTap{}, false
	}
	if e.Type == 0 {
		switch e.Code {
		case 2: // SYN_MT_REPORT, for protocol-A drivers.
			t.frameContacts++
			if t.frameContacts > 1 {
				t.cancel()
			}
		case 0: // SYN_REPORT atomically commits the completed input frame.
			var tap touchTap
			emit := false
			if t.contact.active {
				t.sample()
				elapsed := now - t.contact.started
				if elapsed < 0 || elapsed > touchMaxTapDuration {
					t.cancel()
				}
				if t.contact.ended && !t.down() {
					emit = !t.contact.cancelled && !t.blockedUntilUp && t.contact.haveSample && now >= t.armAt
					tap = touchTap{Point: t.contact.last, Duration: elapsed}
					t.contact = touchContact{}
				}
			}
			if t.blockedUntilUp && t.releaseObserved && !t.down() {
				t.blockedUntilUp = false
			}
			t.clearFrame()
			return tap, emit
		}
		return touchTap{}, false
	}
	if e.Type == 1 {
		switch e.Code {
		case 330: // BTN_TOUCH is an aggregate contact signal.
			if e.Value == 1 {
				wasDown := t.down()
				t.buttonDown = true
				if !wasDown {
					t.begin(now)
				}
			} else if e.Value == 0 {
				t.buttonDown = false
				clear(t.tracking)
				t.releaseObserved = true
				t.finishIfUp()
			}
		case 328, 333, 334, 335: // BTN_TOOL_QUINTTAP / DOUBLE / TRIPLE / QUADTAP.
			if e.Value > 0 {
				t.cancel()
				t.blockedUntilUp = true
			}
		}
		return touchTap{}, false
	}
	if e.Type != 3 {
		return touchTap{}, false
	}
	switch e.Code {
	case 47: // ABS_MT_SLOT. A single finger may legitimately reuse a nonzero slot.
		if e.Value < 0 || e.Value >= 32 {
			t.cancel()
			t.blockedUntilUp = true
		} else {
			t.slot = e.Value
		}
	case 57: // ABS_MT_TRACKING_ID.
		if e.Value >= 0 {
			wasDown, wasMT := t.down(), len(t.tracking) > 0
			if old, ok := t.tracking[t.slot]; ok && old != e.Value {
				t.cancel() // Replacing an unreleased contact is ambiguous/multitouch.
			}
			t.tracking[t.slot] = e.Value
			if !wasDown {
				t.begin(now)
			} else if !wasMT && t.contact.active {
				t.contact.slot = t.slot
				t.contact.mt = t.frameMT[t.slot]
				t.contact.mtSeen = t.contact.mt.haveX || t.contact.mt.haveY
			}
			if len(t.tracking) > 1 {
				t.cancel()
			}
		} else if e.Value == -1 {
			delete(t.tracking, t.slot)
			t.releaseObserved = true
			t.finishIfUp()
		} else {
			t.cancel()
		}
	case 0, 1: // Legacy ABS_X / ABS_Y.
		t.frameSingle.update(e.Code == 0, e.Value)
		if t.contact.active {
			t.contact.single.update(e.Code == 0, e.Value)
		}
	case 53, 54: // ABS_MT_POSITION_X / Y.
		a := t.frameMT[t.slot]
		a.update(e.Code == 53, e.Value)
		t.frameMT[t.slot] = a
		if t.contact.active && t.slot == t.contact.slot {
			t.contact.mt.update(e.Code == 53, e.Value)
			t.contact.mtSeen = true
		}
	}
	return touchTap{}, false
}
