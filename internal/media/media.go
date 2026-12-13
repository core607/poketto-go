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

	usersRoot, err := ensureSubdirRoot(r, "users")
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
	if s == nil || s.root == "" {
		return "", fmt.Errorf("%w: store not initialized", ErrInvalid)
	}
	if !isLowerHex(accountID, accountIDLen) {
		return "", fmt.Errorf("%w: account id", ErrInvalid)
	}
	if r == nil {
		return "", fmt.Errorf("%w: nil reader", ErrInvalid)
	}

	mediaRoot, err := s.ensureMediaRoot(accountID)
	if err != nil {
		return "", err
	}
	defer mediaRoot.Close()

	tmp, tmpName, err := createTempFile(mediaRoot)
	if err != nil {
		return "", err
	}
	keepTmp := false
	defer func() {
		if tmp != nil {
			_ = tmp.Close()
		}
		if !keepTmp {
			_ = mediaRoot.Remove(tmpName)
		}
	}()

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(r, MaxBytes))
	if err != nil {
		return "", err
	}
	if written == 0 {
		return "", fmt.Errorf("%w: empty payload", ErrInvalid)
	}
	if written == MaxBytes {
		extra, err := io.CopyN(io.Discard, r, 1)
		if extra > 0 {
			return "", ErrTooLarge
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
	}

	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if _, err := validateImage(tmp); err != nil {
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		tmp = nil
		return "", err
	}
	tmp = nil

	digest := hex.EncodeToString(hasher.Sum(nil))
	if err := s.publishFile(mediaRoot, accountID, tmpName, digest, &keepTmp); err != nil {
		return "", err
	}
	return digest, nil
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

	mediaRoot, err := s.openMediaRoot(accountID)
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

func (s *Store) ensureMediaRoot(accountID string) (*os.Root, error) {
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	usersRoot, err := ensureSubdirRoot(root, "users")
	if err != nil {
		return nil, err
	}
	defer usersRoot.Close()

	acctRoot, err := ensureSubdirRoot(usersRoot, accountID)
	if err != nil {
		return nil, err
	}
	defer acctRoot.Close()

	return ensureSubdirRoot(acctRoot, "media")
}

func (s *Store) openMediaRoot(accountID string) (*os.Root, error) {
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	usersRoot, err := openSubdirRoot(root, "users")
	if err != nil {
		return nil, err
	}
	defer usersRoot.Close()

	acctRoot, err := openSubdirRoot(usersRoot, accountID)
	if err != nil {
		return nil, err
	}
	defer acctRoot.Close()

	return openSubdirRoot(acctRoot, "media")
}

func ensureSubdirRoot(parent *os.Root, name string) (*os.Root, error) {
	if err := parent.Mkdir(name, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	fi, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !isPlainDir(fi) {
		return nil, fmt.Errorf("%w: storage directory %q", ErrInvalid, name)
	}
	return parent.OpenRoot(name)
}

func openSubdirRoot(parent *os.Root, name string) (*os.Root, error) {
	fi, err := parent.Lstat(name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if !isPlainDir(fi) {
		return nil, ErrNotFound
	}
	sub, err := parent.OpenRoot(name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return sub, nil
}

func isPlainDir(fi os.FileInfo) bool {
	return fi.Mode()&os.ModeType == os.ModeDir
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

func (s *Store) publishFile(mediaRoot *os.Root, accountID, tmpName, digest string, keepTmp *bool) error {
	if exists, err := checkExistingTarget(mediaRoot, digest); err != nil {
		return err
	} else if exists {
		return nil
	}

	if err := mediaRoot.Link(tmpName, digest); err == nil {
		return nil
	} else if errors.Is(err, fs.ErrExist) {
		return requireRegularTarget(mediaRoot, digest)
	}

	if err := mediaRoot.Rename(tmpName, digest); err == nil {
		*keepTmp = true
		return nil
	} else if exists, checkErr := checkExistingTarget(mediaRoot, digest); checkErr != nil {
		return checkErr
	} else if exists {
		return nil
	}

	// Fallback for filesystems/drivers (e.g. some Windows virtual/filtered volumes)
	// where Root.Link/Root.Rename cannot use handle-relative NtSetInformationFile.
	mediaDir, err := s.verifiedMediaDirPath(accountID)
	if err != nil {
		return err
	}
	tmpPath := filepath.Join(mediaDir, tmpName)
	dstPath := filepath.Join(mediaDir, digest)
	if err := os.Link(tmpPath, dstPath); err == nil {
		return nil
	} else if errors.Is(err, fs.ErrExist) {
		return requireRegularTarget(mediaRoot, digest)
	}

	if err := os.Rename(tmpPath, dstPath); err == nil {
		*keepTmp = true
		return nil
	} else {
		if exists, checkErr := checkExistingTarget(mediaRoot, digest); checkErr != nil {
			return checkErr
		} else if exists {
			return nil
		}
		return err
	}
}

func (s *Store) verifiedMediaDirPath(accountID string) (string, error) {
	cur := s.root
	for _, seg := range []string{"users", accountID, "media"} {
		cur = filepath.Join(cur, seg)
		fi, err := os.Lstat(cur)
		if err != nil {
			return "", err
		}
		if !isPlainDir(fi) {
			return "", fmt.Errorf("%w: storage directory %q", ErrInvalid, seg)
		}
	}
	return cur, nil
}

func checkExistingTarget(mediaRoot *os.Root, name string) (bool, error) {
	fi, err := mediaRoot.Lstat(name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if !fi.Mode().IsRegular() {
		return false, fmt.Errorf("%w: media target is not a regular file", ErrInvalid)
	}
	return true, nil
}

func requireRegularTarget(mediaRoot *os.Root, name string) error {
	fi, err := mediaRoot.Lstat(name)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%w: media target is not a regular file", ErrInvalid)
	}
	return nil
}

func validateImage(rs io.ReadSeeker) (string, error) {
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
