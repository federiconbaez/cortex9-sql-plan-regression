package plan

import (
	"fmt"
	"strings"
)

// Query es una query con nombre de un archivo de queries.
type Query struct {
	Name string `json:"name"`
	SQL  string `json:"sql"`
}

// ParseQueries lee un archivo con secciones "-- name: x" seguidas del SQL. Los nombres tienen que ser únicos.
func ParseQueries(src string) ([]Query, error) {
	var out []Query
	seen := map[string]int{}
	var cur *Query
	var body []string
	flush := func() error {
		if cur == nil {
			return nil
		}
		cur.SQL = strings.TrimSuffix(strings.TrimSpace(strings.Join(body, "\n")), ";")
		if cur.SQL == "" {
			return fmt.Errorf("la query %q está vacía", cur.Name)
		}
		out = append(out, *cur)
		return nil
	}
	for i, line := range strings.Split(src, "\n") {
		t := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(t, "-- name:"); ok {
			if err := flush(); err != nil {
				return nil, err
			}
			name := strings.TrimSpace(rest)
			if name == "" {
				return nil, fmt.Errorf("línea %d: nombre vacío", i+1)
			}
			if prev, dup := seen[name]; dup {
				return nil, fmt.Errorf("línea %d: %q ya está definida en la línea %d", i+1, name, prev)
			}
			seen[name] = i + 1
			cur, body = &Query{Name: name}, nil
			continue
		}
		if cur == nil {
			if t != "" && !strings.HasPrefix(t, "--") {
				return nil, fmt.Errorf("línea %d: SQL antes del primer \"-- name:\"", i+1)
			}
			continue
		}
		body = append(body, line)
	}
	if err := flush(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no hay queries (cada una empieza con \"-- name: nombre\")")
	}
	return out, nil
}
