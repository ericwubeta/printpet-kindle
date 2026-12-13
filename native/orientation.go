// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"image"
)

const (
	physicalScreenWidth  = 600
	physicalScreenHeight = 800

	orientationPortrait       = "portrait"
	orientationLandscapeLeft  = "landscape_left"  // Charging port on the left (device rotated 90° clockwise).
	orientationLandscapeRight = "landscape_right" // Charging port on the right (device rotated 90° counter-clockwise).
)

func normalizeOrientation(v string) string {
	switch v {
	case orientationLandscapeLeft, orientationLandscapeRight, orientationPortrait:
		return v
	case "":
		return orientationPortrait
	default:
		return v
	}
}

func validOrientation(v string) bool {
	switch v {
	case "", orientationPortrait, orientationLandscapeLeft, orientationLandscapeRight:
		return true
	default:
		return false
	}
}

func isLandscape(v string) bool {
	return v == orientationLandscapeLeft || v == orientationLandscapeRight
}

func nextOrientation(v string) string {
	switch normalizeOrientation(v) {
	case orientationPortrait:
		return orientationLandscapeLeft
	case orientationLandscapeLeft:
		return orientationLandscapeRight
	default:
		return orientationPortrait
	}
}

func orientationLabel(v string) string {
	switch normalizeOrientation(v) {
	case orientationLandscapeLeft:
		return "横屏(左充)"
	case orientationLandscapeRight:
		return "横屏(右充)"
	default:
		return "竖屏"
	}
}

func orientationHint(v string) string {
	switch normalizeOrientation(v) {
	case orientationLandscapeLeft:
		return "800×600 · 充电口在左侧"
	case orientationLandscapeRight:
		return "800×600 · 充电口在右侧"
	default:
		return "600×800 · 充电口在底部"
	}
}

func canvasSize(orientation string) (int, int) {
	if isLandscape(orientation) {
		return physicalScreenHeight, physicalScreenWidth
	}
	return physicalScreenWidth, physicalScreenHeight
}

// rotateCanvasToPhysical converts a logical-orientation grayscale canvas into the
// KT3 physical 600x800 portrait framebuffer orientation without modifying Kindle
// system rotation state.
func rotateCanvasToPhysical(src *image.Gray, orientation string) *image.Gray {
	if src == nil {
		return nil
	}
	switch normalizeOrientation(orientation) {
	case orientationLandscapeLeft:
		// Device rotated 90° clockwise (charging port on left).
		// Logical (lx, ly) in 800x600 maps to physical (ly, 799-lx) in 600x800.
		dst := image.NewGray(image.Rect(0, 0, physicalScreenWidth, physicalScreenHeight))
		b := src.Bounds()
		for ly := 0; ly < physicalScreenWidth && b.Min.Y+ly < b.Max.Y; ly++ {
			row := (b.Min.Y + ly - src.Rect.Min.Y) * src.Stride
			for lx := 0; lx < physicalScreenHeight && b.Min.X+lx < b.Max.X; lx++ {
				px := ly
				py := physicalScreenHeight - 1 - lx
				dst.Pix[py*dst.Stride+px] = src.Pix[row+(b.Min.X+lx-src.Rect.Min.X)]
			}
		}
		return dst
	case orientationLandscapeRight:
		// Device rotated 90° counter-clockwise (charging port on right).
		// Logical (lx, ly) in 800x600 maps to physical (599-ly, lx) in 600x800.
		dst := image.NewGray(image.Rect(0, 0, physicalScreenWidth, physicalScreenHeight))
		b := src.Bounds()
		for ly := 0; ly < physicalScreenWidth && b.Min.Y+ly < b.Max.Y; ly++ {
			row := (b.Min.Y + ly - src.Rect.Min.Y) * src.Stride
			px := physicalScreenWidth - 1 - ly
			for lx := 0; lx < physicalScreenHeight && b.Min.X+lx < b.Max.X; lx++ {
				py := lx
				dst.Pix[py*dst.Stride+px] = src.Pix[row+(b.Min.X+lx-src.Rect.Min.X)]
			}
		}
		return dst
	default:
		return src
	}
}

// mapPhysicalTouchToLogical maps a calibrated 600x800 physical portrait touch point
// into the current logical screen coordinate system. It is the exact inverse of
// rotateCanvasToPhysical.
func mapPhysicalTouchToLogical(p touchPoint, orientation string) touchPoint {
	switch normalizeOrientation(orientation) {
	case orientationLandscapeLeft:
		return touchPoint{X: physicalScreenHeight - 1 - p.Y, Y: p.X}
	case orientationLandscapeRight:
		return touchPoint{X: p.Y, Y: physicalScreenWidth - 1 - p.X}
	default:
		return p
	}
}
