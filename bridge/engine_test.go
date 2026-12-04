// SPDX-License-Identifier: GPL-2.0-only

package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

// requireSolver points the engine at the in-repo CMake build output and skips the
// test when the fkern/triangle binaries have not been built (e.g. a Go-only CI job).
func requireSolver(t *testing.T) {
	t.Helper()
	dir, err := filepath.Abs("../vendor-src/femm/build")
	if err != nil {
		t.Fatalf("resolve solver dir: %v", err)
	}
	for _, b := range []string{"triangle", "fkern"} {
		if _, err := os.Stat(filepath.Join(dir, b)); err != nil {
			t.Skipf("solver not built (%s): run `cmake --build vendor-src/femm/build`", b)
		}
	}
	t.Setenv("OBK_FEMM_BIN", dir)
}

// fakeSolver writes the .fem and .poly inputs (exercising file writers) and emits a
// deterministic .ans solution with a known potential gradient.
type fakeSolver struct {
	ansBody string
	err     error
}

func newFakeSolver(a10, a01 float64) *fakeSolver {
	return &fakeSolver{ansBody: syntheticAns(a10, a01)}
}

func syntheticAns(a10, a01 float64) string {
	// Over unit right triangle (0,0)-(1,0)-(0,1) cm, A = a10*x + a01*y gives
	// B = (dA/dy, -dA/dx)*100 = (a01*100, -a10*100) T.
	return "[Format] = 4.0\n[Solution]\n4\n" +
		"0\t0\t0\t-2\n" +
		"2\t0\t" + jsonFloat(2*a10) + "\t-2\n" +
		"2\t2\t" + jsonFloat(2*a10+2*a01) + "\t-2\n" +
		"0\t2\t" + jsonFloat(2*a01) + "\t-2\n" +
		"2\n0\t1\t2\t0\t-2\t-2\t-2\t0\n0\t2\t3\t0\t-2\t-2\t-2\t0\n"
}

func jsonFloat(v float64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (f *fakeSolver) solveProblem(dir, base string, p *femProblem, m *polyMesh) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	stem := filepath.Join(dir, base)
	if err := writeFile(stem+".fem", func(w *os.File) error { return writeFEM(w, p) }); err != nil {
		return "", err
	}
	if err := writeFile(stem+".poly", func(w *os.File) error { return writePoly(w, m) }); err != nil {
		return "", err
	}
	ans := stem + ".ans"
	if err := os.WriteFile(ans, []byte(f.ansBody), 0o600); err != nil {
		return "", err
	}
	return ans, nil
}

// fakeHost is a thread-safe named fake HostCaller recording every outbound RPC.
type fakeHost struct {
	mu           sync.Mutex
	calls        []string
	failOn       string
	strokes      wire.StrokeSetResult
	facets       wire.FacetSetResult
	material     wire.MaterialInfo
	docs         []wire.DocumentInfo
	objBody      string
	commands     []wire.CreateCommandArgs
	windows      []wire.DockableWindowSpec
	patches      []wire.PatchDockableWindowControlsArgs
	graphicsSets []wire.SetClientGraphicsArgs
	legends      []wire.ViewportLegendSpec
	deletedGfx   []string
	deletedLeg   []string
	statuses     []string
	signalCh     chan string
}

func (h *fakeHost) Call(method string, req []byte) ([]byte, error) {
	h.mu.Lock()
	h.calls = append(h.calls, method)
	fail := method == h.failOn
	sig := h.signalCh
	h.recordPayloadLocked(method, req)
	h.mu.Unlock()

	if sig != nil {
		select {
		case sig <- method:
		default:
		}
	}
	if fail {
		return nil, os.ErrInvalid
	}
	return h.reply(method, req)
}

func (h *fakeHost) recordPayloadLocked(method string, req []byte) {
	switch method {
	case wire.MethodCommandsCreate:
		var a wire.CreateCommandArgs
		_ = json.Unmarshal(req, &a)
		h.commands = append(h.commands, a)
	case wire.MethodDockableWindowsSet:
		var a wire.SetDockableWindowArgs
		_ = json.Unmarshal(req, &a)
		h.windows = append(h.windows, a.Window)
	case wire.MethodDockableWindowsPatchControls:
		var a wire.PatchDockableWindowControlsArgs
		_ = json.Unmarshal(req, &a)
		h.patches = append(h.patches, a)
	case wire.MethodClientGraphicsSet:
		var a wire.SetClientGraphicsArgs
		_ = json.Unmarshal(req, &a)
		h.graphicsSets = append(h.graphicsSets, a)
	case wire.MethodClientGraphicsSetLegend:
		var a wire.SetViewportLegendArgs
		_ = json.Unmarshal(req, &a)
		h.legends = append(h.legends, a.Legend)
	case wire.MethodClientGraphicsDelete:
		var a wire.DeleteClientGraphicsArgs
		_ = json.Unmarshal(req, &a)
		h.deletedGfx = append(h.deletedGfx, a.ClientId)
	case wire.MethodClientGraphicsDeleteLegend:
		var a wire.DeleteViewportLegendArgs
		_ = json.Unmarshal(req, &a)
		h.deletedLeg = append(h.deletedLeg, a.ID)
	case wire.MethodStatusSetText:
		var a struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(req, &a)
		h.statuses = append(h.statuses, a.Text)
	}
}

