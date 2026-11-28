package huffman_test

import (
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"huffcompressor/internal/huffman"
)

func TestCodecStreamRoundTrip(t *testing.T) {
	all256 := make([]byte, 0, 256*8)
	for rep := 0; rep < 8; rep++ {
		for b := 0; b < 256; b++ {
			all256 = append(all256, byte(b))
		}
	}

	rng := rand.New(rand.NewPCG(42, 99))
	randomData := make([]byte, 32*1024)
	for i := range randomData {
		randomData[i] = byte(rng.Uint32())
	}

	multiChunkText := bytes.Repeat(
		[]byte("Compressão de Huffman em Go — estudo de entropia, bits e estruturas de dados.\n"),
		2500, // > 190 KB (cruza múltiplos buffers de 64 KB)
	)

	cases := []struct {
		name string
		data []byte
	}{
		{name: "empty", data: nil},
		{name: "single_byte", data: []byte{'A'}},
		{name: "single_symbol_repeated", data: bytes.Repeat([]byte{'Z'}, 100_000)},
		{name: "all_256_bytes", data: all256},
		{name: "random_bytes", data: randomData},
		{name: "multiblock_utf8_text", data: multiChunkText},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var compressed bytes.Buffer
			var encProg [][2]int64
			encRes, err := huffman.EncodeStream(
				bytes.NewReader(tc.data),
				&compressed,
				"amostra.bin",
				func(done, total int64) {
					encProg = append(encProg, [2]int64{done, total})
				},
			)
			if err != nil {
				t.Fatalf("EncodeStream() error = %v", err)
			}
			if encRes.OriginalSize != uint64(len(tc.data)) {
				t.Fatalf("OriginalSize = %d, want %d", encRes.OriginalSize, len(tc.data))
			}
			if encRes.CompressedSize != uint64(compressed.Len()) {
				t.Fatalf("CompressedSize = %d, want %d", encRes.CompressedSize, compressed.Len())
			}
			assertMonotonicProgress(t, encProg, int64(len(tc.data))*2)

			// Caso de 1 símbolo único não deve gravar bytes de payload além do cabeçalho.
			if tc.name == "single_symbol_repeated" {
				var hdrOnly bytes.Buffer
				if err := huffman.WriteHeader(&hdrOnly, encRes.Header); err != nil {
					t.Fatalf("WriteHeader() error = %v", err)
				}
				if compressed.Len() != hdrOnly.Len() {
					t.Fatalf("single-symbol compressed len = %d, want header-only %d", compressed.Len(), hdrOnly.Len())
				}
			}

			var restored bytes.Buffer
			var decProg [][2]int64
			decRes, err := huffman.DecodeStream(
				bytes.NewReader(compressed.Bytes()),
				&restored,
				func(done, total int64) {
					decProg = append(decProg, [2]int64{done, total})
				},
			)
			if err != nil {
				t.Fatalf("DecodeStream() error = %v", err)
			}
			if decRes.OriginalSize != uint64(len(tc.data)) {
				t.Fatalf("DecodeResult.OriginalSize = %d, want %d", decRes.OriginalSize, len(tc.data))
			}
			assertMonotonicProgress(t, decProg, int64(len(tc.data)))

			if !bytes.Equal(restored.Bytes(), tc.data) {
				t.Fatalf("round-trip mismatch: got %d bytes, want %d bytes", restored.Len(), len(tc.data))
			}
		})
	}
}

