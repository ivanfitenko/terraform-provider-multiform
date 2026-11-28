// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package configs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/hcl/v2"
)

// IncludesEnvVar is the environment variable that lists additional
// directories (one per line, relative to the root configuration directory)
// whose configuration files are implicitly folded into the root module, as
// if they were colocated with it.
//
// It is an unconditional, live-read override: it is read fresh on every
// load, never snapshotted into a saved plan. The -includes flag of the
// commands that load configuration (see internal/command/arguments) sets
// this same variable for the remainder of the process, and
// terraform-provider-multiform sets it directly for its inner binary.
const IncludesEnvVar = "MULTIFORM_INCLUDES"

// UseStatesEnvVar and PreferredStateEnvVar select which backend(s) state is
// written to and read from; they are handled the same way as IncludesEnvVar.
const (
	UseStatesEnvVar      = "MULTIFORM_USE_STATES"
	PreferredStateEnvVar = "MULTIFORM_PREFERRED_STATE"
)

// isInvocationRoot reports whether dir is the directory Terraform was
// started in (after any -chdir), which is the root module's directory and the
// one MULTIFORM_INCLUDES is relative to. Parser.LoadConfigDir is also used
// for every child module, and folding the includes into those as well would
// make each of them look for the included directories under its own path.
func isInvocationRoot(dir string) bool {
	here, err := os.Stat(".")
	if err != nil {
		return false
	}
	there, err := os.Stat(dir)
	if err != nil {
		return false
	}
	return os.SameFile(here, there)
}

// includedDirs reads IncludesEnvVar and returns the paths of the
// directories it lists, resolved relative to dir. Blank lines are ignored.
// It returns nil if the variable is unset or empty, or if dir is not the
// root module's directory (see isInvocationRoot).
func includedDirs(dir string) []string {
	raw := os.Getenv(IncludesEnvVar)
	if raw == "" || !isInvocationRoot(dir) {
		return nil
	}

	var dirs []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		dirs = append(dirs, filepath.Join(dir, line))
	}
	return dirs
}

// Recognized values for MULTIFORM_USE_STATES: which backend(s) get written
// on apply.
const (
	UseStatesGlobal         = "global"           // only the root's own backend
	UseStatesLocal          = "local"            // only each folded-in directory's own backend
	UseStatesGlobalAndLocal = "global_and_local" // both
)

// Recognized values for MULTIFORM_PREFERRED_STATE: which state is read as
// the planning baseline.
const (
	PreferredStateGlobal = "global" // the root's own backend's state
	PreferredStateLocal  = "local"  // the state assembled from folded-in directories' own backends
)

// multiformStateConfig returns the values of MULTIFORM_USE_STATES and
// MULTIFORM_PREFERRED_STATE, each defaulting to "global" when unset.
//
// Like the other multiform variables these are read live on every load and
// never snapshotted into a plan file; a mismatch between plan and apply is
// caught by the usual staleness checks.
func multiformStateConfig() (useStates, preferredState string, diags hcl.Diagnostics) {
	useStates = UseStatesGlobal
	preferredState = PreferredStateGlobal

	if v := os.Getenv(UseStatesEnvVar); v != "" {
		switch v {
		case UseStatesGlobal, UseStatesLocal, UseStatesGlobalAndLocal:
			useStates = v
		default:
			diags = append(diags, &hcl.Diagnostic{
				Severity: hcl.DiagError,
				Summary:  "Invalid " + UseStatesEnvVar + " value",
				Detail:   fmt.Sprintf("%s must be one of %q, %q, or %q, got %q.", UseStatesEnvVar, UseStatesGlobal, UseStatesLocal, UseStatesGlobalAndLocal, v),
			})
		}
	}

	if v := os.Getenv(PreferredStateEnvVar); v != "" {
		switch v {
		case PreferredStateGlobal, PreferredStateLocal:
			preferredState = v
		default:
			diags = append(diags, &hcl.Diagnostic{
				Severity: hcl.DiagError,
				Summary:  "Invalid " + PreferredStateEnvVar + " value",
				Detail:   fmt.Sprintf("%s must be one of %q or %q, got %q.", PreferredStateEnvVar, PreferredStateGlobal, PreferredStateLocal, v),
			})
		}
	}

	// If the state read as the planning baseline is never written by an
	// apply under this same configuration, it can only drift.
	switch {
	case preferredState == PreferredStateGlobal && useStates == UseStatesLocal:
		diags = append(diags, &hcl.Diagnostic{
			Severity: hcl.DiagError,
			Summary:  "preferred_state and use_states are inconsistent",
			Detail:   fmt.Sprintf("%s = %q reads from the root backend's own state, but %s = %q never writes to it, so it would never reflect the results of an apply made under this configuration.", PreferredStateEnvVar, PreferredStateGlobal, UseStatesEnvVar, UseStatesLocal),
		})
	case preferredState == PreferredStateLocal && useStates == UseStatesGlobal:
		diags = append(diags, &hcl.Diagnostic{
			Severity: hcl.DiagError,
			Summary:  "preferred_state and use_states are inconsistent",
			Detail:   fmt.Sprintf("%s = %q reads from each folded-in directory's own backend, but %s = %q never writes to them, so they would never reflect the results of an apply made under this configuration.", PreferredStateEnvVar, PreferredStateLocal, UseStatesEnvVar, UseStatesGlobal),
		})
	}

	return useStates, preferredState, diags
}
