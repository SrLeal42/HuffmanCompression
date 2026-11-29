package ui

import (
	"fmt"
	"image/color"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"huffcompressor/internal/huffman"
)

var (
	colorTileBg     = color.NRGBA{R: 32, G: 35, B: 42, A: 255}
	colorTileBorder = color.NRGBA{R: 56, G: 61, B: 74, A: 255}
	colorMuted      = color.NRGBA{R: 156, G: 163, B: 175, A: 255}
	colorNeutralVal = color.NRGBA{R: 243, G: 244, B: 246, A: 255}
	colorGreen      = color.NRGBA{R: 52, G: 211, B: 153, A: 255}
	colorRed        = color.NRGBA{R: 248, G: 113, B: 113, A: 255}
	colorCyan       = color.NRGBA{R: 56, G: 189, B: 248, A: 255}
	colorPurple     = color.NRGBA{R: 167, G: 139, B: 250, A: 255}
	colorBarTrack   = color.NRGBA{R: 45, G: 49, B: 58, A: 255}
)

type kpiTile struct {
	root  fyne.CanvasObject
	val   *canvas.Text
	sub   *canvas.Text
}

func newKPITile(title string, valueSize float32) *kpiTile {
	bg := canvas.NewRectangle(colorTileBg)
	bg.StrokeColor = colorTileBorder
	bg.StrokeWidth = 1
	bg.CornerRadius = 8
	bg.SetMinSize(fyne.NewSize(160, 86))

	titleTxt := canvas.NewText(title, colorMuted)
	titleTxt.TextSize = 11

	valTxt := canvas.NewText("—", colorMuted)
	valTxt.TextSize = valueSize
	valTxt.TextStyle = fyne.TextStyle{Bold: true}
	valTxt.Alignment = fyne.TextAlignCenter

	subTxt := canvas.NewText("Aguardando...", colorMuted)
	subTxt.TextSize = 11

	inner := container.NewPadded(
		container.NewBorder(
			titleTxt,
			subTxt,
			nil,
			nil,
			container.NewCenter(valTxt),
		),
	)
	return &kpiTile{
		root: container.NewStack(bg, inner),
		val:  valTxt,
		sub:  subTxt,
	}
}

func (k *kpiTile) Set(value string, c color.Color, subtitle string) {
	k.val.Text = value
	k.val.Color = c
	k.val.Refresh()

	k.sub.Text = subtitle
	k.sub.Refresh()
}

type ratioBarLayout struct {
	fraction float64
}

func (l *ratioBarLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(100, 10)
}

func (l *ratioBarLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) < 2 {
		return
	}
	objects[0].Move(fyne.NewPos(0, 0))
	objects[0].Resize(size)

	f := l.fraction
	if f < 0 {
		f = 0
	} else if f > 1 {
		f = 1
	}
	objects[1].Move(fyne.NewPos(0, 0))
	objects[1].Resize(fyne.NewSize(size.Width*float32(f), size.Height))
}

// MetricsPanel exibe o dashboard de KPIs, barra visual de proporção e detalhes técnicos.
type MetricsPanel struct {
	root fyne.CanvasObject

	kpiReduction *kpiTile
	kpiEntropy   *kpiTile
	kpiSize      *kpiTile
	kpiSpeed     *kpiTile

	barLayout *ratioBarLayout
	barFill   *canvas.Rectangle
	barBox    *fyne.Container
	barLabel  *widget.Label

	detailOp       *widget.Label
	detailFile     *widget.Label
	detailTheory   *widget.Label
	detailOverhead *widget.Label
}

// NewMetricsPanel cria o painel de métricas em estado inicial.
func NewMetricsPanel() *MetricsPanel {
	m := &MetricsPanel{
		kpiReduction: newKPITile("REDUÇÃO", 20),
		kpiEntropy:   newKPITile("ENTROPIA (SHANNON)", 20),
		kpiSize:      newKPITile("TAMANHO", 15),
		kpiSpeed:     newKPITile("VELOCIDADE", 20),
		barLayout:    &ratioBarLayout{fraction: 0},
		barLabel:     widget.NewLabel("Proporção comprimida: —"),
		detailOp:     newDetailLabel("Operação: —"),
		detailFile:   newDetailLabel("Arquivo: —"),
		detailTheory: newDetailLabel("Limite teórico: —"),
		detailOverhead: newDetailLabel("Overhead (cabeçalho + bits): —"),
	}

	track := canvas.NewRectangle(colorBarTrack)
	track.CornerRadius = 5
	m.barFill = canvas.NewRectangle(colorGreen)
	m.barFill.CornerRadius = 5
	m.barBox = container.New(m.barLayout, track, m.barFill)

	kpiGrid := container.NewGridWithColumns(2,
		m.kpiReduction.root,
		m.kpiEntropy.root,
		m.kpiSize.root,
		m.kpiSpeed.root,
	)

	header := widget.NewLabelWithStyle("Métricas e Entropia", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	detailsTitle := widget.NewLabelWithStyle("Detalhes Técnicos", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})

	content := container.NewVBox(
		header,
		kpiGrid,
		newSpacedSeparator(),
		m.barLabel,
		m.barBox,
		newSpacedSeparator(),
		detailsTitle,
		m.detailOp,
		m.detailFile,
		m.detailTheory,
		m.detailOverhead,
	)

	m.root = container.NewVScroll(container.NewPadded(content))
	return m
}

