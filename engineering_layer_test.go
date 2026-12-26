package cera

import (
	"slices"
	"testing"
)

func TestEngineeringMembership(t *testing.T) {
	doc := openLayers(t)
	p, _ := doc.Page(0)
	v, err := p.VectorDrawing(t.Context(), nil)
	if err != nil || len(v.Objects) != 2 || v.Objects[0].Layer != "Walls" || v.Objects[1].Layer != "(Walls ∧ ¬Dims)" {
		t.Fatal(v, err)
	}
	vis := doc.Layers().Visibility().With(doc.Layers().Layers[1], true)
	p, _ = doc.Page(1)
	v, err = p.VectorDrawing(t.Context(), &vis)
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, o := range v.Objects {
		labels = append(labels, o.Layer)
	}
	if !slices.Contains(labels, "Walls ∧ Dims") || !slices.Contains(labels, "Dims") || labels[len(labels)-1] != "" {
		t.Fatal(labels)
	}
}
