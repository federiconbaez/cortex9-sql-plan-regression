package plan

import (
	"strings"
	"testing"
)

func n(op string, kids ...*Node) *Node { return &Node{Op: op, Children: kids} }

func TestDistanceKnownCases(t *testing.T) {
	// Ejemplo clásico de Zhang y Shasha: f(d(a c(b)) e) contra f(c(d(a b)) e) = 2.
	a := n("f", n("d", n("a"), n("c", n("b"))), n("e"))
	b := n("f", n("c", n("d", n("a"), n("b"))), n("e"))
	cases := []struct {
		name string
		x, y *Node
		want int
	}{
		{"idénticos", a, a, 0},
		{"zhang-shasha", a, b, 2},
		{"reetiquetar hoja", n("r", n("x")), n("r", n("y")), 1},
		{"insertar raíz", n("x"), n("r", n("x")), 1},
		{"borrar subárbol de 3", n("r", n("a", n("b"), n("c")), n("d")), n("r", n("d")), 3},
		{"orden de hijos importa", n("r", n("a"), n("b")), n("r", n("b"), n("a")), 2},
	}
	for _, c := range cases {
		if got := Distance(c.x, c.y); got != c.want {
			t.Errorf("%s: distancia %d, esperaba %d", c.name, got, c.want)
		}
		if got := Distance(c.y, c.x); got != c.want {
			t.Errorf("%s: la distancia debe ser simétrica (%d)", c.name, got)
		}
	}
}

func TestCanonUnifiesPlannerNoise(t *testing.T) {
	parallel := &Node{Op: "Gather", Cost: 900, Rows: 10, Children: []*Node{{Op: "Parallel Seq Scan", Relation: "orders", Cost: 800}}}
	if c := Canon(parallel); c.Label() != "Seq Scan on orders" || c.Cost != 900 {
		t.Fatalf("Gather + Parallel Seq Scan: %q %.0f", c.Label(), c.Cost)
	}
	twoPhase := &Node{Op: "Aggregate", Partial: "Finalize", Strategy: "Hashed", Cost: 50, Children: []*Node{{Op: "Gather", Children: []*Node{
		{Op: "Aggregate", Partial: "Partial", Strategy: "Hashed", Children: []*Node{{Op: "Parallel Seq Scan", Relation: "items"}}}}}}}
	single := &Node{Op: "Aggregate", Partial: "Simple", Strategy: "Hashed", Children: []*Node{{Op: "Seq Scan", Relation: "items"}}}
	if c := Canon(twoPhase); Distance(c, Canon(single)) != 0 || c.Cost != 50 {
		t.Fatalf("agregación paralela en dos fases ≡ agregación simple:\n%s", c.Render())
	}
	bitmap := &Node{Op: "Bitmap Heap Scan", Relation: "orders", Children: []*Node{{Op: "Bitmap Index Scan", Index: "orders_user"}}}
	idx := &Node{Op: "Index Scan", Relation: "orders", Index: "orders_user"}
	only := &Node{Op: "Index Only Scan", Relation: "orders", Index: "orders_user"}
	if Distance(Canon(bitmap), Canon(idx)) != 0 || Distance(Canon(only), Canon(idx)) != 0 {
		t.Fatal("bitmap, index e index-only sobre el mismo índice son el mismo acceso")
	}
	or := &Node{Op: "Bitmap Heap Scan", Relation: "users", Children: []*Node{{Op: "BitmapOr", Children: []*Node{
		{Op: "Bitmap Index Scan", Index: "users_email"}, {Op: "Bitmap Index Scan", Index: "users_name"}}}}}
	if got := Canon(or).Label(); got != "Index Access on users using users_email+users_name" {
		t.Fatalf("BitmapOr: %q", got)
	}
	agg := &Node{Op: "Aggregate", Strategy: "Hashed", Children: []*Node{{Op: "Sort", SortKey: []string{"a", "b DESC"}}}}
	if got := Canon(agg).Children[0].Label(); got != "Sort by a, b DESC" || Canon(agg).Label() != "Aggregate Hashed" {
		t.Fatalf("etiquetas: %q", got)
	}
	if !strings.Contains(Canon(agg).Render(), "  Sort by a, b DESC  (costo 0, filas 0)") {
		t.Fatalf("render:\n%s", Canon(agg).Render())
	}
}

func scan(op, rel, idx string, rows, cost float64) *Node {
	return &Node{Op: op, Relation: rel, Index: idx, Rows: rows, Cost: cost}
}

