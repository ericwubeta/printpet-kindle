// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"testing"
	"time"
)

func TestTouchUsesExistingKT3SixteenByteEventReader(t *testing.T) {
	reader := bytes.NewReader(pack(
		inputEvent{3, 53, 210}, inputEvent{3, 54, 420}, inputEvent{3, 57, 13}, inputEvent{0, 0, 0},
		inputEvent{3, 57, -1}, inputEvent{0, 0, 0},
	))
	tracker := newTouchTracker(touchPixelCalibration, 0)
	var taps []touchTap
	for i := 0; ; i++ {
		e, err := readEvent(reader)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if tap, ok := tracker.Feed(e, 2*time.Second+time.Duration(i)*10*time.Millisecond); ok {
			taps = append(taps, tap)
		}
	}
	if len(taps) != 1 || taps[0].Point != (touchPoint{210, 420}) {
		t.Fatalf("16-byte event stream: %+v", taps)
	}
}

var touchPixelCalibration = touchCalibration{0, 599, 0, 799}

func touchFeedFrame(tracker *touchTracker, at time.Duration, events ...inputEvent) []touchTap {
	var taps []touchTap
	for _, e := range append(events, inputEvent{0, 0, 0}) {
		if tap, ok := tracker.Feed(e, at); ok {
			taps = append(taps, tap)
		}
	}
	return taps
}

func TestTouchLegacyTapUsesCalibratedPositionAndRelease(t *testing.T) {
	tracker := newTouchTracker(touchCalibration{100, 4195, 200, 4295}, 0)
	if taps := touchFeedFrame(tracker, 2*time.Second, inputEvent{3, 0, 100}, inputEvent{3, 1, 4295}, inputEvent{1, 330, 1}); len(taps) != 0 {
		t.Fatal("a press is not a completed tap")
	}
	if _, ok := tracker.Feed(inputEvent{1, 330, 0}, 2100*time.Millisecond); ok {
		t.Fatal("release must wait for SYN_REPORT")
	}
	tap, ok := tracker.Feed(inputEvent{0, 0, 0}, 2100*time.Millisecond)
	if !ok || tap.Point != (touchPoint{0, 799}) || tap.Duration != 100*time.Millisecond {
		t.Fatalf("unexpected tap: %+v, %v", tap, ok)
	}
	if _, ok := tracker.Feed(inputEvent{0, 0, 0}, 2100*time.Millisecond); ok {
		t.Fatal("tap emitted twice")
	}
}

func TestTouchMTAndButtonSignalsProduceOneTap(t *testing.T) {
	tracker := newTouchTracker(touchPixelCalibration, 0)
	touchFeedFrame(tracker, 2*time.Second, inputEvent{3, 47, 3}, inputEvent{3, 57, 42}, inputEvent{3, 53, 160}, inputEvent{3, 54, 240}, inputEvent{1, 330, 1})
	taps := touchFeedFrame(tracker, 2200*time.Millisecond, inputEvent{3, 57, -1}, inputEvent{1, 330, 0})
	if len(taps) != 1 || taps[0].Point != (touchPoint{160, 240}) {
		t.Fatalf("MT/button tap: %+v", taps)
	}
}

func TestTouchLaunchContactHeldPastArmingIsSuppressed(t *testing.T) {
	tracker := newTouchTracker(touchPixelCalibration, 0)
	touchFeedFrame(tracker, 900*time.Millisecond, inputEvent{1, 330, 1}, inputEvent{3, 0, 50}, inputEvent{3, 1, 70})
	if taps := touchFeedFrame(tracker, 1100*time.Millisecond, inputEvent{1, 330, 0}); len(taps) != 0 {
		t.Fatal("launch contact must remain suppressed after arming")
	}
	touchFeedFrame(tracker, 2*time.Second, inputEvent{1, 330, 1}, inputEvent{3, 0, 50}, inputEvent{3, 1, 70})
	if taps := touchFeedFrame(tracker, 2100*time.Millisecond, inputEvent{1, 330, 0}); len(taps) != 1 {
		t.Fatal("fresh contact did not recover")
	}
}

