package ui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"huffcompressor/internal/huffman"
)

const maxDisplayedPathRunes = 40

// AppUI gerencia o estado e os widgets principais da interface gráfica.
type AppUI struct {
	win fyne.Window

	srcPath string
	dstDir  string

	btnSrcPath  *widget.Button
	btnDstPath  *widget.Button
	btnCompress *widget.Button
	btnDecode   *widget.Button

	actionsRow  *fyne.Container
	loadingRow  *fyne.Container
	progressBar *widget.ProgressBar
	statusLabel *widget.Label

	metricsPanel *MetricsPanel
	symbolTable  *SymbolTable
}

// NewAppUI constrói a árvore de widgets da aplicação e a associa à janela fornecida.
func NewAppUI(win fyne.Window) *AppUI {
	u := &AppUI{
		win: win,
	}

	u.btnSrcPath = widget.NewButtonWithIcon("Selecionar arquivo...", theme.FileIcon(), u.openFileDialog)
	u.btnSrcPath.Alignment = widget.ButtonAlignLeading

	u.btnDstPath = widget.NewButtonWithIcon("Selecionar pasta de destino...", theme.FolderOpenIcon(), u.openFolderDialog)
	u.btnDstPath.Alignment = widget.ButtonAlignLeading

	u.btnCompress = widget.NewButton("Comprimir para .huff", u.handleCompress)
	u.btnCompress.Importance = widget.HighImportance

	u.btnDecode = widget.NewButton("Descomprimir .huff", u.handleDecode)
	u.btnDecode.Importance = widget.MediumImportance

	u.progressBar = widget.NewProgressBar()
	u.progressBar.Min = 0
	u.progressBar.Max = 1
	u.progressBar.SetValue(0)

	u.statusLabel = widget.NewLabel("")

	u.actionsRow = container.NewGridWithColumns(2, u.btnCompress, u.btnDecode)
	u.loadingRow = container.NewBorder(nil, nil, u.statusLabel, nil, u.progressBar)
	u.loadingRow.Hide()

	u.metricsPanel = NewMetricsPanel()
	u.symbolTable = NewSymbolTable()

	return u
}

// Root retorna o fyne.CanvasObject raiz para ser instalado em win.SetContent.
func (u *AppUI) Root() fyne.CanvasObject {
	srcGroup := container.NewBorder(
		nil, nil,
		widget.NewLabelWithStyle("Origem:", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		nil,
		u.btnSrcPath,
	)
	dstGroup := container.NewBorder(
		nil, nil,
		widget.NewLabelWithStyle("Destino:", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		nil,
		u.btnDstPath,
	)

	pathsRow := container.NewGridWithColumns(2, srcGroup, dstGroup)
	actionSlot := container.NewStack(u.actionsRow, u.loadingRow)

	titleTxt := canvas.NewText("Compressão Huffman", colorNeutralVal)
	titleTxt.TextSize = 20
	titleTxt.TextStyle = fyne.TextStyle{Bold: true}

	subtitleTxt := canvas.NewText("Compressor binário estático · formato .huff (HUF1)", colorMuted)
	subtitleTxt.TextSize = 12

	headerBlock := container.NewVBox(
		titleTxt,
		subtitleTxt,
		newVSpacer(4),
	)

	topBar := container.NewVBox(
		headerBlock,
		pathsRow,
		actionSlot,
		newSpacedSeparator(),
	)

	bodySplit := container.NewHSplit(
		u.metricsPanel.Object(),
		u.symbolTable.Object(),
	)
	bodySplit.SetOffset(0.39)

	return container.NewPadded(
		container.NewBorder(topBar, nil, nil, nil, bodySplit),
	)
}

func (u *AppUI) openFileDialog() {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil {
			u.showFriendlyError(err)
			return
		}
		if r == nil {
			return
		}
		path := r.URI().Path()
		_ = r.Close()

		u.setSourcePath(path)
		if strings.TrimSpace(u.dstDir) == "" {
			u.setDestDir(filepath.Dir(path))
		}
	}, u.win)

	d.Resize(fyne.NewSize(820, 520))
	d.Show()
}