func TestClassification(t *testing.T) {
	p := DefaultPolicy
	base := &Node{Op: "Limit", Cost: 10, Children: []*Node{scan(IndexAccess, "orders", "orders_user", 20, 10)}}
	noisy := &Node{Op: "Limit", Cost: 14, Rows: 30, Children: []*Node{scan(IndexAccess, "orders", "orders_user", 31, 14)}}
	if f := Compare("q", base, noisy, p); f.Verdict != Same || f.Before != "" {
		t.Fatalf("misma estructura con otros costos es ruido: %+v", f)
	}
	seq := &Node{Op: "Limit", Cost: 11, Children: []*Node{{Op: "Sort", Rows: 20, Children: []*Node{scan("Seq Scan", "orders", "", 20, 11)}}}}
	f := Compare("q", base, seq, p)
	if f.Verdict != Regression || len(f.Reasons) != 1 || !strings.Contains(f.Reasons[0], "orders se leía por índice") {
		t.Fatalf("pérdida de índice aunque el costo apenas suba: %+v", f)
	}
	other := &Node{Op: "Limit", Cost: 10.5, Children: []*Node{scan(IndexAccess, "orders", "orders_created", 20, 10.5)}}
	if f := Compare("q", base, other, p); f.Verdict != Changed || f.Distance != 1 {
		t.Fatalf("otro índice con costo parecido es un cambio, no una regresión: %+v", f)
	}
	pricey := &Node{Op: "Limit", Cost: 30, Children: []*Node{scan(IndexAccess, "orders", "orders_created", 20, 30)}}
	if f := Compare("q", base, pricey, p); f.Verdict != Regression || !strings.Contains(f.Reasons[0], "costo estimado 3.0×") {
		t.Fatalf("cambio estructural con costo 3×: %+v", f)
	}
	hash := &Node{Op: "Hash Join", Cost: 100, Children: []*Node{scan("Seq Scan", "a", "", 5000, 50), {Op: "Hash", Children: []*Node{scan("Seq Scan", "b", "", 5000, 40)}}}}
	loop := &Node{Op: "Nested Loop", Cost: 110, Children: []*Node{scan("Seq Scan", "a", "", 5000, 50), {Op: "Materialize", Rows: 5000, Children: []*Node{scan("Seq Scan", "b", "", 5000, 40)}}}}
	if f := Compare("q", hash, loop, p); f.Verdict != Regression || !strings.Contains(strings.Join(f.Reasons, ";"), "Nested Loop nuevo") {
		t.Fatalf("nested loop grande: %+v", f)
	}
	small := &Node{Op: "Seq Scan", Relation: "t", Rows: 50000, Cost: 100}
	sorted := &Node{Op: "Sort", Cost: 110, Children: []*Node{{Op: "Seq Scan", Relation: "t", Rows: 50000, Cost: 100}}}
	if f := Compare("q", small, sorted, p); f.Verdict != Regression || !strings.Contains(f.Reasons[0], "Sort nuevo") {
		t.Fatalf("sort grande: %+v", f)
	}
}

func TestCompareAllAndCounts(t *testing.T) {
	a := scan("Index Scan", "u", "u_pk", 1, 8)
	b := scan("Seq Scan", "u", "", 1, 900)
	fs := CompareAll(map[string]*Node{"q1": a, "q2": a, "gone": a}, map[string]*Node{"q1": a, "q2": b, "fresh": a}, DefaultPolicy)
	got := ""
	for _, f := range fs {
		got += f.Query + ":" + string(f.Verdict) + " "
	}
	if got != "fresh:nueva gone:eliminada q1:igual q2:regresión " || Regressions(fs) != 1 {
		t.Fatalf("%s", got)
	}
}

func TestParseQueries(t *testing.T) {
	qs, err := ParseQueries("-- plan de queries\n\n-- name: by_email\nSELECT *\n  FROM users WHERE email = 'a';\n-- name: count\nSELECT count(*) FROM t\n")
	if err != nil || len(qs) != 2 || qs[0].SQL != "SELECT *\n  FROM users WHERE email = 'a'" || qs[1].Name != "count" {
		t.Fatalf("%+v %v", qs, err)
	}
	bad := map[string]string{
		"SELECT 1": "antes del primer",
		"-- name: a\nSELECT 1\n-- name: a\nSELECT 2": "ya está definida en la línea 1",
		"-- name: a\n\n":      "vacía",
		"-- name:\nSELECT 1":  "nombre vacío",
		"-- solo comentarios": "no hay queries",
	}
	for src, want := range bad {
		if _, err := ParseQueries(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: esperaba %q, obtuve %v", src, want, err)
		}
	}
}
