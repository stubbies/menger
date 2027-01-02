// Package inference admits one explicit, bounded text request against a
// project-approved provider. Wire formats stay behind the provider interface.
package inference

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const MaxGrant = 16 << 10
const MaxPrompt = 64 << 10

type grant struct {
	Version    int    `json:"schema_version"`
	Project    string `json:"project_id"`
	Provider   string `json:"provider"`
	Endpoint   string `json:"endpoint"`
	Model      string `json:"model"`
	Digest     string `json:"digest,omitempty"`
	Credential string `json:"credential_env"`
	MaxOutput  int    `json:"max_output_tokens"`
	TimeoutMS  int    `json:"timeout_ms"`
	MaxCalls   int64  `json:"max_calls"`
	Budget     *int64 `json:"budget_micros,omitzero"`
	Price      *int64 `json:"max_call_micros,omitzero"`
}

// Plan holds a validated snapshot. Loading a file gives no authority to call it.
type Plan struct {
	g       grant
	pin     string
	backend provider
}

var (
	hexDigest = regexp.MustCompile("^[0-9a-f]{64}$")
	envName   = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]{0,127}$")
	modelName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9][A-Za-z0-9._-]*)*(:[A-Za-z0-9][A-Za-z0-9._-]*)?$")
)

func Parse(project string, b []byte) (Plan, error) {
	var g grant
	var fields map[string]jsontext.Value
	if len(b) > MaxGrant || json.Unmarshal(b, &g, json.RejectUnknownMembers(true)) != nil || json.Unmarshal(b, &fields) != nil {
		return Plan{}, Invalid
	}
	for _, raw := range fields {
		if raw.Kind() == 'n' {
			return Plan{}, Invalid
		}
	}
	if project == "" || g.Project != project || g.Version != 1 || len(g.Model) > 200 || !modelName.MatchString(g.Model) ||
		g.MaxCalls < 1 || g.TimeoutMS < 1 || g.TimeoutMS > 300000 || g.MaxOutput < 1 || g.MaxOutput > 65536 ||
		g.Budget != nil && *g.Budget < 0 || g.Price != nil && *g.Price < 0 {
		return Plan{}, Invalid
	}
	u, e := url.Parse(g.Endpoint)
	if e != nil || u.Hostname() == "" || u.User != nil || u.Hostname() != strings.TrimSpace(u.Hostname()) ||
		g.Endpoint != u.Scheme+"://"+u.Host || strings.ContainsAny(u.Host, "%\\") || strings.HasSuffix(u.Host, ":") {
		return Plan{}, Invalid
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			return Plan{}, Invalid
		}
	}
	ip, e := netip.ParseAddr(u.Hostname())
	loopback := e == nil && ip.IsLoopback() && ip.Zone() == ""
	var backend provider
	switch g.Provider {
	case "openai":
		// Only literal loopback test servers may use cleartext HTTP.
		if u.Scheme != "https" && !(u.Scheme == "http" && loopback) || g.Credential == "none" || !envName.MatchString(g.Credential) || fields["digest"] != nil || strings.HasSuffix(strings.ToLower(g.Model), "latest") {
			return Plan{}, Invalid
		}
		backend = openAI{}
	case "ollama":
		if !loopback || u.Scheme != "http" || g.Credential != "none" || !hexDigest.MatchString(g.Digest) || !strings.Contains(g.Model, ":") || strings.HasSuffix(strings.ToLower(g.Model), "cloud") {
			return Plan{}, Invalid
		}
		backend = ollama{}
	default:
		return Plan{}, Unsupported
	}
	canonical, e := json.Marshal(g)
	if e != nil {
		return Plan{}, Invalid
	}
	return Plan{g: g, pin: fmt.Sprintf("%x", sha256.Sum256(canonical)), backend: backend}, nil
}

func (p Plan) Enable(ctx context.Context, db *sql.DB) (string, error) {
	if p.backend == nil {
		return "", Invalid
	}
	_, e := db.ExecContext(ctx, "INSERT INTO inference_grants(project,pin) VALUES(?,?) ON CONFLICT DO NOTHING", p.g.Project, p.pin)
	return p.pin, e
}

func Disable(ctx context.Context, db *sql.DB, project, pin string) error {
	if !hexDigest.MatchString(pin) {
		return Invalid
	}
	res, e := db.ExecContext(ctx, "DELETE FROM inference_grants WHERE project=? AND pin=?", project, pin)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return e
	}
	if n != 1 {
		return Denied
	}
	return nil
}

func (p Plan) approved(ctx context.Context, db *sql.DB) (bool, error) {
	var one int
	e := db.QueryRowContext(ctx, "SELECT 1 FROM inference_grants WHERE project=? AND pin=?", p.g.Project, p.pin).Scan(&one)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	return e == nil, e
}