func TestTouchCoordinatesAreNotBorrowedOrMixed(t *testing.T) {
	for _, name := range []string{"missing", "one-axis", "mixed-source", "coordinates-in-earlier-frame"} {
		t.Run(name, func(t *testing.T) {
			tracker := newTouchTracker(touchPixelCalibration, 0)
			touchFeedFrame(tracker, 2*time.Second, inputEvent{1, 330, 1}, inputEvent{3, 0, 100}, inputEvent{3, 1, 200})
			touchFeedFrame(tracker, 2100*time.Millisecond, inputEvent{1, 330, 0})
			if name == "coordinates-in-earlier-frame" {
				touchFeedFrame(tracker, 3*time.Second, inputEvent{3, 0, 100}, inputEvent{3, 1, 200})
			}
			events := []inputEvent{{1, 330, 1}}
			if name == "one-axis" || name == "mixed-source" {
				events = append(events, inputEvent{3, 0, 100})
			}
			if name == "mixed-source" {
				events = append(events, inputEvent{3, 54, 200})
			}
			touchFeedFrame(tracker, 3100*time.Millisecond, events...)
			if taps := touchFeedFrame(tracker, 3200*time.Millisecond, inputEvent{1, 330, 0}); len(taps) != 0 {
				t.Fatalf("guessed coordinates for %s: %+v", name, taps)
			}
		})
	}
}

func TestTouchCancelsSlidesLongPressAndOutOfRange(t *testing.T) {
	for _, tc := range []struct {
		name    string
		x       int32
		elapsed time.Duration
		wantTap bool
	}{
		{"jitter", 124, 100 * time.Millisecond, true},
		{"slide", 125, 100 * time.Millisecond, false},
		{"out-of-range", 600, 100 * time.Millisecond, false},
		{"duration-boundary", 100, 800 * time.Millisecond, true},
		{"long-press", 100, 801 * time.Millisecond, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tracker := newTouchTracker(touchPixelCalibration, 0)
			touchFeedFrame(tracker, 2*time.Second, inputEvent{1, 330, 1}, inputEvent{3, 0, 100}, inputEvent{3, 1, 200})
			taps := touchFeedFrame(tracker, 2*time.Second+tc.elapsed, inputEvent{3, 0, tc.x}, inputEvent{1, 330, 0})
			if (len(taps) == 1) != tc.wantTap {
				t.Fatalf("taps=%+v, wanted=%v", taps, tc.wantTap)
			}
		})
	}
	tracker := newTouchTracker(touchPixelCalibration, 0)
	touchFeedFrame(tracker, 2*time.Second, inputEvent{1, 330, 1}, inputEvent{3, 0, 100}, inputEvent{3, 1, 200})
	touchFeedFrame(tracker, 2100*time.Millisecond, inputEvent{3, 0, 140})
	if taps := touchFeedFrame(tracker, 2200*time.Millisecond, inputEvent{3, 0, 100}, inputEvent{1, 330, 0}); len(taps) != 0 {
		t.Fatal("returning to the start must not turn a drag into a tap")
	}
}

func TestTouchMultitouchCancelsWholeContact(t *testing.T) {
	for _, name := range []string{"slot", "tracking-replaced", "tool-double", "protocol-a"} {
		t.Run(name, func(t *testing.T) {
			tracker := newTouchTracker(touchPixelCalibration, 0)
			touchFeedFrame(tracker, 2*time.Second, inputEvent{1, 330, 1}, inputEvent{3, 57, 10}, inputEvent{3, 53, 100}, inputEvent{3, 54, 200})
			switch name {
			case "slot":
				touchFeedFrame(tracker, 2050*time.Millisecond, inputEvent{3, 47, 1}, inputEvent{3, 57, 11})
				touchFeedFrame(tracker, 2100*time.Millisecond, inputEvent{3, 57, -1}, inputEvent{3, 47, 0})
			case "tracking-replaced":
				touchFeedFrame(tracker, 2050*time.Millisecond, inputEvent{3, 57, 11})
			case "tool-double":
				touchFeedFrame(tracker, 2050*time.Millisecond, inputEvent{1, 333, 1})
			case "protocol-a":
				touchFeedFrame(tracker, 2050*time.Millisecond, inputEvent{0, 2, 0}, inputEvent{0, 2, 0})
			}
			if taps := touchFeedFrame(tracker, 2200*time.Millisecond, inputEvent{1, 330, 0}); len(taps) != 0 {
				t.Fatalf("multitouch generated tap: %+v", taps)
			}
		})
	}
}

