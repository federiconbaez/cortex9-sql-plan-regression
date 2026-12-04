// Package pg implementa ports.Db sobre Postgres con pgx.
package pg

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/domain/plan"
	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/ports"
)

// Db es una conexión a Postgres.
type Db struct{ conn *pgx.Conn }

var _ ports.Db = (*Db)(nil)

// Open conecta con dsn.
func Open(ctx context.Context, dsn string) (*Db, error) {
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return &Db{conn: conn}, nil
}

// Close cierra la conexión.
func (d *Db) Close(ctx context.Context) error { return d.conn.Close(ctx) }

// Exec ejecuta SQL fuera de una transacción (para preparar esquemas de prueba).
func (d *Db) Exec(ctx context.Context, sql string) error {
	_, err := d.conn.Exec(ctx, sql)
	return err
}

// Explain corre EXPLAIN (FORMAT JSON) en una transacción que se descarta.
func (d *Db) Explain(ctx context.Context, query string, setup []string) (_ *plan.Node, err error) {
	tx, err := d.conn.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		if rerr := tx.Rollback(ctx); err == nil && rerr != nil {
			err = rerr
		}
	}()
	for _, s := range setup {
		if _, err := tx.Exec(ctx, s); err != nil {
			return nil, fmt.Errorf("setup %q: %w", s, err)
		}
	}
	var raw []byte
	if err := tx.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+query).Scan(&raw); err != nil {
		return nil, err
	}
	return Parse(raw)
}

type jsonNode struct {
	NodeType string     `json:"Node Type"`
	Relation string     `json:"Relation Name"`
	Index    string     `json:"Index Name"`
	Join     string     `json:"Join Type"`
	Strategy string     `json:"Strategy"`
	SortKey  []string   `json:"Sort Key"`
	CTE      string     `json:"CTE Name"`
	Partial  string     `json:"Partial Mode"`
	Rows     float64    `json:"Plan Rows"`
	Cost     float64    `json:"Total Cost"`
	Plans    []jsonNode `json:"Plans"`
}

func (j jsonNode) node() *plan.Node {
	n := &plan.Node{Op: j.NodeType, Relation: j.Relation, Index: j.Index, Join: j.Join, Strategy: j.Strategy,
		SortKey: j.SortKey, CTE: j.CTE, Partial: j.Partial, Rows: j.Rows, Cost: j.Cost}
	for _, c := range j.Plans {
		n.Children = append(n.Children, c.node())
	}
	return n
}

// Parse convierte la salida de EXPLAIN (FORMAT JSON) en un plan.
func Parse(raw []byte) (*plan.Node, error) {
	var doc []struct {
		Plan *jsonNode `json:"Plan"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("EXPLAIN devolvió JSON inválido: %w", err)
	}
	if len(doc) != 1 || doc[0].Plan == nil {
		return nil, fmt.Errorf("EXPLAIN devolvió %d planes", len(doc))
	}
	return doc[0].Plan.node(), nil
}
