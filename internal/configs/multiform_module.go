// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package configs

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/hashicorp/hcl/v2"
)

// isFolded reports whether a file with the given name was folded into the
// module from a directory other than the module's own (see IncludesEnvVar).
// A module without a SourceDir has no folded-in files.
func (m *Module) isFolded(filename string) bool {
	return m.SourceDir != "" && filepath.Dir(filename) != filepath.Clean(m.SourceDir)
}

// mergeRequiredProviders merges the required_providers block of another
// directory into m.ProviderRequirements, per provider.
//
// An exact duplicate of a provider entry is silently deduplicated; a
// discrepancy (such as a differing version constraint) is an error, since an
// implicit merge must not silently resolve to a different provider version
// than the one each directory would select when run standalone.
func (m *Module) mergeRequiredProviders(r *RequiredProviders) hcl.Diagnostics {
	var diags hcl.Diagnostics

	for name, rp := range r.RequiredProviders {
		existing, exists := m.ProviderRequirements.RequiredProviders[name]
		if !exists {
			m.ProviderRequirements.RequiredProviders[name] = rp
			continue
		}

		if existing.Type != rp.Type || existing.Requirement.Required.String() != rp.Requirement.Required.String() {
			diags = append(diags, &hcl.Diagnostic{
				Severity: hcl.DiagError,
				Summary:  "Conflicting required providers configuration",
				Detail: fmt.Sprintf(
					"Provider %q was previously required as %s %q in %s, but is now required as %s %q in %s. Unlike when using explicit modules, where Terraform would select a version satisfying every constraint, directories folded together must declare exactly matching provider requirements, so that the merged configuration cannot drift from what each directory would select when run standalone.",
					name,
					existing.Source, existing.Requirement.Required.String(), existing.DeclRange.Filename,
					rp.Source, rp.Requirement.Required.String(), rp.DeclRange.Filename,
				),
				Subject: &rp.DeclRange,
			})
			continue
		}

		// An exact duplicate. Any configuration aliases it declares still
		// have to be known to the merged entry.
		merged := *existing
		for _, alias := range rp.Aliases {
			if !slices.Contains(merged.Aliases, alias) {
				merged.Aliases = append(merged.Aliases[:len(merged.Aliases):len(merged.Aliases)], alias)
			}
		}
		m.ProviderRequirements.RequiredProviders[name] = &merged
	}

	return diags
}
