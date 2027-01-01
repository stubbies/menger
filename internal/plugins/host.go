package plugins

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/stubbies/menger/internal/projects"
)

// Host scopes all decisions to one project and one explicit installation root.
type Host struct {
	DB      *sql.DB
	Project string
	Dir     string
}

func (h Host) List(ctx context.Context) ([]Candidate, error) {
	items, e := Discover(ctx, h.Dir)
	if e != nil {
		return nil, e
	}
	rows, e := h.DB.QueryContext(ctx, "SELECT pin, actions FROM plugin_grants WHERE project=?", h.Project)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	enabled := map[string]string{}
	for rows.Next() {
		var pin, actions string
		if e = rows.Scan(&pin, &actions); e != nil {
			return nil, e
		}
		enabled[pin] = actions
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	for i, c := range items {
		if c.Status == "disabled" && enabled[c.Pin] != "" {
			items[i].Granted = strings.Split(enabled[c.Pin], ",")
			items[i].Status = "available"
		}
	}
	return items, nil
}

func (h Host) find(ctx context.Context, pin string) (Candidate, error) {
	items, e := Discover(ctx, h.Dir)
	if e != nil {
		return Candidate{}, e
	}
	for _, c := range items {
		if c.Pin == pin {
			if c.Status == "incompatible" {
				return Candidate{}, ErrIncompatible
			}
			return c, nil
		}
	}
	return Candidate{}, ErrDenied
}

func (h Host) Enable(ctx context.Context, pin string, actions []string) error {
	c, e := h.find(ctx, pin)
	if e != nil {
		return e
	}
	if len(actions) == 0 {
		return ErrDenied
	}
	for i, a := range actions {
		if !slices.Contains(c.Manifest.Controlled, a) || slices.Contains(actions[:i], a) {
			return ErrDenied
		}
	}
	workspace, e := projects.Workspace(ctx, h.DB, h.Project)
	if e != nil {
		return e
	}
	// Probe through clean shutdown before atomically replacing the old grant.
	if _, e = c.run(ctx, h.Dir, workspace, nil); e != nil {
		return e
	}
	// Do not replace a working selection with a pin that vanished during the probe.
	if _, e = h.find(ctx, pin); e != nil {
		return e
	}
	_, e = h.DB.ExecContext(ctx, `INSERT INTO plugin_grants(project,component,pin,actions) VALUES(?,?,?,?)
 ON CONFLICT(project,component) DO UPDATE SET pin=excluded.pin,actions=excluded.actions`,
		h.Project, c.Manifest.Component.ID, pin, strings.Join(actions, ","))
	return e
}

func (h Host) Disable(ctx context.Context, pin string) error {
	// Revocation must still work when the installation has disappeared.
	res, e := h.DB.ExecContext(ctx, "DELETE FROM plugin_grants WHERE project=? AND pin=?", h.Project, pin)
	if e != nil {
		return e
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return ErrDenied
	}
	return nil
}

func (h Host) grants(ctx context.Context, c Candidate, action string) (string, error) {
	if action == "cancel" || !slices.Contains(c.Manifest.Controlled, action) {
		return "", ErrDenied
	}
	var grant string
	e := h.DB.QueryRowContext(ctx, "SELECT actions FROM plugin_grants WHERE project=? AND component=? AND pin=?", h.Project, c.Manifest.Component.ID, c.Pin).Scan(&grant)
	if errors.Is(e, sql.ErrNoRows) || e == nil && !slices.Contains(strings.Split(grant, ","), action) {
		return "", ErrDenied
	}
	return grant, e
}

func (h Host) Invoke(ctx context.Context, pin, action, input string) (Result, error) {
	return h.InvokeGuarded(ctx, pin, action, input, nil)
}

// InvokeGuarded rechecks a caller's additional policy before startup and
// after negotiation. The caller cannot override project grants.
func (h Host) InvokeGuarded(ctx context.Context, pin, action, input string, allowed func() bool) (Result, error) {
	if len(input) > maxFrame || len(action) > 64 {
		return Result{}, ErrProtocol
	}
	msg, e := frame("2", "invoke", map[string]string{"action": action, "input": input})
	if e != nil {
		return Result{}, e
	}
	c, e := h.find(ctx, pin)
	if e != nil {
		return Result{}, e
	}
	grant, e := h.grants(ctx, c, action)
	if e != nil {
		return Result{}, e
	}
	workspace, e := projects.Workspace(ctx, h.DB, h.Project)
	if e != nil {
		return Result{}, e
	}
	authorize := func() error {
		current, e := h.grants(ctx, c, action)
		if e != nil {
			return e
		}
		if current != grant || allowed != nil && !allowed() {
			return ErrDenied
		}
		return nil
	}
	if allowed != nil && !allowed() {
		return Result{}, ErrDenied
	}
	return c.run(ctx, h.Dir, workspace, &call{
		frame: msg, authorize: authorize,
		cancel: slices.Contains(strings.Split(grant, ","), "cancel") && slices.Contains(c.Manifest.Controlled, "cancel"),
	})
}