func (u *AppUI) openFolderDialog() {
	d := dialog.NewFolderOpen(func(uri fyne.ListableURI, err error) {
		if err != nil {
			u.showFriendlyError(err)
			return
		}
		if uri == nil {
			return
		}
		u.setDestDir(uri.Path())
	}, u.win)

	d.Resize(fyne.NewSize(820, 520))
	d.Show()
}

func (u *AppUI) setSourcePath(path string) {
	u.srcPath = path
	u.btnSrcPath.SetText(truncatePathLeft(path, maxDisplayedPathRunes))
	u.updateActionHighlight(path)
}

func (u *AppUI) setDestDir(dir string) {
	u.dstDir = dir
	u.btnDstPath.SetText(truncatePathLeft(dir, maxDisplayedPathRunes))
}

func (u *AppUI) updateActionHighlight(path string) {
	isHuff := strings.EqualFold(filepath.Ext(path), ".huff")
	if !isHuff {
		if _, err := huffman.InspectFile(path); err == nil {
			isHuff = true
		}
	}

	if isHuff {
		u.btnDecode.Importance = widget.HighImportance
		u.btnCompress.Importance = widget.MediumImportance
	} else {
		u.btnCompress.Importance = widget.HighImportance
		u.btnDecode.Importance = widget.MediumImportance
	}
	u.btnCompress.Refresh()
	u.btnDecode.Refresh()
}

func (u *AppUI) setBusy(busy bool, msg string) {
	if busy {
		u.btnSrcPath.Disable()
		u.btnDstPath.Disable()
		u.statusLabel.SetText(msg)
		u.actionsRow.Hide()
		u.loadingRow.Show()
	} else {
		u.loadingRow.Hide()
		u.actionsRow.Show()
		u.btnSrcPath.Enable()
		u.btnDstPath.Enable()
	}
}

func (u *AppUI) validatePaths() (string, string, error) {
	srcPath := strings.TrimSpace(u.srcPath)
	dstDir := strings.TrimSpace(u.dstDir)

	if srcPath == "" {
		return "", "", errors.New("selecione um arquivo de entrada")
	}
	if dstDir == "" {
		return "", "", errors.New("selecione uma pasta de destino")
	}

	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		return "", "", fmt.Errorf("não foi possível acessar o arquivo de entrada: %w", err)
	}
	if srcInfo.IsDir() {
		return "", "", fmt.Errorf("o caminho de entrada %q é um diretório, não um arquivo", srcPath)
	}

	dstInfo, err := os.Stat(dstDir)
	if err != nil {
		return "", "", fmt.Errorf("não foi possível acessar a pasta de destino: %w", err)
	}
	if !dstInfo.IsDir() {
		return "", "", fmt.Errorf("o destino %q precisa ser uma pasta válida", dstDir)
	}

	return srcPath, dstDir, nil
}

func (u *AppUI) handleCompress() {
	srcPath, dstDir, err := u.validatePaths()
	if err != nil {
		u.showFriendlyError(err)
		return
	}

	dstPath := filepath.Join(dstDir, filepath.Base(srcPath)+".huff")
	if isSameFile(srcPath, dstPath) {
		u.showFriendlyError(huffman.ErrSameFile)
		return
	}

	u.confirmIfExists(dstPath, func() {
		u.runCompressAsync(srcPath, dstPath)
	})
}

func (u *AppUI) handleDecode() {
	srcPath, dstDir, err := u.validatePaths()
	if err != nil {
		u.showFriendlyError(err)
		return
	}

	hdr, err := huffman.InspectFile(srcPath)
	if err != nil {
		u.showFriendlyError(err)
		return
	}

	dstPath := filepath.Join(dstDir, filepath.Base(hdr.Filename))
	if isSameFile(srcPath, dstPath) {
		u.showFriendlyError(huffman.ErrSameFile)
		return
	}

	u.confirmIfExists(dstPath, func() {
		u.runDecodeAsync(srcPath, dstDir)
	})
}

