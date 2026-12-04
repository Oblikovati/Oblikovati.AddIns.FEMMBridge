// SPDX-License-Identifier: GPL-2.0-only

package bridge

import "math"

// field is a scalar field sampled at section vertices — here |B| (flux density,
// tesla) solved by fkern on the 2D triangle mesh.
type field struct {
	verts   []point2
	indices []int     // triangle indices over verts
	scalars []float64 // |B| per vertex
}

func (f *field) vertexCount() int { return len(f.verts) }

// floodPlotOpacity is the |B| overlay's translucency: opaque enough to read the field, sheer
// enough that the motor parts underneath stay visible.
const floodPlotOpacity = 0.6

// pushFieldHeatmap renders the solved |B| field into the host viewport via a named perceptual
// flood plot (defaulting to obk.viridis) paired with a 2D screen-space HUD legend.
func (e *Engine) pushFieldHeatmap(f *field) (string, error) {
	_, scaleMax, colormap, _ := e.snapshotState()
	coords := fieldCoords(f)
	scalars := finiteScalars(f.scalars)
	if _, err := e.api.Graphics().AddNamedFloodPlot(GraphicsClientID, coords, f.indices, scalars, colormap, floodPlotOpacity); err != nil {
		return "", err
	}
	if err := e.publishLegendAndSummary(f, colormap, scaleMax); err != nil {
		return "", err
	}
	return GraphicsClientID, nil
}

func finiteScalars(in []float64) []float64 {
	out := make([]float64, len(in))
	for i, v := range in {
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			out[i] = v
		}
	}
	return out
}

func fieldCoords(f *field) []float64 {
	coords := make([]float64, 0, len(f.verts)*3)
	for _, p := range f.verts {
		coords = append(coords, p.X, p.Y, 0)
	}
	return coords
}
