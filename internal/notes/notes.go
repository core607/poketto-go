// Package notes stores each account's private Markdown notes in a bare Git repository.
package notes

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrNotFound = errors.New("note not found")
	ErrConflict = errors.New("note revision conflict")
	ErrInvalid  = errors.New("invalid note input")
)

type Note struct {
	ID, Title, Body, Revision string
	Credit                    string
	Format, Description       string
	UpdatedAt                 time.Time
	Attachments               []string
}

type Version struct {
	Revision, Message string
	UpdatedAt         time.Time
}

type Store struct {
	users string
	git   string
}

const (
	idLength       = 32
	revisionLength = 40
	MaxBodyBytes   = 1 << 20
	maxHeaderBytes = 8 << 10
	MaxAttachments = 8
)

func New(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("%w: missing storage root", ErrInvalid)
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(git) {
		return nil, errors.New("Git executable must resolve to an absolute path")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	users := filepath.Join(root, "users")
	if err := ensureDirectory(users); err != nil {
		return nil, err
	}
	return &Store{users: users, git: git}, nil
}

// Ensure provisions a new account before registration commits. Only registration
// may create a repository. A missing directory later indicates a storage error.
func (s *Store) Ensure(ctx context.Context, accountID string) error {
	home, err := s.home(accountID)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	account := filepath.Dir(home)
	if err := ensureDirectory(account); err != nil {
		return err
	}
	if err := checkDirectory(home); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	temporary, err := os.MkdirTemp(account, ".home-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temporary)

	if _, err := s.run(ctx, "", nil, "init", "--bare", "--template=", "--initial-branch=main", "--object-format=sha1", temporary); err != nil {
		return err
	}
	if err := os.Rename(temporary, home); err != nil {
		// Another initializer may have published a complete repository.
		if checkDirectory(home) == nil {
			return nil
		}
		return err
	}
	return nil
}

// List returns note metadata in newest-first order. Use Get to read a note's body.
func (s *Store) List(ctx context.Context, accountID string) ([]Note, error) {
	return s.Search(ctx, accountID, "")
}

// Search filters the same Git snapshot without returning private note bodies.
func (s *Store) Search(ctx context.Context, accountID, query string) ([]Note, error) {
	return s.list(ctx, accountID, strings.ToLower(strings.TrimSpace(query)), nil)
}

// Preload returns List metadata plus the longest prefix of bodies that fits
// both limits. An empty file still occupies a slot. Both use one Git snapshot.
func (s *Store) Preload(ctx context.Context, accountID string, count, budget int) ([]Note, [][]byte, error) {
	prefix := bodyPrefix{count: count, budget: budget}
	list, err := s.list(ctx, accountID, "", &prefix)
	if err != nil {
		return nil, nil, err
	}
	return list, prefix.bodies, nil
}

func (s *Store) list(ctx context.Context, accountID, query string, prefix *bodyPrefix) ([]Note, error) {
	home, head, err := s.snapshot(ctx, accountID)
	if err != nil {
		return nil, err
	}
	tree, err := s.tree(ctx, home, head)
	if err != nil {
		return nil, err
	}
	versions, err := s.latestVersions(ctx, home, tree, head)
	if err != nil {
		return nil, err
	}
	return s.readSummaries(ctx, home, tree, versions, query, prefix)
}

func (s *Store) Get(ctx context.Context, accountID, id, revision string) (Note, error) {
	if !isHex(id, idLength) || (revision != "" && !isHex(revision, revisionLength)) {
		return Note{}, ErrInvalid
	}
	home, head, err := s.snapshot(ctx, accountID)
	if err != nil {
		return Note{}, err
	}
	version, err := s.findVersion(ctx, home, head, id, revision)
	if err != nil {
		return Note{}, err
	}
	return s.readNote(ctx, home, id, version)
}

// ValidateDraft checks user-supplied fields before an upload becomes durable.
// Save repeats validation with the final attachment digests.
func ValidateDraft(note Note, message string) error {
	creating := note.ID == ""
	if creating && note.Revision != "" || !creating && (!isHex(note.ID, idLength) || !isHex(note.Revision, revisionLength)) {
		return ErrInvalid
	}
	note.Title = strings.TrimSpace(note.Title)
	if len(note.Credit) > 256 || !utf8.ValidString(note.Credit) || note.Title == "" || len(note.Body) > MaxBodyBytes ||
		!utf8.ValidString(note.Title) || !utf8.ValidString(note.Body) || utf8.RuneCountInString(note.Title) > 200 ||
		strings.ContainsRune(note.Title, 0) || strings.ContainsRune(note.Body, 0) {
		return ErrInvalid
	}
	switch note.Format {
	case "", "note", "album", "audio", "interactive":
	default:
		return ErrInvalid
	}
	if !utf8.ValidString(note.Description) || strings.ContainsRune(note.Description, 0) || utf8.RuneCountInString(note.Description) > 300 {
		return ErrInvalid
	}
	if err := validateAttachments(note.Attachments); err != nil {
		return err
	}
	if !utf8.ValidString(message) || utf8.RuneCountInString(message) > 200 || strings.ContainsAny(message, "\x00\r\n\v\f\u0085\u2028\u2029") {
		return ErrInvalid
	}
	return nil
}

func (s *Store) Save(ctx context.Context, accountID string, note Note, message string) (Note, error) {
	saved, err := s.SaveBatch(ctx, accountID, []Note{note}, message, nil)
	if err != nil {
		return Note{}, err
	}
	return saved[0], nil
}

// SaveBatch commits all selected revisions together or leaves the branch
// untouched. A caller may supply an authorization check to repeat immediately
// before each reference update, including retries after an unrelated edit.
func (s *Store) SaveBatch(ctx context.Context, accountID string, drafts []Note, message string, authorize func() error) ([]Note, error) {
	if len(drafts) == 0 || len(drafts) > 16 {
		return nil, ErrInvalid
	}
	batch := make([]Note, len(drafts))
	ids := make(map[string]bool, len(drafts))
	for i, n := range drafts {
		if err := ValidateDraft(n, message); err != nil {
			return nil, err
		}
		n.Title = strings.TrimSpace(n.Title)
		if n.ID == "" {
			var id [idLength / 2]byte
			rand.Read(id[:])
			n.ID = hex.EncodeToString(id[:])
		}
		if ids[n.ID] {
			return nil, ErrInvalid
		}
		ids[n.ID] = true
		batch[i] = n
	}
	message = strings.TrimSpace(message)
	if message == "" {
		message = "修改笔记"
		if len(batch) > 1 {
			message = "批量保存笔记"
		} else if drafts[0].ID == "" {
			message = "新建笔记"
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	home, err := s.existingHome(accountID)
	if err != nil {
		return nil, err
	}
	return s.write(ctx, home, batch, message, authorize)
}

func (s *Store) History(ctx context.Context, accountID, id string) ([]Version, error) {
	if !isHex(id, idLength) {
		return nil, ErrInvalid
	}
	home, head, err := s.snapshot(ctx, accountID)
	if err != nil {
		return nil, err
	}
	versions, err := s.versions(ctx, home, head, id, false)
	if err != nil {
		return nil, err
	}
	if len(versions) == 0 {
		return nil, ErrNotFound
	}
	return versions, nil
}

func (s *Store) Restore(ctx context.Context, accountID, id, revision, expected string) (Note, error) {
	if !isHex(revision, revisionLength) || !isHex(expected, revisionLength) {
		return Note{}, ErrInvalid
	}
	note, err := s.Get(ctx, accountID, id, revision)
	if err != nil {
		return Note{}, err
	}
	home, err := s.home(accountID)
	if err != nil {
		return Note{}, err
	}
	note.Revision = expected
	saved, err := s.write(ctx, home, []Note{note}, "恢复历史版本\n\nRestored from "+revision, nil)
	if err != nil {
		return Note{}, err
	}
	return saved[0], nil
}

func (s *Store) home(accountID string) (string, error) {
	if !isHex(accountID, idLength) {
		return "", ErrInvalid
	}
	if err := checkDirectory(s.users); err != nil {
		return "", err
	}
	return filepath.Join(s.users, accountID, "home.git"), nil
}

func (s *Store) existingHome(accountID string) (string, error) {
	home, err := s.home(accountID)
	if err != nil {
		return "", err
	}
	if err := checkDirectory(filepath.Dir(home)); err != nil {
		return "", err
	}
	return home, checkDirectory(home)
}

func (s *Store) snapshot(ctx context.Context, accountID string) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	home, err := s.existingHome(accountID)
	if err != nil {
		return "", "", err
	}
	head, err := s.head(ctx, home)
	return home, head, err
}

func (s *Store) write(ctx context.Context, home string, batch []Note, message string, authorize func() error) ([]Note, error) {
	blobs := make(map[string]string, len(batch))
	for {
		head, err := s.head(ctx, home)
		if err != nil {
			return nil, err
		}
		tree, err := s.tree(ctx, home, head)
		if err != nil {
			return nil, err
		}
		for _, n := range batch {
			_, exists := tree[n.ID]
			switch {
			case !exists && n.Revision != "":
				return nil, ErrNotFound
			case exists && n.Revision == "":
				return nil, ErrConflict
			case exists:
				current, err := s.findVersion(ctx, home, head, n.ID, "")
				if err != nil {
					return nil, err
				}
				if current.Revision != n.Revision {
					return nil, ErrConflict
				}
			}
		}
		for _, n := range batch {
			if blobs[n.ID] == "" {
				content, err := encodeNote(n)
				if err != nil {
					return nil, err
				}
				blob, err := s.hashBlob(ctx, home, content)
				if err != nil {
					return nil, err
				}
				blobs[n.ID] = blob
			}
			tree[n.ID] = blobs[n.ID]
		}
		commit, err := s.commit(ctx, home, head, tree, message)
		if err != nil {
			return nil, err
		}
		// Every input changes its path, including a restore of identical data.
		version, err := s.findVersion(ctx, home, commit, batch[0].ID, "")
		if err != nil {
			return nil, err
		}
		if version.Revision != commit {
			return nil, ErrConflict
		}
		if authorize != nil {
			if err := authorize(); err != nil {
				return nil, err
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Let Git release its reference lock and report the outcome once publication starts.
		publishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		err = s.publish(publishCtx, home, head, commit)
		cancel()
		if err == nil {
			for i := range batch {
				batch[i].Revision = commit
				batch[i].UpdatedAt = version.UpdatedAt
				if batch[i].Attachments == nil {
					batch[i].Attachments = []string{}
				}
			}
			return batch, nil
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		latest, readErr := s.head(ctx, home)
		if readErr != nil || latest == head {
			return nil, err
		}
		// An unrelated edit may have advanced the branch. Recheck every path.
	}
}

type metadata struct {
	Format      string   `json:"format,omitempty"`
	Description string   `json:"description,omitempty"`
	Credit      string   `json:"credit,omitempty"`
	Title       string   `json:"title"`
	Attachments []string `json:"attachments"`
	// The predecessor makes a new version visible even when restoring identical content.
	Previous string `json:"previous,omitempty"`
}

func encodeNote(note Note) ([]byte, error) {
	attachments := note.Attachments
	if attachments == nil {
		attachments = []string{}
	}
	header, err := json.Marshal(metadata{Credit: note.Credit, Format: note.Format, Description: note.Description, Title: note.Title, Attachments: attachments, Previous: note.Revision})
	if len(header)+1 > maxHeaderBytes {
		return nil, ErrInvalid
	}
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.WriteString("---\n")
	out.Write(header)
	out.WriteString("\n---\n")
	out.WriteString(note.Body)
	return out.Bytes(), nil
}

func readMetadata(reader *bufio.Reader) (metadata, error) {
	if line, err := reader.ReadSlice('\n'); err != nil || string(line) != "---\n" {
		return metadata{}, errors.New("invalid stored note front matter")
	}
	header, err := reader.ReadSlice('\n')
	if err != nil {
		return metadata{}, fmt.Errorf("read stored note front matter: %w", err)
	}
	var fields metadata
	if err := json.Unmarshal(header, &fields); err != nil {
		return metadata{}, fmt.Errorf("decode stored note front matter: %w", err)
	}
	if line, err := reader.ReadSlice('\n'); err != nil || string(line) != "---\n" {
		return metadata{}, errors.New("incomplete stored note front matter")
	}
	return fields, nil
}

func (fields metadata) note(id string, version Version) Note {
	return Note{
		ID: id, Format: fields.Format, Description: fields.Description, Credit: fields.Credit, Title: fields.Title, Revision: version.Revision,
		UpdatedAt: version.UpdatedAt, Attachments: fields.Attachments,
	}
}

func validateAttachments(attachments []string) error {
	if len(attachments) > MaxAttachments {
		return ErrInvalid
	}
	seen := make(map[string]bool, len(attachments))
	for _, digest := range attachments {
		if !isHex(digest, 64) || seen[digest] {
			return ErrInvalid
		}
		seen[digest] = true
	}
	return nil
}

func isHex(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for _, b := range []byte(value) {
		if !(b >= '0' && b <= '9' || b >= 'a' && b <= 'f') {
			return false
		}
	}
	return true
}

func ensureDirectory(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return checkDirectory(path)
}

func checkDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("storage path is not a directory: %s", path)
	}
	return nil
}
