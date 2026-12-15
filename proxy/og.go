package proxy

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/png"
	"log"
	"path"
	"strings"

	"github.com/fogleman/gg"
	"github.com/golang/freetype/truetype"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

var (
	fontRegular *truetype.Font
	fontBold    *truetype.Font
	logoImage   image.Image
)

func init() {
	var err error
	fontRegular, err = truetype.Parse(goregular.TTF)
	if err != nil {
		log.Fatalf("failed to parse GoRegular font: %v", err)
	}
	fontBold, err = truetype.Parse(gobold.TTF)
	if err != nil {
		log.Fatalf("failed to parse GoBold font: %v", err)
	}

	logoImage, _, err = image.Decode(bytes.NewReader(iconTransparentBytes))
	if err != nil {
		log.Printf("failed to decode icon transparent bytes: %v", err)
	}
}

// splitTitleWords splits a filename into chunks by spaces, underscores, hyphens, and dots.
func splitTitleWords(s string) []string {
	var words []string
	var cur strings.Builder
	for _, r := range s {
		cur.WriteRune(r)
		if r == ' ' || r == '_' || r == '-' || r == '.' {
			words = append(words, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		words = append(words, cur.String())
	}
	return words
}

// wrapTitleToLines formats title text to fit within maxWidth across at most maxLines.
func wrapTitleToLines(dc *gg.Context, name string, maxWidth float64, maxLines int) []string {
	words := splitTitleWords(name)
	if len(words) == 0 {
		return []string{name}
	}

	var lines []string
	var curLine string

	for _, w := range words {
		testLine := curLine + w
		width, _ := dc.MeasureString(strings.TrimSpace(testLine))
		if width <= maxWidth {
			curLine = testLine
		} else {
			if curLine != "" {
				lines = append(lines, strings.TrimSpace(curLine))
				curLine = w
			} else {
				lines = append(lines, strings.TrimSpace(w))
				curLine = ""
			}
		}
	}
	if curLine != "" {
		lines = append(lines, strings.TrimSpace(curLine))
	}

	if len(lines) > maxLines {
		lastLine := lines[maxLines-1]
		for len(lastLine) > 0 {
			w, _ := dc.MeasureString(lastLine + "...")
			if w <= maxWidth {
				lines[maxLines-1] = lastLine + "..."
				break
			}
			r := []rune(lastLine)
			lastLine = string(r[:len(r)-1])
		}
		lines = lines[:maxLines]
	}

	return lines
}

// fitTitle finds the best font size and line split that fits within maxWidth and maxHeight.
func fitTitle(dc *gg.Context, name string, maxWidth, maxHeight float64) (font.Face, []string, float64) {
	for size := 48.0; size >= 24.0; size -= 2.0 {
		face := truetype.NewFace(fontBold, &truetype.Options{Size: size})
		dc.SetFontFace(face)

		// 1. Try single line without splitting
		w, h := dc.MeasureString(name)
		if w <= maxWidth && h <= maxHeight {
			return face, []string{name}, size
		}

		// 2. Try wrapping into up to 2 lines
		lines := wrapTitleToLines(dc, name, maxWidth, 2)
		allFit := true
		for _, l := range lines {
			lw, _ := dc.MeasureString(l)
			if lw > maxWidth {
				allFit = false
				break
			}
		}
		totalH := float64(len(lines)) * (size * 1.22)
		if allFit && totalH <= maxHeight && len(lines) <= 2 {
			return face, lines, size
		}
	}

	// Fallback at size 24: wrap and truncate to fit 2 lines
	size := 24.0
	face := truetype.NewFace(fontBold, &truetype.Options{Size: size})
	dc.SetFontFace(face)
	lines := wrapTitleToLines(dc, name, maxWidth, 2)
	for i, l := range lines {
		w, _ := dc.MeasureString(l)
		if w > maxWidth {
			for len(l) > 0 {
				tw, _ := dc.MeasureString(l + "...")
				if tw <= maxWidth {
					lines[i] = l + "..."
					break
				}
				r := []rune(l)
				l = string(r[:len(r)-1])
			}
		}
	}
	return face, lines, size
}

// GenerateOGImage generates an OG image matching the old HTML template design.
func GenerateOGImage(name, size, hash, itemType string) ([]byte, error) {
	const width = 1200
	const height = 630

	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	if strings.TrimSpace(name) == "" {
		name = "Unknown File"
	}

	dc := gg.NewContext(width, height)

	// Gravure & Relay Swiss Brutalist obsidian canvas
	dc.SetColor(parseHexColor("#09090B"))
	dc.DrawRectangle(0, 0, width, height)
	dc.Fill()

	// Inner architectural panel card
	dc.SetColor(parseHexColor("#111114"))
	dc.DrawRoundedRectangle(36, 36, width-72, height-72, 4)
	dc.Fill()
	dc.SetColor(parseHexColor("#222228"))
	dc.SetLineWidth(2)
	dc.DrawRoundedRectangle(36, 36, width-72, height-72, 4)
	dc.Stroke()

	// Left emerald relay rail
	dc.SetColor(parseHexColor("#10B981"))
	dc.DrawRectangle(36, 36, 5, height-72)
	dc.Fill()

	// Top-right subtle emerald status bar
	dc.SetColor(parseHexColor("#10B981"))
	dc.DrawRectangle(width-140, 68, 72, 3)
	dc.Fill()

	// Vertical architectural rule
	dc.SetColor(parseHexColor("#222228"))
	dc.DrawRectangle(370, 64, 1, height-128)
	dc.Fill()

	// Left Panel: Emblem & Wordmark
	if logoImage != nil {
		dc.DrawImage(logoImage, 82, 132)
	}

	faceBold42 := truetype.NewFace(fontBold, &truetype.Options{Size: 42})
	dc.SetFontFace(faceBold42)
	dc.SetColor(parseHexColor("#F4F4F5"))
	dc.DrawString("relais", 82, 456)

	faceBold14 := truetype.NewFace(fontBold, &truetype.Options{Size: 14})
	dc.SetFontFace(faceBold14)
	dc.SetColor(parseHexColor("#10B981"))
	dc.DrawString("TORBOX RELAY · HUB", 82, 488)

	// Right Panel Title (Dynamic size & Wrapping)
	maxWidth := 700.0
	maxTitleH := 160.0
	titleFace, titleLines, fontSize := fitTitle(dc, name, maxWidth, maxTitleH)

	dc.SetFontFace(titleFace)
	dc.SetColor(parseHexColor("#F4F4F5"))

	lineSpacing := fontSize * 1.25
	titleStartY := 215.0
	if len(titleLines) > 1 {
		titleStartY = 185.0
	}

	for i, line := range titleLines {
		dc.DrawString(line, 420, titleStartY+float64(i)*lineSpacing)
	}

	// Accent Bar below title
	accentY := titleStartY + float64(len(titleLines)-1)*lineSpacing + 35
	dc.SetColor(parseHexColor("#10B981"))
	dc.DrawRectangle(420, accentY, 56, 3)
	dc.Fill()

	// Metadata Labels & Values
	faceBold18 := truetype.NewFace(fontBold, &truetype.Options{Size: 18})
	faceReg18 := truetype.NewFace(fontRegular, &truetype.Options{Size: 18})

	startY := accentY + 46
	drawMeta := func(label, value string, y float64) {
		dc.SetFontFace(faceBold18)
		dc.SetColor(parseHexColor("#71717A"))
		dc.DrawString(label, 420, y)

		w, _ := dc.MeasureString(label)
		dc.SetFontFace(faceReg18)
		dc.SetColor(parseHexColor("#F4F4F5"))
		dc.DrawString(value, 420+w+12, y)
	}

	drawMeta("TYPE:", itemType, startY)
	drawMeta("SIZE:", size, startY+30)
	drawMeta("HASH:", hash, startY+60)

	buf := new(bytes.Buffer)
	if err := dc.EncodePNG(buf); err != nil {
		return nil, fmt.Errorf("failed to encode png: %w", err)
	}

	return buf.Bytes(), nil
}

func parseHexColor(s string) color.Color {
	c := color.NRGBA{A: 255}
	if len(s) > 0 && s[0] == '#' {
		s = s[1:]
	}
	if len(s) == 6 {
		fmt.Sscanf(s, "%02x%02x%02x", &c.R, &c.G, &c.B)
	}
	return c
}
