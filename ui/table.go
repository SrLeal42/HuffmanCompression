package ui

import (
	"fmt"
	"sort"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"huffcompressor/internal/huffman"
)

type sortOrder int

const (
	sortByFreqDesc sortOrder = iota
	sortByFreqAsc
	sortBySymbolAsc
)

type symbolRow struct {
	symbol  byte
	freq    uint64
	percent float64
	bitLen  uint16
	codeStr string
}

// SymbolTable encapsula a widget.Table virtualizada para inspeção dos códigos de Huffman.
type SymbolTable struct {
	root     fyne.CanvasObject
	table    *widget.Table
	titleLbl *widget.Label

	btnFreqDesc *widget.Button
	btnFreqAsc  *widget.Button
	btnByteAsc  *widget.Button

	rows  []symbolRow
	order sortOrder
}

// NewSymbolTable cria a tabela de símbolos com controles de ordenação.
func NewSymbolTable() *SymbolTable {
	st := &SymbolTable{
		order:    sortByFreqDesc,
		titleLbl: widget.NewLabelWithStyle("Tabela de Símbolos (0)", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
	}

	st.table = widget.NewTable(
		func() (int, int) {
			return len(st.rows) + 1, 4
		},
		func() fyne.CanvasObject {
			lbl := widget.NewLabel("0x00 ('W')       ")
			lbl.TextStyle = fyne.TextStyle{Monospace: true}
			return lbl
		},
		func(id widget.TableCellID, cell fyne.CanvasObject) {
			lbl := cell.(*widget.Label)
			if id.Row == 0 {
				lbl.TextStyle = fyne.TextStyle{Bold: true}
				switch id.Col {
				case 0:
					lbl.SetText("Byte (Hex / Char)")
				case 1:
					lbl.SetText("Frequência (%)")
				case 2:
					lbl.SetText("Bits")
				case 3:
					lbl.SetText("Código Binário")
				}
				return
			}

			r := st.rows[id.Row-1]
			lbl.TextStyle = fyne.TextStyle{Monospace: true}
			switch id.Col {
			case 0:
				lbl.SetText(formatSymbolCell(r.symbol))
			case 1:
				lbl.SetText(fmt.Sprintf("%d (%.2f%%)", r.freq, r.percent))
			case 2:
				lbl.SetText(fmt.Sprintf("%d", r.bitLen))
			case 3:
				lbl.SetText(r.codeStr)
			}
		},
	)

	st.table.SetColumnWidth(0, 145)
	st.table.SetColumnWidth(1, 160)
	st.table.SetColumnWidth(2, 55)
	st.table.SetColumnWidth(3, 250)

	st.btnFreqDesc = widget.NewButton("Freq ↓", func() {
		st.setSortOrder(sortByFreqDesc)
	})
	st.btnFreqAsc = widget.NewButton("Freq ↑", func() {
		st.setSortOrder(sortByFreqAsc)
	})
	st.btnByteAsc = widget.NewButton("00→FF", func() {
		st.setSortOrder(sortBySymbolAsc)
	})
	st.updateSortButtons()

	toolbar := container.NewBorder(
		nil, nil,
		st.titleLbl,
		container.NewHBox(st.btnFreqDesc, st.btnFreqAsc, st.btnByteAsc),
	)

	st.root = container.NewPadded(
		container.NewBorder(
			container.NewVBox(toolbar, newSpacedSeparator()),
			nil, nil, nil,
			st.table,
		),
	)
	return st
}

// Object retorna o widget raiz da tabela.
func (st *SymbolTable) Object() fyne.CanvasObject {
	return st.root
}

// SetData reconstrói as linhas da tabela a partir do Header e da CodeTable.
func (st *SymbolTable) SetData(hdr huffman.Header, codes huffman.CodeTable) {
	rows := make([]symbolRow, 0, hdr.SymbolCount)
	for b := 0; b < huffman.MaxSymbolCount; b++ {
		freq := hdr.Freqs[b]
		if freq == 0 {
			continue
		}
		var pct float64
		if hdr.OriginalSize > 0 {
			pct = (float64(freq) / float64(hdr.OriginalSize)) * 100.0
		}
		code := codes[b]
		rows = append(rows, symbolRow{
			symbol:  byte(b),
			freq:    freq,
			percent: pct,
			bitLen:  code.BitLen,
			codeStr: code.String(),
		})
	}

	st.rows = rows
	st.titleLbl.SetText(fmt.Sprintf("Tabela de Símbolos (%d)", len(rows)))
	st.applySort()
	st.table.Refresh()
	st.table.ScrollToTop()
}

func (st *SymbolTable) setSortOrder(order sortOrder) {
	st.order = order
	st.updateSortButtons()
	st.applySort()
	st.table.Refresh()
	st.table.ScrollToTop()
}

func (st *SymbolTable) updateSortButtons() {
	st.btnFreqDesc.Importance = widget.MediumImportance
	st.btnFreqAsc.Importance = widget.MediumImportance
	st.btnByteAsc.Importance = widget.MediumImportance

	switch st.order {
	case sortByFreqAsc:
		st.btnFreqAsc.Importance = widget.HighImportance
	case sortBySymbolAsc:
		st.btnByteAsc.Importance = widget.HighImportance
	default:
		st.btnFreqDesc.Importance = widget.HighImportance
	}

	st.btnFreqDesc.Refresh()
	st.btnFreqAsc.Refresh()
	st.btnByteAsc.Refresh()
}

func (st *SymbolTable) applySort() {
	sort.Slice(st.rows, func(i, j int) bool {
		a, b := st.rows[i], st.rows[j]
		switch st.order {
		case sortByFreqAsc:
			if a.freq != b.freq {
				return a.freq < b.freq
			}
			return a.symbol < b.symbol
		case sortBySymbolAsc:
			return a.symbol < b.symbol
		default: // sortByFreqDesc
			if a.freq != b.freq {
				return a.freq > b.freq
			}
			return a.symbol < b.symbol
		}
	})
}

func formatSymbolCell(b byte) string {
	switch b {
	case '\n':
		return fmt.Sprintf("0x%02X ('\\n')", b)
	case '\r':
		return fmt.Sprintf("0x%02X ('\\r')", b)
	case '\t':
		return fmt.Sprintf("0x%02X ('\\t')", b)
	case ' ':
		return fmt.Sprintf("0x%02X (' ' esp)", b)
	default:
		if b >= 0x21 && b <= 0x7E {
			return fmt.Sprintf("0x%02X ('%c')", b, b)
		}
		return fmt.Sprintf("0x%02X (—)", b)
	}
}