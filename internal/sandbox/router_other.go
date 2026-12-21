//go:build !linux

package sandbox

import "errors"

func NewRouter(string, string, bool) (*Router, error) {
	return nil, errors.New("Sandcrab node routing requires Linux")
}
