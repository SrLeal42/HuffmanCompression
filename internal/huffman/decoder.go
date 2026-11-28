package huffman

import (
	"bufio"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Erros sentinela específicos da etapa de decodificação e escrita segura.
var (
	ErrCRCMismatch = errors.New("huffman: CRC32 checksum mismatch (corrupted data)")
	ErrSameFile    = errors.New("huffman: destination path cannot be the same as source path")
)

// DecodeResult reúne os metadados e métricas obtidos após descomprimir um arquivo .huff.
type DecodeResult struct {
	Header         Header        // Cabeçalho HUF1 lido e validado
	Codes          CodeTable     // Tabela de códigos reconstruída (para exibição na GUI)
	OutputPath     string        // Caminho final gravado (preenchido por DecodeFile)
	OriginalSize   uint64        // Quantidade de bytes restaurados
	CompressedSize uint64        // Total de bytes lidos da fonte comprimida
	Entropy        float64       // Entropia de Shannon calculada da tabela de frequências
	Duration       time.Duration // Tempo total de descompressão
}

// SpeedMBps retorna a velocidade em MiB/s baseada em OriginalSize e Duration.
func (r DecodeResult) SpeedMBps() float64 {
	secs := r.Duration.Seconds()
	if r.OriginalSize == 0 || secs <= 0 {
		return 0
	}
	return (float64(r.OriginalSize) / (1024.0 * 1024.0)) / secs
}

type countingReader struct {
	r io.Reader
	n uint64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += uint64(n)
	return n, err
}

func ensureNotSameFile(srcPath, dstPath string) error {
	srcAbs, err := filepath.Abs(srcPath)
	if err != nil {
		return err
	}
	dstAbs, err := filepath.Abs(dstPath)
	if err != nil {
		return err
	}
	if srcAbs == dstAbs {
		return ErrSameFile
	}

	srcInfo, errSrc := os.Stat(srcAbs)
	dstInfo, errDst := os.Stat(dstAbs)
	if errSrc == nil && errDst == nil && os.SameFile(srcInfo, dstInfo) {
		return ErrSameFile
	}
	return nil
}

// InspectFile lê e valida apenas o cabeçalho HUF1 de um arquivo .huff em disco.
func InspectFile(srcPath string) (Header, error) {
	if srcPath == "" {
		return Header{}, errors.New("huffman: source path must not be empty")
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return Header{}, err
	}
	defer f.Close()

	return ReadHeader(f)
}

// DecodeStream descomprime um fluxo HUF1 de src para dst validando o cabeçalho e o CRC32 final.
// Em caso de falha de CRC, retorna ErrCRCMismatch (use DecodeFile para atomicidade em disco).
func DecodeStream(src io.Reader, dst io.Writer, onProgress ProgressFunc) (DecodeResult, error) {
	if src == nil {
		return DecodeResult{}, errors.New("huffman: nil source reader")
	}
	if dst == nil {
		return DecodeResult{}, errors.New("huffman: nil destination writer")
	}

	start := time.Now()
	cr := &countingReader{r: src}

	hdr, err := ReadHeader(cr)
	if err != nil {
		return DecodeResult{}, err
	}

	root := BuildTree(hdr.Freqs)
	codes := GenerateCodes(root)
	total := int64(hdr.OriginalSize)
	reportProgress(onProgress, 0, total)

	if hdr.OriginalSize > 0 && root == nil {
		return DecodeResult{}, fmt.Errorf("%w: nil Huffman tree for non-empty payload", ErrInvalidHeader)
	}

	crc := crc32.NewIEEE()
	outBuf := bufio.NewWriterSize(dst, DefaultBufferSize)

	if hdr.OriginalSize > 0 && hdr.SymbolCount == 1 {
		fillBuf := make([]byte, DefaultBufferSize)
		for i := range fillBuf {
			fillBuf[i] = root.Symbol
		}

		var written uint64
		for written < hdr.OriginalSize {
			n := DefaultBufferSize
			if rem := hdr.OriginalSize - written; rem < uint64(n) {
				n = int(rem)
			}
			part := fillBuf[:n]
			if _, err := outBuf.Write(part); err != nil {
				return DecodeResult{}, err
			}
			_, _ = crc.Write(part)
			written += uint64(n)
			if written < hdr.OriginalSize {
				reportProgress(onProgress, int64(written), total)
			}
		}
	} else if hdr.OriginalSize > 0 {
		br := NewBitReader(cr)
		chunk := make([]byte, 0, DefaultBufferSize)
		var decoded uint64

		for decoded < hdr.OriginalSize {
			curr := root
			for !curr.IsLeaf {
				bit, err := br.ReadBit()
				if err != nil {
					return DecodeResult{}, err
				}
				if bit == 0 {
					curr = curr.Left
				} else {
					curr = curr.Right
				}
				if curr == nil {
					return DecodeResult{}, fmt.Errorf("%w: unexpected nil tree node", ErrInvalidHeader)
				}
			}

			chunk = append(chunk, curr.Symbol)
			decoded++

			if len(chunk) == DefaultBufferSize || decoded == hdr.OriginalSize {
				if _, err := outBuf.Write(chunk); err != nil {
					return DecodeResult{}, err
				}
				_, _ = crc.Write(chunk)
				chunk = chunk[:0]
				if decoded < hdr.OriginalSize {
					reportProgress(onProgress, int64(decoded), total)
				}
			}
		}
	}

	if err := outBuf.Flush(); err != nil {
		return DecodeResult{}, err
	}

	if crc.Sum32() != hdr.CRC32 {
		return DecodeResult{}, fmt.Errorf("%w: got %#08x, want %#08x", ErrCRCMismatch, crc.Sum32(), hdr.CRC32)
	}

	reportProgress(onProgress, total, total)

	return DecodeResult{
		Header:         hdr,
		Codes:          codes,
		OriginalSize:   hdr.OriginalSize,
		CompressedSize: cr.n,
		Entropy:        ShannonEntropy(hdr.Freqs, hdr.OriginalSize),
		Duration:       time.Since(start),
	}, nil
}

// DecodeFile descomprime srcPath dentro de dstDir restaurando o nome original sanitizado do cabeçalho.
// Grava em arquivo temporário e só executa os.Rename após validar o CRC32.
func DecodeFile(srcPath, dstDir string, onProgress ProgressFunc) (DecodeResult, error) {
	if srcPath == "" || dstDir == "" {
		return DecodeResult{}, errors.New("huffman: source path and destination directory must not be empty")
	}

	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		return DecodeResult{}, err
	}
	if srcInfo.IsDir() {
		return DecodeResult{}, fmt.Errorf("huffman: source %q is a directory", srcPath)
	}

	hdr, err := InspectFile(srcPath)
	if err != nil {
		return DecodeResult{}, err
	}

	dstPath := filepath.Join(dstDir, filepath.Base(hdr.Filename))
	if err := ensureNotSameFile(srcPath, dstPath); err != nil {
		return DecodeResult{}, err
	}

	srcFile, err := os.Open(srcPath)
	if err != nil {
		return DecodeResult{}, err
	}
	defer func() {
		if srcFile != nil {
			_ = srcFile.Close()
		}
	}()

	tmpFile, err := os.CreateTemp(dstDir, ".hufftmp-*")
	if err != nil {
		return DecodeResult{}, err
	}
	tmpPath := tmpFile.Name()
	committed := false
	defer func() {
		if !committed {
			if tmpFile != nil {
				_ = tmpFile.Close()
			}
			_ = os.Remove(tmpPath)
		}
	}()

	res, err := DecodeStream(srcFile, tmpFile, onProgress)
	if err != nil {
		return DecodeResult{}, err
	}

	if err := tmpFile.Close(); err != nil {
		tmpFile = nil
		return DecodeResult{}, err
	}
	tmpFile = nil

	if err := srcFile.Close(); err != nil {
		srcFile = nil
		return DecodeResult{}, err
	}
	srcFile = nil

	if err := os.Rename(tmpPath, dstPath); err != nil {
		return DecodeResult{}, err
	}
	committed = true

	res.OutputPath = dstPath
	res.CompressedSize = uint64(srcInfo.Size())
	return res, nil
}