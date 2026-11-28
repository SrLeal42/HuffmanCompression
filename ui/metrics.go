package ui

import (
	"fmt"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"huffcompressor/internal/huffman"
)

// MetricsPanel exibe os indicadores de tamanho, desempenho e entropia da última operação.
type MetricsPanel struct {
	card *widget.Card

	opValue      *widget.Label
	sizesValue   *widget.Label
	ratioValue   *widget.Label
	perfValue    *widget.Label
	entropyValue *widget.Label
	theoryValue  *widget.Label
}

// NewMetricsPanel cria o painel de métricas em estado inicial.
func NewMetricsPanel() *MetricsPanel {
	m := &MetricsPanel{
		opValue:      newMetricValueLabel("Nenhuma operação executada"),
		sizesValue:   newMetricValueLabel("—"),
		ratioValue:   newMetricValueLabel("—"),
		perfValue:    newMetricValueLabel("—"),
		entropyValue: newMetricValueLabel("—"),
		theoryValue:  newMetricValueLabel("—"),
	}

	grid := container.NewGridWithColumns(2,
		makeMetricItem("Operação / Arquivo:", m.opValue),
		makeMetricItem("Original vs. Comprimido:", m.sizesValue),
		makeMetricItem("Taxa / Redução:", m.ratioValue),
		makeMetricItem("Tempo / Velocidade:", m.perfValue),
		makeMetricItem("Entropia de Shannon:", m.entropyValue),
		makeMetricItem("Mínimo Teórico vs. Real:", m.theoryValue),
	)

	m.card = widget.NewCard("Métricas e Entropia", "", grid)
	return m
}

// Object retorna o widget raiz do painel.
func (m *MetricsPanel) Object() fyne.CanvasObject {
	return m.card
}

// ShowEncode preenche o painel com as métricas de uma compressão concluída.
func (m *MetricsPanel) ShowEncode(dstPath string, res huffman.EncodeResult) {
	m.opValue.SetText(fmt.Sprintf("Compressão → %s (%d símbolos)", filepath.Base(dstPath), res.Header.SymbolCount))
	m.updateCommon(
		res.OriginalSize,
		res.CompressedSize,
		res.CompressionRatio(),
		res.ReductionPercent(),
		res.Entropy,
		res.TheoreticalMinBytes,
		res.Duration,
		res.SpeedMBps(),
	)
}

// ShowDecode preenche o painel com as métricas de uma descompressão concluída.
func (m *MetricsPanel) ShowDecode(srcPath string, res huffman.DecodeResult) {
	var ratio, reduction float64
	if res.OriginalSize > 0 {
		ratio = (float64(res.CompressedSize) / float64(res.OriginalSize)) * 100.0
		reduction = 100.0 - ratio
	}
	theoryMin := huffman.TheoreticalMinBytes(res.Entropy, res.OriginalSize)

	m.opValue.SetText(fmt.Sprintf(
		"Descompressão (CRC32 %#08x OK) → %s",
		res.Header.CRC32,
		filepath.Base(res.OutputPath),
	))
	m.updateCommon(
		res.OriginalSize,
		res.CompressedSize,
		ratio,
		reduction,
		res.Entropy,
		theoryMin,
		res.Duration,
		res.SpeedMBps(),
	)
}

func (m *MetricsPanel) updateCommon(
	origSize, compSize uint64,
	ratio, reduction, entropy, theoryMin float64,
	dur time.Duration,
	speedMBps float64,
) {
	m.sizesValue.SetText(fmt.Sprintf(
		"%s (%d B)  →  %s (%d B)",
		formatBytes(origSize), origSize,
		formatBytes(compSize), compSize,
	))

	if origSize == 0 {
		m.ratioValue.SetText("Arquivo vazio (0%)")
	} else {
		m.ratioValue.SetText(fmt.Sprintf("Taxa: %.2f%%  |  Redução: %.2f%%", ratio, reduction))
	}

	m.perfValue.SetText(fmt.Sprintf(
		"%v  |  %.2f MiB/s",
		dur.Round(time.Microsecond),
		speedMBps,
	))

	m.entropyValue.SetText(fmt.Sprintf("%.4f bits/byte (máx. 8.0000)", entropy))

	overhead := float64(compSize) - theoryMin
	m.theoryValue.SetText(fmt.Sprintf(
		"Teórico: %.1f B  |  Real: %d B  (overhead: %+.1f B)",
		theoryMin,
		compSize,
		overhead,
	))
}

func newMetricValueLabel(text string) *widget.Label {
	lbl := widget.NewLabel(text)
	lbl.Wrapping = fyne.TextWrapWord
	return lbl
}

func makeMetricItem(title string, value *widget.Label) fyne.CanvasObject {
	titleLbl := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	return container.NewVBox(titleLbl, value)
}

func formatBytes(b uint64) string {
	const (
		KiB = 1024.0
		MiB = 1024.0 * KiB
		GiB = 1024.0 * MiB
	)
	val := float64(b)
	switch {
	case val >= GiB:
		return fmt.Sprintf("%.2f GiB", val/GiB)
	case val >= MiB:
		return fmt.Sprintf("%.2f MiB", val/MiB)
	case val >= KiB:
		return fmt.Sprintf("%.2f KiB", val/KiB)
	default:
		return fmt.Sprintf("%d B", b)
	}
}