package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

const (
	testAccountA = "0123456789abcdef0123456789abcdef"
	testAccountB = "fedcba9876543210fedcba9876543210"
)

func mustPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{
		color.RGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xff},
		color.RGBA{R: 0xab, G: 0xcd, B: 0xef, A: 0xff},
	})
	if w > 0 && h > 0 {
		img.SetColorIndex(0, 0, 1)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode(%dx%d): %v", w, h, err)
	}
	return buf.Bytes()
}

func mustPNGWithChunk(t *testing.T, w, h int, chunkType string, data []byte) []byte {
	t.Helper()
	base := mustPNG(t, w, h)
	// Insert ancillary chunk right before the 12-byte IEND chunk.
	iendOffset := len(base) - 12
	var out bytes.Buffer
	out.Grow(len(base) + 12 + len(data))
	out.Write(base[:iendOffset])
	writePNGChunk(&out, chunkType, data)
	out.Write(base[iendOffset:])
	return out.Bytes()
}

func writePNGChunk(w *bytes.Buffer, typ string, data []byte) {
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(data)))
	w.Write(lenBuf[:])
	w.WriteString(typ)
	w.Write(data)
	crc := crc32.NewIEEE()
	_, _ = crc.Write([]byte(typ))
	_, _ = crc.Write(data)
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], crc.Sum32())
	w.Write(crcBuf[:])
}

func craftPNGHeaderOnly(w, h uint32) []byte {
	var out bytes.Buffer
	out.Write(pngSig)
	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 2 // RGB
	writePNGChunk(&out, "IHDR", ihdr[:])
	writePNGChunk(&out, "IEND", nil)
	return out.Bytes()
}

func mustJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 11), B: 0x80, A: 0xff})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("jpeg.Encode(%dx%d): %v", w, h, err)
	}
	return buf.Bytes()
}

func mustJPEGWithComment(t *testing.T, w, h int, comment []byte) []byte {
	t.Helper()
	base := mustJPEG(t, w, h)
	// Insert COM (0xFFFE) marker right after SOI (0xFFD8).
	var out bytes.Buffer
	out.Write(base[:2])
	out.Write([]byte{0xff, 0xfe})
	var segLen [2]byte
	binary.BigEndian.PutUint16(segLen[:], uint16(len(comment)+2))
	out.Write(segLen[:])
	out.Write(comment)
	out.Write(base[2:])
	return out.Bytes()
}

func craftJPEGHeaderOnly(w, h uint16) []byte {
	// Minimal SOI + SOF0 with crafted dimensions + EOI.
	return []byte{
		0xff, 0xd8, // SOI
		0xff, 0xc0, // SOF0
		0x00, 0x0b, // length = 11
		0x08,                  // precision = 8
		byte(h >> 8), byte(h), // height
		byte(w >> 8), byte(w), // width
		0x01,             // 1 component
		0x01, 0x11, 0x00, // component spec
		0xff, 0xd9, // EOI
	}
}

func mustGIF(t *testing.T, w, h int, frames int) []byte {
	t.Helper()
	pal := color.Palette{
		color.RGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xff},
		color.RGBA{R: 0xff, G: 0x40, B: 0x20, A: 0xff},
	}
	anim := &gif.GIF{}
	for i := range frames {
		img := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		img.SetColorIndex(i%w, i%h, 1)
		anim.Image = append(anim.Image, img)
		anim.Delay = append(anim.Delay, 5)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, anim); err != nil {
		t.Fatalf("gif.EncodeAll(%dx%d, %d): %v", w, h, frames, err)
	}
	return buf.Bytes()
}

func craftGIFHeaderOnly(w, h uint16) []byte {
	var buf bytes.Buffer
	buf.WriteString("GIF89a")
	var lsd [7]byte
	binary.LittleEndian.PutUint16(lsd[0:2], w)
	binary.LittleEndian.PutUint16(lsd[2:4], h)
	lsd[4] = 0x00 // no global color table
	buf.Write(lsd[:])
	buf.WriteByte(0x3b) // trailer
	return buf.Bytes()
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func assertNoTempFiles(t *testing.T, root, accountID string) {
	t.Helper()
	mediaDir := filepath.Join(root, "users", accountID, "media")
	entries, err := os.ReadDir(mediaDir)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", mediaDir, err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") || !isLowerHex(e.Name(), 64) {
			t.Errorf("unexpected leftover entry in %s: %q", mediaDir, e.Name())
		}
	}
}

