// SPDX-License-Identifier: GPL-2.0-only

package bridge

import (
	"reflect"
	"testing"
	"time"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

func TestSetupRegistersRibbonCommandsAndStartupOnDemandInspector(t *testing.T) {
	h := &fakeHost{}
	eng := NewEngine(h)
	if err := eng.Setup(); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	if len(h.commands) != 3 {
		t.Fatalf("registered commands = %d, want 3 (ShowPanel, RunStudy, ClearOverlay)", len(h.commands))
	}
	showCmd, runCmd, clearCmd := h.commands[0], h.commands[1], h.commands[2]
	wantRibbons := []types.RibbonKey{types.PartRibbon, types.AssemblyRibbon}

	if showCmd.ID != ShowPanelCommandID || showCmd.DisplayName != "FEMM Magnetics" {
		t.Errorf("showCmd identity = %+v", showCmd)
	}
	if showCmd.Tab != RibbonTabTools || showCmd.Category != RibbonCategoryMagnetics ||
		showCmd.Ribbon != types.PartRibbon || !reflect.DeepEqual(showCmd.Ribbons, wantRibbons) ||
		showCmd.ButtonStyle != types.LargeIconButton || showCmd.IconSVG == "" || showCmd.IconSmallSVG == "" {
		t.Errorf("showCmd placement/icons mismatch: %+v", showCmd)
	}

	if runCmd.ID != RunStudyCommandID || runCmd.Tab != RibbonTabTools ||
		runCmd.Category != RibbonCategoryMagnetics || runCmd.Ribbon != types.PartRibbon ||
		!reflect.DeepEqual(runCmd.Ribbons, wantRibbons) ||
		runCmd.ButtonStyle != types.LargeIconButton || runCmd.IconSVG == "" {
		t.Errorf("runCmd placement/icons mismatch: %+v", runCmd)
	}

	if clearCmd.ID != ClearOverlayCommandID || clearCmd.Placement != types.PlacementPanelAction {
		t.Errorf("clearCmd = %+v, want panelAction placement", clearCmd)
	}

	if len(h.windows) != 1 {
		t.Fatalf("windows registered = %d, want 1", len(h.windows))
	}
	win := h.windows[0]
	if win.Visible {
		t.Errorf("Setup must register StartupOnDemand inspector hidden (Visible=false), got Visible=true")
	}
	if win.Placement == nil || win.Placement.Startup != types.StartupOnDemand ||
		win.Placement.PreferredWidth != 300 || win.Placement.Slot != types.DockRight {
		t.Errorf("Placement = %+v, want DockRight width 300 StartupOnDemand", win.Placement)
	}
}

func TestShowPanelBuildsAccordionsAndPinnedFooter(t *testing.T) {
	h := &fakeHost{}
	eng := NewEngine(h)
	if _, err := eng.ShowPanel(); err != nil {
		t.Fatalf("ShowPanel: %v", err)
	}
	win := h.windows[0]
	if !win.Visible || win.Dock != types.DockRight || win.IconSVG == "" {
		t.Fatalf("ShowPanel window = %+v, want Visible=true DockRight with IconSVG", win)
	}
	if len(win.Controls) != 2 {
		t.Fatalf("accordion count = %d, want 2", len(win.Controls))
	}
	exc, sum := win.Controls[0], win.Controls[1]
	if exc.Kind != types.PanelAccordion || exc.Title != "Excitation & Colormap" || len(exc.Children) != 3 {
		t.Errorf("excitation accordion = %+v", exc)
	}
	if exc.Children[0].ID != ControlSourceJ || exc.Children[0].Unit != "MA/m²" {
		t.Errorf("source_j control = %+v", exc.Children[0])
	}
	if exc.Children[1].ID != ControlScaleMax || exc.Children[1].Unit != "T" {
		t.Errorf("scale_max control = %+v", exc.Children[1])
	}
	wantMaps := []string{types.ColormapViridis, types.ColormapPlasma, types.ColormapCividis, types.ColormapCoolWarm}
	if exc.Children[2].ID != ControlColormap || exc.Children[2].Value != types.ColormapViridis ||
		!reflect.DeepEqual(exc.Children[2].Options, wantMaps) {
		t.Errorf("colormap dropdown = %+v, want Viridis default and options %v", exc.Children[2], wantMaps)
	}

	if sum.Kind != types.PanelAccordion || sum.Title != "Magnetostatic Summary" || len(sum.Children) != 3 {
		t.Errorf("summary accordion = %+v", sum)
	}
	if sum.Children[0].Kind != types.PanelReadout || sum.Children[1].Kind != types.PanelReadout ||
		sum.Children[2].Kind != types.PanelCallout {
		t.Errorf("summary children kinds = %+v", sum.Children)
	}
	if win.Footer == nil || win.Footer.PrimaryLabel != "Run Magnetics" ||
		win.Footer.PrimaryCommandID != RunStudyCommandID ||
		win.Footer.SecondaryLabel != "Clear Overlay" ||
		win.Footer.SecondaryCommandID != ClearOverlayCommandID {
		t.Errorf("Footer = %+v", win.Footer)
	}
}

func TestShowPanelCommandReopensClosedInspectorPreservingEdits(t *testing.T) {
	h := &fakeHost{signalCh: make(chan string, 8)}
	eng := NewEngine(h)
	if err := eng.Setup(); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	drainSignals(h.signalCh)

	// User edits J, scale max, and colormap, then closes the inspector and clicks FEMM.ShowPanel.
	eng.Notify([]byte(`{"type":"` + wire.EventPanelValueChanged + `","windowId":"` + FEMMPanelID + `","controlId":"source_j","value":"4.2 MA/m²"}`))
	eng.Notify([]byte(`{"type":"` + wire.EventPanelValueChanged + `","windowId":"` + FEMMPanelID + `","controlId":"scale_max","value":"3.5 T"}`))
	eng.Notify([]byte(`{"type":"` + wire.EventPanelValueChanged + `","windowId":"` + FEMMPanelID + `","controlId":"colormap","value":"obk.plasma"}`))
	// Foreign window and invalid values must be ignored.
	eng.Notify([]byte(`{"type":"` + wire.EventPanelValueChanged + `","windowId":"other","controlId":"scale_max","value":"9"}`))
	eng.Notify([]byte(`{"type":"` + wire.EventPanelValueChanged + `","windowId":"` + FEMMPanelID + `","controlId":"scale_max","value":"-1"}`))
	eng.Notify([]byte(`{"type":"` + wire.EventPanelValueChanged + `","windowId":"` + FEMMPanelID + `","controlId":"colormap","value":"rainbow"}`))

	eng.Notify([]byte(`{"type":"` + wire.EventCommandStarted + `","command":"` + ShowPanelCommandID + `"}`))
	waitForMethod(t, h.signalCh, wire.MethodDockableWindowsSet)

	h.mu.Lock()
	reopened := h.windows[len(h.windows)-1]
	h.mu.Unlock()

	if !reopened.Visible {
		t.Fatal("FEMM.ShowPanel must reopen the inspector with Visible=true")
	}
	children := reopened.Controls[0].Children
	if children[0].Value != "4.2" || children[1].Value != "3.5" || children[2].Value != types.ColormapPlasma {
		t.Errorf("reopened controls lost edited state: %+v", children)
	}
}

func drainSignals(ch chan string) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

func waitForMethod(t *testing.T, ch chan string, want string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case got := <-ch:
			if got == want {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for host method %q", want)
		}
	}
}
