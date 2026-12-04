//go:build js && wasm

// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"sync"

	"oblikovati.org/api/client"
	"oblikovati.org/api/wasmaddin"
	"oblikovati.org/femm-bridge/bridge"
)

const addInID = "com.oblikovati.femm-bridge"

// wasmFEMMAddIn adapts the FEMM magnetics engine to the browser WebAssembly worker bridge.
type wasmFEMMAddIn struct {
	mu     sync.Mutex
	engine *bridge.Engine
}

func (a *wasmFEMMAddIn) ID() string       { return addInID }
func (a *wasmFEMMAddIn) Manifest() string { return manifestJSON }

func (a *wasmFEMMAddIn) Activate(caller client.Caller) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	eng := bridge.NewEngine(caller)
	a.engine = eng
	go func() { _ = eng.Setup() }()
	return nil
}

func (a *wasmFEMMAddIn) Deactivate() error {
	a.mu.Lock()
	a.engine = nil
	a.mu.Unlock()
	return nil
}

func (a *wasmFEMMAddIn) Notify(event []byte) {
	a.mu.Lock()
	eng := a.engine
	a.mu.Unlock()
	if eng != nil {
		eng.Notify(event)
	}
}

func main() {
	wasmaddin.Serve(&wasmFEMMAddIn{})
}
