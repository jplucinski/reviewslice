package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
)

// ErrWriterHeld means the shared session already has a different writer.
var ErrWriterHeld = errors.New("WRITER_HELD")

// Channel is one subscriber of the shared session.
type Channel string

const (
	// ChannelTUI is the human channel.
	ChannelTUI Channel = "tui"
	// ChannelAgent is the agent channel.
	ChannelAgent Channel = "agent"
)

// Subscriber is a channel cursor that survives restart.
type Subscriber struct {
	Channel     Channel
	LastVersion Version
}

// SharedView is the session and the coverage the engine calculated for it.
type SharedView struct {
	Session  SessionAggregate
	Coverage CoverageReport
}

// SharedSession is the single writer and the subscriber cursors for one store.
type SharedSession struct {
	svc    *Service
	store  SessionStore
	mu     sync.Mutex
	writer string
	subs   map[Channel]Version
}

// OpenShared binds a shared session to store.
func OpenShared(store SessionStore) (*SharedSession, error) {
	if store == nil {
		return nil, ErrSessionStoreRequired
	}
	return &SharedSession{
		svc:   NewSessionService(store, nil),
		store: store,
		subs:  map[Channel]Version{},
	}, nil
}

// CreateSession opens a session through the shared engine service.
func (s *SharedSession) CreateSession(ctx context.Context, cmd CreateSessionCommand) (Session, error) {
	if err := s.ready(ctx); err != nil {
		return Session{}, err
	}
	return s.svc.CreateSession(ctx, cmd)
}

// RecordDecision commits a human decision when this caller may write.
func (s *SharedSession) RecordDecision(ctx context.Context, cmd DecisionCommand, actor Actor) (CommandResult, error) {
	if err := s.allowWrite(ctx, actor.ID); err != nil {
		return CommandResult{}, err
	}
	return s.svc.RecordDecision(ctx, cmd, actor)
}

// ProposeDecision commits an agent proposal when this caller may write.
func (s *SharedSession) ProposeDecision(ctx context.Context, cmd DecisionCommand, actor Actor) (CommandResult, error) {
	if err := s.allowWrite(ctx, actor.ID); err != nil {
		return CommandResult{}, err
	}
	return s.svc.ProposeDecision(ctx, cmd, actor)
}

// View returns the stored session and engine coverage. It does not take the writer.
func (s *SharedSession) View(ctx context.Context, id SessionID) (SharedView, error) {
	if err := s.ready(ctx); err != nil {
		return SharedView{}, err
	}
	agg, err := s.store.Load(ctx, id)
	if err != nil {
		return SharedView{}, err
	}
	if agg.State == "" {
		return SharedView{}, fmt.Errorf("session not found")
	}
	coverage, err := s.svc.GetCoverage(ctx, id)
	if err != nil {
		return SharedView{}, err
	}
	return SharedView{Session: agg, Coverage: coverage}, nil
}

// Note records the version a channel has applied.
func (s *SharedSession) Note(ctx context.Context, channel Channel, version Version) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	if !knownChannel(channel) || version < 0 {
		return fmt.Errorf("subscriber is invalid")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subs[channel] = version
	return nil
}

// Subscribers returns the cursors kept for restart.
func (s *SharedSession) Subscribers(ctx context.Context) ([]Subscriber, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return subscriberSnapshot(s.subs), nil
}

// ClaimWriter takes the single writer for owner.
func (s *SharedSession) ClaimWriter(ctx context.Context, owner string) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return fmt.Errorf("writer is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.writer != "" && s.writer != owner {
		return ErrWriterHeld
	}
	s.writer = owner
	return nil
}

// ReleaseWriter drops the claim held by owner.
func (s *SharedSession) ReleaseWriter(ctx context.Context, owner string) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return fmt.Errorf("writer is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.writer != owner {
		return ErrWriterHeld
	}
	s.writer = ""
	return nil
}

