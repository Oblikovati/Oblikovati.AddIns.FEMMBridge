// SPDX-License-Identifier: GPL-2.0-only

// Package bridge is the host-facing core of the FEMM magnetics add-in: it turns a
// host body into a 2D magnetostatics study (section -> .fem -> mesh -> solve -> |B|
// render) using only the Apache-2.0 oblikovati.org/api client. The cgo c-shared
// shell (../export.go) owns the C ABI; this package owns the FEMM pipeline and stays
// cgo-free so it unit-tests on every platform.
package bridge

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"oblikovati.org/api/client"
	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

// HostCaller is the transport the engine talks to the host through — matching the
// api/client Caller contract, supplied by the cgo or wasm shell at Activate (or a
// named fake in tests).
type HostCaller interface {
	Call(method string, req []byte) ([]byte, error)
}

// Engine runs 2D magnetostatic studies and manages the Tier 3 FEMM inspector and HUD legend.
type Engine struct {
	host        HostCaller
	api         *client.Client
	solver      problemSolver
	handoffPath string

	mu       sync.Mutex // guards running, simulation parameters, and latest summary
	running  bool       // a study is in flight (coalesces overlapping command triggers)
	sourceJ  float64    // study excitation: uniform current density (MA/m²) on region 0
	scaleMax float64    // |B| legend ceiling (tesla)
	colormap string     // built-in perceptual LUT name (default obk.viridis)
	summary  FieldSummary
}

// defaultScaleMax is the default |B| colorbar ceiling (tesla); core iron typically runs 1-2 T.
const defaultScaleMax = 2.0

// NewEngine binds a new magnetics engine to host with default Viridis colormap and 2.0 T scale.
//
//	eng := bridge.NewEngine(caller)
func NewEngine(host HostCaller) *Engine {
	return &Engine{
		host:        host,
		api:         client.New(host),
		solver:      execProblemSolver{},
		handoffPath: motorDescriptorHandoffPath(),
		scaleMax:    defaultScaleMax,
		colormap:    types.ColormapViridis,
	}
}

// SetSourceCurrent sets the uniform excitation current density jr (MA/m²) on region 0
// and returns the engine for chaining.
//
//	eng.SetSourceCurrent(2.5)
func (e *Engine) SetSourceCurrent(jr float64) *Engine {
	e.mu.Lock()
	e.sourceJ = jr
	e.mu.Unlock()
	return e
}

func (e *Engine) snapshotState() (sourceJ, scaleMax float64, colormap string, summary FieldSummary) {
	e.mu.Lock()
	defer e.mu.Unlock()
	scaleMax = e.scaleMax
	if scaleMax <= 0 {
		scaleMax = defaultScaleMax
	}
	colormap = e.colormap
	if colormap == "" {
		colormap = types.ColormapViridis
	}
	return e.sourceJ, scaleMax, colormap, e.summary
}

const (
	// ShowPanelCommandID opens or re-opens the Right Dock FEMM Magnetics inspector.
	ShowPanelCommandID = "FEMM.ShowPanel"

	// RunStudyCommandID executes the 2D magnetostatics study on the active motor or part.
	RunStudyCommandID = "FEMM.RunStudy"

	// ClearOverlayCommandID clears the |B| flood/tint overlay and 2D viewport legend.
	ClearOverlayCommandID = "FEMM.ClearOverlay"

	// RibbonTabTools is the host ribbon tab hosting the Magnetics (FEMM) panel.
	RibbonTabTools = "Tools"

	// RibbonCategoryMagnetics is the ribbon panel caption grouping FEMM commands.
	RibbonCategoryMagnetics = "Magnetics (FEMM)"
)

// RegisterCommands registers the FEMM ribbon buttons on Tools > Magnetics (FEMM) across Part and
// Assembly ribbons, plus the panel-scoped Clear Overlay footer action.
//
//	err := eng.RegisterCommands()
func (e *Engine) RegisterCommands() error {
	specs := []wire.CreateCommandArgs{
		showPanelCommandSpec(),
		runStudyCommandSpec(),
		clearOverlayCommandSpec(),
	}
	for _, spec := range specs {
		if _, err := e.api.Commands().Create(spec); err != nil {
			return fmt.Errorf("create command %s: %w", spec.ID, err)
		}
	}
	return nil
}

