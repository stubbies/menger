package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/stubbies/menger/internal/plugins"
)

var (
	ErrPolicy     = errors.New("invalid MCP operation policy")
	ErrAccess     = errors.New("MCP access denied")
	namePattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)
	actionPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	pinPattern    = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

const maxInput = 4096

type step struct {
	Pin      string  `json:"pin"`
	Action   string  `json:"action"`
	Expected *string `json:"expected_output"`
}
type operation struct {
	Name      string `json:"name"`
	TimeoutMS int    `json:"timeout_ms"`
	Steps     []step `json:"steps"`
}

type Server struct {
	host       plugins.Host
	operations []operation
	accessPath string
	accessHash [32]byte
	expiry     time.Time
}

func readFile(path string, private bool) ([]byte, error) {
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, ErrPolicy
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() {
		return nil, ErrPolicy
	}
	if private {
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(st.Uid) != os.Geteuid() || info.Mode().Perm()&0077 != 0 {
			return nil, ErrAccess
		}
	}
	data, e := io.ReadAll(io.LimitReader(f, maxFrame+1))
	if e != nil || len(data) > maxFrame {
		return nil, ErrPolicy
	}
	return data, nil
}

// New freezes the operator's policy for this session. A bare local session
// has no tools. The private tunnel entry point also requires a short lease.
func New(host plugins.Host, policyPath, accessPath string) (*Server, error) {
	s := &Server{host: host, accessPath: accessPath}
	if host.Project == "" || host.DB == nil {
		return nil, ErrPolicy
	}
	if policyPath == "" && host.Dir == "" && accessPath == "" {
		return s, nil
	}
	var policy struct {
		Version    int         `json:"schema_version"`
		Project    string      `json:"project_id"`
		Operations []operation `json:"operations"`
	}
	data, e := readFile(policyPath, false)
	if e != nil || host.Dir == "" || !decode(data, &policy) || policy.Version != 1 || policy.Project != host.Project ||
		len(policy.Operations) < 1 || len(policy.Operations) > 16 {
		return nil, ErrPolicy
	}
	seen := map[string]bool{}
	for _, op := range policy.Operations {
		if !namePattern.MatchString(op.Name) || seen[op.Name] || op.TimeoutMS < 1 || op.TimeoutMS > 300000 ||
			len(op.Steps) < 1 || len(op.Steps) > 8 {
			return nil, ErrPolicy
		}
		seen[op.Name] = true
		for _, step := range op.Steps {
			if !pinPattern.MatchString(step.Pin) || !actionPattern.MatchString(step.Action) || step.Action == "cancel" ||
				step.Expected == nil || utf8.RuneCountInString(*step.Expected) > maxInput {
				return nil, ErrPolicy
			}
		}
	}
	s.operations = policy.Operations
	if accessPath != "" {
		var grant struct {
			Version int       `json:"schema_version"`
			Project string    `json:"project_id"`
			Digest  string    `json:"operations_sha256"`
			Expires time.Time `json:"expires_at"`
		}
		raw, e := readFile(accessPath, true)
		if e != nil || !decode(raw, &grant) || grant.Version != 1 || grant.Project != host.Project ||
			grant.Digest != fmt.Sprintf("%x", sha256.Sum256(data)) || !grant.Expires.After(time.Now()) ||
			time.Until(grant.Expires) > 24*time.Hour {
			return nil, ErrAccess
		}
		s.accessHash = sha256.Sum256(raw)
		s.expiry = grant.Expires
	}
	return s, nil
}

func (s *Server) authorized() bool {
	if s.accessPath == "" {
		return true
	}
	raw, e := readFile(s.accessPath, true)
	return e == nil && time.Now().Before(s.expiry) && sha256.Sum256(raw) == s.accessHash
}

// Check revocation independently of the transport, even if a client
// has stopped draining its response pipe.
func (s *Server) monitor(ctx context.Context, cancel context.CancelFunc) {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if !s.authorized() {
				cancel()
				return
			}
		}
	}
}

func (s *Server) resolve(params jsontext.Value) (operation, string, bool) {
	var p struct {
		Name      string `json:"name"`
		Arguments struct {
			Version int     `json:"schema_version"`
			Input   *string `json:"input"`
		} `json:"arguments"`
		Meta jsontext.Value `json:"_meta"`
	}
	if decode(params, &p) && p.Arguments.Version == 1 && p.Arguments.Input != nil && utf8.RuneCountInString(*p.Arguments.Input) <= maxInput {
		for _, op := range s.operations {
			if op.Name == p.Name {
				return op, *p.Arguments.Input, true
			}
		}
	}
	return operation{}, "", false
}

func (op operation) allowed(items []plugins.Candidate) bool {
	for _, step := range op.Steps {
		found := slices.ContainsFunc(items, func(c plugins.Candidate) bool {
			return c.Pin == step.Pin && c.Status == "available" && slices.Contains(c.Granted, step.Action) &&
				slices.Contains(c.Manifest.Controlled, step.Action)
		})
		if !found {
			return false
		}
	}
	return true
}

// AvailableTools reports only operations with every project grant in
// place. This reads the catalog without starting a session or any plugin.
func (s *Server) AvailableTools(ctx context.Context) ([]string, error) {
	if !s.authorized() {
		return nil, ErrAccess
	}
	var names []string
	if len(s.operations) == 0 {
		return names, nil
	}
	items, e := s.host.List(ctx)
	if e != nil {
		return nil, e
	}
	for _, op := range s.operations {
		if op.allowed(items) {
			names = append(names, op.Name)
		}
	}
	return names, nil
}

func (s *Server) list(ctx context.Context) ([]object, error) {
	names, e := s.AvailableTools(ctx)
	if e != nil {
		return nil, e
	}
	tools := []object{}
	for _, op := range s.operations {
		if !slices.Contains(names, op.Name) {
			continue
		}
		tools = append(tools, object{
			"name":        op.Name,
			"description": fmt.Sprintf("Run %s in the configured project (%d verified steps). Returns local references and outcomes only.", op.Name, len(op.Steps)),
			"inputSchema": inputSchema, "outputSchema": outputSchema,
			"annotations": object{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": true},
		})
	}
	return tools, nil
}

var inputSchema = jsontext.Value(`{
 "type":"object","additionalProperties":false,"required":["schema_version","input"],
 "properties":{"schema_version":{"type":"integer","const":1},"input":{"type":"string","maxLength":4096}}
}`)

var outputSchema = jsontext.Value(`{
 "type":"object","additionalProperties":false,"required":["schema_version","steps"],
 "properties":{"schema_version":{"type":"integer","const":1},"steps":{"type":"array","minItems":1,"maxItems":8,
  "items":{"type":"object","additionalProperties":false,"required":["index","status"],"properties":{
   "index":{"type":"integer","minimum":1,"maximum":8},
   "task_id":{"type":"string"},"run_id":{"type":"string"},"step_id":{"type":"string"},"check_id":{"type":"string"},
   "status":{"enum":["verified","mismatch","failed","cancelled","timed_out","denied","skipped","uncertain"]}
  }}
 }}
}`)
