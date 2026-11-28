package huffman_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"testing"
	"testing/iotest"

	"huffcompressor/internal/huffman"
)

func buildRawHeader(magic string, origSize uint64, filename string, crc uint32, symCount uint16, entries []struct {
	sym  byte
	freq uint64
}) []byte {
	var buf []byte
	buf = append(buf, magic...)
	buf = binary.LittleEndian.AppendUint64(buf, origSize)
	buf = binary.LittleEndian.AppendUint16(buf, uint16(len(filename)))
	buf = append(buf, filename...)
	buf = binary.LittleEndian.AppendUint32(buf, crc)
	buf = binary.LittleEndian.AppendUint16(buf, symCount)
	for _, e := range entries {
		buf = append(buf, e.sym)
		buf = binary.AppendUvarint(buf, e.freq)
	}
	return buf
}

func TestHeaderRoundTrip(t *testing.T) {
	var allFreqs [256]uint64
	var allTotal uint64
	for b := 0; b < 256; b++ {
		var f uint64
		switch {
		case b < 100:
			f = uint64(b + 1) // 1 byte em uvarint
		case b < 200:
			f = uint64(b * 100) // 2-3 bytes em uvarint
		default:
			f = uint64(1)<<40 + uint64(b) // multi-byte grande em uvarint
		}
		allFreqs[b] = f
		allTotal += f
	}

	var singleFreqs [256]uint64
	singleFreqs['A'] = 100000

	cases := []struct {
		name           string
		header         huffman.Header
		wantSymCount   uint16
	}{
		{
			name: "empty_file",
			header: huffman.Header{
				OriginalSize: 0,
				Filename:     "vazio.txt",
				CRC32:        0,
				SymbolCount:  0,
			},
			wantSymCount: 0,
		},
		{
			name: "single_symbol",
			header: huffman.Header{
				OriginalSize: 100000,
				Filename:     "repetido.bin",
				CRC32:        0x12345678,
				SymbolCount:  1,
				Freqs:        singleFreqs,
			},
			wantSymCount: 1,
		},
		{
			name: "all_256_symbols_utf8_auto_count",
			header: huffman.Header{
				OriginalSize: allTotal,
				Filename:     "relatório_final.bin",
				CRC32:        0xDEADBEEF,
				SymbolCount:  0, // Deve ser auto-calculado por WriteHeader
				Freqs:        allFreqs,
			},
			wantSymCount: 256,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := huffman.WriteHeader(&buf, tc.header); err != nil {
				t.Fatalf("WriteHeader() error = %v", err)
			}

			got, err := huffman.ReadHeader(bytes.NewReader(buf.Bytes()))
			if err != nil {
				t.Fatalf("ReadHeader() error = %v", err)
			}

			if got.OriginalSize != tc.header.OriginalSize ||
				got.Filename != tc.header.Filename ||
				got.CRC32 != tc.header.CRC32 ||
				got.SymbolCount != tc.wantSymCount ||
				got.Freqs != tc.header.Freqs {
				t.Fatalf("ReadHeader() mismatch:\ngot  = %+v\nwant = %+v (SymbolCount=%d)",
					got, tc.header, tc.wantSymCount)
			}
		})
	}
}

func TestReadHeaderPreservesPayload(t *testing.T) {
	var freqs [256]uint64
	freqs['a'] = 3
	freqs['b'] = 5

	hdr := huffman.Header{
		OriginalSize: 8,
		Filename:     "sample.txt",
		CRC32:        0xAABBCCDD,
		SymbolCount:  2,
		Freqs:        freqs,
	}

	var buf bytes.Buffer
	if err := huffman.WriteHeader(&buf, hdr); err != nil {
		t.Fatalf("WriteHeader() error = %v", err)
	}
	payload := []byte{0xDE, 0xAD, 0xBE, 0xEF}
	buf.Write(payload)

	// iotest.OneByteReader não implementa io.ByteReader e força leitura via singleByteReader.
	r := iotest.OneByteReader(bytes.NewReader(buf.Bytes()))
	gotHdr, err := huffman.ReadHeader(r)
	if err != nil {
		t.Fatalf("ReadHeader() error = %v", err)
	}
	if gotHdr.Filename != hdr.Filename || gotHdr.OriginalSize != hdr.OriginalSize {
		t.Fatalf("header mismatch: got %+v", gotHdr)
	}

	rest, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("io.ReadAll(rest) error = %v", err)
	}
	if !bytes.Equal(rest, payload) {
		t.Fatalf("remaining payload = % X, want % X", rest, payload)
	}
}