func showPanelCommandSpec() wire.CreateCommandArgs {
	return wire.CreateCommandArgs{
		ID:           ShowPanelCommandID,
		DisplayName:  "FEMM Magnetics",
		Ribbon:       types.PartRibbon,
		Ribbons:      []types.RibbonKey{types.PartRibbon, types.AssemblyRibbon},
		Tab:          RibbonTabTools,
		Category:     RibbonCategoryMagnetics,
		ButtonStyle:  types.LargeIconButton,
		IconSVG:      cmdFEMMPanel32SVG,
		IconSmallSVG: cmdFEMMInspector16SVG,
		TooltipTitle: "FEMM Magnetics",
		Tooltip:      "Open the 2D magnetostatics inspector for excitation, colormap, and |B| summary.",
	}
}

func runStudyCommandSpec() wire.CreateCommandArgs {
	return wire.CreateCommandArgs{
		ID:           RunStudyCommandID,
		DisplayName:  "Run Magnetics Study",
		Ribbon:       types.PartRibbon,
		Ribbons:      []types.RibbonKey{types.PartRibbon, types.AssemblyRibbon},
		Tab:          RibbonTabTools,
		Category:     RibbonCategoryMagnetics,
		ButtonStyle:  types.LargeIconButton,
		IconSVG:      cmdRunMagnetics32SVG,
		TooltipTitle: "Run Magnetics Study",
		Tooltip:      "Solve the |B| field and render a perceptual flood plot with a 2D HUD legend.",
	}
}

func clearOverlayCommandSpec() wire.CreateCommandArgs {
	return wire.CreateCommandArgs{
		ID:          ClearOverlayCommandID,
		DisplayName: "Clear Overlay",
		Placement:   types.PlacementPanelAction,
		Tooltip:     "Remove the |B| field overlay and 2D viewport legend.",
	}
}

// Setup performs one-time host initialization off the session goroutine: registering ribbon
// commands and declaring the Right Dock inspector with StartupOnDemand (hidden until invoked).
//
//	go func() { _ = eng.Setup() }()
func (e *Engine) Setup() error {
	if err := e.RegisterCommands(); err != nil {
		return err
	}
	_, err := e.registerInspector(false)
	return err
}

type eventHeader struct {
	Type string `json:"type"`
}

type commandEvent struct {
	Command string `json:"command"`
}

type panelValueEvent struct {
	WindowID  string `json:"windowId"`
	ControlID string `json:"controlId"`
	Value     string `json:"value"`
}

// Notify handles host push events. Commands execute off the session goroutine so outbound RPCs
// never block the host frame loop; panel edits mutate engine state inline.
//
//	eng.Notify(rawEventJSON)
func (e *Engine) Notify(ev []byte) {
	var hdr eventHeader
	if json.Unmarshal(ev, &hdr) != nil {
		return
	}
	switch hdr.Type {
	case wire.EventCommandStarted:
		var c commandEvent
		if json.Unmarshal(ev, &c) == nil {
			e.dispatchCommand(c.Command)
		}
	case wire.EventPanelValueChanged:
		var p panelValueEvent
		if json.Unmarshal(ev, &p) == nil && p.WindowID == FEMMPanelID {
			e.applyPanelEdit(p.ControlID, p.Value)
		}
	}
}

func (e *Engine) dispatchCommand(cmdID string) {
	switch cmdID {
	case ShowPanelCommandID:
		go e.openPanelAsync()
	case RunStudyCommandID:
		e.launchStudy()
	case ClearOverlayCommandID:
		go e.clearOverlayAsync()
	}
}

func (e *Engine) openPanelAsync() {
	if _, err := e.ShowPanel(); err != nil {
		e.reportStatus("FEMM inspector failed: " + err.Error())
	}
}

