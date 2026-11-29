package main

import (
	_ "embed"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"

	"huffcompressor/ui"
)

//go:embed Icon.png
var iconData []byte

func main() {
	a := app.NewWithID("com.huffcompressor.desktop")
	iconRes := fyne.NewStaticResource("Icon.png", iconData)
	a.SetIcon(iconRes)

	w := a.NewWindow("Huffman Compressor")
	w.SetIcon(iconRes)
	w.Resize(fyne.NewSize(1040, 680))

	appUI := ui.NewAppUI(w)
	w.SetContent(appUI.Root())
	w.ShowAndRun()
}