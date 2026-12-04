// Package plan es el dominio de planguard: árboles de plan, canonicalización, distancia de edición y
// clasificación de cambios. Es puro: no habla con la base ni lee archivos.
package plan

import (
	"fmt"
	"strings"
)

// Node es un nodo de un plan de Postgres con lo que importa para comparar.
type Node struct {
	Op       string   `json:"op"`                 // "Node Type"
	Relation string   `json:"relation,omitempty"` // "Relation Name"
	Index    string   `json:"index,omitempty"`    // "Index Name"
	Join     string   `json:"join,omitempty"`     // "Join Type"
	Strategy string   `json:"strategy,omitempty"` // "Strategy" (Aggregate, SetOp)
	SortKey  []string `json:"sort_key,omitempty"`
	CTE      string   `json:"cte,omitempty"`     // "CTE Name"
	Partial  string   `json:"partial,omitempty"` // "Partial Mode" de Aggregate: Partial, Finalize o Simple
	Rows     float64  `json:"rows"`              // "Plan Rows"
	Cost     float64  `json:"cost"`              // "Total Cost"
	Children []*Node  `json:"children,omitempty"`
}

// Label es la etiqueta estructural del nodo: lo que se compara.
func (n *Node) Label() string {
	parts := []string{n.Op}
	if n.Join != "" {
		parts = append(parts, n.Join)
	}
	if n.Strategy != "" {
		parts = append(parts, n.Strategy)
	}
	if n.Relation != "" {
		parts = append(parts, "on "+n.Relation)
	}
	if n.Index != "" {
		parts = append(parts, "using "+n.Index)
	}
	if n.CTE != "" {
		parts = append(parts, "cte "+n.CTE)
	}
	if len(n.SortKey) > 0 {
		parts = append(parts, "by "+strings.Join(n.SortKey, ", "))
	}
	return strings.Join(parts, " ")
}

// Walk recorre el árbol en preorden.
func (n *Node) Walk(f func(*Node)) {
	f(n)
	for _, c := range n.Children {
		c.Walk(f)
	}
}

// Render dibuja el árbol con sangría, costo y filas.
func (n *Node) Render() string {
	var b strings.Builder
	var rec func(*Node, int)
	rec = func(x *Node, depth int) {
		fmt.Fprintf(&b, "%s%s  (costo %.0f, filas %.0f)\n", strings.Repeat("  ", depth), x.Label(), x.Cost, x.Rows)
		for _, c := range x.Children {
			rec(c, depth+1)
		}
	}
	rec(n, 0)
	return b.String()
}

// IndexAccess es la operación canónica de leer una relación por índice (Index Scan, Index Only Scan y el par
// Bitmap Heap Scan + Bitmap Index Scan, que el planner alterna según la selectividad estimada).
const IndexAccess = "Index Access"

// Canon devuelve una copia canónica del plan: sin nodos de paralelismo (Gather, el prefijo "Parallel" y la
// agregación en dos fases Partial/Finalize) y con los accesos por índice unificados. Costo y filas se conservan
// (no forman parte de la etiqueta).
func Canon(n *Node) *Node {
	op := strings.TrimPrefix(n.Op, "Parallel ")
	if (op == "Gather" || op == "Gather Merge") && len(n.Children) == 1 {
		c := Canon(n.Children[0])
		c.Cost, c.Rows = n.Cost, n.Rows
		return c
	}
	if op == "Aggregate" && n.Partial == "Finalize" && len(n.Children) == 1 {
		if c := Canon(n.Children[0]); c.Op == "Aggregate" && c.Partial == "Partial" {
			c.Partial, c.Cost, c.Rows = "", n.Cost, n.Rows
			return c
		}
	}
	out := &Node{Op: op, Relation: n.Relation, Index: n.Index, Join: n.Join, Strategy: n.Strategy, SortKey: n.SortKey, CTE: n.CTE, Partial: n.Partial, Rows: n.Rows, Cost: n.Cost}
	switch op {
	case "Index Scan", "Index Only Scan":
		out.Op = IndexAccess
	case "Bitmap Heap Scan":
		out.Op = IndexAccess
		var idx []string
		for _, c := range n.Children {
			c.Walk(func(x *Node) {
				if x.Op == "Bitmap Index Scan" {
					idx = append(idx, x.Index)
				}
			})
		}
		out.Index = strings.Join(idx, "+")
		return out
	}
	for _, c := range n.Children {
		out.Children = append(out.Children, Canon(c))
	}
	return out
}
