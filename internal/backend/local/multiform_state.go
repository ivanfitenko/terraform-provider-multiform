// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package local

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/hashicorp/hcl/v2/hcldec"
	"github.com/zclconf/go-cty/cty"

	"github.com/hashicorp/terraform/internal/backend"
	"github.com/hashicorp/terraform/internal/backend/backendrun"
	"github.com/hashicorp/terraform/internal/configs"
	"github.com/hashicorp/terraform/internal/states"
	"github.com/hashicorp/terraform/internal/states/statemgr"
	"github.com/hashicorp/terraform/internal/terraform"
	"github.com/hashicorp/terraform/internal/tfdiags"
)

// globalStateFileEnvVar, when set, names a plain local file that stands in
// for the primary ("global") role's state manager instead of the backend
// the root configuration declares. It is internal plumbing for
// terraform-provider-multiform, which keeps the global role's bytes inside
// its own resource state and hands them to its inner multiform process via
// a temporary file; it is not meant to be set by hand.
const globalStateFileEnvVar = "MULTIFORM_GLOBAL_STATE_FILE"

// primaryStateMgr returns the state manager for the primary role: normally
// b.StateMgr, or the file named by globalStateFileEnvVar.
//
// This is deliberately not folded into StateMgr itself: that method is
// shared with the *Local instances instantiateKnownBackend builds for
// folded-in directories that declare a "local" backend, which would all be
// hijacked onto the one override file.
func (b *Local) primaryStateMgr(workspace string) (statemgr.Full, tfdiags.Diagnostics) {
	if path := os.Getenv(globalStateFileEnvVar); path != "" {
		return statemgr.NewFilesystem(path), nil
	}
	return b.StateMgr(workspace)
}

// instantiateKnownBackend builds and configures a backend for one of a
// module's KnownBackends entries (a backend block of a folded-in directory),
// so that its state can be read or written independently of the primary
// backend.
//
// resolver maps a backend type name to its constructor. It is threaded in
// through backendrun.Operation.BackendResolver because the registry that
// provides it imports this package.
func instantiateKnownBackend(knownBackend *configs.Backend, resolver func(name string) backend.InitFn) (backend.Backend, tfdiags.Diagnostics) {
	var diags tfdiags.Diagnostics

	if resolver == nil {
		return nil, diags.Append(fmt.Errorf(
			"cannot instantiate the backend declared at %s for multiform local state handling: no backend resolver is available",
			knownBackend.DeclRange,
		))
	}

	f := resolver(knownBackend.Type)
	if f == nil {
		return nil, diags.Append(fmt.Errorf("unsupported backend type %q for the backend declared at %s", knownBackend.Type, knownBackend.DeclRange))
	}
	b := f()

	schema := b.ConfigSchema()
	configVal, hclDiags := hcldec.Decode(knownBackend.Config, schema.NoneRequired().DecoderSpec(), nil)
	diags = diags.Append(hclDiags)
	if hclDiags.HasErrors() {
		return nil, diags
	}

	if !configVal.IsWhollyKnown() {
		return nil, diags.Append(tfdiags.Sourceless(
			tfdiags.Error,
			"Unknown values within backend definition",
			fmt.Sprintf("The backend configuration declared at %s should contain only concrete and static values.", knownBackend.DeclRange),
		))
	}

	if knownBackend.Type == "local" {
		// A "local" backend's path is written relative to its declaring
		// directory, not to wherever this process happens to run.
		configVal = resolveLocalBackendPath(configVal, filepath.Dir(knownBackend.DeclRange.Filename))
	}

	newVal, validateDiags := b.PrepareConfig(configVal)
	diags = diags.Append(validateDiags.InConfigBody(knownBackend.Config, ""))
	if validateDiags.HasErrors() {
		return nil, diags
	}

	configureDiags := b.Configure(newVal)
	diags = diags.Append(configureDiags.InConfigBody(knownBackend.Config, ""))
	if configureDiags.HasErrors() {
		return nil, diags
	}

	return b, diags
}

// resolveLocalBackendPath returns configVal with a relative "path" attribute
// resolved against baseDir. Any other shape of value is returned unchanged.
func resolveLocalBackendPath(configVal cty.Value, baseDir string) cty.Value {
	if configVal.IsNull() || !configVal.Type().IsObjectType() || !configVal.Type().HasAttribute("path") {
		return configVal
	}

	pathVal := configVal.GetAttr("path")
	if pathVal.IsNull() || pathVal.Type() != cty.String {
		return configVal
	}

	path := pathVal.AsString()
	if path == "" || filepath.IsAbs(path) {
		return configVal
	}

	attrs := configVal.AsValueMap()
	attrs["path"] = cty.StringVal(filepath.Join(baseDir, path))
	return cty.ObjectVal(attrs)
}

// sortedKnownBackends returns mod's folded-in backends ordered by the path of
// the directory that declares them, so that every run visits the directories
// (and reports any errors) in the same order.
func sortedKnownBackends(mod *configs.Module) []*configs.Backend {
	backends := make([]*configs.Backend, 0, len(mod.KnownBackends))
	for _, b := range mod.KnownBackends {
		backends = append(backends, b)
	}
	sort.Slice(backends, func(i, j int) bool {
		return backends[i].DeclRange.Filename < backends[j].DeclRange.Filename
	})
	return backends
}

