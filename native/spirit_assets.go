// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"bytes"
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
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type spiritRole struct {
	ID       string                         `json:"id"`
	Name     string                         `json:"name"`
	Portrait string                         `json:"portrait"`
	Scenes   map[string]map[string][]string `json:"scenes"`
	Voices   map[string]string              `json:"voices"`
}
type spiritAssets struct {
	Version int          `json:"version"`
	Roles   []spiritRole `json:"roles"`
	Root    string       `json:"-"`
}

var spiritIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func spiritAssetPath(root, name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "\\:\n\r\x00") || filepath.IsAbs(name) || !filepath.IsLocal(filepath.FromSlash(name)) {
		return "", errors.New("invalid character asset path")
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(name)))
	if clean != name || strings.HasPrefix(clean, "../") {
		return "", errors.New("invalid character asset path")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	full := filepath.Join(absolute, filepath.FromSlash(name))
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", err
	}
	absolute, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(absolute, resolved)
	if err != nil || !filepath.IsLocal(relative) {
		return "", errors.New("asset escaped character directory")
	}
	info, err := os.Stat(full)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("asset is not a regular file")
	}
	return full, nil
}
func readLimitedJSON(name string, dst any, limit int64) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() > limit {
		return errors.New("JSON file too large")
	}
	payload, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(payload, []byte{0xef, 0xbb, 0xbf})))
	if err = d.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err = d.Decode(&extra); err != io.EOF {
		return errors.New("trailing JSON content")
	}
	return nil
}
func loadSpiritAssets(root string) (*spiritAssets, error) {
	a := &spiritAssets{Root: root}
	if err := readLimitedJSON(filepath.Join(root, "manifest.json"), a, 2<<20); err != nil {
		return nil, err
	}
	if err := validateSpiritAssets(a, root); err != nil {
		return nil, err
	}
	return a, nil
}

// Source indexes and installed catalogs share the same relative-path schema.
// A source index resolves references from its own directory, never the cwd.
func validateSpiritAssets(a *spiritAssets, root string) error {
	if a.Version != 1 || len(a.Roles) < 1 || len(a.Roles) > 6 {
		return errors.New("unsupported character catalog")
	}
	seen := map[string]bool{}
	for _, r := range a.Roles {
		if !spiritIDPattern.MatchString(r.ID) || seen[r.ID] || r.Name == "" || len([]rune(r.Name)) > 24 || strings.ContainsAny(r.Name, "\r\n\x00") {
			return errors.New("invalid character identity")
		}
		seen[r.ID] = true
		if _, err := spiritAssetPath(root, r.Portrait); err != nil {
			return err
		}
		for family, states := range r.Scenes {
			if family != "universal" && family != "a_open" && family != "enclosed" {
				return errors.New("invalid character family")
			}
			for state, frames := range states {
				if !spiritStateName(state) || len(frames) < 1 || len(frames) > 2 {
					return errors.New("invalid state frames")
				}
				for _, frame := range frames {
					if _, err := spiritAssetPath(root, frame); err != nil {
						return err
					}
				}
			}
		}
		for state, voice := range r.Voices {
			if !spiritStateName(state) {
				return errors.New("invalid voice event")
			}
			if _, err := spiritAssetPath(root, voice); err != nil {
				return err
			}
		}
	}
	return nil
}
func spiritStateName(s string) bool {
	switch s {
	case "idle", "printing", "paused", "runout", "failed", "completed":
		return true
	}
	return false
}
func (a *spiritAssets) role(id string) spiritRole {
	for _, r := range a.Roles {
		if r.ID == id {
			return r
		}
	}
	return a.Roles[0]
}

