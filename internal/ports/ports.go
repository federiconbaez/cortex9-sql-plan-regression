// Package ports define lo que la aplicación necesita: una base que explique queries y dónde guardar planes.
package ports

import (
	"context"

	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/domain/plan"
)

// Db explica queries. setup son sentencias que se ejecutan antes en la misma transacción (por ejemplo
// SET LOCAL o DDL de prueba); la transacción se descarta siempre.
type Db interface {
	Explain(ctx context.Context, query string, setup []string) (*plan.Node, error)
}

// Entry es el plan guardado de una query.
type Entry struct {
	SQL  string     `json:"sql"`
	Plan *plan.Node `json:"plan"`
}

// Baseline son los planes por nombre de query.
type Baseline map[string]Entry

// PlanStore guarda y lee líneas de base.
type PlanStore interface {
	Save(path string, b Baseline) error
	Load(path string) (Baseline, error)
}
