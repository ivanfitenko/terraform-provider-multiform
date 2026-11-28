// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package arguments

import (
	"flag"
	"os"
	"strings"

	"github.com/hashicorp/terraform/internal/configs"
)

// addMultiformFlags registers multiform's own flags on f: -includes (which
// directories to fold into the configuration), and -use-states and
// -preferred-state (which backend(s) state is written to and read from).
//
// These directives are ultimately read from environment variables by the
// configs package, rather than threaded through the call chain as parsed
// struct fields. The flags are therefore flag.Values whose Set method
// exports the value to the process environment as soon as the flag is
// parsed, so configs sees a flag and a real environment variable
// uniformly. A flag that is not given leaves any pre-existing environment
// variable untouched.
func addMultiformFlags(f *flag.FlagSet) {
	f.Var(&envFlag{name: configs.UseStatesEnvVar}, "use-states", "use-states")
	f.Var(&envFlag{name: configs.PreferredStateEnvVar}, "preferred-state", "preferred-state")
	f.Var(&envFlag{name: configs.IncludesEnvVar, multi: true}, "includes", "includes")
}

// envFlag is a flag.Value that stores its value in an environment variable.
// If multi is set the flag may be repeated, and the values are joined with
// newlines: the first occurrence replaces any value inherited from the
// environment, later ones append to it.
type envFlag struct {
	name  string
	multi bool
	seen  bool
}

func (e *envFlag) String() string {
	if e == nil {
		return ""
	}
	return os.Getenv(e.name)
}

func (e *envFlag) Set(v string) error {
	if e.multi && e.seen {
		v = os.Getenv(e.name) + "\n" + v
	}
	e.seen = true
	return os.Setenv(e.name, strings.TrimSpace(v))
}