func (u *AppUI) confirmIfExists(dstPath string, onProceed func()) {
	info, err := os.Stat(dstPath)
	if err == nil {
		if info.IsDir() {
			u.showFriendlyError(fmt.Errorf("o destino %q é um diretório existente", dstPath))
			return
		}
		msg := fmt.Sprintf("O arquivo de destino já existe:\n%s\n\nDeseja sobrescrevê-lo?", dstPath)
		dialog.ShowConfirm("Confirmar Sobrescrita", msg, func(ok bool) {
			if ok {
				onProceed()
			}
		}, u.win)
		return
	}
	onProceed()
}

func (u *AppUI) runCompressAsync(srcPath, dstPath string) {
	u.progressBar.SetValue(0)
	u.setBusy(true, "Comprimindo...")

	go func() {
		res, err := huffman.EncodeFile(srcPath, dstPath, u.makeProgressCallback())
		fyne.Do(func() {
			u.setBusy(false, "")
			if err != nil {
				u.progressBar.SetValue(0)
				u.showFriendlyError(err)
				return
			}
			u.progressBar.SetValue(1)
			u.metricsPanel.ShowEncode(dstPath, res)
			u.symbolTable.SetData(res.Header, res.Codes)
		})
	}()
}

func (u *AppUI) runDecodeAsync(srcPath, dstDir string) {
	u.progressBar.SetValue(0)
	u.setBusy(true, "Descomprimindo e verificando CRC32...")

	go func() {
		res, err := huffman.DecodeFile(srcPath, dstDir, u.makeProgressCallback())
		fyne.Do(func() {
			u.setBusy(false, "")
			if err != nil {
				u.progressBar.SetValue(0)
				u.showFriendlyError(err)
				return
			}
			u.progressBar.SetValue(1)
			u.metricsPanel.ShowDecode(srcPath, res)
			u.symbolTable.SetData(res.Header, res.Codes)
		})
	}()
}

func (u *AppUI) makeProgressCallback() huffman.ProgressFunc {
	var lastUpdate time.Time
	return func(done, total int64) {
		now := time.Now()
		isMilestone := done == 0 || done >= total
		if !isMilestone && now.Sub(lastUpdate) < 25*time.Millisecond {
			return
		}
		lastUpdate = now

		var ratio float64
		if total <= 0 {
			ratio = 1.0
		} else {
			ratio = float64(done) / float64(total)
			if ratio < 0 {
				ratio = 0
			} else if ratio > 1 {
				ratio = 1
			}
		}

		fyne.Do(func() {
			u.progressBar.SetValue(ratio)
		})
	}
}

func (u *AppUI) showFriendlyError(err error) {
	dialog.ShowError(errors.New(formatUserError(err)), u.win)
}

func truncatePathLeft(p string, maxRunes int) string {
	clean := filepath.ToSlash(strings.TrimSpace(p))
	runes := []rune(clean)
	if len(runes) <= maxRunes || maxRunes < 6 {
		return clean
	}
	return "..." + string(runes[len(runes)-(maxRunes-3):])
}

func isSameFile(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA == nil && errB == nil && absA == absB {
		return true
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

func formatUserError(err error) string {
	switch {
	case errors.Is(err, huffman.ErrInvalidMagic):
		return "Arquivo inválido: assinatura 'HUF1' não encontrada no cabeçalho."
	case errors.Is(err, huffman.ErrInvalidFilename):
		return "Cabeçalho inválido: o nome original armazenado no arquivo .huff é inseguro ou malformado."
	case errors.Is(err, huffman.ErrInvalidHeader):
		return fmt.Sprintf("Cabeçalho .huff corrompido ou inconsistente.\nDetalhes: %v", err)
	case errors.Is(err, huffman.ErrCRCMismatch):
		return "Erro de integridade (CRC32): os dados descomprimidos não conferem com o checksum original.\nO arquivo temporário foi removido com segurança."
	case errors.Is(err, huffman.ErrSameFile):
		return "Operação bloqueada: o arquivo de destino não pode sobrescrever o próprio arquivo de origem."
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "Arquivo corrompido ou truncado: fim de arquivo inesperado antes de concluir a leitura."
	default:
		return fmt.Sprintf("Ocorreu um erro durante a operação:\n%v", err)
	}
}