func (e *Engine) clearOverlayAsync() {
	if err := e.ClearOverlay(); err != nil {
		e.reportStatus("FEMM clear failed: " + err.Error())
		return
	}
	e.reportStatus("FEMM overlay cleared.")
}

// launchStudy starts one study goroutine, coalescing overlapping triggers, and reports the
// outcome to the host status bar so a failed solve is visible rather than silently empty.
func (e *Engine) launchStudy() {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return
	}
	e.running = true
	e.mu.Unlock()
	go e.runMotorStudyAsync()
}

func (e *Engine) runMotorStudyAsync() {
	defer func() {
		e.mu.Lock()
		e.running = false
		e.mu.Unlock()
	}()
	if _, err := e.RunMotorStudyOnHost(); err != nil {
		e.reportStatus("FEMM study failed: " + err.Error())
		return
	}
	e.reportStatus("FEMM study complete: |B| field tinted onto the motor.")
}

// reportStatus surfaces a study's outcome on the host status bar (best-effort: a status
// failure must not mask the study result).
func (e *Engine) reportStatus(msg string) { _, _ = e.api.Status().SetText(msg) }

// StudyResult summarizes one magnetics run.
type StudyResult struct {
	AnsPath          string // the fkern .ans solution file
	PointCount       int
	RegionCount      int
	FieldVertices    int
	GraphicsClientID string
}

// RunStudy sections bodyIndex, resolves region materials, meshes and solves the 2D magnetostatic
// problem, and renders the |B| flood plot with a 2D HUD legend.
//
//	res, err := eng.RunStudy(0)
func (e *Engine) RunStudy(bodyIndex int) (*StudyResult, error) {
	section, err := e.extractSection(bodyIndex)
	if err != nil {
		return nil, fmt.Errorf("section body %d: %w", bodyIndex, err)
	}
	regions, err := e.resolveRegionMaterials(section)
	if err != nil {
		return nil, fmt.Errorf("region materials: %w", err)
	}
	ansPath, err := e.solveStudy(section, regions)
	if err != nil {
		return nil, err
	}
	res, err := e.renderAns(ansPath)
	if err != nil {
		return nil, err
	}
	res.PointCount = section.pointCount()
	res.RegionCount = len(regions)
	return res, nil
}

// RunSquareStudy solves the side x side cm square carrying uniform current density sourceJ
// (MA/m²) and publishes the |B| flood plot and 2D HUD legend to the host viewport.
//
//	res, err := eng.RunSquareStudy(4.0, 2.0)
func (e *Engine) RunSquareStudy(side, sourceJ float64) (*StudyResult, error) {
	prob, mesh := squareProblem(side, sourceJ)
	dir, err := os.MkdirTemp("", "femm-square")
	if err != nil {
		return nil, fmt.Errorf("study workdir: %w", err)
	}
	ansPath, err := e.solver.solveProblem(dir, "square", prob, mesh)
	if err != nil {
		return nil, err
	}
	return e.renderAns(ansPath)
}

// renderAns parses a .ans solution into the |B| field and pushes it as a host
// flood plot + 2D legend, returning the run summary.
func (e *Engine) renderAns(ansPath string) (*StudyResult, error) {
	sol, err := parseAns(ansPath)
	if err != nil {
		return nil, fmt.Errorf("parse solution: %w", err)
	}
	field := solutionField(sol)
	clientID, err := e.pushFieldHeatmap(field)
	if err != nil {
		return nil, fmt.Errorf("push |B| heatmap: %w", err)
	}
	return &StudyResult{AnsPath: ansPath, FieldVertices: field.vertexCount(), GraphicsClientID: clientID}, nil
}

// solveStudy builds the FEMM problem from the section + materials and runs the
// solver, returning the .ans path.
func (e *Engine) solveStudy(s *section, regions []regionMaterial) (string, error) {
	sourceJ, _, _, _ := e.snapshotState()
	prob, mesh, err := buildProblem(s, regions, sourceJ)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "femm-study")
	if err != nil {
		return "", fmt.Errorf("study workdir: %w", err)
	}
	return e.solver.solveProblem(dir, "study", prob, mesh)
}
