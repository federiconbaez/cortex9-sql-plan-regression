package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/adapters/filestore"
	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/domain/plan"
	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/ports"
)

func cli(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(context.Background(), args, &out, &errb)
	return code, out.String(), errb.String()
}

func write(t *testing.T, name string, b ports.Baseline) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := (filestore.JSON{}).Save(p, b); err != nil {
		t.Fatal(err)
	}
	return p
}

func idx(cost float64) *plan.Node {
	return &plan.Node{Op: "Index Scan", Relation: "users", Index: "users_email", Cost: cost, Rows: 1}
}

func TestDiffExitCodesAndJSON(t *testing.T) {
	base := write(t, "base.json", ports.Baseline{"q": {SQL: "x", Plan: idx(8)}})
	noisy := write(t, "noisy.json", ports.Baseline{"q": {SQL: "x", Plan: idx(9.5)}})
	bad := write(t, "bad.json", ports.Baseline{"q": {SQL: "x", Plan: &plan.Node{Op: "Seq Scan", Relation: "users", Cost: 1141, Rows: 1}}})

	if code, out, _ := cli("diff", base, noisy); code != 0 || !strings.Contains(out, "1 iguales") {
		t.Fatalf("ruido de costo: %d %s", code, out)
	}
	code, out, _ := cli("diff", base, bad)
	if code != 1 || !strings.Contains(out, "REGRESIÓN") || !strings.Contains(out, "se recorre entera") || !strings.Contains(out, "antes:") {
		t.Fatalf("regresión: %d %s", code, out)
	}
	code, out, _ = cli("diff", "-json", base, bad)
	var fs []plan.Finding
	if err := json.Unmarshal([]byte(out), &fs); err != nil || code != 1 || fs[0].Verdict != plan.Regression {
		t.Fatalf("json: %d %v %s", code, err, out)
	}
	if code, _, _ := cli("diff", "-min-cost-ratio", "1000", base, bad); code != 1 {
		t.Fatal("la señal roja de Seq Scan alerta aunque el umbral de costo sea alto")
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{{}, {"nada"}, {"diff", "uno"}, {"capture"}, {"check", "-queries", "q.sql"}, {"diff", "/no/existe", "/tampoco"}} {
		if code, _, _ := cli(args...); code != 2 {
			t.Fatalf("%v: código %d", args, code)
		}
	}
	if code, out, _ := cli("--help"); code != 0 || !strings.Contains(out, "planguard check") {
		t.Fatal("ayuda")
	}
}
