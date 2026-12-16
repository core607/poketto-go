// The sandbox executes this binary through sb. Never run a guest manifest in the server.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/core607/poketto-go/internal/guestcmd"
)

func main() {
	if err := os.Chdir("/workspace"); err != nil {
		fmt.Fprintln(os.Stderr, "workspace unavailable")
		os.Exit(1)
	}
	registry, err := guestcmd.Registry()
	if err == nil {
		err = registry.Serve(context.Background(), os.Args[1:], os.Stdin, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
