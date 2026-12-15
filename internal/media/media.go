// Package media stores immutable image originals outside the note repositories.
package media

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	// MaxBytes is the maximum allowed size of an uploaded media payload (8 MiB).
	MaxBytes = 8 << 20

	maxPixels    = 20_000_000
	accountIDLen = 32
	digestLen    = 64
	dirMode      = 0o700
	fileMode     = 0o600

	mimePNG  = "image/png"
	mimeJPEG = "image/jpeg"
	mimeGIF  = "image/gif"
)

var (
	// ErrInvalid indicates invalid input, unsupported/broken media, or unsafe storage state.
	ErrInvalid = errors.New("media: invalid")
	// ErrNotFound indicates the requested media object was not found for the account.
	ErrNotFound = errors.New("media: not found")
	// ErrTooLarge indicates the media payload exceeds MaxBytes.
	ErrTooLarge = errors.New("media: too large")
)

var (
	pngSig   = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	jpegSig  = []byte{0xff, 0xd8, 0xff}
	gif87Sig = []byte("GIF87a")
	gif89Sig = []byte("GIF89a")
)

// Store manages per-account immutable media files under a root directory.
type Store struct {
	root string
}

// New initializes a media store rooted at root.
func New(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" || strings.ContainsRune(root, 0) {
		return nil, fmt.Errorf("%w: root path", ErrInvalid)
	}
	absRoot, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := os.MkdirAll(absRoot, dirMode); err != nil {
		return nil, err
	}

	r, err := os.OpenRoot(absRoot)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	usersRoot, err := subdir(r, "users", true)
	if err != nil {
		return nil, err
	}
	if err := usersRoot.Close(); err != nil {
		return nil, err
	}

	return &Store{root: absRoot}, nil
}

// Put validates and stores an immutable PNG, JPEG, or GIF image for accountID,
// returning its 64-character lowercase hex SHA-256 digest.
func (s *Store) Put(accountID string, r io.Reader) (string, error) {
	digests, err := s.PutAll(accountID, []io.Reader{r})
	if err != nil {
		return "", err
	}
	return digests[0], nil
}

// PutAll validates the whole upload before publishing any image. Once linking
// starts an I/O failure can leave complete, unreferenced originals. Other
// saves can share those bytes, so rollback must never unlink them blindly.
func (s *Store) PutAll(accountID string, inputs []io.Reader) ([]string, error) {
	if s == nil || s.root == "" || !isLowerHex(accountID, accountIDLen) {
		return nil, ErrInvalid
	}
	dir, err := s.mediaRoot(accountID, true)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	names := make([]string, len(inputs))
	digests := make([]string, len(inputs))
	for i, input := range inputs {
		if input == nil {
			return nil, ErrInvalid
		}
		tmp, name, err := createTempFile(dir)
		if err != nil {
			return nil, err
		}
		defer dir.Remove(name)
		names[i] = name
		digests[i], err = stage(tmp, input)
		closeErr := tmp.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
	}
	for i, name := range names {
		if err := publishFile(dir, name, digests[i]); err != nil {
			return nil, err
		}
	}
	return digests, nil
}

func stage(tmp *os.File, r io.Reader) (string, error) {
	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return "", err
	}
	if written > MaxBytes {
		return "", ErrTooLarge
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if _, err := ValidateImage(tmp); err != nil {
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// Open opens a stored media object for accountID and digest, returning the
// read-only file positioned at offset 0 and its canonical MIME type.
func (s *Store) Open(accountID, digest string) (*os.File, string, error) {
	if s == nil || s.root == "" {
		return nil, "", fmt.Errorf("%w: store not initialized", ErrInvalid)
	}
	if !isLowerHex(accountID, accountIDLen) {
		return nil, "", fmt.Errorf("%w: account id", ErrInvalid)
	}
	if !isLowerHex(digest, digestLen) {
		return nil, "", fmt.Errorf("%w: digest", ErrInvalid)
	}

	mediaRoot, err := s.mediaRoot(accountID, false)
	if err != nil {
		return nil, "", err
	}
	defer mediaRoot.Close()

	fi, err := mediaRoot.Lstat(digest)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, "", ErrNotFound
		}
		return nil, "", err
	}
	if !fi.Mode().IsRegular() {
		return nil, "", ErrNotFound
	}

	f, err := mediaRoot.Open(digest)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, "", ErrNotFound
		}
		return nil, "", err
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
		}
	}()

	openInfo, err := f.Stat()
	if err != nil {
		return nil, "", err
	}
	if !openInfo.Mode().IsRegular() {
		return nil, "", ErrNotFound
	}

	mime, err := sniffImageMIME(f)
	if err != nil {
		return nil, "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	ok = true
	return f, mime, nil
}

