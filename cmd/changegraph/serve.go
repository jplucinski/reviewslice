package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jedrz/changegraph/internal/transport/localapi"
	"github.com/jedrz/changegraph/internal/worker"
)

const (
	workerModeEnv     = "CHANGEGRAPH_WORKER_MODE"
	workerDirEnv      = "CHANGEGRAPH_STATE_DIR"
	workerModeServe   = "serve"
	workerModeConnect = "connect"

	humanTokenFile = "human.token"
	agentTokenFile = "agent.token"
	workerLogFile  = "worker.log"
)

func init() {
	switch os.Getenv(workerModeEnv) {
	case workerModeServe:
		os.Exit(serveProcess())
	case workerModeConnect:
		os.Exit(connectProcess())
	}
}

func serveProcess() int {
	dir := os.Getenv(workerDirEnv)
	if dir == "" {
		fmt.Fprintln(os.Stderr, "state directory is required")
		return 1
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	logFile, err := os.OpenFile(filepath.Join(dir, workerLogFile), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer logFile.Close()
	os.Stderr = logFile
	fmt.Fprintf(os.Stderr, "argv %q\n", os.Args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	app, err := composeApplication(ctx, dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = app.sched.Run(ctx)
	}()

	runErr := worker.Run(ctx, worker.Config{Dir: dir, Checkpoints: app.store}, bindWorkerCredentials(dir, app.services))
	stop()
	<-done
	closeErr := app.store.Close()
	if runErr != nil && !errors.Is(runErr, context.Canceled) {
		fmt.Fprintln(os.Stderr, runErr)
		return 1
	}
	if closeErr != nil {
		fmt.Fprintln(os.Stderr, closeErr)
		return 1
	}
	return 0
}

func connectProcess() int {
	dir := os.Getenv(workerDirEnv)
	if dir == "" {
		fmt.Fprintln(os.Stderr, "state directory is required")
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ep, err := worker.StartOrConnect(ctx, worker.Config{Dir: dir})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := json.NewEncoder(os.Stdout).Encode(ep); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// bindWorkerCredentials reads the token files worker.Run writes before it accepts calls.
// The same bytes select the human or agent actor. authorKind on the payload does not.
func bindWorkerCredentials(dir string, services localapi.Services) http.Handler {
	var (
		once sync.Once
		next http.Handler
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() {
			human, herr := os.ReadFile(filepath.Join(dir, humanTokenFile))
			agent, aerr := os.ReadFile(filepath.Join(dir, agentTokenFile))
			if herr != nil || aerr != nil {
				next = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusServiceUnavailable)
					_, _ = w.Write([]byte(`{"error":{"code":"UNAUTHORIZED","retryable":true,"suggestedAction":"start the worker again"}}`))
				})
				return
			}
			next = localapi.NewHandler(services, localapi.Credentials{
				Human: strings.TrimSpace(string(human)),
				Agent: strings.TrimSpace(string(agent)),
			})
		})
		next.ServeHTTP(w, r)
	})
}