// Source PNGs are read-only. All transformed, bounded gray assets go to a new pack.
func containSpiritImage(src image.Image, w, h int) *image.Gray {
	out := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	b := src.Bounds()
	scale := math.Min(float64(w)/float64(b.Dx()), float64(h)/float64(b.Dy()))
	dw := max(1, int(float64(b.Dx())*scale))
	dh := max(1, int(float64(b.Dy())*scale))
	left, top := (w-dw)/2, (h-dh)/2
	luminance := func(x, y int) float64 {
		r, g, bb, a := src.At(x, y).RGBA() // RGBA components are already alpha-premultiplied.
		return (0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(bb) + float64(65535-a)) / 257
	}
	for y := 0; y < dh; y++ {
		sy := (float64(y)+.5)*float64(b.Dy())/float64(dh) - .5
		iy := int(math.Floor(sy))
		fy := sy - float64(iy)
		y0, y1 := max(0, min(b.Dy()-1, iy))+b.Min.Y, max(0, min(b.Dy()-1, iy+1))+b.Min.Y
		for x := 0; x < dw; x++ {
			sx := (float64(x)+.5)*float64(b.Dx())/float64(dw) - .5
			ix := int(math.Floor(sx))
			fx := sx - float64(ix)
			x0, x1 := max(0, min(b.Dx()-1, ix))+b.Min.X, max(0, min(b.Dx()-1, ix+1))+b.Min.X
			v := (luminance(x0, y0)*(1-fx)+luminance(x1, y0)*fx)*(1-fy) + (luminance(x0, y1)*(1-fx)+luminance(x1, y1)*fx)*fy
			out.SetGray(left+x, top+y, color.Gray{Y: uint8(max(0, min(255, int(v+.5))))})
		}
	}
	return out
}
func readSpiritPNG(path string, maxPixels int) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() > 16<<20 {
		return nil, errors.New("character image size invalid")
	}
	cfg, err := png.DecodeConfig(f)
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > maxPixels {
		return nil, errors.New("character image dimensions invalid")
	}
	if _, err = f.Seek(0, 0); err != nil {
		return nil, err
	}
	return png.Decode(f)
}
func writeSpiritPNG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	err = enc.Encode(f, img)
	ce := f.Close()
	if err != nil {
		return err
	}
	return ce
}
func buildSpiritAssets(args []string) error {
	flags := flag.NewFlagSet("asset-build", flag.ContinueOnError)
	input := flags.String("source", "", "source index with PNG/WAV paths relative to that JSON file")
	out := flags.String("out", "", "new asset pack directory")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *input == "" || *out == "" {
		return errors.New("source and out required")
	}
	for _, name := range []string{"manifest.json", "images", "voices"} {
		if _, err := os.Stat(filepath.Join(*out, name)); err == nil {
			return errors.New("refusing to replace existing character pack")
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	var source spiritAssets
	if err := readLimitedJSON(*input, &source, 4<<20); err != nil {
		return err
	}
	sourceFile, err := filepath.Abs(*input)
	if err != nil {
		return err
	}
	sourceRoot := filepath.Dir(sourceFile)
	if err = validateSpiritAssets(&source, sourceRoot); err != nil {
		return err
	}
	// Inspect optional audio before creating any output; never truncate a line.
	for _, r := range source.Roles {
		for _, name := range r.Voices {
			path, err := spiritAssetPath(sourceRoot, name)
			if err != nil {
				return err
			}
			if err = validateSpiritWAV(path); err != nil {
				return err
			}
		}
	}
	result := spiritAssets{Version: 1}
	count := 0
	for _, r := range source.Roles {
		item := spiritRole{ID: r.ID, Name: r.Name, Portrait: "images/" + r.ID + "/portrait.png", Scenes: map[string]map[string][]string{}, Voices: map[string]string{}}
		portrait, err := spiritAssetPath(sourceRoot, r.Portrait)
		if err != nil {
			return err
		}
		img, err := readSpiritPNG(portrait, 20<<20)
		if err != nil {
			return err
		}
		if err = writeSpiritPNG(filepath.Join(*out, filepath.FromSlash(item.Portrait)), containSpiritImage(img, 356, 372)); err != nil {
			return err
		}
		count++
		done := map[string]string{}
		for _, family := range []string{"universal", "a_open", "enclosed"} {
			states := r.Scenes[family]
			if len(states) == 0 {
				continue
			}
			item.Scenes[family] = map[string][]string{}
			for _, state := range []string{"idle", "printing", "paused", "runout", "failed", "completed"} {
				frames := states[state]
				if len(frames) == 0 {
					continue
				}
				for i, name := range frames {
					sourcePNG, err := spiritAssetPath(sourceRoot, name)
					if err != nil {
						return err
					}
					local, ok := done[sourcePNG]
					if !ok {
						local = fmt.Sprintf("images/%s/%s/%s-%d.png", r.ID, family, state, i)
						decoded, err := readSpiritPNG(sourcePNG, 20<<20)
						if err != nil {
							return err
						}
						if err = writeSpiritPNG(filepath.Join(*out, filepath.FromSlash(local)), containSpiritImage(decoded, 374, 372)); err != nil {
							return err
						}
						done[sourcePNG] = local
						count++
					}
					item.Scenes[family][state] = append(item.Scenes[family][state], local)
				}
			}
		}
		for state, voice := range r.Voices {
			path, err := spiritAssetPath(sourceRoot, voice)
			if err != nil {
				return err
			}
			rel := "voices/" + r.ID + "/" + state + ".wav"
			if err = copySpiritVoice(path, filepath.Join(*out, filepath.FromSlash(rel))); err != nil {
				return err
			}
			item.Voices[state] = rel
		}
		result.Roles = append(result.Roles, item)
	}
	payload, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	manifestFile, err := os.OpenFile(filepath.Join(*out, "manifest.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = manifestFile.Write(append(payload, '\n'))
	closeErr := manifestFile.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	fmt.Printf("SPIRIT_ASSET_BUILD roles=%d gray_images=%d source_pixels_unchanged=1\n", len(result.Roles), count)
	return nil
}

func copySpiritVoice(source, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, spiritAudioMaxBytes+1))
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func paintSpiritImage(canvas *image.Gray, t textRun) error {
	img, err := readSpiritPNG(t.Text, 600*800)
	if err != nil {
		return err
	}
	b := canvas.Bounds()
	if t.X < b.Min.X || t.Y < b.Min.Y || t.W < 1 || t.H < 1 || t.X+t.W > b.Max.X || t.Y+t.H > b.Max.Y {
		return errors.New("character artwork outside screen")
	}
	scaled := containSpiritImage(img, t.W, t.H)
	draw.Draw(canvas, image.Rect(t.X, t.Y, t.X+t.W, t.Y+t.H), scaled, image.Point{}, draw.Src)
	return nil
}
