package notes

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const notesRef = "refs/heads/main"

func (s *Store) head(ctx context.Context, home string) (string, error) {
	out, err := s.run(ctx, home, nil, "rev-parse", "--verify", "--quiet", notesRef)
	var status *exec.ExitError
	if errors.As(err, &status) && status.ExitCode() == 1 {
		return "", nil
	}
	return objectID(out, err)
}

func (s *Store) tree(ctx context.Context, home, head string) (map[string]string, error) {
	tree := make(map[string]string)
	if head == "" {
		return tree, nil
	}
	out, err := s.run(ctx, home, nil, "ls-tree", "-z", head)
	if err != nil {
		return nil, err
	}
	records := bytes.Split(bytes.TrimSuffix(out, []byte{0}), []byte{0})
	for _, record := range records {
		entry, path, ok := strings.Cut(string(record), "\t")
		id, markdown := strings.CutSuffix(path, ".md")
		blob, regular := strings.CutPrefix(entry, "100644 blob ")
		if !ok || !markdown || !regular || !isHex(id, idLength) || !isHex(blob, revisionLength) {
			return nil, errors.New("unexpected entry in the note tree")
		}
		tree[id] = blob
	}
	return tree, nil
}

func (s *Store) versions(ctx context.Context, home, head, id string, latestOnly bool) ([]Version, error) {
	if head == "" {
		return nil, nil
	}
	args := []string{"log", "-z", "--format=%H%x00%ct%x00%s"}
	if latestOnly {
		args = append(args, "-1")
	}
	args = append(args, head, "--", id+".md")
	out, err := s.run(ctx, home, nil, args...)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(fields)%3 != 0 {
		return nil, errors.New("unexpected format in note history")
	}
	versions := make([]Version, 0, len(fields)/3)
	for i := 0; i < len(fields); i += 3 {
		revision, timestamp, message := fields[i], fields[i+1], fields[i+2]
		version, err := gitVersion(revision, timestamp)
		if err != nil {
			return nil, err
		}
		version.Message = message
		versions = append(versions, version)
	}
	return versions, nil
}

func (s *Store) findVersion(ctx context.Context, home, head, id, revision string) (Version, error) {
	versions, err := s.versions(ctx, home, head, id, revision == "")
	if err != nil {
		return Version{}, err
	}
	for _, version := range versions {
		if revision == "" || version.Revision == revision {
			return version, nil
		}
	}
	return Version{}, ErrNotFound
}

func (s *Store) readNote(ctx context.Context, home, id string, version Version) (Note, error) {
	out, err := s.run(ctx, home, nil, "cat-file", "blob", version.Revision+":"+id+".md")
	if err != nil {
		return Note{}, err
	}
	reader := bufio.NewReaderSize(bytes.NewReader(out), maxHeaderBytes)
	fields, err := readMetadata(reader)
	if err != nil {
		return Note{}, err
	}
	body, err := io.ReadAll(reader)
	if err != nil {
		return Note{}, err
	}
	note := fields.note(id, version)
	note.Body = string(body)
	return note, nil
}

func (s *Store) hashBlob(ctx context.Context, home string, content []byte) (string, error) {
	out, err := s.run(ctx, home, content, "hash-object", "-w", "--stdin")
	return objectID(out, err)
}

func (s *Store) commit(ctx context.Context, home, head string, tree map[string]string, message string) (string, error) {
	var entries strings.Builder
	for id, blob := range tree {
		fmt.Fprintf(&entries, "100644 blob %s\t%s.md\x00", blob, id)
	}
	out, err := s.run(ctx, home, []byte(entries.String()), "mktree", "-z")
	treeID, err := objectID(out, err)
	if err != nil {
		return "", err
	}
	args := []string{"commit-tree", treeID}
	if head != "" {
		args = append(args, "-p", head)
	}
	out, err = s.run(ctx, home, []byte(message+"\n"), args...)
	return objectID(out, err)
}

func (s *Store) publish(ctx context.Context, home, head, commit string) error {
	if head == "" {
		head = strings.Repeat("0", revisionLength)
	}
	_, err := s.run(ctx, home, nil, "update-ref", "--no-deref", notesRef, commit, head)
	if errors.Is(err, context.DeadlineExceeded) {
		// Git may already have moved the ref before its process was stopped.
		// Another note can have advanced it again in the meantime.
		check, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, readErr := s.run(check, home, nil, "merge-base", "--is-ancestor", commit, notesRef); readErr == nil {
			return nil
		}
	}
	return err
}

func objectID(out []byte, err error) (string, error) {
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(out))
	if !isHex(id, revisionLength) {
		return "", errors.New("Git returned an invalid object ID")
	}
	return id, nil
}

func (s *Store) command(ctx context.Context, home string, input []byte, args ...string) *exec.Cmd {
	options := []string{
		"-c", "core.hooksPath=/dev/null",
		"-c", "commit.gpgSign=false",
		"-c", "log.showSignature=false",
		"-c", "core.filesRefLockTimeout=1000",
	}
	if home != "" {
		options = append(options, "--git-dir", home)
	}
	command := exec.CommandContext(ctx, s.git, append(options, args...)...)
	command.Stdin = bytes.NewReader(input)
	// Git's ambient environment can redirect repositories, load extra config, or set identity.
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(variable), "GIT_") {
			command.Env = append(command.Env, variable)
		}
	}
	command.Env = append(command.Env,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_ALLOW_PROTOCOL=",
		"GIT_NO_LAZY_FETCH=1",
		"GIT_NO_REPLACE_OBJECTS=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=Poketto",
		"GIT_AUTHOR_EMAIL=notes@poketto.invalid",
		"GIT_COMMITTER_NAME=Poketto",
		"GIT_COMMITTER_EMAIL=notes@poketto.invalid",
	)
	return command
}

func (s *Store) run(ctx context.Context, home string, input []byte, args ...string) ([]byte, error) {
	output, err := s.command(ctx, home, input, args...).Output()
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, bytes.TrimSpace(exit.Stderr))
	}
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return output, nil
}
