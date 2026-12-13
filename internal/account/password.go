package account

import (
	"context"

	"golang.org/x/crypto/argon2"
)

const (
	saltSize     = 16
	hashSize     = 32
	argonMemory  = 64 * 1024 // KiB per derivation.
	argonPasses  = 3
	argonThreads = 1
)

// Bound concurrent memory-intensive work across all stores in this process.
var passwordWorkers = make(chan struct{}, 2)

func derivePassword(ctx context.Context, password string, salt []byte) ([]byte, error) {
	select {
	case passwordWorkers <- struct{}{}:
		defer func() { <-passwordWorkers }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	hash := argon2.IDKey([]byte(password), salt, argonPasses, argonMemory, argonThreads, hashSize)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return hash, nil
}
