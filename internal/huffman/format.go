package huffman

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// MagicHUF1 identifica a versão 1 do formato de arquivo comprimido (.huff).
const MagicHUF1 = "HUF1"

// MaxSymbolCount é o número máximo de símbolos distintos possíveis (bytes 0x00..0xFF).
const MaxSymbolCount = 256

// Erros sentinela exportados para inspeção via errors.Is nos testes e na GUI.
var (
	ErrInvalidMagic    = errors.New("huffman: invalid magic number (expected HUF1)")
	ErrInvalidHeader   = errors.New("huffman: invalid or corrupted header")
	ErrInvalidFilename = errors.New("huffman: invalid or unsafe filename in header")
)

// Header representa os metadados serializados no início de um arquivo .huff (versão HUF1).
type Header struct {
	OriginalSize uint64      // Tamanho original do arquivo em bytes
	Filename     string      // Nome base original do arquivo (UTF-8, sem diretórios)
	CRC32        uint32      // Checksum CRC32 (IEEE) dos dados originais
	SymbolCount  uint16      // Quantidade de símbolos com frequência > 0 (0 a 256)
	Freqs        [256]uint64 // Tabela de frequências por byte
}

// ValidateFilename verifica se o nome de arquivo armazenado no cabeçalho é seguro:
// não vazio, UTF-8 válido, sem separadores ('/' ou '\'), sem byte nulo,
// diferente de "." e "..", e idêntico a filepath.Base(name).
func ValidateFilename(name string) error {
	if len(name) == 0 || len(name) > math.MaxUint16 {
		return fmt.Errorf("%w: filename length %d out of range", ErrInvalidFilename, len(name))
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("%w: filename is not valid UTF-8", ErrInvalidFilename)
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("%w: filename contains forbidden characters", ErrInvalidFilename)
	}
	if name == "." || name == ".." {
		return fmt.Errorf("%w: relative path entry %q is not allowed", ErrInvalidFilename, name)
	}
	if filepath.Base(name) != name {
		return fmt.Errorf("%w: filename %q must be a base name without volume or directory", ErrInvalidFilename, name)
	}
	return nil
}

// Validate verifica a consistência completa do Header (Filename, SymbolCount <= 256,
// contagem real de símbolos com Freqs[b] > 0 igual a SymbolCount, e soma das frequências
// sem overflow igual a OriginalSize).
func (h *Header) Validate() error {
	if h == nil {
		return fmt.Errorf("%w: nil header", ErrInvalidHeader)
	}
	if err := ValidateFilename(h.Filename); err != nil {
		return err
	}
	if h.SymbolCount > MaxSymbolCount {
		return fmt.Errorf("%w: symbol count %d exceeds %d", ErrInvalidHeader, h.SymbolCount, MaxSymbolCount)
	}

	var actualCount uint16
	var totalFreq uint64
	for _, freq := range h.Freqs {
		if freq == 0 {
			continue
		}
		actualCount++
		if math.MaxUint64-totalFreq < freq {
			return fmt.Errorf("%w: frequency sum overflow", ErrInvalidHeader)
		}
		totalFreq += freq
	}

	if h.SymbolCount != actualCount {
		return fmt.Errorf("%w: symbol count (%d) != non-zero symbols (%d)", ErrInvalidHeader, h.SymbolCount, actualCount)
	}
	if totalFreq != h.OriginalSize {
		return fmt.Errorf("%w: frequency sum (%d) != original size (%d)", ErrInvalidHeader, totalFreq, h.OriginalSize)
	}
	return nil
}

// WriteHeader valida e serializa o cabeçalho HUF1 em w usando little-endian para campos
// fixos e uvarint para as frequências dos símbolos presentes (em ordem crescente 0..255).
// Nota: WriteHeader auto-calcula h.SymbolCount se este estiver zerado mas houver frequências,
// ou valida se já estiver preenchido.
func WriteHeader(w io.Writer, h Header) error {
	if w == nil {
		return errors.New("huffman: nil writer")
	}

	if h.SymbolCount == 0 {
		for _, freq := range h.Freqs {
			if freq > 0 {
				h.SymbolCount++
			}
		}
	}

	if err := h.Validate(); err != nil {
		return err
	}

	buf := make([]byte, 0, 20+len(h.Filename)+int(h.SymbolCount)*4)
	buf = append(buf, MagicHUF1...)
	buf = binary.LittleEndian.AppendUint64(buf, h.OriginalSize)
	buf = binary.LittleEndian.AppendUint16(buf, uint16(len(h.Filename)))
	buf = append(buf, h.Filename...)
	buf = binary.LittleEndian.AppendUint32(buf, h.CRC32)
	buf = binary.LittleEndian.AppendUint16(buf, h.SymbolCount)

	for b := 0; b < MaxSymbolCount; b++ {
		if h.Freqs[b] == 0 {
			continue
		}
		buf = append(buf, byte(b))
		buf = binary.AppendUvarint(buf, h.Freqs[b])
	}

	n, err := w.Write(buf)
	if err != nil {
		return err
	}
	if n != len(buf) {
		return io.ErrShortWrite
	}
	return nil
}

