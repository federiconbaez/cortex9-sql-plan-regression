package pg

import (
	"os"
	"strings"
	"testing"

	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/domain/plan"
)

func TestParseRealExplainJSON(t *testing.T) {
	raw, err := os.ReadFile("testdata/join.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.Op != "Nested Loop" || p.Join != "Inner" || p.Cost <= 0 || len(p.Children) != 2 {
		t.Fatalf("raíz: %+v", p)
	}
	c := plan.Canon(p)
	got := c.Render()
	for _, want := range []string{"Nested Loop Inner", "Index Access on orders using orders_user_created", "on items using items_order"} {
		if !strings.Contains(got, want) {
			t.Fatalf("falta %q en\n%s", want, got)
		}
	}
}

func TestParseRejectsGarbage(t *testing.T) {
	for _, raw := range []string{"", "{}", "[]", `[{"Plan": null}]`, `[{"Plan":{}},{"Plan":{}}]`} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Fatalf("%q debería fallar", raw)
		}
	}
}