func TestNewValidation(t *testing.T) {
	t.Run("invalid roots", func(t *testing.T) {
		for _, root := range []string{"", "   ", "bad\x00path"} {
			if _, err := New(root); !errors.Is(err, ErrInvalid) {
				t.Errorf("New(%q) error = %v, want ErrInvalid", root, err)
			}
		}
	})

	t.Run("root is regular file", func(t *testing.T) {
		dir := t.TempDir()
		f := filepath.Join(dir, "not-a-dir")
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := New(f); err == nil {
			t.Fatalf("New(%q) succeeded on regular file, want error", f)
		}
	})

	t.Run("creates users dir with restricted mode", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "store")
		if _, err := New(root); err != nil {
			t.Fatalf("New(%q): %v", root, err)
		}
		if runtime.GOOS != "windows" {
			for _, p := range []string{root, filepath.Join(root, "users")} {
				fi, err := os.Stat(p)
				if err != nil {
					t.Fatalf("Stat(%q): %v", p, err)
				}
				if got := fi.Mode().Perm(); got != 0o700 {
					t.Errorf("%q mode = %o, want 0700", p, got)
				}
			}
		}
	})
}

func TestPutAndOpenValidImagesPreserveBytes(t *testing.T) {
	pngWithMeta := mustPNGWithChunk(t, 16, 12, "tEXt", []byte("Comment\x00preserve-exact-bytes"))
	jpegWithComment := mustJPEGWithComment(t, 24, 18, []byte("preserve-jpeg-bytes"))
	gifStatic := mustGIF(t, 10, 10, 1)
	gifAnimated := mustGIF(t, 12, 8, 3)
	gif87a := append([]byte(nil), gifStatic...)
	copy(gif87a[:6], "GIF87a")

	cases := []struct {
		name     string
		data     []byte
		wantMIME string
	}{
		{name: "png_with_metadata", data: pngWithMeta, wantMIME: "image/png"},
		{name: "jpeg_with_comment", data: jpegWithComment, wantMIME: "image/jpeg"},
		{name: "gif89a_static", data: gifStatic, wantMIME: "image/gif"},
		{name: "gif89a_animated", data: gifAnimated, wantMIME: "image/gif"},
		{name: "gif87a", data: gif87a, wantMIME: "image/gif"},
	}

	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			digest, err := store.Put(testAccountA, bytes.NewReader(tc.data))
			if err != nil {
				t.Fatalf("Put: %v", err)
			}
			wantDigest := sha256Hex(tc.data)
			if digest != wantDigest {
				t.Fatalf("digest = %q, want %q", digest, wantDigest)
			}

			storedPath := filepath.Join(root, "users", testAccountA, "media", digest)
			fi, err := os.Stat(storedPath)
			if err != nil {
				t.Fatalf("Stat(%q): %v", storedPath, err)
			}
			if runtime.GOOS != "windows" {
				if got := fi.Mode().Perm(); got != 0o600 {
					t.Errorf("file mode = %o, want 0600", got)
				}
				for _, dir := range []string{
					filepath.Join(root, "users", testAccountA),
					filepath.Join(root, "users", testAccountA, "media"),
				} {
					dfi, err := os.Stat(dir)
					if err != nil {
						t.Fatalf("Stat(%q): %v", dir, err)
					}
					if got := dfi.Mode().Perm(); got != 0o700 {
						t.Errorf("dir %q mode = %o, want 0700", dir, got)
					}
				}
			}

			f, mime, err := store.Open(testAccountA, digest)
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			defer f.Close()

			if mime != tc.wantMIME {
				t.Errorf("mime = %q, want %q", mime, tc.wantMIME)
			}
			got, err := io.ReadAll(f)
			if err != nil {
				t.Fatalf("ReadAll: %v", err)
			}
			if !bytes.Equal(got, tc.data) {
				t.Errorf("stored bytes differ from original (got %d bytes, want %d bytes)", len(got), len(tc.data))
			}
			assertNoTempFiles(t, root, testAccountA)
		})
	}
}