type singleByteReader struct {
	r   io.Reader
	buf [1]byte
}

func (s *singleByteReader) ReadByte() (byte, error) {
	_, err := io.ReadFull(s.r, s.buf[:])
	if errors.Is(err, io.EOF) {
		return 0, io.ErrUnexpectedEOF
	}
	return s.buf[0], err
}

func readExact(r io.Reader, buf []byte) error {
	_, err := io.ReadFull(r, buf)
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

// ReadHeader lê e valida defensivamente um cabeçalho HUF1 a partir de r.
// Não lê nenhum byte além do final do cabeçalho (preservando o início do payload comprimido).
// Qualquer truncamento durante a leitura retorna io.ErrUnexpectedEOF.
func ReadHeader(r io.Reader) (Header, error) {
	if r == nil {
		return Header{}, errors.New("huffman: nil reader")
	}

	var magic [4]byte
	if err := readExact(r, magic[:]); err != nil {
		return Header{}, err
	}
	if string(magic[:]) != MagicHUF1 {
		return Header{}, fmt.Errorf("%w: got %q", ErrInvalidMagic, magic[:])
	}

	var fixedHead [10]byte // OriginalSize (8) + FilenameLength (2)
	if err := readExact(r, fixedHead[:]); err != nil {
		return Header{}, err
	}

	var h Header
	h.OriginalSize = binary.LittleEndian.Uint64(fixedHead[0:8])
	filenameLen := binary.LittleEndian.Uint16(fixedHead[8:10])
	if filenameLen == 0 {
		return Header{}, fmt.Errorf("%w: empty filename", ErrInvalidFilename)
	}

	nameBuf := make([]byte, filenameLen)
	if err := readExact(r, nameBuf); err != nil {
		return Header{}, err
	}
	h.Filename = string(nameBuf)
	if err := ValidateFilename(h.Filename); err != nil {
		return Header{}, err
	}

	var fixedTail [6]byte // CRC32 (4) + SymbolCount (2)
	if err := readExact(r, fixedTail[:]); err != nil {
		return Header{}, err
	}
	h.CRC32 = binary.LittleEndian.Uint32(fixedTail[0:4])
	h.SymbolCount = binary.LittleEndian.Uint16(fixedTail[4:6])
	if h.SymbolCount > MaxSymbolCount {
		return Header{}, fmt.Errorf("%w: symbol count %d exceeds %d", ErrInvalidHeader, h.SymbolCount, MaxSymbolCount)
	}

	var br io.ByteReader
	if existingBR, ok := r.(io.ByteReader); ok {
		br = existingBR
	} else {
		br = &singleByteReader{r: r}
	}

	var totalFreq uint64
	var prevSym byte
	for i := uint16(0); i < h.SymbolCount; i++ {
		sym, err := br.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return Header{}, io.ErrUnexpectedEOF
			}
			return Header{}, err
		}
		if i > 0 && sym <= prevSym {
			return Header{}, fmt.Errorf("%w: symbols not in strictly increasing order (%d after %d)", ErrInvalidHeader, sym, prevSym)
		}
		prevSym = sym

		freq, err := binary.ReadUvarint(br)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return Header{}, io.ErrUnexpectedEOF
			}
			if strings.Contains(err.Error(), "overflow") {
				return Header{}, fmt.Errorf("%w: malformed uvarint frequency: %v", ErrInvalidHeader, err)
			}
			return Header{}, err
		}
		if freq == 0 {
			return Header{}, fmt.Errorf("%w: symbol %d has zero frequency", ErrInvalidHeader, sym)
		}
		if math.MaxUint64-totalFreq < freq {
			return Header{}, fmt.Errorf("%w: frequency sum overflow", ErrInvalidHeader)
		}
		totalFreq += freq
		h.Freqs[sym] = freq
	}

	if totalFreq != h.OriginalSize {
		return Header{}, fmt.Errorf("%w: frequency sum (%d) != original size (%d)", ErrInvalidHeader, totalFreq, h.OriginalSize)
	}

	return h, nil
}