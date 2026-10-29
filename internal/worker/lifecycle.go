// Package worker runs one local review process behind an OS lock.
package worker

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"crypto/subtle"

	"github.com/jedrz/changegraph/internal/engine"
)

const (
	// ProtocolMajor is the worker wire protocol major version.
	ProtocolMajor = 1

	modeEnv   = "CHANGEGRAPH_WORKER_MODE"
	dirEnv    = "CHANGEGRAPH_STATE_DIR"
	modeServe = "serve"

	workerLockName = "worker.lock"
	spawnLockName  = "spawn.lock"
	workerLogName  = "worker.log"

	shutdownTimeout = 5 * time.Second
	lockPoll        = 20 * time.Millisecond
)

const (
	// CodeLockHeld means a live process owns the worker lock.
	CodeLockHeld = "LOCK_HELD"
	// CodeDiscoveryMissing means the discovery file is not present.
	CodeDiscoveryMissing = "DISCOVERY_MISSING"
	// CodeDiscoveryStale means discovery failed the health handshake.
	CodeDiscoveryStale = "DISCOVERY_STALE"
	// CodeProtocolMismatch means the worker major version is not supported.
	CodeProtocolMismatch = "PROTOCOL_MISMATCH"
	// CodeStartTimeout means the worker was not ready before the deadline.
	CodeStartTimeout = "START_TIMEOUT"
	// CodeStartFailed means the worker process exited before readiness.
	CodeStartFailed = "START_FAILED"
	// CodeConfig means the state directory cannot be used.
	CodeConfig = "CONFIG"
	// CodeBind means loopback listen failed.
	CodeBind = "BIND"
	// CodePublish means discovery could not be published.
	CodePublish = "PUBLISH"
	// CodeUnauthorized means the caller did not present a current user credential.
	CodeUnauthorized = "UNAUTHORIZED"
	// CodePrivate means a state path is readable by someone other than the current user.
	CodePrivate = "PRIVATE_PATH"
)

// Config is the worker process and state-directory configuration.
// Args are extra argv for the re-exec'd binary. Nil selects the serve subcommand.
// The token is never placed in Args or the environment.
// Checkpoints enables engine recovery under the worker lock before discovery is published.
type Config struct {
	Dir         string
	Args        []string
	Checkpoints engine.CheckpointStore
}

// CredentialRefs names the human and agent credential files. It does not contain secrets.
type CredentialRefs struct {
	Human string `json:"human"`
	Agent string `json:"agent"`
}

// Endpoint is a loopback worker reached after a health handshake.
type Endpoint struct {
	Port        int
	Protocol    int
	InstanceID  string
	Credentials CredentialRefs
}

// Error is a worker failure with a stable code and a next action.
type Error struct {
	Code            string
	Description     string
	SuggestedAction string
	err             error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	msg := e.Code + ": " + e.Description
	if e.SuggestedAction != "" {
		msg += "; next: " + e.SuggestedAction
	}
	if e.err != nil {
		msg += ": " + e.err.Error()
	}
	return msg
}

func (e *Error) Unwrap() error { return e.err }

var errLockHeld = errors.New("lock held")

var loopbackClient = &http.Client{
	Timeout: 500 * time.Millisecond,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return errors.New("redirect refused")
	},
	Transport: &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
	},
}

type healthBody struct {
	Protocol   int    `json:"protocol"`
	InstanceID string `json:"instanceId"`
	Ready      bool   `json:"ready"`
}

// LockHeld reports whether a live worker holds the OS lock in dir.
func LockHeld(dir string) (bool, error) {
	return lockHeld(filepath.Join(dir, workerLockName))
}