// mergeKnownBackendStates reads the current state of each of mod's
// KnownBackends through its own backend and unions the whole of it, child
// modules included, into one state. This is the planning baseline when
// PreferredState is "local".
//
// Folded-in directories share one flat root module, so each directory's root
// module content can be inserted as it is. Address collisions between
// directories cannot occur: they would already have been rejected as
// duplicate declarations when the configurations were merged.
//
// The reads are not locked, unlike the primary backend, which the operation's
// StateLocker holds for the duration.
func mergeKnownBackendStates(op *backendrun.Operation, mod *configs.Module) (*states.State, tfdiags.Diagnostics) {
	var diags tfdiags.Diagnostics
	merged := states.NewState()

	for _, knownBackend := range sortedKnownBackends(mod) {
		dirBackend, kbDiags := instantiateKnownBackend(knownBackend, op.BackendResolver)
		diags = diags.Append(kbDiags)
		if kbDiags.HasErrors() {
			continue
		}

		dirStateMgr, smDiags := dirBackend.StateMgr(op.Workspace)
		if smDiags.HasErrors() {
			diags = diags.Append(fmt.Errorf("error loading state for the backend declared at %s: %w", knownBackend.DeclRange, smDiags.Err()))
			continue
		}

		dirState, err := statemgr.RefreshAndRead(dirStateMgr)
		if err != nil {
			diags = diags.Append(fmt.Errorf("error reading state for the backend declared at %s: %w", knownBackend.DeclRange, err))
			continue
		}
		if dirState == nil {
			continue
		}

		for _, dirModule := range dirState.Modules {
			mergedModule := merged.EnsureModule(dirModule.Addr)
			for key, resource := range dirModule.Resources {
				mergedModule.Resources[key] = resource
			}
		}
		for name, output := range dirState.RootOutputValues {
			merged.RootOutputValues[name] = output
		}
	}

	return merged, diags
}

// writeKnownBackendStates splits applyState by the folded-in directory each
// resource and output value was declared in, and writes every directory's
// share to that directory's own backend.
//
// Root-module objects are attributed through their configuration's
// DeclRange. Objects inside a module call are attributed as a whole, however
// deeply nested, by the first step of their module address, which names a
// module call declared directly in the flattened root module.
//
// Objects belonging to the root directory itself, or to a directory with no
// known backend, are left out of every per-directory write.
//
// A failed write for one directory is reported but does not stop the others.
// Unlike the primary backend there is no backup-file fallback, so a
// directory whose write failed may be out of sync until the next apply.
func writeKnownBackendStates(op *backendrun.Operation, mod *configs.Module, applyState *states.State, schemas *terraform.Schemas) tfdiags.Diagnostics {
	var diags tfdiags.Diagnostics
	if len(mod.KnownBackends) == 0 {
		return diags
	}

	backendsByDir := make(map[string]*configs.Backend, len(mod.KnownBackends))
	var dirOrder []string
	for _, knownBackend := range sortedKnownBackends(mod) {
		dir := filepath.Dir(knownBackend.DeclRange.Filename)
		if _, seen := backendsByDir[dir]; !seen {
			dirOrder = append(dirOrder, dir)
		}
		backendsByDir[dir] = knownBackend
	}

	dirStates := make(map[string]*states.State, len(backendsByDir))
	for dir := range backendsByDir {
		dirStates[dir] = states.NewState()
	}

	for _, module := range applyState.Modules {
		if module.Addr.IsRoot() {
			for key, resource := range module.Resources {
				configResource := mod.ResourceByAddr(resource.Addr.Resource)
				if configResource == nil {
					continue
				}
				if dirState, ok := dirStates[filepath.Dir(configResource.DeclRange.Filename)]; ok {
					dirState.RootModule().Resources[key] = resource
				}
			}
			continue
		}

		moduleCall, ok := mod.ModuleCalls[module.Addr[0].Name]
		if !ok {
			continue
		}
		dirState, ok := dirStates[filepath.Dir(moduleCall.DeclRange.Filename)]
		if !ok {
			continue
		}
		dirModule := dirState.EnsureModule(module.Addr)
		for key, resource := range module.Resources {
			dirModule.Resources[key] = resource
		}
	}

	for name, output := range applyState.RootOutputValues {
		configOutput, ok := mod.Outputs[name]
		if !ok {
			continue
		}
		if dirState, ok := dirStates[filepath.Dir(configOutput.DeclRange.Filename)]; ok {
			dirState.RootOutputValues[name] = output
		}
	}

	for _, dir := range dirOrder {
		knownBackend := backendsByDir[dir]
		dirBackend, kbDiags := instantiateKnownBackend(knownBackend, op.BackendResolver)
		diags = diags.Append(kbDiags)
		if kbDiags.HasErrors() {
			continue
		}

		dirStateMgr, smDiags := dirBackend.StateMgr(op.Workspace)
		if smDiags.HasErrors() {
			diags = diags.Append(fmt.Errorf("error loading state for the backend declared at %s: %w", knownBackend.DeclRange, smDiags.Err()))
			continue
		}

		if err := statemgr.WriteAndPersist(dirStateMgr, dirStates[dir], schemas); err != nil {
			diags = diags.Append(fmt.Errorf(
				"error writing local state for directory %q (backend declared at %s): %w; this directory's own state may now be out of sync and should be re-applied",
				dir, knownBackend.DeclRange, err,
			))
		}
	}

	return diags
}
