// Package acceptance corre el criterio de aceptación contra un Postgres real con el esquema de examples/shop:
// 15 regresiones inducidas tienen que detectarse y 6 tipos de ruido no pueden generar ninguna alerta.
package acceptance

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/adapters/pg"
	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/app"
	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/domain/plan"
	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/ports"
)

// variant es una versión alterada de una query de la línea de base: otro SQL, sentencias previas, o ambas.
type variant struct {
	name  string
	query string // query de la línea de base contra la que se compara
	sql   string // vacío: el SQL original
	setup []string
}

var regressions = []variant{
	{name: "índice único de email borrado", query: "user_by_email",
		setup: []string{"DROP INDEX users_email", "DROP INDEX users_email_prefix"}},
	{name: "lower() sobre columna indexada", query: "user_by_email",
		sql: "SELECT id, name FROM users WHERE lower(email) = 'user4242@example.com'"},
	{name: "aritmética sobre la columna (user_id + 0)", query: "user_recent_orders",
		sql: "SELECT id, total, created_at FROM orders WHERE user_id + 0 = 4242 ORDER BY created_at DESC LIMIT 20"},
	{name: "índice compuesto borrado", query: "user_recent_orders",
		setup: []string{"DROP INDEX orders_user_created"}},
	{name: "índice de la FK borrado", query: "order_items",
		setup: []string{"DROP INDEX items_order"}},
	{name: "índice parcial y de fecha borrados", query: "open_orders_since",
		setup: []string{"DROP INDEX orders_open", "DROP INDEX orders_created"}},
	{name: "orden sin índice (top-N sobre toda la tabla)", query: "latest_orders",
		setup: []string{"DROP INDEX orders_created", "DROP INDEX orders_open"}},
	{name: "comodín inicial en LIKE", query: "email_prefix",
		sql: "SELECT id FROM users WHERE email LIKE '%user4242%'"},
	{name: "cast implícito a texto de la PK", query: "order_by_id",
		sql: "SELECT * FROM orders WHERE id::text = '123456'"},
	{name: "OR entre columnas, una sin índice", query: "order_by_id",
		sql: "SELECT * FROM orders WHERE id = 123456 OR ref_code = 'R0123456'"},
	{name: "NOT IN sin memoria para hashear la subconsulta", query: "users_without_orders",
		sql:   "SELECT u.id FROM users u WHERE u.id NOT IN (SELECT o.user_id FROM orders o)",
		setup: []string{"SET LOCAL work_mem = '64kB'"}},
	{name: "CTE materializada que oculta el filtro", query: "user_recent_orders",
		sql: "WITH o AS MATERIALIZED (SELECT * FROM orders) SELECT id, total, created_at FROM o WHERE user_id = 4242 ORDER BY created_at DESC LIMIT 20"},
	{name: "planner sin index scans (enable_indexscan/bitmapscan = off)", query: "revenue_by_country_month",
		setup: []string{"SET LOCAL enable_indexscan = off", "SET LOCAL enable_bitmapscan = off"}},
	{name: "planner sin hash aggregate", query: "top_skus",
		setup: []string{"SET LOCAL enable_hashagg = off"}},
	{name: "planner sin hash join ni merge join", query: "users_without_orders",
		setup: []string{"SET LOCAL enable_hashjoin = off", "SET LOCAL enable_mergejoin = off"}},
}

// noise son cambios que no deberían alertar sobre ninguna query.
var noise = []struct {
	name  string
	setup []string
	sql   map[string]string // reescrituras cosméticas o de valores por query
}{
	{name: "re-ANALYZE (muestra aleatoria nueva)", setup: []string{"ANALYZE"}},
	{name: "+5 % de pedidos e ítems", setup: []string{
		"INSERT INTO orders SELECT 200000 + i, 1 + (i * 13) % 50000, 'paid', 10, 'X' || i, timestamptz '2024-01-01' + (i % 1000) * interval '1 day' FROM generate_series(1, 10000) i",
		"INSERT INTO items SELECT 200000 + 1 + i % 10000, 'SKU-' || (i % 3000), 1, 1 FROM generate_series(1, 25000) i",
		"ANALYZE orders", "ANALYZE items"}},
	{name: "−3 % de ítems", setup: []string{"DELETE FROM items WHERE order_id % 33 = 0", "ANALYZE items"}},
	{name: "estadísticas más finas (STATISTICS 1000)", setup: []string{
		"ALTER TABLE orders ALTER COLUMN created_at SET STATISTICS 1000",
		"ALTER TABLE orders ALTER COLUMN user_id SET STATISTICS 1000",
		"ALTER TABLE items ALTER COLUMN sku SET STATISTICS 1000", "ANALYZE"}},
	{name: "cambios cosméticos del SQL", sql: map[string]string{
		"user_by_email":      "select u.id, u.name\n  from users as u\n where u.email = 'user4242@example.com'",
		"user_recent_orders": "SELECT o.id, o.total, o.created_at FROM orders o WHERE o.user_id = 4242 ORDER BY o.created_at DESC LIMIT 20",
		"order_items":        "SELECT items.sku, items.qty, items.price FROM orders INNER JOIN items ON orders.id = items.order_id WHERE orders.user_id = 4242",
		"top_skus":           "SELECT sku, sum(qty) n FROM items GROUP BY 1 ORDER BY 2 DESC LIMIT 10",
	}},
	{name: "otros valores de parámetros", sql: map[string]string{
		"user_by_email":      "SELECT id, name FROM users WHERE email = 'user777@example.com'",
		"user_recent_orders": "SELECT id, total, created_at FROM orders WHERE user_id = 31337 ORDER BY created_at DESC LIMIT 20",
		"order_items":        "SELECT i.sku, i.qty, i.price FROM orders o JOIN items i ON i.order_id = o.id WHERE o.user_id = 101",
		"order_by_id":        "SELECT * FROM orders WHERE id = 7",
		"email_prefix":       "SELECT id FROM users WHERE email LIKE 'user1%'",
		"open_orders_since":  "SELECT id, total FROM orders WHERE status = 'open' AND created_at > '2026-09-15'",
	}},
}