// Run holds the worker lock, serves handler on 127.0.0.1, and publishes discovery.
// Canceling ctx shuts the server down. The lock is released when Run returns.
func Run(ctx context.Context, cfg Config, handler http.Handler) error {
	dir, err := prepareDir(cfg)
	if err != nil {
		return err
	}
	lock, err := tryAcquire(filepath.Join(dir, workerLockName))
	if err != nil {
		if errors.Is(err, errLockHeld) {
			return &Error{
				Code:            CodeLockHeld,
				Description:     "worker lock is held by a live process",
				SuggestedAction: "connect to the running worker",
				err:             err,
			}
		}
		return err
	}
	defer releaseLock(lock)
	if err := protectPath(filepath.Join(dir, workerLockName), false); err != nil {
		return privatePath(err)
	}
	if cfg.Checkpoints != nil {
		if _, err := engine.Recover(ctx, cfg.Checkpoints); err != nil {
			return err
		}
	}

	human, agent, refs, err := createCredentials(dir)
	if err != nil {
		return err
	}
	ln, port, err := listenLoopback(ctx)
	if err != nil {
		return err
	}
	instanceID, err := newInstanceID()
	if err != nil {
		ln.Close()
		return err
	}
	ep := Endpoint{Port: port, Protocol: ProtocolMajor, InstanceID: instanceID, Credentials: refs}
	srv := &http.Server{
		Handler:           serveHandler(ep, human, agent, handler),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	if err := publishDiscovery(dir, ep, os.Getpid()); err != nil {
		_ = shutdownServer(srv)
		<-errCh
		return &Error{
			Code:            CodePublish,
			Description:     "discovery was not published",
			SuggestedAction: "retry StartOrConnect",
			err:             err,
		}
	}

	select {
	case <-ctx.Done():
		shutErr := shutdownServer(srv)
		<-errCh
		removeDiscovery(dir)
		return shutErr
	case err := <-errCh:
		removeDiscovery(dir)
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// StartOrConnect returns the running worker, starting one process when the lock is free.
// Two overlapping calls share one worker. The caller exiting does not stop that process.
func StartOrConnect(ctx context.Context, cfg Config) (Endpoint, error) {
	dir, err := prepareDir(cfg)
	if err != nil {
		return Endpoint{}, err
	}
	cfg.Dir = dir

	ep, discErr := Discover(ctx, dir)
	if discErr == nil {
		return ep, nil
	}
	if err := ctx.Err(); err != nil {
		return Endpoint{}, err
	}
	if !startable(discErr) {
		return Endpoint{}, discErr
	}

	spawn, err := acquire(ctx, filepath.Join(dir, spawnLockName))
	if err != nil {
		return Endpoint{}, err
	}
	defer releaseLock(spawn)

	ep, discErr = Discover(ctx, dir)
	if discErr == nil {
		return ep, nil
	}
	if err := ctx.Err(); err != nil {
		return Endpoint{}, err
	}
	if !startable(discErr) {
		return Endpoint{}, discErr
	}

	held, err := lockHeld(filepath.Join(dir, workerLockName))
	if err != nil {
		return Endpoint{}, err
	}
	if held && errorCode(discErr) == CodeProtocolMismatch {
		return Endpoint{}, discErr
	}

	var exited <-chan error
	if !held {
		exited, err = spawnWorker(cfg)
		if err != nil {
			return Endpoint{}, &Error{
				Code:            CodeStartFailed,
				Description:     "worker process was not started",
				SuggestedAction: "retry StartOrConnect",
				err:             err,
			}
		}
	}
	return waitReady(ctx, dir, cfg, exited)
}

func prepareDir(cfg Config) (string, error) {
	dir := cfg.Dir
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", &Error{
				Code:            CodeConfig,
				Description:     "user config directory is unavailable",
				SuggestedAction: "set Config.Dir to a writable directory",
				err:             err,
			}
		}
		dir = filepath.Join(base, "changegraph")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", &Error{
			Code:            CodeConfig,
			Description:     "state directory was not created",
			SuggestedAction: "choose a writable Config.Dir",
			err:             err,
		}
	}
	if err := protectPath(dir, true); err != nil {
		return "", privatePath(err)
	}
	return dir, nil
}

func listenLoopback(ctx context.Context) (net.Listener, int, error) {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, 0, &Error{
			Code:            CodeBind,
			Description:     "cannot bind 127.0.0.1",
			SuggestedAction: "retry; the OS chooses a free loopback port",
			err:             err,
		}
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || addr == nil || addr.Port <= 0 || !addr.IP.IsLoopback() {
		ln.Close()
		return nil, 0, &Error{
			Code:            CodeBind,
			Description:     "listener is not a loopback TCP port",
			SuggestedAction: "retry StartOrConnect",
		}
	}
	return ln, addr.Port, nil
}

type apiError struct {
	Code            string `json:"code"`
	Retryable       bool   `json:"retryable"`
	SuggestedAction string `json:"suggestedAction"`
}

