package cera

import (
	"context"
	"errors"
	"math"
	"testing"
)

func TestRegisteredVectors(t *testing.T) {
	a := &VectorDrawing{Width: 100, Height: 100, Objects: []VectorObject{{Paths: [][]VectorPoint{{{10, 10}, {50, 20}}}, Width: 1, Dash: []float64{2}}}}
	b := &VectorDrawing{Width: 260, Height: 300, Objects: []VectorObject{{Paths: [][]VectorPoint{{{200, 30}, {180, 110}}}, Width: 2, Dash: []float64{4}}}}
	x, y := []VectorPoint{{0, 0}, {100, 0}, {0, 100}}, []VectorPoint{{220, 10}, {220, 210}, {20, 10}}
	for _, n := range []int{2, 3} {
		tr, d, err := a.CompareRegistered(t.Context(), b, x[:n], y[:n])
		if err != nil || len(d) != 0 || math.Abs(tr.B-2) > 1e-6 || tr.RMS > 1e-6 {
			t.Fatal(tr, d, err)
		}
	}
	if b.Objects[0].Dash[0] != 4 || b.Objects[0].Paths[0][0][0] != 200 {
		t.Fatal("mutated target")
	}
	b.Objects[0].Paths[0][1][1]++
	if _, d, err := a.CompareRegistered(t.Context(), b, x, y); err != nil || len(d) == 0 {
		t.Fatal(d, err)
	}
	y[2][1] += 2
	if tr, err := a.Register(b, x, y); err != nil || tr.RMS <= 0 {
		t.Fatal(tr, err)
	}
	y[2] = y[0]
	if _, err := a.Register(b, x, y); err == nil {
		t.Fatal("duplicate")
	}
	y[2][0] = math.NaN()
	if _, err := a.Register(b, x, y); err == nil {
		t.Fatal("nonfinite")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := a.CompareRegistered(ctx, b, x, y); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
