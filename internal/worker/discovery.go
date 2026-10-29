package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	discoveryFileName = "discovery.json"
	humanCredFile     = "human.token"
	agentCredFile     = "agent.token"
)

type discoveryDoc struct {
	Port        int            `json:"port"`
	Protocol    int            `json:"protocol"`
	InstanceID  string         `json:"instanceId"`
	PID         int            `json:"pid"`
	Credentials CredentialRefs `json:"credentials"`
}

// Discover reads discovery and accepts it only after a loopback health handshake.
// The PID in the file is not proof that this endpoint is live.
func Discover(ctx context.Context, dir string) (Endpoint, error) {
	if err := ctx.Err(); err != nil {
		return Endpoint{}, err
	}
	path := filepath.Join(dir, discoveryFileName)
	body, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Endpoint{}, &Error{
				Code:            CodeDiscoveryMissing,
				Description:     "discovery file is absent",
				SuggestedAction: "start the worker",
				err:             err,
			}
		}
		return Endpoint{}, &Error{
			Code:            CodeDiscoveryStale,
			Description:     "discovery file cannot be read",
			SuggestedAction: "start the worker again",
			err:             err,
		}
	}
	var doc discoveryDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return Endpoint{}, &Error{
			Code:            CodeDiscoveryStale,
			Description:     "discovery file is not valid",
			SuggestedAction: "start the worker again",
			err:             err,
		}
	}
	ep := Endpoint{
		Port:        doc.Port,
		Protocol:    doc.Protocol,
		InstanceID:  doc.InstanceID,
		Credentials: doc.Credentials,
	}
	if ep.InstanceID == "" || ep.Port <= 0 {
		return Endpoint{}, &Error{
			Code:            CodeDiscoveryStale,
			Description:     "discovery file has no endpoint",
			SuggestedAction: "start the worker again",
		}
	}
	if ep.Protocol != ProtocolMajor {
		return Endpoint{}, &Error{
			Code:            CodeProtocolMismatch,
			Description:     "worker protocol major does not match this client",
			SuggestedAction: "upgrade the client to the worker protocol",
		}
	}
	if err := handshake(ctx, dir, ep); err != nil {
		return Endpoint{}, err
	}
	return ep, nil
}

func handshake(ctx context.Context, dir string, ep Endpoint) error {
	token, err := readCredential(dir, ep.Credentials.Human)
	if err != nil {
		return staleDiscovery(err)
	}
	hctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(hctx, http.MethodGet, "http://127.0.0.1:"+fmtPort(ep.Port)+"/v1/health", nil)
	if err != nil {
		return staleDiscovery(err)
	}
	req.Close = true
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := loopbackClient.Do(req)
	if err != nil {
		return staleDiscovery(err)
	}
	defer res.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return staleDiscovery(err)
	}
	if res.StatusCode == http.StatusUnauthorized {
		return &Error{
			Code:            CodeUnauthorized,
			Description:     "worker rejected the credential",
			SuggestedAction: "use the human or agent credential file for this user",
		}
	}
	if res.StatusCode != http.StatusOK {
		return staleDiscovery(errors.New("health status"))
	}
	var hb healthBody
	if err := json.Unmarshal(payload, &hb); err != nil {
		return staleDiscovery(err)
	}
	if hb.Protocol != ProtocolMajor {
		return &Error{
			Code:            CodeProtocolMismatch,
			Description:     "worker protocol major does not match this client",
			SuggestedAction: "upgrade the client to the worker protocol",
		}
	}
	if !hb.Ready || hb.InstanceID != ep.InstanceID || hb.Protocol != ep.Protocol {
		return staleDiscovery(errors.New("health identity"))
	}
	return nil
}

func staleDiscovery(err error) error {
	return &Error{
		Code:            CodeDiscoveryStale,
		Description:     "worker handshake failed",
		SuggestedAction: "start the worker again",
		err:             err,
	}
}

func createCredentials(dir string) (human, agent []byte, refs CredentialRefs, err error) {
	humanToken, err := newSecret()
	if err != nil {
		return nil, nil, CredentialRefs{}, err
	}
	agentToken, err := newSecret()
	if err != nil {
		return nil, nil, CredentialRefs{}, err
	}
	refs = CredentialRefs{Human: humanCredFile, Agent: agentCredFile}
	if err := writePrivate(filepath.Join(dir, refs.Human), []byte(humanToken)); err != nil {
		return nil, nil, CredentialRefs{}, err
	}
	if err := writePrivate(filepath.Join(dir, refs.Agent), []byte(agentToken)); err != nil {
		return nil, nil, CredentialRefs{}, err
	}
	return []byte(humanToken), []byte(agentToken), refs, nil
}

func writePrivate(path string, data []byte) error {
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	if err := protectPath(path, false); err != nil {
		_ = os.Remove(path)
		return privatePath(err)
	}
	return nil
}

func readCredential(dir, name string) (string, error) {
	if name != humanCredFile && name != agentCredFile {
		return "", errors.New("credential ref")
	}
	body, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(body))
	if token == "" {
		return "", errors.New("empty credential")
	}
	return token, nil
}

func publishDiscovery(dir string, ep Endpoint, pid int) error {
	body, err := json.Marshal(discoveryDoc{
		Port:        ep.Port,
		Protocol:    ep.Protocol,
		InstanceID:  ep.InstanceID,
		PID:         pid,
		Credentials: ep.Credentials,
	})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".discovery-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	done := false
	defer func() {
		if !done {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.Write(body); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := protectPath(tmpName, false); err != nil {
		return err
	}
	dest := filepath.Join(dir, discoveryFileName)
	if err := replaceFile(tmpName, dest); err != nil {
		return err
	}
	if err := protectPath(dest, false); err != nil {
		return err
	}
	done = true
	return nil
}

func removeDiscovery(dir string) {
	_ = os.Remove(filepath.Join(dir, discoveryFileName))
}

func workerPID(dir string) (int, error) {
	body, err := os.ReadFile(filepath.Join(dir, discoveryFileName))
	if err != nil {
		return 0, err
	}
	var doc discoveryDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return 0, err
	}
	if doc.PID <= 1 {
		return 0, errors.New("worker pid")
	}
	return doc.PID, nil
}