func serveHandler(ep Endpoint, human, agent []byte, next http.Handler) http.Handler {
	body := healthBody{Protocol: ep.Protocol, InstanceID: ep.InstanceID, Ready: true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !credentialMatches(r.Header.Get("Authorization"), human, agent) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(apiError{
				Code:            CodeUnauthorized,
				Retryable:       false,
				SuggestedAction: "use the human or agent credential file for this user",
			})
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/health" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)
			return
		}
		if next == nil {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func credentialMatches(header string, human, agent []byte) bool {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	got := []byte(header[len(prefix):])
	return matchToken(got, human) || matchToken(got, agent)
}

func matchToken(got, want []byte) bool {
	if len(want) == 0 || len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

func newInstanceID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func newSecret() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func privatePath(err error) error {
	return &Error{
		Code:            CodePrivate,
		Description:     "state path is not private to the current user",
		SuggestedAction: "choose a directory owned by the current user and retry",
		err:             err,
	}
}

func shutdownServer(srv *http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	err := srv.Shutdown(ctx)
	if err != nil {
		_ = srv.Close()
	}
	return err
}

func spawnWorker(cfg Config) (<-chan error, error) {
	cmd, err := workerCommand(cfg)
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	ch := make(chan error, 1)
	go func() {
		ch <- cmd.Wait()
	}()
	return ch, nil
}

func workerCommand(cfg Config) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args := cfg.Args
	if args == nil {
		args = []string{modeServe}
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = setEnv(os.Environ(), modeEnv, modeServe)
	cmd.Env = setEnv(cmd.Env, dirEnv, cfg.Dir)
	cmd.Stdin = nil
	configureCommand(cmd)
	return cmd, nil
}

func setEnv(env []string, key, val string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			continue
		}
		out = append(out, entry)
	}
	return append(out, prefix+val)
}

func waitReady(ctx context.Context, dir string, cfg Config, exited <-chan error) (Endpoint, error) {
	var last error
	spawned := exited != nil
	timer := time.NewTimer(lockPoll)
	defer timer.Stop()
	for {
		ep, err := Discover(ctx, dir)
		if err == nil {
			return ep, nil
		}
		last = err
		if exited != nil {
			select {
			case werr := <-exited:
				ep, err = Discover(context.WithoutCancel(ctx), dir)
				if err == nil {
					return ep, nil
				}
				return Endpoint{}, &Error{
					Code:            CodeStartFailed,
					Description:     "worker process exited before it was ready",
					SuggestedAction: "read " + filepath.Join(dir, workerLogName) + " and retry",
					err:             errors.Join(werr, err),
				}
			default:
			}
		}
		if !spawned {
			held, herr := lockHeld(filepath.Join(dir, workerLockName))
			if herr != nil {
				return Endpoint{}, herr
			}
			if !held {
				exited, err = spawnWorker(cfg)
				if err != nil {
					return Endpoint{}, &Error{
						Code:            CodeStartFailed,
						Description:     "worker process was not started",
						SuggestedAction: "retry StartOrConnect",
						err:             err,
					}
				}
				spawned = true
			}
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(lockPoll)
		select {
		case <-ctx.Done():
			return Endpoint{}, &Error{
				Code:            CodeStartTimeout,
				Description:     "worker did not become ready before the deadline",
				SuggestedAction: "retry StartOrConnect",
				err:             errors.Join(ctx.Err(), last),
			}
		case <-timer.C:
		}
	}
}

func startable(err error) bool {
	switch errorCode(err) {
	case CodeDiscoveryMissing, CodeDiscoveryStale, CodeProtocolMismatch:
		return true
	default:
		return false
	}
}

func errorCode(err error) string {
	var we *Error
	if errors.As(err, &we) {
		return we.Code
	}
	return ""
}

func tryAcquire(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		if isLockConflict(err) {
			return nil, errLockHeld
		}
		return nil, err
	}
	return f, nil
}

func acquire(ctx context.Context, path string) (*os.File, error) {
	for {
		f, err := tryAcquire(path)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, errLockHeld) {
			return nil, err
		}
		timer := time.NewTimer(lockPoll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func releaseLock(f *os.File) error {
	if f == nil {
		return nil
	}
	uerr := unlockFile(f)
	cerr := f.Close()
	if uerr != nil {
		return uerr
	}
	return cerr
}

func lockHeld(path string) (bool, error) {
	f, err := tryAcquire(path)
	if errors.Is(err, errLockHeld) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, releaseLock(f)
}

func fmtPort(port int) string {
	return fmt.Sprintf("%d", port)
}