func TestTouchDroppedFrameCancelsAndRequiresRelease(t *testing.T) {
	tracker := newTouchTracker(touchPixelCalibration, 0)
	touchFeedFrame(tracker, 2*time.Second, inputEvent{1, 330, 1}, inputEvent{3, 0, 100}, inputEvent{3, 1, 200})
	touchFeedFrame(tracker, 2050*time.Millisecond, inputEvent{0, 3, 0}, inputEvent{3, 0, 300}, inputEvent{3, 1, 400})
	if taps := touchFeedFrame(tracker, 2100*time.Millisecond, inputEvent{1, 330, 0}); len(taps) != 0 {
		t.Fatal("dropped sequence emitted a tap")
	}
	touchFeedFrame(tracker, 3*time.Second, inputEvent{1, 330, 1}, inputEvent{3, 0, 120}, inputEvent{3, 1, 220})
	if taps := touchFeedFrame(tracker, 3100*time.Millisecond, inputEvent{1, 330, 0}); len(taps) != 1 || taps[0].Point != (touchPoint{120, 220}) {
		t.Fatalf("clean contact did not recover: %+v", taps)
	}
}

func TestTouchDropWithReleaseInDiscardedBatchRecovers(t *testing.T) {
	tracker := newTouchTracker(touchPixelCalibration, 0)
	touchFeedFrame(tracker, 2*time.Second, inputEvent{1, 330, 1}, inputEvent{3, 0, 100}, inputEvent{3, 1, 200})
	if taps := touchFeedFrame(tracker, 2100*time.Millisecond, inputEvent{0, 3, 0}, inputEvent{1, 330, 0}); len(taps) != 0 {
		t.Fatal("discarded batch emitted a tap")
	}
	touchFeedFrame(tracker, 3*time.Second, inputEvent{1, 330, 1}, inputEvent{3, 0, 100}, inputEvent{3, 1, 200})
	// An axis unchanged within one contact remains known; a small Y-only update is valid.
	if taps := touchFeedFrame(tracker, 3100*time.Millisecond, inputEvent{3, 1, 210}, inputEvent{1, 330, 0}); len(taps) != 1 || taps[0].Point != (touchPoint{100, 210}) {
		t.Fatalf("fresh post-drop contact: %+v", taps)
	}
}

func TestTouchNonMonotonicTimeCancels(t *testing.T) {
	tracker := newTouchTracker(touchPixelCalibration, 0)
	touchFeedFrame(tracker, 2*time.Second, inputEvent{1, 330, 1}, inputEvent{3, 0, 100}, inputEvent{3, 1, 200})
	if taps := touchFeedFrame(tracker, 1900*time.Millisecond, inputEvent{1, 330, 0}); len(taps) != 0 {
		t.Fatal("negative elapsed time emitted a tap")
	}
}

func TestTouchCalibrationRejectsInvalidRangesAndHandlesInt32Span(t *testing.T) {
	for _, c := range []touchCalibration{{}, {0, 0, 0, 10}, {10, 1, 0, 10}, {0, 10, 5, 4}} {
		if _, ok := c.normalize(0, 0); ok {
			t.Fatalf("accepted invalid calibration: %+v", c)
		}
	}
	c := touchCalibration{math.MinInt32, math.MaxInt32, math.MinInt32, math.MaxInt32}
	for _, tc := range []struct {
		x, y int32
		want touchPoint
	}{
		{math.MinInt32, math.MinInt32, touchPoint{0, 0}},
		{math.MaxInt32, math.MaxInt32, touchPoint{599, 799}},
		{0, 0, touchPoint{300, 400}},
	} {
		if p, ok := c.normalize(tc.x, tc.y); !ok || p != tc.want {
			t.Fatalf("point=%+v ok=%v want=%+v", p, ok, tc.want)
		}
	}
}

func TestTouchDecodeABSInfoSignedWords(t *testing.T) {
	data := make([]byte, 24)
	for i, value := range []int32{0, -100, 4095, 3, 0, 12} {
		binary.LittleEndian.PutUint32(data[i*4:], uint32(value))
	}
	info, err := decodeTouchABSInfo(data)
	if err != nil || info != (touchABSInfo{0, -100, 4095, 3, 0, 12}) {
		t.Fatalf("absinfo=%+v err=%v", info, err)
	}
	if _, err := decodeTouchABSInfo(data[:23]); err == nil {
		t.Fatal("short absinfo accepted")
	}
}
