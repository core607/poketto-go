package sandbox

import (
	"context"
	"errors"

	sandcrab "github.com/core607/sandcrab/sdk/go"
)

// Dispatcher callbacks share the application budget for a single command.
// Each callback receives file access scoped to that call by the SDK.
func staging(onCall CallHandler) func(context.Context, sandcrab.Call, sandcrab.SessionFiles) ([]byte, error) {
	remaining, files := MaxCaptureBytes, 0
	budget, deliveries := MaxPreloadBytes, MaxPreloadFiles
	return func(ctx context.Context, call sandcrab.Call, session sandcrab.SessionFiles) ([]byte, error) {
		read := func(ctx context.Context, name string) ([]byte, error) {
			if !validPath(name) || files >= 17 || remaining <= 0 {
				return nil, errors.New("file outside staging budget")
			}
			files++
			data, err := session.Snapshot(ctx, name, min(remaining, 1<<20))
			remaining -= len(data)
			return data, err
		}
		deliver := func(ctx context.Context, name string, data []byte) error {
			if !validPath(name) || deliveries == 0 || len(data) > min(budget, MaxFileBytes) {
				return errors.New("file outside input budget")
			}
			deliveries--
			budget -= len(data)
			return session.Upload(ctx, name, data, true)
		}
		return onCall(ctx, call.Payload, read, deliver)
	}
}
