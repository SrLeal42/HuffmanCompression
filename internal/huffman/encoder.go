package huffman

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// ProgressFunc recebe o progresso de operações de compressão ou descompressão em bytes.
type ProgressFunc func(done, total int64)

// EncodeResult reúne métricas, cabeçalho e códigos gerados durante a compressão.
type EncodeResult struct {
	Header              Header        // Metadados gravados no cabeçalho HUF1
	Codes               CodeTable     // Tabela de códigos gerada (para exibição na GUI)
	OriginalSize        uint64        // Tamanho original em bytes
	CompressedSize      uint64        // Tamanho total gerado em bytes (cabeçalho + payload)
	Entropy             float64       // Entropia de Shannon (bits/byte)
	TheoreticalMinBytes float64       // Limite teórico mínimo em bytes
	Duration            time.Duration // Tempo total de compressão
}

// CompressionRatio retorna (CompressedSize / OriginalSize) * 100, ou 0 se OriginalSize == 0.
func (r EncodeResult) CompressionRatio() float64 {
	if r.OriginalSize == 0 {
		return 0
	}
	return (float64(r.CompressedSize) / float64(r.OriginalSize)) * 100.0
}

// ReductionPercent retorna 100 - CompressionRatio(), ou 0 se OriginalSize == 0.
func (r EncodeResult) ReductionPercent() float64 {
	if r.OriginalSize == 0 {
		return 0
	}
	return 100.0 - r.CompressionRatio()
}

// SpeedMBps retorna a velocidade em MiB/s baseada em OriginalSize e Duration.
func (r EncodeResult) SpeedMBps() float64 {
	secs := r.Duration.Seconds()
	if r.OriginalSize == 0 || secs <= 0 {
		return 0
	}
	return (float64(r.OriginalSize) / (1024.0 * 1024.0)) / secs
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func reportProgress(fn ProgressFunc, done, total int64) {
	if fn != nil {
		fn(done, total)
	}
}

// EncodeStream comprime src em dst no formato HUF1 em duas passagens (streaming O(1) em RAM),
// registrando origFilename (nome base) no cabeçalho.
func EncodeStream(src io.ReadSeeker, dst io.Writer, origFilename string, onProgress ProgressFunc) (EncodeResult, error) {
	if src == nil {
		return EncodeResult{}, errors.New("huffman: nil source reader")
	}
	if dst == nil {
		return EncodeResult{}, errors.New("huffman: nil destination writer")
	}
	if err := ValidateFilename(origFilename); err != nil {
		return EncodeResult{}, err
	}

	start := time.Now()

	origSizeSigned, err := src.Seek(0, io.SeekEnd)
	if err != nil {
		return EncodeResult{}, err
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return EncodeResult{}, err
	}

	estimatedTotal := origSizeSigned * 2
	reportProgress(onProgress, 0, estimatedTotal)

	// Passagem 1: frequências, tamanho exato e CRC32.
	scan, err := ScanReader(src)
	if err != nil {
		return EncodeResult{}, err
	}

	totalWork := int64(scan.OriginalSize) * 2
	reportProgress(onProgress, int64(scan.OriginalSize), totalWork)

	hdr := Header{
		OriginalSize: scan.OriginalSize,
		Filename:     origFilename,
		CRC32:        scan.CRC32,
		SymbolCount:  scan.SymbolCount,
		Freqs:        scan.Freqs,
	}

	root := BuildTree(scan.Freqs)
	codes := GenerateCodes(root)

	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return EncodeResult{}, err
	}

	cw := &countingWriter{w: dst}
	if err := WriteHeader(cw, hdr); err != nil {
		return EncodeResult{}, err
	}

	// Passagem 2: codificação bit a bit quando há >= 2 símbolos distintos.
	bw := NewBitWriter(cw)
	if scan.OriginalSize > 0 && scan.SymbolCount > 1 {
		buf := make([]byte, DefaultBufferSize)
		var encodedBytes int64
		origTotal := int64(scan.OriginalSize)

		for {
			n, readErr := src.Read(buf)
			if n > 0 {
				for _, b := range buf[:n] {
					if err := bw.WriteCode(codes[b]); err != nil {
						return EncodeResult{}, err
					}
				}
				encodedBytes += int64(n)
				if encodedBytes < origTotal {
					reportProgress(onProgress, origTotal+encodedBytes, totalWork)
				}
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				return EncodeResult{}, readErr
			}
		}
	}

	if err := bw.Flush(); err != nil {
		return EncodeResult{}, err
	}

	reportProgress(onProgress, totalWork, totalWork)

	entropy := ShannonEntropy(scan.Freqs, scan.OriginalSize)
	return EncodeResult{
		Header:              hdr,
		Codes:               codes,
		OriginalSize:        scan.OriginalSize,
		CompressedSize:      uint64(cw.n),
		Entropy:             entropy,
		TheoreticalMinBytes: TheoreticalMinBytes(entropy, scan.OriginalSize),
		Duration:            time.Since(start),
	}, nil
}

// EncodeFile comprime srcPath para dstPath de forma atômica via arquivo temporário
// no diretório de destino, impedindo sobrescrita do arquivo de origem.
func EncodeFile(srcPath, dstPath string, onProgress ProgressFunc) (EncodeResult, error) {
	if srcPath == "" || dstPath == "" {
		return EncodeResult{}, errors.New("huffman: source and destination paths must not be empty")
	}
	if err := ensureNotSameFile(srcPath, dstPath); err != nil {
		return EncodeResult{}, err
	}

	srcFile, err := os.Open(srcPath)
	if err != nil {
		return EncodeResult{}, err
	}
	defer func() {
		if srcFile != nil {
			_ = srcFile.Close()
		}
	}()

	srcInfo, err := srcFile.Stat()
	if err != nil {
		return EncodeResult{}, err
	}
	if srcInfo.IsDir() {
		return EncodeResult{}, fmt.Errorf("huffman: source %q is a directory", srcPath)
	}

	dstDir := filepath.Dir(dstPath)
	tmpFile, err := os.CreateTemp(dstDir, ".hufftmp-*")
	if err != nil {
		return EncodeResult{}, err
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

	res, err := EncodeStream(srcFile, tmpFile, filepath.Base(srcPath), onProgress)
	if err != nil {
		return EncodeResult{}, err
	}

	if err := tmpFile.Close(); err != nil {
		tmpFile = nil
		return EncodeResult{}, err
	}
	tmpFile = nil

	if err := srcFile.Close(); err != nil {
		srcFile = nil
		return EncodeResult{}, err
	}
	srcFile = nil

	if err := os.Rename(tmpPath, dstPath); err != nil {
		return EncodeResult{}, err
	}
	committed = true

	return res, nil
}