func TestPutRejectsInvalidMalformedAndLimits(t *testing.T) {
	validPNG := mustPNG(t, 16, 16)
	validJPEG := mustJPEG(t, 32, 32)
	validGIF := mustGIF(t, 16, 16, 1)

	badCRCPNG := append([]byte(nil), validPNG...)
	badCRCPNG[len(badCRCPNG)-13] ^= 0xff // corrupt IDAT CRC byte

	missingIENDPNG := validPNG[:len(validPNG)-12]
	missingEOIJPEG := validJPEG[:len(validJPEG)-2]
	truncatedJPEG := validJPEG[:len(validJPEG)/2]

	// Build a valid PNG whose total byte length is exactly MaxBytes + 1.
	basePNG := mustPNG(t, 2, 2)
	oversizedChunkLen := MaxBytes + 1 - len(basePNG) - 12
	oversizedValidPNG := mustPNGWithChunk(t, 2, 2, "tEXt", make([]byte, oversizedChunkLen))
	if len(oversizedValidPNG) != MaxBytes+1 {
		t.Fatalf("oversizedValidPNG len = %d, want %d", len(oversizedValidPNG), MaxBytes+1)
	}

	cases := []struct {
		name    string
		data    []byte
		wantErr error
	}{
		{name: "empty", data: nil, wantErr: ErrInvalid},
		{name: "svg_active", data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), wantErr: ErrInvalid},
		{name: "html_active", data: []byte(`<!DOCTYPE html><html><body><script>alert(1)</script></body></html>`), wantErr: ErrInvalid},
		{name: "xml_svg", data: []byte(`<?xml version="1.0"?><svg></svg>`), wantErr: ErrInvalid},
		{name: "pdf", data: []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n"), wantErr: ErrInvalid},
		{name: "webp_unsupported", data: []byte("RIFF\x10\x00\x00\x00WEBPVP8 \x04\x00\x00\x00\x00\x00\x00\x00"), wantErr: ErrInvalid},
		{name: "bmp_unsupported", data: []byte("BM\x36\x00\x00\x00\x00\x00\x00\x00\x36\x00\x00\x00"), wantErr: ErrInvalid},
		{name: "fake_png_header", data: append(append([]byte(nil), pngSig...), []byte("<script>alert(1)</script>")...), wantErr: ErrInvalid},
		{name: "fake_jpeg_header", data: append(append([]byte(nil), jpegSig...), []byte("not a jpeg")...), wantErr: ErrInvalid},
		{name: "fake_gif_header", data: []byte("GIF89a<script>alert(1)</script>"), wantErr: ErrInvalid},
		{name: "truncated_png", data: validPNG[:len(validPNG)/2], wantErr: ErrInvalid},
		{name: "png_missing_iend", data: missingIENDPNG, wantErr: ErrInvalid},
		{name: "png_bad_crc", data: badCRCPNG, wantErr: ErrInvalid},
		{name: "truncated_jpeg", data: truncatedJPEG, wantErr: ErrInvalid},
		{name: "jpeg_missing_eoi", data: missingEOIJPEG, wantErr: ErrInvalid},
		{name: "truncated_gif", data: validGIF[:len(validGIF)/2], wantErr: ErrInvalid},
		{name: "png_over_20m_pixels", data: craftPNGHeaderOnly(5000, 4001), wantErr: ErrInvalid},
		{name: "png_decompression_bomb_dims", data: craftPNGHeaderOnly(100000, 100000), wantErr: ErrInvalid},
		{name: "png_zero_dims", data: craftPNGHeaderOnly(0, 10), wantErr: ErrInvalid},
		{name: "gif_over_20m_pixels", data: craftGIFHeaderOnly(5000, 4001), wantErr: ErrInvalid},
		{name: "gif_zero_dims", data: craftGIFHeaderOnly(0, 0), wantErr: ErrInvalid},
		{name: "jpeg_over_20m_pixels", data: craftJPEGHeaderOnly(5000, 4001), wantErr: ErrInvalid},
		{name: "oversized_raw", data: make([]byte, MaxBytes+1), wantErr: ErrTooLarge},
		{name: "oversized_png", data: oversizedValidPNG, wantErr: ErrTooLarge},
	}

	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if _, err := store.Put(testAccountA, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Put(nil reader) error = %v, want ErrInvalid", err)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			digest, err := store.Put(testAccountA, bytes.NewReader(tc.data))
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Put(%s) = (%q, %v), want error %v", tc.name, digest, err, tc.wantErr)
			}
			if digest != "" {
				t.Errorf("digest = %q, want empty on error", digest)
			}
			assertNoTempFiles(t, root, testAccountA)
		})
	}
}

