package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"strings"

	"github.com/fyne-io/oksvg"
	"github.com/srwiley/rasterx"
)

const bgSvg = `<svg xmlns="http://www.w3.org/2000/svg" width="540" height="380" viewBox="0 0 540 380">
  <defs>
    <linearGradient id="bg" x1="0%" y1="0%" x2="0%" y2="100%">
      <stop offset="0%" stop-color="#FFFFFF"/>
      <stop offset="100%" stop-color="#F8FAFC"/>
    </linearGradient>
    <linearGradient id="arrowGrad" x1="0%" y1="0%" x2="100%" y2="0%">
      <stop offset="0%" stop-color="#94A3B8"/>
      <stop offset="100%" stop-color="#2563EB"/>
    </linearGradient>
  </defs>

  <!-- Background -->
  <rect width="540" height="380" fill="url(#bg)"/>

  <!-- Top Title -->
  <text x="270" y="55" text-anchor="middle" font-family="-apple-system, BlinkMacSystemFont, 'PingFang SC', 'Helvetica Neue', sans-serif" font-size="15" font-weight="bold" fill="#334155">拖拽图标至右侧 Applications 完成安装</text>

  <!-- Center Arrow -->
  <line x1="225" y1="165" x2="310" y2="165" stroke="url(#arrowGrad)" stroke-width="5" stroke-linecap="round"/>
  <polyline points="298,153 313,165 298,177" fill="none" stroke="#2563EB" stroke-width="5" stroke-linecap="round" stroke-linejoin="round"/>

  <!-- Target indicator circle under Applications -->
  <circle cx="400" cy="165" r="56" fill="none" stroke="#CBD5E1" stroke-width="2" stroke-dasharray="6,6"/>
</svg>`

func main() {
	target := "dist/dmg_background.png"
	if len(os.Args) > 1 {
		target = os.Args[1]
	}

	icon, err := oksvg.ReadIconStream(strings.NewReader(bgSvg))
	if err != nil {
		panic(err)
	}

	// 2x Retina resolution: 1080 x 760
	const w, h = 1080, 760
	icon.SetTarget(0, 0, float64(w), float64(h))
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	scanner := rasterx.NewScannerGV(w, h, rgba, rgba.Bounds())
	raster := rasterx.NewDasher(w, h, scanner)
	icon.Draw(raster, 1.0)

	var buf bytes.Buffer
	if err := png.Encode(&buf, rgba); err != nil {
		panic(err)
	}
	if err := os.WriteFile(target, buf.Bytes(), 0644); err != nil {
		panic(err)
	}
}
