// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunWritesClientGraphicsJSON(t *testing.T) {
	binDir := t.TempDir()
	triScript := "#!/bin/sh\nexit 0\n"
	fkernScript := "#!/bin/sh\ncat <<'EOF' > \"$1.ans\"\n[Format] = 4.0\n[Solution]\n3\n0\t0\t0\t-2\n1\t0\t0.01\t-2\n0\t1\t0.02\t-2\n1\n0\t1\t2\t0\t-2\t-2\t-2\t0\nEOF\n"
	if err := os.WriteFile(filepath.Join(binDir, "triangle"), []byte(triScript), 0o755); err != nil {
		t.Fatalf("write fake triangle: %v", err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "fkern"), []byte(fkernScript), 0o755); err != nil {
		t.Fatalf("write fake fkern: %v", err)
	}
	t.Setenv("OBK_FEMM_BIN", binDir)

	outPath := filepath.Join(t.TempDir(), "field.json")
	if err := run(outPath, 2.0, 1.5); err != nil {
		t.Fatalf("run: %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil || len(raw) == 0 {
		t.Fatalf("expected non-empty JSON output at %s, err=%v", outPath, err)
	}
}

func TestRunFailsWhenSolverMissingAndIndentJSONFallback(t *testing.T) {
	t.Setenv("OBK_FEMM_BIN", t.TempDir())
	if err := run(filepath.Join(t.TempDir(), "out.json"), 2.0, 1.0); err == nil {
		t.Fatal("expected error when solver binaries are missing")
	}
	invalid := []byte("{not-json")
	if got := indentJSON(invalid); string(got) != string(invalid) {
		t.Errorf("indentJSON(invalid) = %q, want raw fallback", got)
	}
}