func (h *fakeHost) reply(method string, req []byte) ([]byte, error) {
	switch method {
	case wire.MethodBodyCalculateStrokes:
		return json.Marshal(h.strokes)
	case wire.MethodBodyCalculateFacets:
		return json.Marshal(h.facets)
	case wire.MethodMaterialsList:
		return json.Marshal(wire.ListMaterialsResult{Materials: []wire.MaterialInfo{h.material}})
	case wire.MethodDocumentsList:
		return json.Marshal(wire.ListDocumentsResult{Documents: h.docs})
	case wire.MethodDocumentsExport:
		var exp wire.ExportRequest
		_ = json.Unmarshal(req, &exp)
		if h.objBody != "" {
			_ = os.WriteFile(exp.Path, []byte(h.objBody), 0o600)
		}
		return []byte(`{"ok":true}`), nil
	default:
		return []byte(`{"ok":true}`), nil
	}
}

func squareHost() *fakeHost {
	return &fakeHost{
		strokes: wire.StrokeSetResult{
			VertexCount:       4,
			VertexCoordinates: []float64{0, 0, 0, 1, 0, 0, 1, 1, 0, 0, 1, 0},
			PolylineCount:     1,
			PolylineLengths:   []int{4},
		},
		facets:   wire.FacetSetResult{IndexCountPerFace: []int{2}},
		material: wire.MaterialInfo{DisplayName: "Steel"},
	}
}

func TestRunStudyWithFakeSolverUsesNamedViridisAnd2DLegend(t *testing.T) {
	h := squareHost()
	eng := NewEngine(h).SetSourceCurrent(2.5)
	eng.solver = newFakeSolver(0, 0.012) // |B| = 1.2 T linear regime

	res, err := eng.RunStudy(0)
	if err != nil {
		t.Fatalf("RunStudy: %v", err)
	}
	if res.RegionCount != 1 || res.PointCount != 4 || res.GraphicsClientID != GraphicsClientID {
		t.Fatalf("unexpected StudyResult: %+v", res)
	}
	if contains(h.calls, wire.MethodClientGraphicsRegisterMapper) {
		t.Errorf("legacy inline RegisterColorMapper must not be called; calls=%v", h.calls)
	}
	want := []string{
		wire.MethodBodyCalculateStrokes,
		wire.MethodBodyCalculateFacets,
		wire.MethodMaterialsList,
		wire.MethodClientGraphicsSet,
		wire.MethodClientGraphicsSetLegend,
		wire.MethodDockableWindowsPatchControls,
	}
	for _, m := range want {
		if !contains(h.calls, m) {
			t.Errorf("study never called %q (calls: %v)", m, h.calls)
		}
	}
	prim := h.graphicsSets[0].Nodes[0].Primitives[0]
	if prim.MapperName != types.ColormapViridis || prim.ColorMapper != nil || !prim.OnTop {
		t.Errorf("flood plot primitive = %+v, want obk.viridis named flood plot without inline ColorMapper", prim)
	}
}

func TestRunSquareStudyAndMotorStudyUseFakeSolver(t *testing.T) {
	h := squareHost()
	eng := NewEngine(h)
	eng.solver = newFakeSolver(0, 0.021) // |B| = 2.1 T saturated regime

	if _, err := eng.RunSquareStudy(4.0, 1.5); err != nil {
		t.Fatalf("RunSquareStudy: %v", err)
	}
	descPath := filepath.Join(t.TempDir(), "motor.json")
	raw, _ := json.Marshal(twoPoleMotor())
	if err := os.WriteFile(descPath, raw, 0o600); err != nil {
		t.Fatalf("write descriptor: %v", err)
	}
	if _, err := eng.RunMotorStudy(descPath); err != nil {
		t.Fatalf("RunMotorStudy: %v", err)
	}
	if len(h.legends) != 2 {
		t.Fatalf("legends count = %d, want 2", len(h.legends))
	}
}

func TestRunStudyDrivesFullPipelineWhenVendoredSolverPresent(t *testing.T) {
	requireSolver(t)
	h := squareHost()
	res, err := NewEngine(h).RunStudy(0)
	if err != nil {
		t.Fatalf("RunStudy: %v", err)
	}
	if fi, err := os.Stat(res.AnsPath); err != nil || fi.Size() == 0 {
		t.Errorf("expected non-empty .ans at %s (err=%v)", res.AnsPath, err)
	}
}

func TestRunStudyPropagatesSectionError(t *testing.T) {
	h := squareHost()
	h.failOn = wire.MethodBodyCalculateStrokes
	if _, err := NewEngine(h).RunStudy(0); err == nil {
		t.Fatal("RunStudy should fail when the host section call fails")
	}
}

func TestMain(m *testing.M) {
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	if base == "triangle" {
		os.Exit(0)
	}
	if base == "fkern" && len(os.Args) >= 2 {
		_ = os.WriteFile(os.Args[1]+".ans", []byte(syntheticAns(0, 0.015)), 0o600)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func copyTestExe(t *testing.T, dst string) {
	t.Helper()
	exePath, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test executable: %v", err)
	}
	raw, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatalf("read test executable: %v", err)
	}
	if err := os.WriteFile(dst, raw, 0o755); err != nil {
		t.Fatalf("write fake binary %s: %v", dst, err)
	}
}

func TestExecProblemSolverRunsSubprocessToolchain(t *testing.T) {
	binDir := t.TempDir()
	ext := exeSuffix()
	copyTestExe(t, filepath.Join(binDir, "triangle"+ext))
	copyTestExe(t, filepath.Join(binDir, "fkern"+ext))
	t.Setenv("OBK_FEMM_BIN", binDir)

	h := squareHost()
	res, err := NewEngine(h).RunSquareStudy(2.0, 1.0)
	if err != nil {
		t.Fatalf("RunSquareStudy via execProblemSolver: %v", err)
	}
	if res.FieldVertices != 4 {
		t.Errorf("FieldVertices = %d, want 4", res.FieldVertices)
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