func TestPutExactBoundariesAccepted(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	t.Run("exact_max_bytes", func(t *testing.T) {
		basePNG := mustPNG(t, 2, 2)
		chunkDataLen := MaxBytes - len(basePNG) - 12
		exactPNG := mustPNGWithChunk(t, 2, 2, "tEXt", make([]byte, chunkDataLen))
		if len(exactPNG) != MaxBytes {
			t.Fatalf("exactPNG len = %d, want %d", len(exactPNG), MaxBytes)
		}

		digest, err := store.Put(testAccountA, bytes.NewReader(exactPNG))
		if err != nil {
			t.Fatalf("Put(MaxBytes): %v", err)
		}
		f, mime, err := store.Open(testAccountA, digest)
		if err != nil {
			t.Fatalf("Open(MaxBytes): %v", err)
		}
		defer f.Close()
		if mime != "image/png" {
			t.Errorf("mime = %q, want image/png", mime)
		}
		fi, err := f.Stat()
		if err != nil {
			t.Fatalf("Stat: %v", err)
		}
		if fi.Size() != MaxBytes {
			t.Errorf("size = %d, want %d", fi.Size(), MaxBytes)
		}
		assertNoTempFiles(t, root, testAccountA)
	})

	t.Run("exact_20m_pixels", func(t *testing.T) {
		// 5000 * 4000 = 20,000,000 pixels (solid paletted PNG compresses well under MaxBytes).
		exactPixelsPNG := mustPNG(t, 5000, 4000)
		digest, err := store.Put(testAccountA, bytes.NewReader(exactPixelsPNG))
		if err != nil {
			t.Fatalf("Put(20M pixels): %v", err)
		}
		f, mime, err := store.Open(testAccountA, digest)
		if err != nil {
			t.Fatalf("Open(20M pixels): %v", err)
		}
		_ = f.Close()
		if mime != "image/png" {
			t.Errorf("mime = %q, want image/png", mime)
		}
		assertNoTempFiles(t, root, testAccountA)
	})
}

