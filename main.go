package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"

	"huffcompressor/ui"
)

func main() {
	a := app.NewWithID("com.huffcompressor.desktop")
	w := a.NewWindow("Huffman Compressor")
	w.Resize(fyne.NewSize(1040, 680))

	appUI := ui.NewAppUI(w)
	w.SetContent(appUI.Root())
	w.ShowAndRun()
}