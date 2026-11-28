package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"

	"huffcompressor/ui"
)

func main() {
	a := app.New()
	w := a.NewWindow("Huffman Compressor")
	w.Resize(fyne.NewSize(920, 640))

	appUI := ui.NewAppUI(w)
	w.SetContent(appUI.Root())
	w.ShowAndRun()
}