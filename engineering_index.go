package cera

import (
	"cmp"
	"context"
	"slices"
)

// A compact immutable R-tree indexes edges rather than paint operations.
// This also prunes inside large polylines and multi-contour objects. Each
// level packs 16 consecutive children under a single bounding rectangle.
const edgeFanout = 16

type drawingIndex struct {
	edges  []drawingEdge
	levels [][]Rect // leaf boxes first
}
type drawingEdge struct {
	object, path, point uint32
	key                 uint32
}

// Interleave the 16-bit coordinates of edge midpoints to keep nearby
// segments together. Only sorting uses this grid, all tests use full precision.
func spreadCoordinate(x, extent float64) uint32 {
	n := uint32(65535 * max(0, min(1, x/extent)))
	n = (n | n<<8) & 0x00ff00ff
	n = (n | n<<4) & 0x0f0f0f0f
	n = (n | n<<2) & 0x33333333
	return (n | n<<1) & 0x55555555
}

func (v *VectorDrawing) buildIndex(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	count := 0
	for _, obj := range v.Objects {
		for _, path := range obj.Paths {
			count += max(0, len(path)-1)
		}
	}
	if count == 0 {
		return nil
	}
	index := &drawingIndex{edges: make([]drawingEdge, 0, count)}
	for i, obj := range v.Objects {
		for k, path := range obj.Paths {
			for j := 1; j < len(path); j++ {
				if len(index.edges)%4096 == 0 && ctx.Err() != nil {
					return ctx.Err()
				}
				p := midpointOf(path[j-1], path[j])
				key := spreadCoordinate(p[0], v.Width) | spreadCoordinate(p[1], v.Height)<<1
				index.edges = append(index.edges, drawingEdge{uint32(i), uint32(k), uint32(j), key})
			}
		}
	}
	slices.SortFunc(index.edges, func(a, b drawingEdge) int { return cmp.Compare(a.key, b.key) })
	boxAt := func(i int) Rect {
		e := index.edges[i]
		path := v.Objects[e.object].Paths[e.path]
		a, b := path[e.point-1], path[e.point]
		return Rect{min(a[0], b[0]), min(a[1], b[1]), max(a[0], b[0]), max(a[1], b[1])}
	}
	for {
		level := make([]Rect, 0, (count+edgeFanout-1)/edgeFanout)
		for i := 0; i < count; i += edgeFanout {
			if i%4096 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			box := boxAt(i)
			for j := i + 1; j < min(i+edgeFanout, count); j++ {
				b := boxAt(j)
				box = Rect{min(box.X0, b.X0), min(box.Y0, b.Y0), max(box.X1, b.X1), max(box.Y1, b.Y1)}
			}
			level = append(level, box)
		}
		index.levels = append(index.levels, level)
		if len(level) == 1 {
			break
		}
		count = len(level)
		boxAt = func(i int) Rect { return level[i] }
	}
	v.spatial = index
	return ctx.Err()
}

func (v *VectorDrawing) nearEdges(p VectorPoint, radius float64, visit func(int, []VectorPoint, int)) {
	index := v.spatial
	if index == nil {
		// A manually constructed drawing has no index.
		for i, obj := range v.Objects {
			for _, path := range obj.Paths {
				for j := 1; j < len(path); j++ {
					visit(i, path, j)
				}
			}
		}
		return
	}
	var walk func(int, int)
	walk = func(level, node int) {
		b := index.levels[level][node]
		if b.X0 > p[0]+radius || b.Y0 > p[1]+radius || b.X1 < p[0]-radius || b.Y1 < p[1]-radius {
			return
		}
		start := node * edgeFanout
		if level > 0 {
			for j := start; j < min(start+edgeFanout, len(index.levels[level-1])); j++ {
				walk(level-1, j)
			}
			return
		}
		for _, e := range index.edges[start:min(start+edgeFanout, len(index.edges))] {
			visit(int(e.object), v.Objects[e.object].Paths[e.path], int(e.point))
		}
	}
	walk(len(index.levels)-1, 0)
}
