// Package skills stores immutable project-scoped instructions. Resolving a
// skill is an offline database operation and confers no execution grants.
package skills

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"

	"github.com/stubbies/menger/internal/contracts"
)

var (
	ErrInvalid  = errors.New("invalid skill")
	ErrConflict = errors.New("skill version conflict")
	ErrNotFound = errors.New("skill not found")
	ErrMissing  = errors.New("missing skill dependency")
	ErrCycle    = errors.New("cyclic skill dependency")
	ErrInUse    = errors.New("skill in use")
)

// MissingDependency carries only a validated pin. Keep it separate from
// the fixed diagnostic text and never include the instruction body.
type MissingDependency struct{ Ref contracts.Component }

func (e *MissingDependency) Error() string { return ErrMissing.Error() }
func (e *MissingDependency) Unwrap() error { return ErrMissing }

const maxSkills = 64

type Registry struct {
	DB      *sql.DB
	Project string
}

// Register accepts one record or an atomic bundle, independent of input order.
// Inserting first lets the same resolver detect cycles across new records.
func (r Registry) Register(ctx context.Context, in io.Reader) error {
	data, e := io.ReadAll(io.LimitReader(in, 65537))
	if e != nil || len(data) > 65536 || !jsontext.Value(data).IsValid() {
		return ErrInvalid
	}
	if jsontext.Value(data).Kind() == '{' {
		data = append(append([]byte{'['}, data...), ']')
	}
	var docs []contracts.Skill
	if json.Unmarshal(data, &docs) != nil || len(docs) == 0 || len(docs) > maxSkills {
		return ErrInvalid
	}
	tx, e := r.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for _, doc := range docs {
		raw, e := json.Marshal(doc)
		if e != nil {
			return ErrInvalid
		}
		ref := doc.Component
		result, e := tx.ExecContext(ctx, `INSERT INTO skills(project,id,version,document) VALUES(?,?,?,?)
   ON CONFLICT(project,id,version) DO NOTHING`, r.Project, ref.ID, ref.Version, string(raw))
		if e != nil {
			return e
		}
		n, e := result.RowsAffected()
		if e != nil {
			return e
		}
		if n == 0 {
			var identical bool
			e = tx.QueryRowContext(ctx, "SELECT document=? FROM skills WHERE project=? AND id=? AND version=?", string(raw), r.Project, ref.ID, ref.Version).Scan(&identical)
			if e != nil {
				return e
			}
			if !identical {
				return ErrConflict
			}
		}
	}
	for _, doc := range docs {
		if _, e = r.resolve(ctx, tx, doc.Component); e != nil {
			return e
		}
	}
	return tx.Commit()
}

func (r Registry) List(ctx context.Context) ([]contracts.Component, error) {
	rows, e := r.DB.QueryContext(ctx, "SELECT id,version FROM skills WHERE project=? ORDER BY id,version", r.Project)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	refs := []contracts.Component{}
	for rows.Next() {
		var id, version string
		if e = rows.Scan(&id, &version); e != nil {
			return nil, e
		}
		ref, e := contracts.SkillRef(id, version)
		if e != nil {
			return nil, ErrInvalid
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}

func (r Registry) Resolve(ctx context.Context, ref contracts.Component) ([]contracts.Skill, error) {
	tx, e := r.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	docs, e := r.resolve(ctx, tx, ref)
	if e != nil {
		return nil, e
	}
	return docs, tx.Commit()
}

// Depth-first postorder preserves declared order and emits a shared
// prerequisite once. Limit the whole graph, including unfinished nodes.
func (r Registry) resolve(ctx context.Context, tx *sql.Tx, root contracts.Component) ([]contracts.Skill, error) {
	done := map[contracts.Component]bool{}
	var docs []contracts.Skill
	var visit func(contracts.Component) error
	visit = func(ref contracts.Component) error {
		if complete, seen := done[ref]; seen {
			if !complete {
				return ErrCycle
			}
			return nil
		}
		if len(done) >= maxSkills {
			return ErrInvalid
		}
		done[ref] = false
		var raw []byte
		e := tx.QueryRowContext(ctx, "SELECT document FROM skills WHERE project=? AND id=? AND version=?", r.Project, ref.ID, ref.Version).Scan(&raw)
		if errors.Is(e, sql.ErrNoRows) {
			if ref == root {
				return ErrNotFound
			}
			return &MissingDependency{Ref: ref}
		}
		if e != nil {
			return e
		}
		var doc contracts.Skill
		if json.Unmarshal(raw, &doc) != nil || doc.Component != ref {
			return ErrInvalid
		}
		for _, dep := range doc.Dependencies {
			if e := visit(dep); e != nil {
				return e
			}
		}
		done[ref] = true
		docs = append(docs, doc)
		return nil
	}
	if e := visit(root); e != nil {
		return nil, e
	}
	return docs, nil
}

// Check inbound references and remove the pin under one SQLite writer lock.
func (r Registry) Remove(ctx context.Context, ref contracts.Component) error {
	tx, e := r.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var used bool
	e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM skills s, json_each(s.document,'$.dependencies') dep
 WHERE s.project=? AND dep.value->>'id'=? AND dep.value->>'version'=?)`, r.Project, ref.ID, ref.Version).Scan(&used)
	if e != nil {
		return e
	}
	if used {
		return ErrInUse
	}
	result, e := tx.ExecContext(ctx, "DELETE FROM skills WHERE project=? AND id=? AND version=?", r.Project, ref.ID, ref.Version)
	if e != nil {
		return e
	}
	n, e := result.RowsAffected()
	if e != nil {
		return e
	}
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}
