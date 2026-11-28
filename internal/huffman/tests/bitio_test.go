package huffman_test

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"testing"

	"huffcompressor/internal/huffman"
)

func TestBitWriterMSBAndPadding(t *testing.T) {
	var buf bytes.Buffer
	bw := huffman.NewBitWriter(&buf)

	for _, bit := range []uint8{1, 0, 1} {
		if err := bw.WriteBit(bit); err != nil {
			t.Fatalf("WriteBit(%d) error = %v", bit, err)
		}
	}
	if err := bw.Flush(); err != nil {
		t.Fatalf("Flush() error = %v", err)
	}

	got := buf.Bytes()
	want := []byte{0b10100000} // 0xA0
	if !bytes.Equal(got, want) {
		t.Fatalf("bytes = %08b, want %08b", got, want)
	}

	br := huffman.NewBitReader(bytes.NewReader(got))
	var bits [8]uint8
	for i := 0; i < 8; i++ {
		b, err := br.ReadBit()
		if err != nil {
			t.Fatalf("ReadBit() at %d error = %v", i, err)
		}
		bits[i] = b
	}

	wantBits := [8]uint8{1, 0, 1, 0, 0, 0, 0, 0}
	if bits != wantBits {
		t.Fatalf("read bits = %v, want %v", bits, wantBits)
	}
}

func TestBitIOAccumulatorBoundaries(t *testing.T) {
	type chunk struct {
		val   uint64
		nBits uint8
	}

	cases := []struct {
		name   string
		chunks []chunk
	}{
		{
			name: "63_plus_1",
			chunks: []chunk{
				{val: (uint64(1) << 62) | 0x1555555555555555, nBits: 63},
				{val: 1, nBits: 1},
			},
		},
		{
			name: "63_plus_2",
			chunks: []chunk{
				{val: 0x7FFFFFFFFFFFFFFF, nBits: 63},
				{val: 0b10, nBits: 2},
			},
		},
		{
			name: "32_plus_32",
			chunks: []chunk{
				{val: 0xDEADBEEF, nBits: 32},
				{val: 0xCAFEBABE, nBits: 32},
			},
		},
		{
			name: "64_plus_64",
			chunks: []chunk{
				{val: 0x0123456789ABCDEF, nBits: 64},
				{val: 0xFEDCBA9876543210, nBits: 64},
			},
		},
		{
			name: "mixed_17_29_31_55",
			chunks: []chunk{
				{val: 0x1A2B3, nBits: 17},
				{val: 0x1FFFFFFF, nBits: 29},
				{val: 0x55AA55AA, nBits: 31},
				{val: 0x7F123456789ABC, nBits: 55},
			},
		},
		{
			name: "dirty_upper_bits_masked",
			chunks: []chunk{
				{val: 0xFFFFFFFFFFFFFFFF, nBits: 5},
				{val: 0xFFFFFFFFFFFFFFF0, nBits: 4},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			bw := huffman.NewBitWriter(bufio.NewWriter(&buf))

			for i, ch := range tc.chunks {
				if err := bw.WriteBits(ch.val, ch.nBits); err != nil {
					t.Fatalf("chunk %d WriteBits error = %v", i, err)
				}
			}
			if err := bw.Flush(); err != nil {
				t.Fatalf("Flush error = %v", err)
			}

			// Round-trip via ReadBits
			brBits := huffman.NewBitReader(bufio.NewReader(bytes.NewReader(buf.Bytes())))
			for i, ch := range tc.chunks {
				got, err := brBits.ReadBits(ch.nBits)
				if err != nil {
					t.Fatalf("chunk %d ReadBits(%d) error = %v", i, ch.nBits, err)
				}
				want := ch.val
				if ch.nBits < 64 {
					want &= (uint64(1) << ch.nBits) - 1
				}
				if got != want {
					t.Fatalf("chunk %d ReadBits(%d) = %#x, want %#x", i, ch.nBits, got, want)
				}
			}

			// Round-trip bit a bit via ReadBit
			brBit := huffman.NewBitReader(bytes.NewReader(buf.Bytes()))
			for i, ch := range tc.chunks {
				want := ch.val
				if ch.nBits < 64 {
					want &= (uint64(1) << ch.nBits) - 1
				}
				for pos := int(ch.nBits) - 1; pos >= 0; pos-- {
					bit, err := brBit.ReadBit()
					if err != nil {
						t.Fatalf("chunk %d bit %d ReadBit error = %v", i, pos, err)
					}
					wantBit := uint8((want >> uint(pos)) & 1)
					if bit != wantBit {
						t.Fatalf("chunk %d bit %d = %d, want %d", i, pos, bit, wantBit)
					}
				}
			}
		})
	}
}