// Keep each pathname lookup rooted in the previously verified directory.
// Only the service writes these private directories.
func (s *Store) mediaRoot(id string, create bool) (*os.Root, error) {
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"users", id, "media"} {
		next, err := subdir(root, name, create)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	return root, nil
}

func subdir(parent *os.Root, name string, create bool) (*os.Root, error) {
	if create {
		if err := parent.Mkdir(name, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	info, err := parent.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeType != os.ModeDir {
		if create {
			return nil, ErrInvalid
		}
		return nil, ErrNotFound
	}
	return parent.OpenRoot(name)
}

func createTempFile(dir *os.Root) (*os.File, string, error) {
	var buf [16]byte
	for range 16 {
		if _, err := rand.Read(buf[:]); err != nil {
			return nil, "", err
		}
		name := ".tmp-" + hex.EncodeToString(buf[:])
		f, err := dir.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, fileMode)
		if err == nil {
			return f, name, nil
		}
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return nil, "", err
	}
	return nil, "", errors.New("media: failed to create temp file")
}

// Link publishes complete, synced bytes without replacing a concurrent upload.
func publishFile(dir *os.Root, tmpName, digest string) error {
	err := dir.Link(tmpName, digest)
	if err == nil {
		return nil
	}
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := dir.Lstat(digest)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrInvalid
	}
	return nil
}

// ValidateImage decodes a size-bounded input and checks pixel limits. Callers
// limit bytes before validation. For GIFs only the first frame is decoded.
func ValidateImage(rs io.ReadSeeker) (string, error) {
	mime, err := sniffImageMIME(rs)
	if err != nil {
		return "", err
	}
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	var cfg image.Config
	switch mime {
	case mimePNG:
		cfg, err = png.DecodeConfig(rs)
	case mimeJPEG:
		cfg, err = jpeg.DecodeConfig(rs)
	case mimeGIF:
		cfg, err = gif.DecodeConfig(rs)
	default:
		return "", fmt.Errorf("%w: unsupported format", ErrInvalid)
	}
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := checkDimensions(cfg.Width, cfg.Height); err != nil {
		return "", err
	}

	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	var img image.Image
	switch mime {
	case mimePNG:
		img, err = png.Decode(rs)
	case mimeJPEG:
		img, err = jpeg.Decode(rs)
	case mimeGIF:
		img, err = gif.Decode(rs)
	}
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	b := img.Bounds()
	if err := checkDimensions(b.Dx(), b.Dy()); err != nil {
		return "", err
	}
	return mime, nil
}

func sniffImageMIME(r io.Reader) (string, error) {
	var hdr [16]byte
	n, err := io.ReadFull(r, hdr[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	b := hdr[:n]
	switch {
	case bytes.HasPrefix(b, pngSig):
		return mimePNG, nil
	case bytes.HasPrefix(b, jpegSig):
		return mimeJPEG, nil
	case bytes.HasPrefix(b, gif87Sig), bytes.HasPrefix(b, gif89Sig):
		return mimeGIF, nil
	default:
		return "", fmt.Errorf("%w: unsupported image format", ErrInvalid)
	}
}

func checkDimensions(w, h int) error {
	if w <= 0 || h <= 0 {
		return fmt.Errorf("%w: invalid image dimensions", ErrInvalid)
	}
	if int64(w) > maxPixels || int64(h) > maxPixels || int64(w)*int64(h) > maxPixels {
		return fmt.Errorf("%w: image exceeds pixel limit", ErrInvalid)
	}
	return nil
}

func isLowerHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}
