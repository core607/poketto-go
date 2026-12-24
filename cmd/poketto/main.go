// Command poketto serves one local, private notebook instance on loopback.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/core607/poketto-go/internal/site"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	addr := value("POKETTO_ADDR", "127.0.0.1:8787")
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("POKETTO_ADDR requires a loopback IP and port")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("set DATABASE_URL to a dedicated Poketto Go database")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	boot, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	db, err := pgxpool.New(boot, dsn)
	if err != nil {
		return errors.New("check DATABASE_URL")
	}
	defer db.Close()
	if err := db.Ping(boot); err != nil {
		return errors.New("could not reach the Poketto database")
	}
	h, err := site.New(boot, db, value("POKETTO_DATA_DIR", "data"))
	if err != nil {
		return fmt.Errorf("prepare notebook: %w", err)
	}
	cancel()
	srv := http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       65 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	log.Printf("Poketto http://%s", listener.Addr())
	done := make(chan error, 1)
	go h.CollectCopies(ctx)
	go h.SyncSteam(ctx)
	go func() { done <- srv.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, finish := context.WithTimeout(context.Background(), 10*time.Second)
		defer finish()
		if err := srv.Shutdown(shutdown); err != nil {
			srv.Close()
			return err
		}
		return nil
	}
}

func value(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