func TestBitIOFibonacciCodesOver64Bits(t *testing.T) {
	const count = 80
	var freqs [256]uint64
	freqs[0] = 1
	freqs[1] = 1
	for i := 2; i < count; i++ {
		freqs[i] = freqs[i-1] + freqs[i-2]
	}

	root := huffman.BuildTree(freqs)
	table := huffman.GenerateCodes(root)

	var buf bytes.Buffer
	bw := huffman.NewBitWriter(&buf)
	for sym := 0; sym < count; sym++ {
		if err := bw.WriteCode(table[sym]); err != nil {
			t.Fatalf("WriteCode(%d) error = %v", sym, err)
		}
	}
	if err := bw.Flush(); err != nil {
		t.Fatalf("Flush() error = %v", err)
	}

	br := huffman.NewBitReader(bytes.NewReader(buf.Bytes()))
	for wantSym := 0; wantSym < count; wantSym++ {
		curr := root
		for !curr.IsLeaf {
			bit, err := br.ReadBit()
			if err != nil {
				t.Fatalf("decoding symbol %d ReadBit error = %v", wantSym, err)
			}
			if bit == 0 {
				curr = curr.Left
			} else {
				curr = curr.Right
			}
		}
		if curr.Symbol != byte(wantSym) {
			t.Fatalf("decoded symbol = %d, want %d", curr.Symbol, wantSym)
		}
	}
}

func TestBitWriterZeroBitCodeAndEmptyFlush(t *testing.T) {
	var freqs [256]uint64
	freqs['X'] = 10
	table := huffman.GenerateCodes(huffman.BuildTree(freqs))

	var buf bytes.Buffer
	bw := huffman.NewBitWriter(&buf)
	if err := bw.WriteCode(table['X']); err != nil {
		t.Fatalf("WriteCode(single) error = %v", err)
	}
	if err := bw.WriteBits(0xFF, 0); err != nil {
		t.Fatalf("WriteBits(..., 0) error = %v", err)
	}
	if err := bw.Flush(); err != nil {
		t.Fatalf("Flush() error = %v", err)
	}

	if buf.Len() != 0 {
		t.Fatalf("buf.Len() = %d, want 0", buf.Len())
	}
}

func TestBitReaderUnexpectedEOF(t *testing.T) {
	brEmpty := huffman.NewBitReader(bytes.NewReader(nil))
	if _, err := brEmpty.ReadBit(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("empty ReadBit err = %v, want io.ErrUnexpectedEOF", err)
	}

	brOneByte := huffman.NewBitReader(bytes.NewReader([]byte{0xFF}))
	for i := 0; i < 8; i++ {
		if _, err := brOneByte.ReadBit(); err != nil {
			t.Fatalf("ReadBit %d error = %v", i, err)
		}
	}
	if _, err := brOneByte.ReadBit(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("exhausted ReadBit err = %v, want io.ErrUnexpectedEOF", err)
	}

	brShort := huffman.NewBitReader(bytes.NewReader([]byte{0xAA}))
	if _, err := brShort.ReadBits(16); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("ReadBits(16) on 1 byte err = %v, want io.ErrUnexpectedEOF", err)
	}

	v, err := brEmpty.ReadBits(0)
	if err != nil || v != 0 {
		t.Fatalf("ReadBits(0) = (%d, %v), want (0, nil)", v, err)
	}
}

func TestBitIOValidationErrors(t *testing.T) {
	var buf bytes.Buffer
	bw := huffman.NewBitWriter(&buf)

	if err := bw.WriteBits(1, 65); err == nil {
		t.Fatal("WriteBits(1, 65) expected error, got nil")
	}
	if err := bw.WriteCode(huffman.Code{Present: false}); err == nil {
		t.Fatal("WriteCode(absent) expected error, got nil")
	}

	br := huffman.NewBitReader(bytes.NewReader([]byte{0x00}))
	if _, err := br.ReadBits(65); err == nil {
		t.Fatal("ReadBits(65) expected error, got nil")
	}
}