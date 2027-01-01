package notes

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

var errListComplete = errors.New("all current note revisions found")

type noteVersion struct {
	id      string
	version Version
}

func (s *Store) latestVersions(ctx context.Context, home string, tree map[string]string, head string) ([]noteVersion, error) {
	versions := make([]noteVersion, 0, len(tree))
	if len(tree) == 0 {
		return versions, nil
	}
	seen := make(map[string]bool, len(tree))
	read := func(output io.Reader) error {
		lines := bufio.NewScanner(output)
		var version Version
		for lines.Scan() {
			line := lines.Text()
			if line == "" {
				continue
			}
			if revision, timestamp, ok := strings.Cut(line, "\t"); ok {
				next, err := gitVersion(revision, timestamp)
				if err != nil {
					return err
				}
				version = next
				continue
			}
			id, markdown := strings.CutSuffix(line, ".md")
			if !markdown || !isHex(id, idLength) || version.Revision == "" {
				return errors.New("unexpected entry in the note path log")
			}
			if _, current := tree[id]; current && !seen[id] {
				seen[id] = true
				versions = append(versions, noteVersion{id: id, version: version})
				if len(versions) == len(tree) {
					return errListComplete
				}
			}
		}
		if err := lines.Err(); err != nil {
			return err
		}
		return errors.New("current note is missing from Git history")
	}
	err := s.stream(ctx, home, nil, read, "log", "--name-only", "--no-renames", "--format=%H%x09%ct", head)
	return versions, err
}

type bodyPrefix struct {
	count, budget int
	bodies        [][]byte
}

func (s *Store) readSummaries(ctx context.Context, home string, tree map[string]string, versions []noteVersion, query string, prefix *bodyPrefix) ([]Note, error) {
	notes := make([]Note, 0, len(versions))
	if len(versions) == 0 {
		return notes, nil
	}
	var requests bytes.Buffer
	for _, current := range versions {
		requests.WriteString(tree[current.id])
		requests.WriteByte('\n')
	}
	read := func(output io.Reader) error {
		records := bufio.NewReader(output)
		contents := bufio.NewReaderSize(nil, maxHeaderBytes)
		for _, current := range versions {
			header, err := records.ReadSlice('\n')
			if err != nil {
				return err
			}
			fields := strings.Fields(string(header))
			if len(fields) != 3 || fields[0] != tree[current.id] || fields[1] != "blob" {
				return errors.New("unexpected response in note blob batch")
			}
			size, err := strconv.ParseInt(fields[2], 10, 64)
			if err != nil || size < 0 || size > MaxBodyBytes+maxHeaderBytes+8 {
				return errors.New("invalid size in note blob batch")
			}
			blob := io.LimitedReader{R: records, N: size}
			contents.Reset(&blob)
			metadata, err := readMetadata(contents)
			if err != nil {
				return err
			}
			if prefix != nil && len(prefix.bodies) < prefix.count {
				length := int(blob.N) + contents.Buffered()
				if length > prefix.budget {
					prefix.count = len(prefix.bodies)
				} else {
					body := make([]byte, length)
					if _, err := io.ReadFull(contents, body); err != nil {
						return err
					}
					prefix.bodies = append(prefix.bodies, body)
					prefix.budget -= length
				}
			}
			match := query == "" || strings.Contains(strings.ToLower(metadata.Title+"\n"+metadata.Description), query)
			if !match {
				body, err := io.ReadAll(contents)
				if err != nil {
					return err
				}
				match = bytes.Contains(bytes.ToLower(body), []byte(query))
			}
			// The buffered front-matter reader may already have consumed part of the body.
			if _, err := io.CopyN(io.Discard, records, blob.N); err != nil {
				return err
			}
			if separator, err := records.ReadByte(); err != nil || separator != '\n' {
				return errors.New("missing separator in note blob batch")
			}
			if match {
				notes = append(notes, metadata.note(current.id, current.version))
			}
		}
		return nil
	}
	err := s.stream(ctx, home, requests.Bytes(), read, "cat-file", "--batch")
	return notes, err
}

func gitVersion(revision, timestamp string) (Version, error) {
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if !isHex(revision, revisionLength) || err != nil {
		return Version{}, errors.New("invalid version in note history")
	}
	return Version{Revision: revision, UpdatedAt: time.Unix(seconds, 0).UTC()}, nil
}

func (s *Store) stream(ctx context.Context, home string, input []byte, read func(io.Reader) error, args ...string) error {
	command := s.command(ctx, home, input, args...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	pipe, err := command.StdoutPipe()
	if err != nil {
		return err
	}
	if err := command.Start(); err != nil {
		return err
	}
	readErr := read(pipe)
	if readErr != nil {
		_ = command.Process.Kill()
	}
	waitErr := command.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	if errors.Is(readErr, errListComplete) {
		return nil
	}
	if waitErr != nil && stderr.Len() > 0 {
		return fmt.Errorf("git %s: %w: %s", args[0], waitErr, bytes.TrimSpace(stderr.Bytes()))
	}
	if readErr != nil {
		return readErr
	}
	return waitErr
}