// Object retorna o widget raiz do painel.
func (m *MetricsPanel) Object() fyne.CanvasObject {
	return m.root
}

// ShowEncode preenche o painel com as métricas de uma compressão concluída.
func (m *MetricsPanel) ShowEncode(dstPath string, res huffman.EncodeResult) {
	m.detailOp.SetText(fmt.Sprintf("Operação: Compressão (%d símbolos)", res.Header.SymbolCount))
	m.detailFile.SetText(fmt.Sprintf("Saída: %s", filepath.Base(dstPath)))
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

	m.detailOp.SetText(fmt.Sprintf("Operação: Descompressão (CRC32 %#08x OK)", res.Header.CRC32))
	m.detailFile.SetText(fmt.Sprintf("Restaurado: %s (%d símbolos)", filepath.Base(res.OutputPath), res.Header.SymbolCount))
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
	// 1. KPI Redução + Cor da Barra Proporcional
	if origSize == 0 {
		m.kpiReduction.Set("0.00%", colorMuted, "Arquivo vazio")
		m.barLayout.fraction = 0
		m.barFill.FillColor = colorMuted
		m.barLabel.SetText("Proporção: arquivo vazio (apenas cabeçalho)")
	} else if reduction >= 0 {
		m.kpiReduction.Set(fmt.Sprintf("-%.2f%%", reduction), colorGreen, fmt.Sprintf("Taxa final: %.2f%%", ratio))
		m.barLayout.fraction = ratio / 100.0
		m.barFill.FillColor = colorGreen
		m.barLabel.SetText(fmt.Sprintf("Proporção comprimida: %.1f%% do original", ratio))
	} else {
		m.kpiReduction.Set(fmt.Sprintf("+%.2f%%", -reduction), colorRed, fmt.Sprintf("Aumentou (taxa: %.2f%%)", ratio))
		m.barLayout.fraction = 1.0
		m.barFill.FillColor = colorRed
		m.barLabel.SetText(fmt.Sprintf("Proporção comprimida: %.1f%% (maior que o original)", ratio))
	}
	m.barFill.Refresh()
	m.barBox.Refresh()

	// 2. KPI Entropia
	m.kpiEntropy.Set(fmt.Sprintf("%.2f b/B", entropy), colorCyan, fmt.Sprintf("Exata: %.4f / 8.0000", entropy))

	// 3. KPI Tamanho
	m.kpiSize.Set(
		fmt.Sprintf("%s → %s", formatBytes(origSize), formatBytes(compSize)),
		colorNeutralVal,
		fmt.Sprintf("%d → %d B", origSize, compSize),
	)

	// 4. KPI Velocidade
	m.kpiSpeed.Set(
		fmt.Sprintf("%.1f MiB/s", speedMBps),
		colorPurple,
		fmt.Sprintf("Tempo: %v", dur.Round(time.Microsecond)),
	)

	// 5. Detalhes Teórico vs Real
	overhead := float64(compSize) - theoryMin
	m.detailTheory.SetText(fmt.Sprintf("Teórico: %.1f B  |  Real: %d B", theoryMin, compSize))
	m.detailOverhead.SetText(fmt.Sprintf("Overhead (cabeçalho + bits): %+.1f B", overhead))
}

func newDetailLabel(text string) *widget.Label {
	lbl := widget.NewLabel(text)
	lbl.Wrapping = fyne.TextWrapWord
	return lbl
}

func newVSpacer(height float32) fyne.CanvasObject {
	r := canvas.NewRectangle(color.Transparent)
	r.SetMinSize(fyne.NewSize(0, height))
	return r
}

func newSpacedSeparator() fyne.CanvasObject {
	return container.NewVBox(
		newVSpacer(4),
		widget.NewSeparator(),
		newVSpacer(4),
	)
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