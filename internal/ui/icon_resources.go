package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// mshellAppIcon is drawn with paths instead of SVG text so that it renders
// consistently in the macOS Dock and on platforms without the chosen font.
var mshellAppIcon = fyne.NewStaticResource("mshell.svg", []byte(
	`<svg xmlns="http://www.w3.org/2000/svg" width="512" height="512" viewBox="0 0 512 512">
  <rect x="24" y="24" width="464" height="464" rx="108" fill="#11151b"/>
  <rect x="25.5" y="25.5" width="461" height="461" rx="106.5" fill="none" stroke="#343b47" stroke-width="3"/>
  <g fill="none" stroke="#35e27d" stroke-width="18" stroke-linecap="round" stroke-linejoin="round">
    <path d="M42 310V230 M42 238Q58 214 76 238V310 M76 238Q94 214 112 238V310"/>
    <path d="M187 232H154Q132 232 132 251Q132 270 154 270H168Q190 270 190 290Q190 310 168 310H132"/>
    <path d="M214 194V310 M214 252Q228 228 245 232Q262 236 262 258V310"/>
    <path d="M337 278H286V257Q286 232 311 232Q337 232 337 258V278H286Q286 310 314 310Q328 310 339 300"/>
    <path d="M368 194V286Q368 310 390 310"/>
    <path d="M420 194V286Q420 310 442 310"/>
  </g>
</svg>`,
))

var chainLinkIcon = theme.NewThemedResource(fyne.NewStaticResource("chain-link.svg", []byte(
	`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M3.9 12A3.1 3.1 0 0 1 7 8.9h4V7H7a5 5 0 0 0 0 10h4v-1.9H7A3.1 3.1 0 0 1 3.9 12zm4.1 1h8v-2H8v2zm9-6h-4v1.9h4a3.1 3.1 0 0 1 0 6.2h-4V17h4a5 5 0 0 0 0-10z"/></svg>`,
)))

var quickConnectIcon = theme.NewThemedResource(fyne.NewStaticResource("quick-connect.svg", []byte(
	`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M13 2 4.5 13H11l-1 9 8.5-12H12l1-8z"/></svg>`,
)))
