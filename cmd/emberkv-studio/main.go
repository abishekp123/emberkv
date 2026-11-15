package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/abishekp123/emberkv"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	dir := flag.String("dir", "./studio-data", "database directory")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, *addr, *dir); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func serve(ctx context.Context, addr, dir string) (result error) {
	db, err := emberkv.Open(dir)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, db.Close()) }()
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w (choose another port with -addr)", addr, err)
	}
	// Stop admission before waiting, so no handler can outlive the DB handle.
	var gate sync.Mutex
	var requests sync.WaitGroup
	stopping := false
	handler := newStudio(db).handler()
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gate.Lock()
		if stopping {
			gate.Unlock()
			http.Error(w, "Server is shutting down", http.StatusServiceUnavailable)
			return
		}
		requests.Add(1)
		gate.Unlock()
		defer requests.Done()
		handler.ServeHTTP(w, r)
	})
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	log.Printf("EmberKV Studio: http://%s (database: %s)", listener.Addr(), dir)
	select {
	case err = <-done:
	case <-ctx.Done():
		gate.Lock()
		stopping = true
		gate.Unlock()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err = server.Shutdown(shutdownCtx)
		cancel()
		if err != nil {
			err = errors.Join(err, server.Close())
		}
		serveErr := <-done
		if !errors.Is(serveErr, http.ErrServerClosed) {
			err = errors.Join(err, serveErr)
		}
	}
	gate.Lock()
	stopping = true
	gate.Unlock()
	_ = server.Close()
	requests.Wait() // includes active storage calls even if a connection was closed
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("HTTP server: %w", err)
	}
	return nil
}
