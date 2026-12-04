// Package app orquesta captura, comparación y chequeo.
package app

import (
	"context"
	"fmt"

	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/domain/plan"
	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/ports"
)

// Capture explica cada query (con setup aplicado antes) y devuelve la línea de base.
func Capture(ctx context.Context, db ports.Db, queries []plan.Query, setup []string) (ports.Baseline, error) {
	b := ports.Baseline{}
	for _, q := range queries {
		p, err := db.Explain(ctx, q.SQL, setup)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", q.Name, err)
		}
		b[q.Name] = ports.Entry{SQL: q.SQL, Plan: p}
	}
	return b, nil
}

func plans(b ports.Baseline) map[string]*plan.Node {
	out := map[string]*plan.Node{}
	for name, e := range b {
		out[name] = e.Plan
	}
	return out
}

// Diff compara dos líneas de base.
func Diff(base, cur ports.Baseline, p plan.Policy) []plan.Finding {
	return plan.CompareAll(plans(base), plans(cur), p)
}

// Check captura los planes actuales y los compara con la línea de base guardada.
func Check(ctx context.Context, db ports.Db, store ports.PlanStore, baselinePath string, queries []plan.Query, setup []string, p plan.Policy) ([]plan.Finding, error) {
	base, err := store.Load(baselinePath)
	if err != nil {
		return nil, err
	}
	cur, err := Capture(ctx, db, queries, setup)
	if err != nil {
		return nil, err
	}
	return Diff(base, cur, p), nil
}
