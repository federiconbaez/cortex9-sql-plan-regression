// Package filestore guarda líneas de base como JSON indentado (legible en un diff de PR).
package filestore

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/federiconbaez/cortex9-sql-plan-regression/internal/ports"
)

// JSON implementa ports.PlanStore.
type JSON struct{}

var _ ports.PlanStore = JSON{}

// Save escribe la línea de base.
func (JSON) Save(path string, b ports.Baseline) error {
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// Load lee la línea de base.
func (JSON) Load(path string) (ports.Baseline, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var b ports.Baseline
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for name, e := range b {
		if e.Plan == nil {
			return nil, fmt.Errorf("%s: la query %q no tiene plan", path, name)
		}
	}
	return b, nil
}
