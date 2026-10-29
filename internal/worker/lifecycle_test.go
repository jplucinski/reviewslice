package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	switch os.Getenv(modeEnv) {
	case modeServe:
		os.Exit(runServeHelper())
	case "client":
		os.Exit(runClientHelper())
	default:
		os.Exit(m.Run())
	}
}

func runServeHelper() int {
	dir := os.Getenv(dirEnv)
	openHelperLog(dir)
	if dir != "" {
		_ = protectPath(filepath.Join(dir, workerLogName), false)
		fmt.Fprintf(os.Stderr, "argv %q\n", os.Args)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := Run(ctx, Config{Dir: dir}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runClientHelper() int {
	dir := os.Getenv(dirEnv)
	openHelperLog(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := StartOrConnect(ctx, helperConfig(dir)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func openHelperLog(dir string) {
	if dir == "" {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, workerLogName), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	os.Stderr = f
}

func TestT64Stage1(t *testing.T) {
	t.Run("os_lock", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, workerLockName)
		first, err := tryAcquire(path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tryAcquire(path)
		if !errors.Is(err, errLockHeld) {
			t.Fatalf("second acquire = %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "worker.pid"), []byte("2147000001"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err = tryAcquire(path)
		if !errors.Is(err, errLockHeld) {
			t.Fatalf("stale pid acquire = %v", err)
		}
		if err := releaseLock(first); err != nil {
			t.Fatal(err)
		}
		second, err := tryAcquire(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := releaseLock(second); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("serve_exec", func(t *testing.T) {
		dir := t.TempDir()
		cmd, err := workerCommand(helperConfig(dir))
		if err != nil {
			t.Fatal(err)
		}
		if !commandDetached(cmd) {
			t.Fatal("worker command is not detached")
		}
		base := strings.ToLower(filepath.Base(cmd.Path))
		if base == "cmd.exe" || base == "sh" || base == "bash" {
			t.Fatalf("shell %s", cmd.Path)
		}
		for _, arg := range cmd.Args {
			if arg == "/c" || arg == "-c" || strings.Contains(strings.ToLower(arg), "token") {
				t.Fatalf("arg %q", arg)
			}
		}
	})

	t.Run("concurrent_start", func(t *testing.T) {
		dir := t.TempDir()
		pids := trackPIDs(t, dir)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		type result struct {
			ep  Endpoint
			err error
		}
		out := make([]result, 2)
		done := make(chan struct{})
		go func() {
			out[0].ep, out[0].err = StartOrConnect(ctx, helperConfig(dir))
			done <- struct{}{}
		}()
		go func() {
			out[1].ep, out[1].err = StartOrConnect(ctx, helperConfig(dir))
			done <- struct{}{}
		}()
		<-done
		<-done
		if out[0].err != nil || out[1].err != nil {
			fatalWorker(t, dir, "start %v %v", out[0].err, out[1].err)
		}
		if out[0].ep != out[1].ep || out[0].ep.InstanceID == "" || out[0].ep.Protocol != ProtocolMajor {
			fatalWorker(t, dir, "endpoints %#v %#v", out[0].ep, out[1].ep)
		}
		pids.note(t, dir)
		if _, err := Discover(ctx, dir); err != nil {
			fatalWorker(t, dir, "discover %v", err)
		}
	})

	t.Run("client_exit", func(t *testing.T) {
		dir := t.TempDir()
		pids := trackPIDs(t, dir)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ep, err := StartOrConnect(ctx, helperConfig(dir))
		if err != nil {
			fatalWorker(t, dir, "start %v", err)
		}
		pids.note(t, dir)
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "-test.run=^$")
		cmd.Env = setEnv(setEnv(os.Environ(), modeEnv, "client"), dirEnv, dir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("client exit: %v %s", err, out)
		}
		got, err := Discover(ctx, dir)
		if err != nil {
			fatalWorker(t, dir, "discover after client %v", err)
		}
		if got != ep {
			t.Fatalf("endpoint after client = %#v, want %#v", got, ep)
		}
	})

	t.Run("stale_discovery", func(t *testing.T) {
		dir := t.TempDir()
		pids := trackPIDs(t, dir)
		body, err := json.Marshal(discoveryDoc{Port: 1, Protocol: ProtocolMajor, InstanceID: "dead", PID: 2147000001})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, discoveryFileName), body, 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ep, err := StartOrConnect(ctx, helperConfig(dir))
		if err != nil {
			fatalWorker(t, dir, "start %v", err)
		}
		if ep.InstanceID == "dead" || ep.Port == 1 {
			t.Fatalf("trusted stale discovery %#v", ep)
		}
		got, err := Discover(ctx, dir)
		if err != nil || got != ep {
			fatalWorker(t, dir, "discover %#v %v", got, err)
		}
		pids.note(t, dir)
	})

	t.Run("live_lock", func(t *testing.T) {
		dir := t.TempDir()
		pids := trackPIDs(t, dir)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ep, err := StartOrConnect(ctx, helperConfig(dir))
		if err != nil {
			fatalWorker(t, dir, "start %v", err)
		}
		pids.note(t, dir)
		if _, err := tryAcquire(filepath.Join(dir, workerLockName)); !errors.Is(err, errLockHeld) {
			t.Fatalf("live lock = %v", err)
		}
		if err := rewritePID(dir, 2147000001); err != nil {
			t.Fatal(err)
		}
		again, err := StartOrConnect(ctx, helperConfig(dir))
		if err != nil {
			fatalWorker(t, dir, "reconnect %v", err)
		}
		if again != ep {
			t.Fatalf("reconnect = %#v, want %#v", again, ep)
		}
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "-test.run=^$")
		cmd.Env = setEnv(setEnv(os.Environ(), modeEnv, modeServe), dirEnv, dir)
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("second serve stole the lock: %s", out)
		}
		got, err := Discover(ctx, dir)
		if err != nil {
			fatalWorker(t, dir, "discover %v", err)
		}
		if got.InstanceID != ep.InstanceID || got.Port != ep.Port {
			t.Fatalf("instance changed to %#v", got)
		}
	})
}

func helperConfig(dir string) Config {
	return Config{Dir: dir, Args: []string{"-test.run=^$"}}
}

type pidTracker struct {
	pids []int
}

func trackPIDs(t *testing.T, dir string) *pidTracker {
	t.Helper()
	tr := &pidTracker{}
	t.Cleanup(func() {
		for _, pid := range tr.pids {
			p, err := os.FindProcess(pid)
			if err != nil {
				continue
			}
			_ = p.Kill()
			_, _ = p.Wait()
		}
	})
	return tr
}

func (tr *pidTracker) note(t *testing.T, dir string) {
	t.Helper()
	pid, err := workerPID(dir)
	if err != nil {
		t.Fatal(err)
	}
	tr.pids = append(tr.pids, pid)
}

func rewritePID(dir string, pid int) error {
	path := filepath.Join(dir, discoveryFileName)
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc discoveryDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return err
	}
	doc.PID = pid
	next, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, next, 0o600); err != nil {
		return err
	}
	return protectPath(path, false)
}

func fatalWorker(t *testing.T, dir string, format string, args ...any) {
	t.Helper()
	logBody, _ := os.ReadFile(filepath.Join(dir, workerLogName))
	t.Fatalf(format+"\nworker.log:\n%s", append(args, logBody)...)
}

func TestT64Stage2(t *testing.T) {
	dir, ep := startForTest(t)

	t.Run("atomic_discovery", func(t *testing.T) {
		body := readDiscovery(t, dir)
		var doc discoveryDoc
		if err := json.Unmarshal(body, &doc); err != nil {
			t.Fatal(err)
		}
		if doc.Port != ep.Port || doc.Protocol != ProtocolMajor || doc.InstanceID != ep.InstanceID {
			t.Fatalf("discovery %#v", doc)
		}
		if doc.Credentials.Human != humanCredFile || doc.Credentials.Agent != agentCredFile {
			t.Fatalf("credential refs %#v", doc.Credentials)
		}
		leftover, err := filepath.Glob(filepath.Join(dir, ".discovery-*.tmp"))
		if err != nil {
			t.Fatal(err)
		}
		if len(leftover) != 0 {
			t.Fatalf("temp discovery left behind: %v", leftover)
		}
	})

	t.Run("separate_credentials", func(t *testing.T) {
		human := readToken(t, dir, humanCredFile)
		agent := readToken(t, dir, agentCredFile)
		if human == agent || len(human) < 32 || len(agent) < 32 {
			t.Fatal("human and agent credentials are not distinct secrets")
		}
		body := readDiscovery(t, dir)
		if bytes.Contains(body, []byte(human)) || bytes.Contains(body, []byte(agent)) {
			t.Fatal("discovery contains a credential")
		}
		logBody, err := os.ReadFile(filepath.Join(dir, workerLogName))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(logBody, []byte("argv")) {
			t.Fatalf("argv was not recorded: %s", logBody)
		}
		if bytes.Contains(logBody, []byte(human)) || bytes.Contains(logBody, []byte(agent)) {
			t.Fatal("credential was written to the worker log or argv")
		}
	})

	t.Run("other_user_read", func(t *testing.T) {
		assertPrivate(t, dir, filepath.Join(dir, humanCredFile), filepath.Join(dir, agentCredFile), filepath.Join(dir, discoveryFileName))
	})

	t.Run("handshake", func(t *testing.T) {
		human := readToken(t, dir, humanCredFile)
		agent := readToken(t, dir, agentCredFile)
		bogus := "not-a-real-token"
		status, body, err := fetchHealth(ep.Port, "")
		if err != nil || status != http.StatusUnauthorized {
			t.Fatalf("missing token status %d %v %s", status, err, body)
		}
		status, body, err = fetchHealth(ep.Port, bogus)
		if err != nil || status != http.StatusUnauthorized {
			t.Fatalf("bad token status %d %v %s", status, err, body)
		}
		if bytes.Contains(body, []byte(bogus)) {
			t.Fatal("error response echoes the token")
		}
		assertHealth(t, ep, human)
		assertHealth(t, ep, agent)
	})

	t.Run("stale_instance", func(t *testing.T) {
		if err := rewriteInstance(dir, "stale-instance"); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, err := Discover(ctx, dir)
		if errorCode(err) != CodeDiscoveryStale {
			t.Fatalf("discover = %v", err)
		}
		assertHealth(t, ep, readToken(t, dir, humanCredFile))
	})
}

func TestWorkerLifecycle(t *testing.T) {
	t.Run("simultaneous_starts", func(t *testing.T) {
		dir := t.TempDir()
		pids := trackPIDs(t, dir)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		type result struct {
			ep  Endpoint
			err error
		}
		out := make([]result, 2)
		done := make(chan struct{})
		for i := 0; i < 2; i++ {
			go func(i int) {
				out[i].ep, out[i].err = StartOrConnect(ctx, helperConfig(dir))
				done <- struct{}{}
			}(i)
		}
		<-done
		<-done
		if out[0].err != nil || out[1].err != nil || out[0].ep != out[1].ep || out[0].ep.InstanceID == "" {
			fatalWorker(t, dir, "starts %#v %#v", out[0], out[1])
		}
		pids.note(t, dir)
	})

	t.Run("client_exit", func(t *testing.T) {
		dir, ep, _ := startTracked(t)
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "-test.run=^$")
		cmd.Env = setEnv(setEnv(os.Environ(), modeEnv, "client"), dirEnv, dir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("client exit: %v %s", err, out)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		got, err := Discover(ctx, dir)
		if err != nil || got != ep {
			fatalWorker(t, dir, "after client %#v %v", got, err)
		}
	})

	t.Run("kill", func(t *testing.T) {
		dir, ep, pids := startTracked(t)
		pid, err := workerPID(dir)
		if err != nil {
			t.Fatal(err)
		}
		proc, err := os.FindProcess(pid)
		if err != nil {
			t.Fatal(err)
		}
		if err := proc.Kill(); err != nil {
			t.Fatal(err)
		}
		_, _ = proc.Wait()
		waitDown(t, dir)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		next, err := StartOrConnect(ctx, helperConfig(dir))
		if err != nil {
			fatalWorker(t, dir, "restart %v", err)
		}
		if next.InstanceID == "" || next.InstanceID == ep.InstanceID {
			t.Fatalf("restart instance %#v", next)
		}
		pids.note(t, dir)
	})

	t.Run("stale_discovery", func(t *testing.T) {
		dir := t.TempDir()
		pids := trackPIDs(t, dir)
		body, err := json.Marshal(discoveryDoc{Port: 1, Protocol: ProtocolMajor, InstanceID: "dead", PID: 2147000001})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, discoveryFileName), body, 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ep, err := StartOrConnect(ctx, helperConfig(dir))
		if err != nil {
			fatalWorker(t, dir, "start %v", err)
		}
		if ep.InstanceID == "dead" || ep.Port == 1 {
			t.Fatalf("trusted stale discovery %#v", ep)
		}
		pids.note(t, dir)
	})

	t.Run("wrong_token", func(t *testing.T) {
		dir, ep, _ := startTracked(t)
		status, body, err := fetchHealth(ep.Port, "wrong-token")
		if err != nil || status != http.StatusUnauthorized {
			t.Fatalf("status %d %v %s", status, err, body)
		}
		if bytes.Contains(body, []byte("wrong-token")) {
			t.Fatal("error response echoes the token")
		}
		assertHealth(t, ep, readToken(t, dir, humanCredFile))
	})
}

func startForTest(t *testing.T) (string, Endpoint) {
	t.Helper()
	dir, ep, _ := startTracked(t)
	return dir, ep
}

func startTracked(t *testing.T) (string, Endpoint, *pidTracker) {
	t.Helper()
	dir := t.TempDir()
	pids := trackPIDs(t, dir)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	ep, err := StartOrConnect(ctx, helperConfig(dir))
	if err != nil {
		fatalWorker(t, dir, "start %v", err)
	}
	pids.note(t, dir)
	return dir, ep, pids
}

func assertPrivate(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		allowed, err := foreignReadAllowed(path)
		if err != nil {
			t.Fatal(path, err)
		}
		if allowed {
			t.Fatalf("another principal can read %s", path)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.IsDir() {
			continue
		}
		if _, err := os.ReadFile(path); err != nil {
			t.Fatalf("owner cannot read %s: %v", path, err)
		}
	}
}

func assertHealth(t *testing.T, ep Endpoint, token string) {
	t.Helper()
	status, body, err := fetchHealth(ep.Port, token)
	if err != nil || status != http.StatusOK {
		t.Fatalf("health %d %v %s", status, err, body)
	}
	var got healthBody
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Ready || got.Protocol != ep.Protocol || got.InstanceID != ep.InstanceID {
		t.Fatalf("health %#v", got)
	}
}

func fetchHealth(port int, token string) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+fmtPort(port)+"/v1/health", nil)
	if err != nil {
		return 0, nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := loopbackClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, body, err
}

func readDiscovery(t *testing.T, dir string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, discoveryFileName))
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func readToken(t *testing.T, dir, name string) string {
	t.Helper()
	token, err := readCredential(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func rewriteInstance(dir, instanceID string) error {
	path := filepath.Join(dir, discoveryFileName)
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc discoveryDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return err
	}
	doc.InstanceID = instanceID
	next, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, next, 0o600); err != nil {
		return err
	}
	return protectPath(path, false)
}

func waitDown(t *testing.T, dir string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_, err := Discover(ctx, dir)
		cancel()
		if err != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("worker still ready after kill")
}
