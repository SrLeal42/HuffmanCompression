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
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"

	"huffcompressor/internal/huffman"
)

// AppUI gerencia o estado e os widgets principais da interface gráfica.
type AppUI struct {
	win fyne.Window

	srcEntry *widget.Entry
	dstEntry *widget.Entry

	btnPickAny  *widget.Button
	btnPickHuff *widget.Button
	btnPickDir  *widget.Button
	btnCompress *widget.Button
	btnDecode   *widget.Button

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

	u.srcEntry = widget.NewEntry()
	u.srcEntry.SetPlaceHolder("Caminho do arquivo a comprimir ou arquivo .huff...")

	u.dstEntry = widget.NewEntry()
	u.dstEntry.SetPlaceHolder("Diretório onde o arquivo gerado será salvo...")

	u.btnPickAny = widget.NewButton("Arquivo...", func() {
		u.openFileDialog(false)
	})
	u.btnPickHuff = widget.NewButton("Arquivo .huff...", func() {
		u.openFileDialog(true)
	})
	u.btnPickDir = widget.NewButton("Pasta...", func() {
		u.openFolderDialog()
	})

	u.btnCompress = widget.NewButton("Comprimir para .huff", u.handleCompress)
	u.btnCompress.Importance = widget.HighImportance

	u.btnDecode = widget.NewButton("Descomprimir .huff", u.handleDecode)
	u.btnDecode.Importance = widget.HighImportance

	u.progressBar = widget.NewProgressBar()
	u.progressBar.Min = 0
	u.progressBar.Max = 1
	u.progressBar.SetValue(0)

	u.statusLabel = widget.NewLabel("Pronto.")
	u.statusLabel.Wrapping = fyne.TextWrapWord

	u.metricsPanel = NewMetricsPanel()
	u.symbolTable = NewSymbolTable()

	return u
}

// Root retorna o fyne.CanvasObject raiz para ser instalado em win.SetContent.
func (u *AppUI) Root() fyne.CanvasObject {
	srcRow := container.NewBorder(
		nil, nil, nil,
		container.NewHBox(u.btnPickAny, u.btnPickHuff),
		u.srcEntry,
	)
	dstRow := container.NewBorder(
		nil, nil, nil,
		u.btnPickDir,
		u.dstEntry,
	)

	selectionCard := widget.NewCard(
		"Arquivos",
		"Escolha o arquivo de origem e a pasta de destino",
		container.NewVBox(
			widget.NewLabel("Arquivo de entrada:"),
			srcRow,
			widget.NewLabel("Pasta de destino:"),
			dstRow,
		),
	)

	actionsRow := container.NewGridWithColumns(2, u.btnCompress, u.btnDecode)

	progressSection := container.NewVBox(
		actionsRow,
		u.progressBar,
		u.statusLabel,
	)

	top := container.NewVBox(selectionCard, progressSection, u.metricsPanel.Object())
	return container.NewPadded(
		container.NewBorder(top, nil, nil, nil, u.symbolTable.Object()),
	)
}

func (u *AppUI) openFileDialog(onlyHuff bool) {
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

		u.srcEntry.SetText(path)
		if strings.TrimSpace(u.dstEntry.Text) == "" {
			u.dstEntry.SetText(filepath.Dir(path))
		}
	}, u.win)

	if onlyHuff {
		d.SetFilter(storage.NewExtensionFileFilter([]string{".huff"}))
	}
	d.Resize(fyne.NewSize(760, 500))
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
		u.dstEntry.SetText(uri.Path())
	}, u.win)

	d.Resize(fyne.NewSize(760, 500))
	d.Show()
}

func (u *AppUI) setBusy(busy bool, msg string) {
	if busy {
		u.srcEntry.Disable()
		u.dstEntry.Disable()
		u.btnPickAny.Disable()
		u.btnPickHuff.Disable()
		u.btnPickDir.Disable()
		u.btnCompress.Disable()
		u.btnDecode.Disable()
	} else {
		u.srcEntry.Enable()
		u.dstEntry.Enable()
		u.btnPickAny.Enable()
		u.btnPickHuff.Enable()
		u.btnPickDir.Enable()
		u.btnCompress.Enable()
		u.btnDecode.Enable()
	}
	u.statusLabel.SetText(msg)
}

func (u *AppUI) validatePaths() (string, string, error) {
	srcPath := strings.TrimSpace(u.srcEntry.Text)
	dstDir := strings.TrimSpace(u.dstEntry.Text)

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
	u.setBusy(true, "Comprimindo arquivo...")
	u.progressBar.SetValue(0)

	go func() {
		res, err := huffman.EncodeFile(srcPath, dstPath, u.makeProgressCallback())
		fyne.Do(func() {
			if err != nil {
				u.progressBar.SetValue(0)
				u.setBusy(false, "Falha na compressão.")
				u.showFriendlyError(err)
				return
			}
			u.progressBar.SetValue(1)
			u.setBusy(false, fmt.Sprintf("Compressão concluída: %s", filepath.Base(dstPath)))
			u.showEncodeSummary(dstPath, res)
		})
	}()
}

func (u *AppUI) runDecodeAsync(srcPath, dstDir string) {
	u.setBusy(true, "Descomprimindo arquivo e verificando CRC32...")
	u.progressBar.SetValue(0)

	go func() {
		res, err := huffman.DecodeFile(srcPath, dstDir, u.makeProgressCallback())
		fyne.Do(func() {
			if err != nil {
				u.progressBar.SetValue(0)
				u.setBusy(false, "Falha na descompressão.")
				u.showFriendlyError(err)
				return
			}
			u.progressBar.SetValue(1)
			u.setBusy(false, fmt.Sprintf("Descompressão concluída: %s", filepath.Base(res.OutputPath)))
			u.showDecodeSummary(srcPath, res)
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

func (u *AppUI) showEncodeSummary(dstPath string, res huffman.EncodeResult) {
	u.metricsPanel.ShowEncode(dstPath, res)
	u.symbolTable.SetData(res.Header, res.Codes)
}

func (u *AppUI) showDecodeSummary(srcPath string, res huffman.DecodeResult) {
	u.metricsPanel.ShowDecode(srcPath, res)
	u.symbolTable.SetData(res.Header, res.Codes)
}

func (u *AppUI) showFriendlyError(err error) {
	dialog.ShowError(errors.New(formatUserError(err)), u.win)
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