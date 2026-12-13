// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

type cachedFont struct {
	parsed *opentype.Font
	faces  map[int]font.Face
}

var (
	fontCacheMu sync.Mutex
	fontCache   = map[string]*cachedFont{}
)

func resolveRenderFont(base string) string {
	if base != "" {
		local := filepath.Join(base, "font.ttf")
		if info, err := os.Stat(local); err == nil && !info.IsDir() {
			return local
		}
	}
	return "/var/local/font/mnt/zh-Hans_font/fonts/STYuanMedium.ttf"
}

func loadCachedFont(path string) (*cachedFont, error) {
	if path == "" {
		return nil, errors.New("font path is empty")
	}
	candidates := []string{path}
	if strings.HasPrefix(path, "/var/local/font/") {
		candidates = append(candidates,
			"/var/local/font/mnt/zh-Hans_font/fonts/STSongMedium.ttf",
			"/var/local/font/mnt/zh-Hans_font/fonts/STKaiMedium.ttf",
			"/usr/java/lib/fonts/STHeiti-Regular.ttf",
			"/usr/java/lib/fonts/Code2000.ttf",
		)
	}
	var errs []string
	for _, candidate := range candidates {
		cf, err := loadSingleCachedFont(candidate)
		if err == nil {
			if candidate != path {
				fmt.Printf("PRINTPET_FONT_FALLBACK requested=%s using=%s errors=%s\n", path, candidate, strings.Join(errs, "; "))
			}
			return cf, nil
		}
		errs = append(errs, fmt.Sprintf("%s: %v", candidate, err))
	}
	return nil, errors.New(strings.Join(errs, "; "))
}

func loadSingleCachedFont(path string) (*cachedFont, error) {
	fontCacheMu.Lock()
	defer fontCacheMu.Unlock()
	if cf, ok := fontCache[path]; ok {
		return cf, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var parsed *opentype.Font
	if f, err := opentype.Parse(data); err == nil {
		parsed = f
	} else if col, cerr := opentype.ParseCollection(data); cerr == nil && col.NumFonts() > 0 {
		parsed, err = col.Font(0)
		if err != nil {
			return nil, err
		}
	} else {
		return nil, fmt.Errorf("parse font %s: %w", path, err)
	}
	cf := &cachedFont{parsed: parsed, faces: map[int]font.Face{}}
	fontCache[path] = cf
	return cf, nil
}

func (cf *cachedFont) face(px int) (font.Face, error) {
	if px < 6 {
		px = 6
	}
	if px > 160 {
		px = 160
	}
	fontCacheMu.Lock()
	defer fontCacheMu.Unlock()
	if face, ok := cf.faces[px]; ok {
		return face, nil
	}
	face, err := opentype.NewFace(cf.parsed, &opentype.FaceOptions{
		Size:    float64(px),
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil, err
	}
	cf.faces[px] = face
	return face, nil
}

// renderFrame renders all rectangles, character artwork, and TrueType text into a
// logical-orientation grayscale canvas (600x800 for portrait, 800x600 for landscape).
func renderFrame(plan []textRun, orientation, fontPath string) (*image.Gray, error) {
	w, h := canvasSize(orientation)
	canvas := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.Gray{255}), image.Point{}, draw.Src)

	for _, t := range plan {
		if t.Kind == "image" {
			if err := paintSpiritImage(canvas, t); err != nil {
				return nil, err
			}
			continue
		}
		if t.Kind == "black" || t.Kind == "white" {
			c := color.Gray{0}
			if t.Kind == "white" {
				c.Y = 255
			}
			rect := image.Rect(t.X, t.Y, t.X+t.W, t.Y+t.H).Intersect(canvas.Bounds())
			if !rect.Empty() {
				draw.Draw(canvas, rect, image.NewUniform(c), image.Point{}, draw.Src)
			}
		}
	}

	var cf *cachedFont
	for _, t := range plan {
		if t.Kind == "black" || t.Kind == "white" || t.Kind == "image" {
			continue
		}
		if strings.TrimSpace(t.Text) == "" {
			continue
		}
		if cf == nil {
			var err error
			cf, err = loadCachedFont(fontPath)
			if err != nil {
				return nil, err
			}
		}
		face, err := cf.face(t.Size)
		if err != nil {
			return nil, err
		}
		clip := image.Rect(t.X, t.Y, t.X+t.W, t.Y+t.H).Intersect(canvas.Bounds())
		if clip.Empty() {
			continue
		}
		// Keep a small vertical bleed tolerance for descenders within canvas bounds
		// while strictly clamping horizontal overflow.
		drawClip := image.Rect(clip.Min.X, clip.Min.Y, clip.Max.X, min(h, clip.Max.Y+4))
		sub, ok := canvas.SubImage(drawClip).(*image.Gray)
		if !ok {
			continue
		}
		ink := image.Black
		if t.Kind == "white-text" {
			ink = image.White
		}
		metrics := face.Metrics()
		ascent := metrics.Ascent.Ceil()
		// Align baseline nicely inside the planned text box height.
		baselineY := t.Y + ascent
		if t.H > 0 {
			lineH := metrics.Height.Ceil()
			if lineH < t.H {
				// Match fbink top-aligned rendering with a minimal optical top pad.
				baselineY = t.Y + ascent + min(2, (t.H-lineH)/4)
			}
		}
		d := font.Drawer{
			Dst:  sub,
			Src:  ink,
			Face: face,
			Dot:  fixed.P(t.X, baselineY),
		}
		d.DrawString(normalizeGlyphs(face, t.Text))
	}
	return canvas, nil
}

func normalizeGlyphs(face font.Face, s string) string {
	if !strings.ContainsRune(s, '−') {
		return s
	}
	if _, ok := face.GlyphAdvance('−'); ok {
		return s
	}
	if _, ok := face.GlyphAdvance('－'); ok {
		return strings.ReplaceAll(s, "−", "－")
	}
	return strings.ReplaceAll(s, "−", "-")
}
