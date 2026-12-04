// SPDX-License-Identifier: GPL-2.0-only

package bridge

import (
	"fmt"
	"strconv"
	"strings"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

const (
	// FEMMPanelID is the stable Right Dock inspector window identifier owned by the FEMM add-in.
	FEMMPanelID = "com.oblikovati.femm-bridge.panel"

	// ControlSourceJ is the panel control ID for uniform coil excitation density J (MA/m²).
	ControlSourceJ = "source_j"
	// ControlScaleMax is the panel control ID for the 2D colorbar ceiling |B| (T).
	ControlScaleMax = "scale_max"
	// ControlColormap is the panel control ID for the perceptual colormap dropdown.
	ControlColormap = "colormap"
	// ControlPeakB is the panel readout control ID for peak flux density |B| (T).
	ControlPeakB = "peak_b"
	// ControlMeanB is the panel readout control ID for mean flux density |B| (T).
	ControlMeanB = "mean_b"
	// ControlSaturationCallout is the panel callout control ID reporting core saturation status.
	ControlSaturationCallout = "saturation_status"

	defaultInspectorWidth = 300
	saturationKneeTesla   = 1.8
)

// FieldSummary holds derived magnetostatic flux-density metrics displayed in the
// inspector's Magnetostatic Summary accordion.
type FieldSummary struct {
	Solved bool
	PeakB  float64
	MeanB  float64
}

// SupportedColormaps returns the perceptual color lookup tables selectable in the
// FEMM Magnetics inspector, ordered with Viridis first as the default.
//
//	maps := bridge.SupportedColormaps() // ["obk.viridis", "obk.plasma", "obk.cividis", "obk.coolwarm"]
func SupportedColormaps() []string {
	return []string{
		types.ColormapViridis,
		types.ColormapPlasma,
		types.ColormapCividis,
		types.ColormapCoolWarm,
	}
}

// ShowPanel opens or re-opens the FEMM Magnetics Right Dock inspector with
// StartupOnDemand placement, preserving current excitation, colormap, and summary state.
//
//	_, err := eng.ShowPanel()
func (e *Engine) ShowPanel() (wire.OKResult, error) {
	return e.registerInspector(true)
}

// registerInspector declares or updates the Right Dock inspector window; visible=false
// registers the StartupOnDemand panel at startup without opening it unsolicited.
func (e *Engine) registerInspector(visible bool) (wire.OKResult, error) {
	sourceJ, scaleMax, colormap, summary := e.snapshotState()
	return e.api.DockableWindows().Set(wire.DockableWindowSpec{
		ID:      FEMMPanelID,
		Title:   "FEMM Magnetics",
		IconSVG: cmdFEMMInspector16SVG,
		Dock:    types.DockRight,
		Visible: visible,
		Placement: &wire.DockPlacementSpec{
			Slot:           types.DockRight,
			PreferredWidth: defaultInspectorWidth,
			Startup:        types.StartupOnDemand,
		},
		Controls: []wire.PanelControlSpec{
			excitationAccordion(sourceJ, scaleMax, colormap),
			summaryAccordion(summary),
		},
		Footer: inspectorFooter(),
	})
}

func excitationAccordion(sourceJ, scaleMax float64, colormap string) wire.PanelControlSpec {
	return wire.PanelControlSpec{
		Kind:  types.PanelAccordion,
		ID:    "excitation_colormap",
		Title: "Excitation & Colormap",
		Children: []wire.PanelControlSpec{
			sourceJControl(sourceJ),
			scaleMaxControl(scaleMax),
			colormapControl(colormap),
		},
	}
}

func sourceJControl(sourceJ float64) wire.PanelControlSpec {
	return wire.PanelControlSpec{
		Kind:    types.PanelValueEditor,
		ID:      ControlSourceJ,
		Text:    "Current Density J",
		Value:   strconv.FormatFloat(sourceJ, 'g', -1, 64),
		Unit:    "MA/m²",
		Tooltip: "Uniform coil excitation current density applied to the energized region.",
	}
}

func scaleMaxControl(scaleMax float64) wire.PanelControlSpec {
	return wire.PanelControlSpec{
		Kind:    types.PanelValueEditor,
		ID:      ControlScaleMax,
		Text:    "Legend Max |B|",
		Value:   strconv.FormatFloat(scaleMax, 'g', -1, 64),
		Unit:    "T",
		Min:     0.1,
		Max:     10,
		Step:    0.1,
		Tooltip: "Upper ceiling of the 2D |B| colorbar legend.",
	}
}

func colormapControl(colormap string) wire.PanelControlSpec {
	return wire.PanelControlSpec{
		Kind:    types.PanelDropdown,
		ID:      ControlColormap,
		Text:    "Colormap",
		Options: SupportedColormaps(),
		Value:   colormap,
		Tooltip: "Perceptual color lookup table for the |B| flood plot and legend.",
	}
}

func summaryAccordion(summary FieldSummary) wire.PanelControlSpec {
	return wire.PanelControlSpec{
		Kind:     types.PanelAccordion,
		ID:       "magnetostatic_summary",
		Title:    "Magnetostatic Summary",
		Children: summaryControls(summary),
	}
}

func summaryControls(summary FieldSummary) []wire.PanelControlSpec {
	peakText, meanText := "—", "—"
	if summary.Solved {
		peakText = fmt.Sprintf("%.3f", summary.PeakB)
		meanText = fmt.Sprintf("%.3f", summary.MeanB)
	}
	return []wire.PanelControlSpec{
		{Kind: types.PanelReadout, ID: ControlPeakB, Text: "Peak |B|", Value: peakText, Unit: "T"},
		{Kind: types.PanelReadout, ID: ControlMeanB, Text: "Mean |B|", Value: meanText, Unit: "T"},
		saturationCallout(summary),
	}
}

func saturationCallout(summary FieldSummary) wire.PanelControlSpec {
	if !summary.Solved {
		return wire.PanelControlSpec{
			Kind: types.PanelCallout, ID: ControlSaturationCallout,
			CalloutSeverity: types.CalloutInfo,
			Text:            "Run a magnetics study to evaluate flux density and core saturation.",
		}
	}
	if summary.PeakB >= saturationKneeTesla {
		return wire.PanelControlSpec{
			Kind: types.PanelCallout, ID: ControlSaturationCallout,
			CalloutSeverity: types.CalloutWarning,
			Text:            fmt.Sprintf("Core saturation warning: peak |B| %.2f T exceeds %.1f T knee.", summary.PeakB, saturationKneeTesla),
		}
	}
	return wire.PanelControlSpec{
		Kind: types.PanelCallout, ID: ControlSaturationCallout,
		CalloutSeverity: types.CalloutSuccess,
		Text:            fmt.Sprintf("Linear regime: peak |B| %.2f T within %.1f T knee.", summary.PeakB, saturationKneeTesla),
	}
}

func inspectorFooter() *wire.PanelFooterSpec {
	return &wire.PanelFooterSpec{
		PrimaryLabel:       "Run Magnetics",
		PrimaryCommandID:   RunStudyCommandID,
		SecondaryLabel:     "Clear Overlay",
		SecondaryCommandID: ClearOverlayCommandID,
	}
}

// patchSummary stores the latest field summary and incrementally patches the inspector's
// readout and callout controls without replacing the whole dockable window.
func (e *Engine) patchSummary(summary FieldSummary) {
	e.mu.Lock()
	e.summary = summary
	e.mu.Unlock()
	_, _ = e.api.DockableWindows().PatchControls(FEMMPanelID, summaryControls(summary))
}

// applyPanelEdit writes one edited simulation parameter back into the engine, keyed by control id.
func (e *Engine) applyPanelEdit(controlID, value string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	switch controlID {
	case ControlScaleMax:
		if v := simNum(value, e.scaleMax); v > 0 {
			e.scaleMax = v
		}
	case ControlSourceJ:
		e.sourceJ = simNum(value, e.sourceJ)
	case ControlColormap:
		if isSupportedColormap(value) {
			e.colormap = value
		}
	}
}

func isSupportedColormap(name string) bool {
	for _, m := range SupportedColormaps() {
		if m == name {
			return true
		}
	}
	return false
}

// simNum reads the leading number from a form value (e.g. "2 T" -> 2), keeping fallback when the
// field is empty or half-typed.
func simNum(value string, fallback float64) float64 {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return fallback
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return fallback
	}
	return v
}
