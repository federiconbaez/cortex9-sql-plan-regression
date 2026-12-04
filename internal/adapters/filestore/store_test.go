package filestore

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/domain/plan"
	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/ports"
)

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "b.json")
	b := ports.Baseline{"q": {SQL: "SELECT 1", Plan: &plan.Node{Op: "Result", Cost: 0.01, Rows: 1}}}
	if err := (JSON{}).Save(path, b); err != nil {
		t.Fatal(err)
	}
	got, err := JSON{}.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got["q"].SQL != "SELECT 1" || got["q"].Plan.Op != "Result" {
		t.Fatalf("%+v", got)
	}
}

func TestLoadErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := (JSON{}).Load(filepath.Join(dir, "no-existe.json")); err == nil {
		t.Fatal("archivo inexistente")
	}
	bad := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(bad, []byte(`{"q": {"sql": "SELECT 1"}}`), 0o644)
	if _, err := (JSON{}).Load(bad); err == nil {
		t.Fatal("query sin plan")
	}
	_ = os.WriteFile(bad, []byte(`no es json`), 0o644)
	if _, err := (JSON{}).Load(bad); err == nil {
		t.Fatal("JSON inválido")
	}
}
