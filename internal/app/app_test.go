package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/domain/plan"
	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/ports"
)

// fakeDb devuelve un Index Scan salvo que el setup borre el índice.
type fakeDb struct{ calls int }

func (f *fakeDb) Explain(_ context.Context, q string, setup []string) (*plan.Node, error) {
	f.calls++
	if strings.Contains(q, "boom") {
		return nil, errors.New("syntax error")
	}
	for _, s := range setup {
		if strings.HasPrefix(s, "DROP INDEX") {
			return &plan.Node{Op: "Seq Scan", Relation: "t", Cost: 900, Rows: 1}, nil
		}
	}
	return &plan.Node{Op: "Index Scan", Relation: "t", Index: "t_pk", Cost: 8, Rows: 1}, nil
}

type memStore map[string]ports.Baseline

func (m memStore) Save(p string, b ports.Baseline) error { m[p] = b; return nil }
func (m memStore) Load(p string) (ports.Baseline, error) {
	b, ok := m[p]
	if !ok {
		return nil, errors.New("no existe")
	}
	return b, nil
}

func TestCaptureThenCheck(t *testing.T) {
	ctx := context.Background()
	db, st := &fakeDb{}, memStore{}
	qs := []plan.Query{{Name: "a", SQL: "SELECT 1 FROM t WHERE id = 1"}, {Name: "b", SQL: "SELECT 2 FROM t WHERE id = 2"}}
	b, err := Capture(ctx, db, qs, nil)
	if err != nil || len(b) != 2 {
		t.Fatal(b, err)
	}
	_ = st.Save("base", b)
	fs, err := Check(ctx, db, st, "base", qs, nil, plan.DefaultPolicy)
	if err != nil || plan.Regressions(fs) != 0 {
		t.Fatal(fs, err)
	}
	fs, err = Check(ctx, db, st, "base", qs, []string{"DROP INDEX t_pk"}, plan.DefaultPolicy)
	if err != nil || plan.Regressions(fs) != 2 {
		t.Fatal(fs, err)
	}
}

func TestErrorsNameTheQuery(t *testing.T) {
	_, err := Capture(context.Background(), &fakeDb{}, []plan.Query{{Name: "rota", SQL: "boom"}}, nil)
	if err == nil || !strings.Contains(err.Error(), "rota") {
		t.Fatal(err)
	}
	if _, err := Check(context.Background(), &fakeDb{}, memStore{}, "falta", nil, nil, plan.DefaultPolicy); err == nil {
		t.Fatal("línea de base inexistente")
	}
}
