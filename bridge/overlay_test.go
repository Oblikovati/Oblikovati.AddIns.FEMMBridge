// SPDX-License-Identifier: GPL-2.0-only

package bridge

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

func TestMotorStudyOnHostSets2DLegendZero3DLegendTrianglesAndPatchesReadouts(t *testing.T) {
	h := &fakeHost{
		docs: []wire.DocumentInfo{
			{ID: 1, Name: "MotorAsm", Type: "assembly"},
			{ID: 2, Name: "Stator", Type: "part"},
			{ID: 3, Name: "Drawing1", Type: "drawing"},
		},
		objBody:  "v 0 0 0\nv 2 0 0\nv 2 2 0\nvn 0 0 1\nvn 0 0 1\nvn 0 0 1\nf 1//1 2//2 3//3\n",
		signalCh: make(chan string, 16),
	}
	descPath := filepath.Join(t.TempDir(), "motor-handoff.json")
	raw, _ := json.Marshal(twoPoleMotor())
	if err := os.WriteFile(descPath, raw, 0o600); err != nil {
		t.Fatalf("write handoff descriptor: %v", err)
	}

	eng := NewEngine(h)
	eng.handoffPath = descPath
	eng.solver = newFakeSolver(0, 0.022) // |B| = 2.2 T -> saturation warning

	// Select Plasma colormap and 2.5 T ceiling before running.
	eng.Notify([]byte(`{"type":"` + wire.EventPanelValueChanged + `","windowId":"` + FEMMPanelID + `","controlId":"colormap","value":"obk.plasma"}`))
	eng.Notify([]byte(`{"type":"` + wire.EventPanelValueChanged + `","windowId":"` + FEMMPanelID + `","controlId":"scale_max","value":"2.5"}`))

	eng.Notify([]byte(`{"type":"` + wire.EventCommandStarted + `","command":"` + RunStudyCommandID + `"}`))
	waitForMethod(t, h.signalCh, wire.MethodStatusSetText)

	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.graphicsSets) != 1 {
		t.Fatalf("graphicsSets = %d, want 1", len(h.graphicsSets))
	}
	// Confirm ONLY the tinted Stator part node exists — ZERO 3D legend bar triangles or world text!
	nodes := h.graphicsSets[0].Nodes
	if len(nodes) != 1 || nodes[0].Id != "Stator" {
		t.Fatalf("client graphics nodes = %+v, want only [Stator] with zero 3D legend nodes", nodes)
	}
	for _, n := range nodes {
		if strings.HasPrefix(n.Id, "legend.") {
			t.Errorf("found legacy 3D legend node %q", n.Id)
		}
		for _, p := range n.Primitives {
			if p.Kind == string(types.GraphicsText) {
				t.Errorf("found legacy 3D text primitive in %q", n.Id)
			}
			if p.MapperName != types.ColormapPlasma {
				t.Errorf("MapperName = %q, want %q", p.MapperName, types.ColormapPlasma)
			}
		}
	}

	if len(h.legends) != 1 {
		t.Fatalf("legends = %d, want 1", len(h.legends))
	}
	leg := h.legends[0]
	if leg.ID != LegendID || leg.Title != "Flux Density |B|" || leg.Unit != "T" ||
		leg.MapperName != types.ColormapPlasma || leg.Min != 0 || leg.Max != 2.5 ||
		leg.Placement != types.LegendLowerRight || !leg.ShowPeak || leg.PeakValue == nil ||
		math.Abs(*leg.PeakValue-2.2) > 1e-6 {
		t.Errorf("ViewportLegendSpec = %+v", leg)
	}

	if len(h.patches) != 1 || h.patches[0].WindowId != FEMMPanelID {
		t.Fatalf("PatchControls = %+v, want 1 patch to %s", h.patches, FEMMPanelID)
	}
	patched := h.patches[0].Controls
	if patched[0].ID != ControlPeakB || patched[0].Value != "2.200" ||
		patched[1].ID != ControlMeanB || patched[1].Value != "2.200" ||
		patched[2].ID != ControlSaturationCallout || patched[2].CalloutSeverity != types.CalloutWarning {
		t.Errorf("patched summary controls = %+v", patched)
	}
}

func TestClearOverlayCommandDeletesGraphicsAndLegendAndResetsSummary(t *testing.T) {
	h := &fakeHost{signalCh: make(chan string, 16)}
	eng := NewEngine(h)
	eng.solver = newFakeSolver(0, 0.011) // 1.1 T -> linear regime CalloutSuccess

	if _, err := eng.pushFieldHeatmap(rampField()); err != nil {
		t.Fatalf("pushFieldHeatmap: %v", err)
	}
	// Verify linear regime CalloutSuccess on a low-field push too.
	lowField := &field{
		verts:   []point2{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 0, Y: 1}},
		indices: []int{0, 1, 2},
		scalars: []float64{0.6, 1.2, math.NaN()},
	}
	if _, err := eng.pushFieldHeatmap(lowField); err != nil {
		t.Fatalf("pushFieldHeatmap lowField: %v", err)
	}
	if got := h.patches[len(h.patches)-1].Controls[2].CalloutSeverity; got != types.CalloutSuccess {
		t.Errorf("linear regime severity = %v, want CalloutSuccess", got)
	}

	drainSignals(h.signalCh)
	eng.Notify([]byte(`{"type":"` + wire.EventCommandStarted + `","command":"` + ClearOverlayCommandID + `"}`))
	waitForMethod(t, h.signalCh, wire.MethodStatusSetText)

	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.deletedGfx) != 1 || h.deletedGfx[0] != GraphicsClientID {
		t.Errorf("deletedGfx = %v, want [%s]", h.deletedGfx, GraphicsClientID)
	}
	if len(h.deletedLeg) != 1 || h.deletedLeg[0] != LegendID {
		t.Errorf("deletedLeg = %v, want [%s]", h.deletedLeg, LegendID)
	}
	lastPatch := h.patches[len(h.patches)-1].Controls
	if lastPatch[0].Value != "—" || lastPatch[1].Value != "—" || lastPatch[2].CalloutSeverity != types.CalloutInfo {
		t.Errorf("cleared summary patch = %+v, want reset dashes and CalloutInfo", lastPatch)
	}
}
