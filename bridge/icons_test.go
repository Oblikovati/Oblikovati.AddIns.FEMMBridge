// SPDX-License-Identifier: GPL-2.0-only

package bridge

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"strings"
	"testing"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

func TestManifestConformsToTier3InspectorContract(t *testing.T) {
	raw, err := os.ReadFile("../manifest.json")
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	var m wire.AddInManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal manifest.json: %v", err)
	}
	if m.ID != "com.oblikovati.femm-bridge" {
		t.Errorf("manifest ID = %q, must remain com.oblikovati.femm-bridge", m.ID)
	}
	if m.UITier != types.UITierInspector {
		t.Errorf("uiTier = %q, want %q", m.UITier, types.UITierInspector)
	}
	if m.APICompat != "0.168" {
		t.Errorf("apiCompat = %q, want 0.168", m.APICompat)
	}
	if m.IconSVG != "icon.svg" {
		t.Errorf("iconSvg = %q, want icon.svg", m.IconSVG)
	}
}

func TestAllSVGAssetsArePureSVG11DualTheme(t *testing.T) {
	rootIcon, err := os.ReadFile("../icon.svg")
	if err != nil {
		t.Fatalf("read ../icon.svg: %v", err)
	}
	cases := []struct {
		name    string
		svg     string
		viewBox string
	}{
		{"icon.svg", string(rootIcon), "0 0 64 64"},
		{"cmd-femm-panel-32.svg", cmdFEMMPanel32SVG, "0 0 32 32"},
		{"cmd-run-magnetics-32.svg", cmdRunMagnetics32SVG, "0 0 32 32"},
		{"cmd-femm-inspector-16.svg", cmdFEMMInspector16SVG, "0 0 16 16"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertPureSVG11DualTheme(t, tc.svg, tc.viewBox)
		})
	}
}

func assertPureSVG11DualTheme(t *testing.T, svgText, wantViewBox string) {
	t.Helper()
	forbidden := map[string]bool{
		"style": true, "defs": true, "linearGradient": true, "radialGradient": true,
		"filter": true, "mask": true, "clipPath": true, "script": true,
		"image": true, "foreignObject": true,
	}
	dec := xml.NewDecoder(strings.NewReader(svgText))
	sawRoot := false
	sawTokenClass := false
	sawHexFallback := false

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("invalid XML: %v", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if forbidden[se.Name.Local] {
			t.Errorf("forbidden non-Pure-SVG-1.1 element <%s>", se.Name.Local)
		}
		if !sawRoot {
			sawRoot = true
			if se.Name.Local != "svg" {
				t.Fatalf("root element = <%s>, want <svg>", se.Name.Local)
			}
			if got := attrVal(se.Attr, "viewBox"); got != wantViewBox {
				t.Errorf("viewBox = %q, want %q", got, wantViewBox)
			}
		}
		if cls := attrVal(se.Attr, "class"); strings.Contains(cls, "f-") || strings.Contains(cls, "s-") {
			sawTokenClass = true
		}
		if strings.HasPrefix(attrVal(se.Attr, "fill"), "#") || strings.HasPrefix(attrVal(se.Attr, "stroke"), "#") {
			sawHexFallback = true
		}
	}
	if !sawRoot || !sawTokenClass || !sawHexFallback {
		t.Errorf("dual-theme check failed: root=%v tokenClass=%v hexFallback=%v", sawRoot, sawTokenClass, sawHexFallback)
	}
}

func attrVal(attrs []xml.Attr, name string) string {
	for _, a := range attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
