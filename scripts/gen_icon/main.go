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

const svgData = `<svg xmlns="http://www.w3.org/2000/svg" width="512" height="512" viewBox="0 0 512 512">
  <rect width="512" height="512" fill="#11151b"/>
  <g fill="none" stroke="#35e27d" stroke-width="18" stroke-linecap="round" stroke-linejoin="round">
    <path d="M42 310V230 M42 238Q58 214 76 238V310 M76 238Q94 214 112 238V310"/>
    <path d="M187 232H154Q132 232 132 251Q132 270 154 270H168Q190 270 190 290Q190 310 168 310H132"/>
    <path d="M214 194V310 M214 252Q228 228 245 232Q262 236 262 258V310"/>
    <path d="M337 278H286V257Q286 232 311 232Q337 232 337 258V278H286Q286 310 314 310Q328 310 339 300"/>
    <path d="M368 194V286Q368 310 390 310"/>
    <path d="M420 194V286Q420 310 442 310"/>
  </g>
</svg>`

func main() {
	icon, err := oksvg.ReadIconStream(strings.NewReader(svgData))
	if err != nil {
		panic(err)
	}
	const w, h = 512, 512
	icon.SetTarget(0, 0, float64(w), float64(h))
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	scanner := rasterx.NewScannerGV(w, h, rgba, rgba.Bounds())
	raster := rasterx.NewDasher(w, h, scanner)
	icon.Draw(raster, 1.0)

	var buf bytes.Buffer
	if err := png.Encode(&buf, rgba); err != nil {
		panic(err)
	}
	target := "icon.png"
	if len(os.Args) > 1 {
		target = os.Args[1]
	}
	if err := os.WriteFile(target, buf.Bytes(), 0644); err != nil {
		panic(err)
	}
}
