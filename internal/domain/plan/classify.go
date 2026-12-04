package plan

import (
	"fmt"
	"sort"
)

// Verdict es el resultado de comparar el plan de una query.
type Verdict string

// Veredictos.
const (
	Same       Verdict = "igual"
	Changed    Verdict = "cambio"
	Regression Verdict = "regresión"
	New        Verdict = "nueva"
	Removed    Verdict = "eliminada"
)

// Policy son los umbrales de la clasificación.
type Policy struct {
	MinCostRatio   float64 // un cambio estructural con costo ≥ este factor es regresión
	NestedLoopRows float64 // un Nested Loop nuevo con ambos lados por encima es señal roja
	SortRows       float64 // un Sort nuevo sobre más filas es señal roja
}

// DefaultPolicy son los umbrales por defecto.
var DefaultPolicy = Policy{MinCostRatio: 1.2, NestedLoopRows: 1000, SortRows: 10000}

// Finding es la comparación de una query.
type Finding struct {
	Query     string   `json:"query"`
	Verdict   Verdict  `json:"verdict"`
	Distance  int      `json:"distance"`
	CostRatio float64  `json:"cost_ratio"`
	Reasons   []string `json:"reasons,omitempty"`
	Before    string   `json:"before,omitempty"`
	After     string   `json:"after,omitempty"`
}

func accesses(n *Node) (indexed, seq map[string]bool) {
	indexed, seq = map[string]bool{}, map[string]bool{}
	n.Walk(func(x *Node) {
		switch x.Op {
		case IndexAccess:
			indexed[x.Relation] = true
		case "Seq Scan":
			seq[x.Relation] = true
		}
	})
	return indexed, seq
}

func count(n *Node, pred func(*Node) bool) int {
	c := 0
	n.Walk(func(x *Node) {
		if pred(x) {
			c++
		}
	})
	return c
}

func redFlags(base, cur *Node, p Policy) []string {
	var flags []string
	bi, _ := accesses(base)
	ci, cs := accesses(cur)
	var lost []string
	for rel := range bi {
		if !ci[rel] && cs[rel] {
			lost = append(lost, rel)
		}
	}
	sort.Strings(lost)
	for _, rel := range lost {
		flags = append(flags, fmt.Sprintf("%s se leía por índice y ahora se recorre entera (Seq Scan)", rel))
	}
	bigLoop := func(x *Node) bool {
		if x.Op != "Nested Loop" || len(x.Children) != 2 {
			return false
		}
		return x.Children[0].Rows > p.NestedLoopRows && x.Children[1].Rows > p.NestedLoopRows
	}
	if count(cur, bigLoop) > count(base, bigLoop) {
		flags = append(flags, fmt.Sprintf("Nested Loop nuevo con ambos lados de más de %.0f filas estimadas", p.NestedLoopRows))
	}
	bigSort := func(x *Node) bool {
		return (x.Op == "Sort" || x.Op == "Incremental Sort") && len(x.Children) == 1 && x.Children[0].Rows > p.SortRows
	}
	if count(cur, bigSort) > count(base, bigSort) {
		flags = append(flags, fmt.Sprintf("Sort nuevo sobre más de %.0f filas", p.SortRows))
	}
	return flags
}

// Compare clasifica el cambio entre dos planes (ya canónicos) de la misma query.
func Compare(query string, base, cur *Node, p Policy) Finding {
	f := Finding{Query: query, Distance: Distance(base, cur)}
	if base.Cost > 0 {
		f.CostRatio = cur.Cost / base.Cost
	}
	if f.Distance == 0 {
		f.Verdict = Same
		return f
	}
	f.Before, f.After = base.Render(), cur.Render()
	f.Reasons = redFlags(base, cur, p)
	if f.CostRatio >= p.MinCostRatio {
		f.Reasons = append([]string{fmt.Sprintf("costo estimado %.1f× (%.0f → %.0f)", f.CostRatio, base.Cost, cur.Cost)}, f.Reasons...)
	}
	f.Verdict = Changed
	if len(f.Reasons) > 0 {
		f.Verdict = Regression
	}
	return f
}

// CompareAll compara dos conjuntos de planes por nombre de query, en orden alfabético.
func CompareAll(base, cur map[string]*Node, p Policy) []Finding {
	names := map[string]bool{}
	for n := range base {
		names[n] = true
	}
	for n := range cur {
		names[n] = true
	}
	var sorted []string
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	var out []Finding
	for _, n := range sorted {
		b, c := base[n], cur[n]
		switch {
		case b == nil:
			out = append(out, Finding{Query: n, Verdict: New, After: c.Render()})
		case c == nil:
			out = append(out, Finding{Query: n, Verdict: Removed, Before: b.Render()})
		default:
			out = append(out, Compare(n, Canon(b), Canon(c), p))
		}
	}
	return out
}

// Regressions cuenta las regresiones.
func Regressions(fs []Finding) int {
	n := 0
	for _, f := range fs {
		if f.Verdict == Regression {
			n++
		}
	}
	return n
}