func TestReadHeaderValidationErrors(t *testing.T) {
	type entry = struct {
		sym  byte
		freq uint64
	}

	cases := []struct {
		name    string
		raw     []byte
		wantErr error
	}{
		{
			name:    "wrong_magic_HUF2",
			raw:     buildRawHeader("HUF2", 0, "a.txt", 0, 0, nil),
			wantErr: huffman.ErrInvalidMagic,
		},
		{
			name:    "wrong_magic_ZIP",
			raw:     buildRawHeader("ZIP\x00", 0, "a.txt", 0, 0, nil),
			wantErr: huffman.ErrInvalidMagic,
		},
		{
			name:    "symbol_count_257",
			raw:     buildRawHeader(huffman.MagicHUF1, 0, "a.txt", 0, 257, nil),
			wantErr: huffman.ErrInvalidHeader,
		},
		{
			name:    "symbol_count_65535",
			raw:     buildRawHeader(huffman.MagicHUF1, 0, "a.txt", 0, 65535, nil),
			wantErr: huffman.ErrInvalidHeader,
		},
		{
			name: "symbols_decreasing_order",
			raw: buildRawHeader(huffman.MagicHUF1, 10, "a.txt", 0, 2, []entry{
				{sym: 10, freq: 5},
				{sym: 5, freq: 5},
			}),
			wantErr: huffman.ErrInvalidHeader,
		},
		{
			name: "symbols_duplicated",
			raw: buildRawHeader(huffman.MagicHUF1, 10, "a.txt", 0, 2, []entry{
				{sym: 10, freq: 5},
				{sym: 10, freq: 5},
			}),
			wantErr: huffman.ErrInvalidHeader,
		},
		{
			name: "zero_frequency_in_table",
			raw: buildRawHeader(huffman.MagicHUF1, 5, "a.txt", 0, 2, []entry{
				{sym: 'a', freq: 0},
				{sym: 'b', freq: 5},
			}),
			wantErr: huffman.ErrInvalidHeader,
		},
		{
			name: "sum_less_than_original_size",
			raw: buildRawHeader(huffman.MagicHUF1, 20, "a.txt", 0, 1, []entry{
				{sym: 'a', freq: 10},
			}),
			wantErr: huffman.ErrInvalidHeader,
		},
		{
			name: "sum_greater_than_original_size",
			raw: buildRawHeader(huffman.MagicHUF1, 5, "a.txt", 0, 1, []entry{
				{sym: 'a', freq: 10},
			}),
			wantErr: huffman.ErrInvalidHeader,
		},
		{
			name:    "zero_symbols_nonzero_original_size",
			raw:     buildRawHeader(huffman.MagicHUF1, 10, "a.txt", 0, 0, nil),
			wantErr: huffman.ErrInvalidHeader,
		},
		{
			name: "frequency_sum_uint64_overflow",
			raw: buildRawHeader(huffman.MagicHUF1, 2, "a.txt", 0, 2, []entry{
				{sym: 1, freq: math.MaxUint64/2 + 2},
				{sym: 2, freq: math.MaxUint64/2 + 2},
			}),
			wantErr: huffman.ErrInvalidHeader,
		},
		{
			name: "uvarint_overflow_in_table",
			raw: func() []byte {
				b := buildRawHeader(huffman.MagicHUF1, 1, "a.txt", 0, 1, nil)
				b = append(b, 'a')
				b = append(b, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01)
				return b
			}(),
			wantErr: huffman.ErrInvalidHeader,
		},
		{
			name:    "filename_empty",
			raw:     buildRawHeader(huffman.MagicHUF1, 0, "", 0, 0, nil),
			wantErr: huffman.ErrInvalidFilename,
		},
		{
			name:    "filename_dot",
			raw:     buildRawHeader(huffman.MagicHUF1, 0, ".", 0, 0, nil),
			wantErr: huffman.ErrInvalidFilename,
		},
		{
			name:    "filename_dotdot",
			raw:     buildRawHeader(huffman.MagicHUF1, 0, "..", 0, 0, nil),
			wantErr: huffman.ErrInvalidFilename,
		},
		{
			name:    "filename_path_traversal_posix",
			raw:     buildRawHeader(huffman.MagicHUF1, 0, "../secret.txt", 0, 0, nil),
			wantErr: huffman.ErrInvalidFilename,
		},
		{
			name:    "filename_subdir_posix",
			raw:     buildRawHeader(huffman.MagicHUF1, 0, "dir/file.txt", 0, 0, nil),
			wantErr: huffman.ErrInvalidFilename,
		},
		{
			name:    "filename_subdir_windows",
			raw:     buildRawHeader(huffman.MagicHUF1, 0, `dir\file.txt`, 0, 0, nil),
			wantErr: huffman.ErrInvalidFilename,
		},
		{
			name:    "filename_null_byte",
			raw:     buildRawHeader(huffman.MagicHUF1, 0, "bad\x00name.txt", 0, 0, nil),
			wantErr: huffman.ErrInvalidFilename,
		},
		{
			name:    "filename_invalid_utf8",
			raw:     buildRawHeader(huffman.MagicHUF1, 0, "\xff\xfe", 0, 0, nil),
			wantErr: huffman.ErrInvalidFilename,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := huffman.ReadHeader(bytes.NewReader(tc.raw))
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ReadHeader() err = %v, want errors.Is(_, %v)", err, tc.wantErr)
			}
		})
	}
}

