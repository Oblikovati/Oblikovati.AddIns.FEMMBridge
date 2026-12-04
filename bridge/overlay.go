// SPDX-License-Identifier: GPL-2.0-only

package bridge

import (
	"fmt"
	"math"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

const (
	// GraphicsClientID is the persistent client-graphics group ID holding the |B| flood plot or surface tint.
	GraphicsClientID = "femm.bfield"

	// LegendID is the 2D screen-space ViewportLegend HUD card ID for |B| flux density.
	LegendID = "femm.b"
)

// summarizeField computes the finite peak and mean |B| (tesla) over a solved field.
func summarizeField(f *field) FieldSummary {
	var peak, sum float64
	var count int
	for _, v := range f.scalars {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		if v > peak {
			peak = v
		}
		sum += v
		count++
	}
	var mean float64
	if count > 0 {
		mean = sum / float64(count)
	}
	return FieldSummary{Solved: count > 0, PeakB: peak, MeanB: mean}
}

// publishLegendAndSummary creates or updates the 2D lower-right HUD colorbar legend
// and patches the inspector's Magnetostatic Summary readouts.
func (e *Engine) publishLegendAndSummary(f *field, colormap string, scaleMax float64) error {
	summary := summarizeField(f)
	peak := summary.PeakB
	legend := wire.ViewportLegendSpec{
		ID:         LegendID,
		ClientID:   GraphicsClientID,
		Title:      "Flux Density |B|",
		Unit:       "T",
		MapperName: colormap,
		Min:        0,
		Max:        scaleMax,
		Placement:  types.LegendLowerRight,
		ShowPeak:   true,
		PeakValue:  &peak,
	}
	if _, err := e.api.Graphics().SetLegend(legend); err != nil {
		return fmt.Errorf("set |B| legend %s: %w", LegendID, err)
	}
	e.patchSummary(summary)
	return nil
}

// ClearOverlay removes the |B| client-graphics mesh and its 2D viewport colorbar legend,
// and resets the inspector's Magnetostatic Summary readouts.
//
//	err := eng.ClearOverlay()
func (e *Engine) ClearOverlay() error {
	if err := e.api.Graphics().Delete(GraphicsClientID); err != nil {
		return fmt.Errorf("delete |B| graphics %s: %w", GraphicsClientID, err)
	}
	if _, err := e.api.Graphics().DeleteLegend(LegendID); err != nil {
		return fmt.Errorf("delete |B| legend %s: %w", LegendID, err)
	}
	e.patchSummary(FieldSummary{})
	return nil
}