// Restart returns a new handle on the same store and the same subscriber cursors.
// The writer claim is not carried across the restart.
func (s *SharedSession) Restart(ctx context.Context) (*SharedSession, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := &SharedSession{
		svc:   NewSessionService(s.store, nil),
		store: s.store,
		subs:  make(map[Channel]Version, len(s.subs)),
	}
	for channel, version := range s.subs {
		next.subs[channel] = version
	}
	return next, nil
}

func (s *SharedSession) ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || s.svc == nil || s.store == nil {
		return ErrSessionStoreRequired
	}
	return nil
}

func (s *SharedSession) allowWrite(ctx context.Context, actorID string) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	writer := s.writer
	s.mu.Unlock()
	if writer != "" && writer != actorID {
		return ErrWriterHeld
	}
	return nil
}

func knownChannel(channel Channel) bool {
	return channel == ChannelTUI || channel == ChannelAgent
}

func subscriberSnapshot(subs map[Channel]Version) []Subscriber {
	out := make([]Subscriber, 0, len(subs))
	for _, channel := range []Channel{ChannelTUI, ChannelAgent} {
		version, ok := subs[channel]
		if !ok {
			continue
		}
		out = append(out, Subscriber{Channel: channel, LastVersion: version})
	}
	return out
}

// WriteCredentialFile stores token so only the current user can read it.
func WriteCredentialFile(ctx context.Context, path, token string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(path) == "" || token == "" {
		return fmt.Errorf("credential path and token are required")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(token); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	if err := restrictCredential(path); err != nil {
		_ = os.Remove(path)
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

// CredentialOpenToOthers reports whether an ACL or mode grants someone else read access.
func CredentialOpenToOthers(ctx context.Context, path string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if strings.TrimSpace(path) == "" {
		return false, fmt.Errorf("credential path is required")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			return false, err
		}
		return info.Mode().Perm()&0o077 != 0, nil
	}
	script := `$p = $env:CG_CRED_PATH
$acl = Get-Acl -LiteralPath $p
$me = [System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value
if (-not $acl.AreAccessRulesProtected) { 'open'; exit 0 }
foreach ($ace in @($acl.Access)) {
  $sid = $ace.IdentityReference.Value
  try { $sid = $ace.IdentityReference.Translate([System.Security.Principal.SecurityIdentifier]).Value } catch {}
  if ($sid -ne $me) { 'open'; exit 0 }
}
'private'`
	out, err := powershell(path, script)
	if err != nil {
		return false, err
	}
	switch strings.TrimSpace(out) {
	case "private":
		return false, nil
	case "open":
		return true, nil
	default:
		return false, fmt.Errorf("PRIVATE_PATH")
	}
}

func restrictCredential(path string) error {
	if runtime.GOOS != "windows" {
		return os.Chmod(path, 0o600)
	}
	script := `$p = $env:CG_CRED_PATH
$me = [System.Security.Principal.WindowsIdentity]::GetCurrent().User
$acl = Get-Acl -LiteralPath $p
$acl.SetAccessRuleProtection($true, $false)
foreach ($ace in @($acl.Access)) { [void]$acl.RemoveAccessRule($ace) }
$rule = New-Object System.Security.AccessControl.FileSystemAccessRule($me, [System.Security.AccessControl.FileSystemRights]::FullControl, [System.Security.AccessControl.AccessControlType]::Allow)
$acl.AddAccessRule($rule)
Set-Acl -LiteralPath $p -AclObject $acl`
	_, err := powershell(path, script)
	if err != nil {
		return fmt.Errorf("PRIVATE_PATH: %w", err)
	}
	return nil
}

func powershell(path, script string) (string, error) {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "CG_CRED_PATH="+path)
	out, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(out))
		if text == "" {
			return "", err
		}
		return "", fmt.Errorf("%w: %s", err, text)
	}
	return string(out), nil
}
