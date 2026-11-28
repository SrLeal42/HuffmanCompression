package huffman

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
)

// BitWriter agrupa bits de comprimento variável em bytes (ordem MSB-first)
// utilizando um acumulador de 64 bits sobre um *bufio.Writer.
type BitWriter struct {
	bw    *bufio.Writer
	acc   uint64 // Bits acumulados nos nBits menos significativos
	nBits uint8  // Quantidade de bits válidos em acc (0..63)
}

// NewBitWriter cria um BitWriter sobre w com buffer de DefaultBufferSize (64 KB).
// Se w já for um *bufio.Writer, reutiliza a instância existente.
func NewBitWriter(w io.Writer) *BitWriter {
	if bw, ok := w.(*bufio.Writer); ok {
		return &BitWriter{bw: bw}
	}
	return &BitWriter{bw: bufio.NewWriterSize(w, DefaultBufferSize)}
}

// WriteBit escreve um único bit (0 se bit == 0, 1 se bit != 0) no fluxo.
func (w *BitWriter) WriteBit(bit uint8) error {
	if bit != 0 {
		return w.WriteBits(1, 1)
	}
	return w.WriteBits(0, 1)
}

// WriteBits escreve os nBits (0 <= nBits <= 64) menos significativos de bits,
// do mais significativo para o menos significativo (MSB-first).
// Retorna erro se nBits > 64.
func (w *BitWriter) WriteBits(bits uint64, nBits uint8) error {
	if nBits == 0 {
		return nil
	}
	if nBits > 64 {
		return errors.New("huffman: WriteBits nBits cannot exceed 64")
	}
	if nBits < 64 {
		bits &= (uint64(1) << nBits) - 1
	}

	if w.nBits+nBits < 64 {
		w.acc = (w.acc << nBits) | bits
		w.nBits += nBits
		return nil
	}

	// Preenche os bits que faltam para fechar 64 bits no acumulador.
	space := 64 - w.nBits
	rem := nBits - space

	var full uint64
	if space == 64 {
		full = bits
	} else {
		full = (w.acc << space) | (bits >> rem)
	}

	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], full)
	if _, err := w.bw.Write(buf[:]); err != nil {
		return err
	}

	if rem == 0 {
		w.acc = 0
		w.nBits = 0
	} else {
		w.acc = bits & ((uint64(1) << rem) - 1)
		w.nBits = rem
	}
	return nil
}

// WriteCode escreve um Code da tabela de Huffman.
// Utiliza o fast path (c.Fast) quando c.BitLen <= 64 e o slice c.Bits quando c.BitLen > 64.
// Para códigos de 0 bits (ex.: árvore de símbolo único), é no-op e retorna nil.
func (w *BitWriter) WriteCode(c Code) error {
	if !c.Present {
		return errors.New("huffman: cannot write absent symbol code")
	}
	if c.BitLen == 0 {
		return nil
	}
	if c.BitLen <= 64 {
		return w.WriteBits(c.Fast, uint8(c.BitLen))
	}

	fullBytes := int(c.BitLen) / 8
	for i := 0; i < fullBytes; i++ {
		if err := w.WriteBits(uint64(c.Bits[i]), 8); err != nil {
			return err
		}
	}
	remBits := uint8(c.BitLen % 8)
	if remBits > 0 {
		tail := uint64(c.Bits[fullBytes] >> (8 - remBits))
		if err := w.WriteBits(tail, remBits); err != nil {
			return err
		}
	}
	return nil
}

// Flush descarrega todos os bytes completos pendentes no acumulador,
// preenche o último byte parcial (se houver) com bits 0 à direita (LSB),
// zera o acumulador e executa Flush() no bufio.Writer subjacente.
func (w *BitWriter) Flush() error {
	for w.nBits >= 8 {
		b := byte(w.acc >> (w.nBits - 8))
		if err := w.bw.WriteByte(b); err != nil {
			return err
		}
		w.nBits -= 8
		if w.nBits == 0 {
			w.acc = 0
		} else {
			w.acc &= (uint64(1) << w.nBits) - 1
		}
	}

	if w.nBits > 0 {
		b := byte((w.acc & ((uint64(1) << w.nBits) - 1)) << (8 - w.nBits))
		if err := w.bw.WriteByte(b); err != nil {
			return err
		}
		w.acc = 0
		w.nBits = 0
	}

	return w.bw.Flush()
}

// BitReader lê bits individualmente (ordem MSB-first) a partir de um *bufio.Reader.
type BitReader struct {
	br    *bufio.Reader
	curr  byte  // Último byte lido do stream
	nBits uint8 // Quantidade de bits ainda não consumidos em curr (0..8)
}

// NewBitReader cria um BitReader sobre r com buffer de DefaultBufferSize (64 KB).
// Se r já for um *bufio.Reader, reutiliza a instância existente.
func NewBitReader(r io.Reader) *BitReader {
	if br, ok := r.(*bufio.Reader); ok {
		return &BitReader{br: br}
	}
	return &BitReader{br: bufio.NewReaderSize(r, DefaultBufferSize)}
}

// ReadBit lê e retorna o próximo bit (0 ou 1) em ordem MSB-first.
// Se o reader subjacente retornar io.EOF, ReadBit retorna io.ErrUnexpectedEOF,
// pois o decoder controla o término exato via OriginalSize.
func (r *BitReader) ReadBit() (uint8, error) {
	if r.nBits == 0 {
		b, err := r.br.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return 0, io.ErrUnexpectedEOF
			}
			return 0, err
		}
		r.curr = b
		r.nBits = 8
	}

	r.nBits--
	return (r.curr >> r.nBits) & 1, nil
}

// ReadBits lê nBits (0 <= nBits <= 64) em ordem MSB-first e os retorna
// nos nBits menos significativos de um uint64.
// Retorna erro se nBits > 64 ou io.ErrUnexpectedEOF se o stream terminar antes.
func (r *BitReader) ReadBits(nBits uint8) (uint64, error) {
	if nBits == 0 {
		return 0, nil
	}
	if nBits > 64 {
		return 0, errors.New("huffman: ReadBits nBits cannot exceed 64")
	}

	var acc uint64
	for i := uint8(0); i < nBits; i++ {
		bit, err := r.ReadBit()
		if err != nil {
			return 0, err
		}
		acc = (acc << 1) | uint64(bit)
	}
	return acc, nil
}