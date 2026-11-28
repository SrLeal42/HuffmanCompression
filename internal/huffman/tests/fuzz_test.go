package huffman_test

import (
	"bytes"
	"errors"
	"testing"

	"huffcompressor/internal/huffman"
)

type limitedWriter struct {
	remaining int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if len(p) > l.remaining {
		return 0, errors.New("fuzz output limit exceeded")
	}
	l.remaining -= len(p)
	return len(p), nil
}

func FuzzRoundTrip(f *testing.F) {
	seeds := [][]byte{
		{},
		{0x00},
		{0xFF},
		bytes.Repeat([]byte{'A'}, 1024),
		[]byte("abracadabra"),
		[]byte("Texto UTF-8 com acentuação: çãõéíóú!"),
		func() []byte {
			b := make([]byte, 256)
			for i := range b {
				b[i] = byte(i)
			}
			return b
		}(),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		var encoded bytes.Buffer
		if _, err := huffman.EncodeStream(bytes.NewReader(data), &encoded, "fuzz.bin", nil); err != nil {
			t.Fatalf("EncodeStream() error = %v", err)
		}

		var decoded bytes.Buffer
		if _, err := huffman.DecodeStream(bytes.NewReader(encoded.Bytes()), &decoded, nil); err != nil {
			t.Fatalf("DecodeStream() error = %v", err)
		}

		if !bytes.Equal(decoded.Bytes(), data) {
			t.Fatalf("round-trip mismatch: got %d bytes, want %d bytes", decoded.Len(), len(data))
		}
	})
}

func FuzzDecode(f *testing.F) {
	var validEmpty, validSingle, validText bytes.Buffer
	_, _ = huffman.EncodeStream(bytes.NewReader(nil), &validEmpty, "vazio.bin", nil)
	_, _ = huffman.EncodeStream(bytes.NewReader(bytes.Repeat([]byte{'K'}, 64)), &validSingle, "unico.bin", nil)
	_, _ = huffman.EncodeStream(bytes.NewReader([]byte("huffman fuzz seed")), &validText, "texto.txt", nil)

	f.Add([]byte{})
	f.Add([]byte("HUF1"))
	f.Add([]byte("HUF2\x00\x00\x00"))
	f.Add(validEmpty.Bytes())
	f.Add(validSingle.Bytes())
	f.Add(validText.Bytes())

	f.Fuzz(func(t *testing.T, data []byte) {
		// Limita a saída a 1 MiB para impedir loop longo caso o fuzzer mutile um
		// cabeçalho SymbolCount=1 válido com OriginalSize gigantesco.
		lw := &limitedWriter{remaining: 1 << 20}
		_, _ = huffman.DecodeStream(bytes.NewReader(data), lw, nil)
	})
}