func TestCodecFileRoundTripAndAtomicCleanup(t *testing.T) {
	tmp := t.TempDir()
	origName := "relatório_estudo.txt"
	srcPath := filepath.Join(tmp, origName)
	huffPath := filepath.Join(tmp, "saida.huff")
	outDir := filepath.Join(tmp, "restaurado")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}

	payload := bytes.Repeat([]byte("Dados de teste para compressão atômica em disco.\n"), 3000)
	if err := os.WriteFile(srcPath, payload, 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	encRes, err := huffman.EncodeFile(srcPath, huffPath, nil)
	if err != nil {
		t.Fatalf("EncodeFile() error = %v", err)
	}
	if encRes.Header.Filename != origName {
		t.Fatalf("Header.Filename = %q, want %q", encRes.Header.Filename, origName)
	}
	if encRes.ReductionPercent() <= 0 {
		t.Fatalf("expected positive reduction on repetitive text, got %.2f%%", encRes.ReductionPercent())
	}

	inspected, err := huffman.InspectFile(huffPath)
	if err != nil {
		t.Fatalf("InspectFile() error = %v", err)
	}
	if inspected.Filename != origName || inspected.OriginalSize != uint64(len(payload)) {
		t.Fatalf("InspectFile() mismatch: %+v", inspected)
	}

	decRes, err := huffman.DecodeFile(huffPath, outDir, nil)
	if err != nil {
		t.Fatalf("DecodeFile() error = %v", err)
	}

	wantOutPath := filepath.Join(outDir, origName)
	if decRes.OutputPath != wantOutPath {
		t.Fatalf("OutputPath = %q, want %q", decRes.OutputPath, wantOutPath)
	}

	gotBytes, err := os.ReadFile(wantOutPath)
	if err != nil {
		t.Fatalf("ReadFile(restored) error = %v", err)
	}
	if !bytes.Equal(gotBytes, payload) {
		t.Fatal("restored file content mismatch")
	}

	// Corrompe 1 bit no payload de um arquivo com códigos de 8 bits exatos (sem padding)
	// para garantir detecção de CRC32 e remoção do arquivo temporário em outDir.
	uniform := make([]byte, 0, 256*4)
	for rep := 0; rep < 4; rep++ {
		for b := 0; b < 256; b++ {
			uniform = append(uniform, byte(b))
		}
	}
	uniformSrc := filepath.Join(tmp, "uniforme.bin")
	uniformHuff := filepath.Join(tmp, "uniforme.huff")
	if err := os.WriteFile(uniformSrc, uniform, 0o644); err != nil {
		t.Fatalf("WriteFile(uniform) error = %v", err)
	}
	if _, err := huffman.EncodeFile(uniformSrc, uniformHuff, nil); err != nil {
		t.Fatalf("EncodeFile(uniform) error = %v", err)
	}

	raw, err := os.ReadFile(uniformHuff)
	if err != nil {
		t.Fatalf("ReadFile(uniform.huff) error = %v", err)
	}
	raw[len(raw)-1] ^= 0x01
	corruptHuff := filepath.Join(tmp, "corrompido.huff")
	if err := os.WriteFile(corruptHuff, raw, 0o644); err != nil {
		t.Fatalf("WriteFile(corrompido) error = %v", err)
	}

	corruptOutDir := filepath.Join(tmp, "corrupt_out")
	if err := os.MkdirAll(corruptOutDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(corruptOutDir) error = %v", err)
	}
	if _, err := huffman.DecodeFile(corruptHuff, corruptOutDir, nil); !errors.Is(err, huffman.ErrCRCMismatch) {
		t.Fatalf("DecodeFile(corrupt) err = %v, want ErrCRCMismatch", err)
	}

	entries, err := os.ReadDir(corruptOutDir)
	if err != nil {
		t.Fatalf("ReadDir(corruptOutDir) error = %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected clean directory after CRC failure, found %d entries", len(entries))
	}
}

func TestCodecSameFileProtection(t *testing.T) {
	tmp := t.TempDir()
	filePath := filepath.Join(tmp, "mesmo.txt")
	if err := os.WriteFile(filePath, []byte("abc"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	if _, err := huffman.EncodeFile(filePath, filePath, nil); !errors.Is(err, huffman.ErrSameFile) {
		t.Fatalf("EncodeFile(same) err = %v, want ErrSameFile", err)
	}

	// Caso DecodeFile: arquivo .huff cujo Filename no header colide com o próprio nome do .huff no mesmo diretório.
	src := filepath.Join(tmp, "alvo.huff")
	if err := os.WriteFile(src, []byte("conteudo"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	var buf bytes.Buffer
	if _, err := huffman.EncodeStream(strings.NewReader("conteudo"), &buf, "alvo.huff", nil); err != nil {
		t.Fatalf("EncodeStream() error = %v", err)
	}
	if err := os.WriteFile(src, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("WriteFile(.huff) error = %v", err)
	}

	if _, err := huffman.DecodeFile(src, tmp, nil); !errors.Is(err, huffman.ErrSameFile) {
		t.Fatalf("DecodeFile(same) err = %v, want ErrSameFile", err)
	}
}

func TestCodecTruncatedPayloadError(t *testing.T) {
	var encoded bytes.Buffer
	_, err := huffman.EncodeStream(strings.NewReader("abracadabra!"), &encoded, "abra.txt", nil)
	if err != nil {
		t.Fatalf("EncodeStream() error = %v", err)
	}

	raw := encoded.Bytes()
	truncated := raw[:len(raw)-1]
	_, err = huffman.DecodeStream(bytes.NewReader(truncated), io.Discard, nil)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("DecodeStream(truncated) err = %v, want io.ErrUnexpectedEOF", err)
	}
}

func assertMonotonicProgress(t *testing.T, events [][2]int64, wantTotal int64) {
	t.Helper()
	if len(events) == 0 {
		t.Fatal("expected at least one progress event")
	}

	var prevDone int64 = -1
	for i, ev := range events {
		done, total := ev[0], ev[1]
		if done < prevDone {
			t.Fatalf("progress decreased at %d: %d < %d", i, done, prevDone)
		}
		if done > total {
			t.Fatalf("progress exceeded total at %d: %d > %d", i, done, total)
		}
		prevDone = done
	}

	last := events[len(events)-1]
	if last[0] != wantTotal || last[1] != wantTotal {
		t.Fatalf("final progress = (%d, %d), want (%d, %d)", last[0], last[1], wantTotal, wantTotal)
	}
}