// SPDX-License-Identifier: GPL-2.0-only

package bridge

import _ "embed"

// Embedded Pure SVG 1.1 dual-theme command and inspector glyphs.
var (
	//go:embed icons/cmd-femm-panel-32.svg
	cmdFEMMPanel32SVG string

	//go:embed icons/cmd-run-magnetics-32.svg
	cmdRunMagnetics32SVG string

	//go:embed icons/cmd-femm-inspector-16.svg
	cmdFEMMInspector16SVG string
)