func TestReadHeaderTruncated(t *testing.T) {
	var freqs [256]uint64
	freqs['x'] = 150
	freqs['y'] = 300

	var buf bytes.Buffer
	err := huffman.WriteHeader(&buf, huffman.Header{
		OriginalSize: 450,
		Filename:     "arquivo.txt",
		CRC32:        0x01020304,
		SymbolCount:  2,
		Freqs:        freqs,
	})
	if err != nil {
		t.Fatalf("WriteHeader() error = %v", err)
	}

	raw := buf.Bytes()
	for cut := 0; cut < len(raw); cut++ {
		_, err := huffman.ReadHeader(bytes.NewReader(raw[:cut]))
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("ReadHeader(raw[:%d/%d]) err = %v, want io.ErrUnexpectedEOF", cut, len(raw), err)
		}
	}
}

func TestWriteHeaderValidation(t *testing.T) {
	var buf bytes.Buffer

	if err := huffman.WriteHeader(&buf, huffman.Header{Filename: "../evil.txt"}); !errors.Is(err, huffman.ErrInvalidFilename) {
		t.Fatalf("WriteHeader(bad filename) err = %v, want ErrInvalidFilename", err)
	}

	var freqs [256]uint64
	freqs['a'] = 5
	if err := huffman.WriteHeader(&buf, huffman.Header{
		OriginalSize: 10,
		Filename:     "ok.txt",
		SymbolCount:  1,
		Freqs:        freqs,
	}); !errors.Is(err, huffman.ErrInvalidHeader) {
		t.Fatalf("WriteHeader(size mismatch) err = %v, want ErrInvalidHeader", err)
	}
}