func setupDB(t *testing.T) (context.Context, *pg.Db, []plan.Query) {
	t.Helper()
	if testing.Short() {
		t.Skip("-short: la aceptación contra Postgres corre en make demo")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("DATABASE_URL es obligatoria en CI")
		}
		t.Skip("sin DATABASE_URL: se saltea la aceptación contra Postgres")
	}
	ctx := context.Background()
	db, err := pg.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	schema, err := os.ReadFile("../../examples/shop/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(ctx, string(schema)); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("../../examples/shop/queries.sql")
	if err != nil {
		t.Fatal(err)
	}
	qs, err := plan.ParseQueries(string(src))
	if err != nil {
		t.Fatal(err)
	}
	return ctx, db, qs
}

func TestAcceptance(t *testing.T) {
	ctx, db, qs := setupDB(t)
	base, err := app.Capture(ctx, db, qs, nil)
	if err != nil {
		t.Fatal(err)
	}
	pol := plan.DefaultPolicy

	t.Run("regresiones", func(t *testing.T) {
		detected := 0
		for _, v := range regressions {
			e, ok := base[v.query]
			if !ok {
				t.Fatalf("%s: la query %q no está en la línea de base", v.name, v.query)
			}
			sql := v.sql
			if sql == "" {
				sql = e.SQL
			}
			cur, err := db.Explain(ctx, sql, v.setup)
			if err != nil {
				t.Fatalf("%s: %v", v.name, err)
			}
			f := plan.Compare(v.query, plan.Canon(e.Plan), plan.Canon(cur), pol)
			mark := "NO DETECTADA"
			if f.Verdict == plan.Regression {
				detected++
				mark = "detectada"
			} else {
				t.Errorf("%s: veredicto %s (distancia %d, costo %.2f×)\nantes:\n%sahora:\n%s", v.name, f.Verdict, f.Distance, f.CostRatio, f.Before, f.After)
			}
			t.Logf("regresión %-58s %-12s distancia %2d  costo %8.1f×  %s", v.name, mark, f.Distance, f.CostRatio, strings.Join(f.Reasons, "; "))
		}
		t.Logf("RESULTADO regresiones detectadas: %d de %d", detected, len(regressions))
	})

	t.Run("ruido", func(t *testing.T) {
		alerts, checked := 0, 0
		for _, nz := range noise {
			cur := ports.Baseline{}
			for _, q := range qs {
				sql := q.SQL
				if s, ok := nz.sql[q.Name]; ok {
					sql = s
				}
				p, err := db.Explain(ctx, sql, nz.setup)
				if err != nil {
					t.Fatalf("%s/%s: %v", nz.name, q.Name, err)
				}
				cur[q.Name] = ports.Entry{SQL: sql, Plan: p}
			}
			fs := app.Diff(base, cur, pol)
			same, changed := 0, 0
			for _, f := range fs {
				checked++
				switch f.Verdict {
				case plan.Same:
					same++
				case plan.Changed:
					changed++
				default:
					alerts++
					t.Errorf("%s: %s dio %s: %s\nantes:\n%sahora:\n%s", nz.name, f.Query, f.Verdict, strings.Join(f.Reasons, "; "), f.Before, f.After)
				}
			}
			t.Logf("ruido %-42s %2d iguales, %d cambios sin alerta", nz.name, same, changed)
			// Las estadísticas de pg_class se actualizan fuera de la transacción: se restauran para el siguiente caso.
			if err := db.Exec(ctx, "ANALYZE"); err != nil {
				t.Fatal(err)
			}
		}
		t.Logf("RESULTADO alertas por ruido: %d en %d comparaciones", alerts, checked)
	})
}
