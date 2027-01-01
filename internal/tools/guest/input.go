// Package guest reads bounded workspace inputs in the offline executable.
package guest

import (
	"encoding/json"
	"errors"
	"io"
	"os"
)

const Binary = "poketto-tools"

func Available(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.Mode().IsRegular()
}

func Read(name string, target any) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	const max = 2 << 20
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || len(b) > max {
		return errors.New("invalid workspace input")
	}
	return json.Unmarshal(b, target)
}
