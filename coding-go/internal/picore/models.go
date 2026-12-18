package picore

import (
	"errors"
	"strings"
)

const proModel = "deepseek-v4-pro"

func (w *Workspace) modelID() string {
	if w.selectedModel == "" {
		return model
	}
	return w.selectedModel
}
func supports(s string) bool { return s == model || s == proModel }
func (w *Workspace) selectModel(id string) error {
	id = strings.TrimPrefix(id, "deepseek/")
	if !supports(id) || w.trialProfile || w.modelLocked && id != w.modelID() {
		return errors.New("model unavailable under current authorization")
	}
	w.selectedModel = id
	return nil
}
func (w *Workspace) modelScope(arg string) (string, error) {
	if arg != "" {
		var seen = map[string]bool{}
		var order []string
		for _, s := range strings.Split(arg, ",") {
			id := strings.TrimPrefix(strings.TrimSpace(s), "deepseek/")
			if !supports(id) || seen[id] {
				return "", errScope
			}
			seen[id] = true
			order = append(order, id)
		}
		w.scoped = order
	}
	return "Ctrl+P cycles " + strings.Join(w.models(), ", "), nil
}
func (w *Workspace) models() []string {
	if len(w.scoped) > 0 {
		return w.scoped
	}
	return []string{model, proModel}
}
func (w *Workspace) cycle() error {
	ids := w.models()
	for i, s := range ids {
		if s == w.modelID() {
			return w.selectModel(ids[(i+1)%len(ids)])
		}
	}
	return w.selectModel(ids[0])
}

// Fixed catalog rates, excluding discounts. This is an estimate, never an invoice.
func (w *Workspace) estimateCost(input, output int) float64 {
	i, o := 0.30, 1.20
	if w.modelID() == proModel {
		i, o = 1.32, 3.96
	}
	return (float64(input)*i + float64(output)*o) / 1000000
}
