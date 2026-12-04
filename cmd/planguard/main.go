// Command planguard captura los planes de Postgres de las queries de una aplicación y avisa cuando un cambio
// (índices, SQL, parámetros del planner) los empeora, ignorando el ruido de estadísticas.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/adapters/filestore"
	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/adapters/pg"
	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/app"
	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/domain/plan"
)

const usage = `uso:
  planguard capture [-dsn URL] -queries FILE.sql -o BASELINE.json [-setup SQL]
  planguard check   [-dsn URL] -queries FILE.sql -baseline BASELINE.json [-min-cost-ratio 1.2] [-setup SQL] [-json]
  planguard diff    [-min-cost-ratio 1.2] [-json] BASE.json CURRENT.json

-dsn por defecto es $DATABASE_URL. -setup se puede repetir: sentencias que corren antes de cada EXPLAIN en la
misma transacción, que siempre se descarta (por ejemplo "SET LOCAL random_page_cost = 1.1").
códigos de salida: 0 sin regresiones, 1 hay regresiones, 2 error
`

type multi []string

func (m *multi) String() string     { return strings.Join(*m, "; ") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func main() { os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr)) }

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}
	var err error
	code := 0
	switch args[0] {
	case "capture":
		err = cmdCapture(ctx, args[1:], stdout, stderr)
	case "check":
		code, err = cmdCheck(ctx, args[1:], stdout, stderr)
	case "diff":
		code, err = cmdDiff(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, usage)
		return 0
	default:
		err = fmt.Errorf("subcomando desconocido %q", args[0])
	}
	if err != nil {
		if err != errUsage {
			_, _ = fmt.Fprintln(stderr, "planguard:", err)
		}
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}
	return code
}

var errUsage = fmt.Errorf("uso")

type common struct {
	dsn, queries string
	setup        multi
}

func (c *common) register(fs *flag.FlagSet) {
	fs.StringVar(&c.dsn, "dsn", os.Getenv("DATABASE_URL"), "conexión a Postgres")
	fs.StringVar(&c.queries, "queries", "", "archivo de queries (-- name: x)")
	fs.Var(&c.setup, "setup", "sentencia previa a cada EXPLAIN (repetible)")
}

func (c *common) load() ([]plan.Query, error) {
	if c.dsn == "" || c.queries == "" {
		return nil, errUsage
	}
	src, err := os.ReadFile(c.queries)
	if err != nil {
		return nil, err
	}
	qs, err := plan.ParseQueries(string(src))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.queries, err)
	}
	return qs, nil
}

func cmdCapture(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("capture", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	c.register(fs)
	out := fs.String("o", "", "archivo de salida")
	if err := fs.Parse(args); err != nil {
		return errUsage
	}
	qs, err := c.load()
	if err != nil || *out == "" || fs.NArg() != 0 {
		if err == nil {
			err = errUsage
		}
		return err
	}
	db, err := pg.Open(ctx, c.dsn)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close(ctx) }()
	b, err := app.Capture(ctx, db, qs, c.setup)
	if err != nil {
		return err
	}
	if err := (filestore.JSON{}).Save(*out, b); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "%d planes guardados en %s\n", len(b), *out)
	return nil
}

func cmdCheck(ctx context.Context, args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	c.register(fs)
	baseline := fs.String("baseline", "", "línea de base")
	pol, asJSON := policyFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 0, errUsage
	}
	qs, err := c.load()
	if err != nil || *baseline == "" || fs.NArg() != 0 {
		if err == nil {
			err = errUsage
		}
		return 0, err
	}
	db, err := pg.Open(ctx, c.dsn)
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close(ctx) }()
	fsd, err := app.Check(ctx, db, filestore.JSON{}, *baseline, qs, c.setup, *pol)
	if err != nil {
		return 0, err
	}
	return emit(stdout, fsd, *asJSON), nil
}

func cmdDiff(args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pol, asJSON := policyFlags(fs)
	if err := fs.Parse(args); err != nil || fs.NArg() != 2 {
		return 0, errUsage
	}
	store := filestore.JSON{}
	base, err := store.Load(fs.Arg(0))
	if err != nil {
		return 0, err
	}
	cur, err := store.Load(fs.Arg(1))
	if err != nil {
		return 0, err
	}
	return emit(stdout, app.Diff(base, cur, *pol), *asJSON), nil
}

func policyFlags(fs *flag.FlagSet) (*plan.Policy, *bool) {
	p := plan.DefaultPolicy
	fs.Float64Var(&p.MinCostRatio, "min-cost-ratio", p.MinCostRatio, "factor de costo que vuelve regresión un cambio estructural")
	return &p, fs.Bool("json", false, "salida JSON")
}

func emit(w io.Writer, fs []plan.Finding, asJSON bool) int {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(fs)
	} else {
		counts := map[plan.Verdict]int{}
		for _, f := range fs {
			counts[f.Verdict]++
			if f.Verdict == plan.Same {
				continue
			}
			_, _ = fmt.Fprintf(w, "%-10s %s", strings.ToUpper(string(f.Verdict)), f.Query)
			if f.Distance > 0 {
				_, _ = fmt.Fprintf(w, "  (distancia %d, costo %.2f×)", f.Distance, f.CostRatio)
			}
			_, _ = fmt.Fprintln(w)
			for _, r := range f.Reasons {
				_, _ = fmt.Fprintf(w, "    - %s\n", r)
			}
			if f.Verdict == plan.Regression {
				_, _ = fmt.Fprintf(w, "    antes:\n%s    ahora:\n%s", indent(f.Before), indent(f.After))
			}
		}
		_, _ = fmt.Fprintf(w, "%d queries: %d iguales, %d cambios, %d regresiones, %d nuevas, %d eliminadas\n", len(fs),
			counts[plan.Same], counts[plan.Changed], counts[plan.Regression], counts[plan.New], counts[plan.Removed])
	}
	if plan.Regressions(fs) > 0 {
		return 1
	}
	return 0
}

func indent(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = "      " + l
	}
	return strings.Join(lines, "\n") + "\n"
}