func TestIdentifierAndTraversalRejection(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	validPNG := mustPNG(t, 4, 4)
	validDigest, err := store.Put(testAccountA, bytes.NewReader(validPNG))
	if err != nil {
		t.Fatalf("Put: %v", err)
	}

	badAccountIDs := []string{
		"",
		strings.Repeat("a", 31),
		strings.Repeat("a", 33),
		strings.ToUpper(testAccountA),
		"0123456789abcdef0123456789abcdeg",
		"../0123456789abcdef0123456789ab",
		`..\0123456789abcdef0123456789ab`,
		"0123456789abcdef/123456789abcdef",
		"0123456789abcdef\\123456789abcdef",
		"0123456789abcdef\x00123456789abcdef",
		"..",
	}
	for _, acct := range badAccountIDs {
		t.Run("put_account_"+acct, func(t *testing.T) {
			if _, err := store.Put(acct, bytes.NewReader(validPNG)); !errors.Is(err, ErrInvalid) {
				t.Errorf("Put(%q) error = %v, want ErrInvalid", acct, err)
			}
		})
		t.Run("open_account_"+acct, func(t *testing.T) {
			if f, _, err := store.Open(acct, validDigest); !errors.Is(err, ErrInvalid) {
				if f != nil {
					_ = f.Close()
				}
				t.Errorf("Open(%q, validDigest) error = %v, want ErrInvalid", acct, err)
			}
		})
	}

	badDigests := []string{
		"",
		strings.Repeat("a", 63),
		strings.Repeat("a", 65),
		strings.ToUpper(validDigest),
		strings.Repeat("g", 64),
		"../" + strings.Repeat("a", 61),
		`..\` + strings.Repeat("a", 61),
		strings.Repeat("a", 31) + "/" + strings.Repeat("a", 32),
		strings.Repeat("a", 31) + "\\" + strings.Repeat("a", 32),
		strings.Repeat("a", 63) + "\x00",
	}
	for _, d := range badDigests {
		t.Run("open_digest_"+d, func(t *testing.T) {
			if f, _, err := store.Open(testAccountA, d); !errors.Is(err, ErrInvalid) {
				if f != nil {
					_ = f.Close()
				}
				t.Errorf("Open(testAccountA, %q) error = %v, want ErrInvalid", d, err)
			}
		})
	}
}

func TestOwnerIsolationAndSameAccountDedup(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	img1 := mustPNG(t, 8, 8)
	img2 := mustJPEG(t, 8, 8)

	d1, err := store.Put(testAccountA, bytes.NewReader(img1))
	if err != nil {
		t.Fatalf("Put A img1: %v", err)
	}

	// Account B has no directory yet; Open must return ErrNotFound without disclosing A.
	if f, _, err := store.Open(testAccountB, d1); !errors.Is(err, ErrNotFound) {
		if f != nil {
			_ = f.Close()
		}
		t.Fatalf("Open(B, d1) before B exists: err = %v, want ErrNotFound", err)
	}

	// Account B stores a different image; still cannot open A's digest.
	if _, err := store.Put(testAccountB, bytes.NewReader(img2)); err != nil {
		t.Fatalf("Put B img2: %v", err)
	}
	if f, _, err := store.Open(testAccountB, d1); !errors.Is(err, ErrNotFound) {
		if f != nil {
			_ = f.Close()
		}
		t.Fatalf("Open(B, d1) after B exists: err = %v, want ErrNotFound", err)
	}

	// Account B stores the same content; stored separately under B's media dir.
	d1B, err := store.Put(testAccountB, bytes.NewReader(img1))
	if err != nil {
		t.Fatalf("Put B img1: %v", err)
	}
	if d1B != d1 {
		t.Fatalf("digest mismatch: B=%q, A=%q", d1B, d1)
	}
	pathA := filepath.Join(root, "users", testAccountA, "media", d1)
	pathB := filepath.Join(root, "users", testAccountB, "media", d1)
	fiA, err := os.Stat(pathA)
	if err != nil {
		t.Fatalf("Stat A: %v", err)
	}
	fiB, err := os.Stat(pathB)
	if err != nil {
		t.Fatalf("Stat B: %v", err)
	}
	if os.SameFile(fiA, fiB) {
		t.Fatalf("accounts A and B share underlying file; want same-account dedup only")
	}

	// Same-account dedup reuses existing file cleanly.
	d1Again, err := store.Put(testAccountA, bytes.NewReader(img1))
	if err != nil {
		t.Fatalf("Put A img1 again: %v", err)
	}
	if d1Again != d1 {
		t.Fatalf("dedup digest = %q, want %q", d1Again, d1)
	}
	fiAAfter, err := os.Stat(pathA)
	if err != nil {
		t.Fatalf("Stat A after dedup: %v", err)
	}
	if !os.SameFile(fiA, fiAAfter) {
		t.Errorf("same-account dedup replaced existing immutable file")
	}
	assertNoTempFiles(t, root, testAccountA)
	assertNoTempFiles(t, root, testAccountB)

	// Non-existent digest returns ErrNotFound.
	missingDigest := strings.Repeat("0", 64)
	if f, _, err := store.Open(testAccountA, missingDigest); !errors.Is(err, ErrNotFound) {
		if f != nil {
			_ = f.Close()
		}
		t.Fatalf("Open(missing) = %v, want ErrNotFound", err)
	}
}

func TestConcurrentSameContentPutAndOpen(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	img := mustPNGWithChunk(t, 32, 32, "tEXt", []byte("concurrency-test"))
	wantDigest := sha256Hex(img)

	const workers = 24
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, workers*2)

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			d, err := store.Put(testAccountA, bytes.NewReader(img))
			if err != nil {
				errs <- err
				return
			}
			if d != wantDigest {
				errs <- errors.New("digest mismatch: " + d)
				return
			}
			f, mime, err := store.Open(testAccountA, d)
			if err != nil {
				errs <- err
				return
			}
			defer f.Close()
			if mime != "image/png" {
				errs <- errors.New("unexpected mime: " + mime)
				return
			}
			got, err := io.ReadAll(f)
			if err != nil {
				errs <- err
				return
			}
			if !bytes.Equal(got, img) {
				errs <- errors.New("content mismatch")
			}
		}()
	}

	close(start)
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("concurrent worker error: %v", err)
	}
	assertNoTempFiles(t, root, testAccountA)
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

type failingReader struct {
	prefix []byte
	err    error
	sent   bool
}

func (r *failingReader) Read(p []byte) (int, error) {
	if !r.sent && len(r.prefix) > 0 {
		n := copy(p, r.prefix)
		r.prefix = r.prefix[n:]
		if len(r.prefix) == 0 {
			r.sent = true
		}
		return n, nil
	}
	return 0, r.err
}

func TestPutReaderErrorsAndCleanup(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	t.Run("infinite_stream_too_large", func(t *testing.T) {
		if _, err := store.Put(testAccountA, zeroReader{}); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("Put(zeroReader) = %v, want ErrTooLarge", err)
		}
		assertNoTempFiles(t, root, testAccountA)
	})

	t.Run("mid_stream_read_error", func(t *testing.T) {
		wantErr := errors.New("boom")
		r := &failingReader{prefix: pngSig, err: wantErr}
		if _, err := store.Put(testAccountA, r); !errors.Is(err, wantErr) {
			t.Fatalf("Put(failingReader) = %v, want %v", err, wantErr)
		}
		assertNoTempFiles(t, root, testAccountA)
	})
}

func TestSymlinkIsolation(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "store")
	outsideDir := filepath.Join(base, "outside")
	if err := os.MkdirAll(outsideDir, 0o700); err != nil {
		t.Fatal(err)
	}

	store, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	img := mustPNG(t, 6, 6)
	outsideFile := filepath.Join(outsideDir, "secret.png")
	if err := os.WriteFile(outsideFile, img, 0o600); err != nil {
		t.Fatal(err)
	}

	digestB, err := store.Put(testAccountB, bytes.NewReader(img))
	if err != nil {
		t.Fatalf("Put B: %v", err)
	}

	// Ensure account A's media dir exists via a different image.
	otherImg := mustGIF(t, 4, 4, 1)
	if _, err := store.Put(testAccountA, bytes.NewReader(otherImg)); err != nil {
		t.Fatalf("Put A other: %v", err)
	}

	mediaDirA := filepath.Join(root, "users", testAccountA, "media")
	outsideLink := filepath.Join(mediaDirA, digestB)
	if err := os.Symlink(outsideFile, outsideLink); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation unavailable on Windows: %v", err)
		}
		t.Fatalf("Symlink(outside): %v", err)
	}

	if f, _, err := store.Open(testAccountA, digestB); !errors.Is(err, ErrNotFound) {
		if f != nil {
			_ = f.Close()
		}
		t.Errorf("Open through outside symlink = %v, want ErrNotFound", err)
	}
	if _, err := store.Put(testAccountA, bytes.NewReader(img)); !errors.Is(err, ErrInvalid) {
		t.Errorf("Put onto outside symlink = %v, want ErrInvalid", err)
	}

	// Replace with a relative symlink pointing into account B's media dir.
	if err := os.Remove(outsideLink); err != nil {
		t.Fatal(err)
	}
	relTarget := filepath.Join("..", "..", testAccountB, "media", digestB)
	if err := os.Symlink(relTarget, outsideLink); err != nil {
		t.Fatalf("Symlink(cross-account): %v", err)
	}
	if f, _, err := store.Open(testAccountA, digestB); !errors.Is(err, ErrNotFound) {
		if f != nil {
			_ = f.Close()
		}
		t.Errorf("Open through cross-account symlink = %v, want ErrNotFound", err)
	}

	// Symlinked account media directory pointing to another account.
	accountC := "11111111111111111111111111111111"
	acctCDir := filepath.Join(root, "users", accountC)
	if err := os.MkdirAll(acctCDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "users", testAccountB, "media"), filepath.Join(acctCDir, "media")); err != nil {
		t.Fatalf("Symlink(media dir): %v", err)
	}
	if f, _, err := store.Open(accountC, digestB); !errors.Is(err, ErrNotFound) {
		if f != nil {
			_ = f.Close()
		}
		t.Errorf("Open through symlinked media dir = %v, want ErrNotFound", err)
	}
	if _, err := store.Put(accountC, bytes.NewReader(otherImg)); !errors.Is(err, ErrInvalid) {
		t.Errorf("Put into symlinked media dir = %v, want ErrInvalid", err)
	}
}

func TestPutAllRejectsBatchBeforePublishing(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	valid := mustPNG(t, 2, 2)
	_, err = store.PutAll(testAccountA, []io.Reader{bytes.NewReader(valid), bytes.NewReader(nil)})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("rejected batch: %v", err)
	}
	if f, _, err := store.Open(testAccountA, sha256Hex(valid)); !errors.Is(err, ErrNotFound) {
		if f != nil {
			f.Close()
		}
		t.Fatalf("first image of rejected batch was published: %v", err)
	}
	assertNoTempFiles(t, root, testAccountA)
}
