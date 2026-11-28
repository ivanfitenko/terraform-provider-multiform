// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package local

import (
	"fmt"

	"github.com/hashicorp/hcl/v2"
	"github.com/zclconf/go-cty/cty"

	"github.com/hashicorp/terraform/internal/addrs"
	"github.com/hashicorp/terraform/internal/configs"
	"github.com/hashicorp/terraform/internal/lang"
	"github.com/hashicorp/terraform/internal/terraform"
	"github.com/hashicorp/terraform/internal/tfdiags"
)

// resolveCrossDirDedup settles the cross-directory deduplication comparisons
// that configs could not decide while loading (see
// configs.Module.PendingCrossDirEqualities): the second of two same-named
// provider, data or output declarations from folded-in directories was
// dropped on the assumption that both mean the same thing, and here, where
// the root module's variable values are known, each such pair of expressions
// is evaluated and compared by value.
//
// The evaluation context offers input variables (by their resolved values),
// local values, path.* and Terraform's built-in functions. A pair that
// can't be evaluated in that context, because it refers to a resource or
// module output for instance, can't be shown to be equal, and is therefore
// reported as a conflict. A pair that evaluates to unknown values is left
// alone, as there is nothing to compare yet.
func resolveCrossDirDedup(config *configs.Config, vars terraform.InputValues) tfdiags.Diagnostics {
	var diags tfdiags.Diagnostics
	mod := config.Module

	if len(mod.PendingCrossDirEqualities) == 0 {
		return diags
	}

	data := &dedupData{module: mod, vars: vars, evaluating: map[string]bool{}}
	data.scope = &lang.Scope{
		Data:     data,
		ParseRef: addrs.ParseRef,
		BaseDir:  mod.SourceDir,
		PureOnly: true,
	}

	for _, pending := range mod.PendingCrossDirEqualities {
		conflicted := false
		for _, pair := range pending.Pairs {
			existing, existingDiags := data.scope.EvalExpr(pair.Existing, cty.DynamicPseudoType)
			candidate, candidateDiags := data.scope.EvalExpr(pair.Candidate, cty.DynamicPseudoType)
			if existingDiags.HasErrors() || candidateDiags.HasErrors() {
				conflicted = true
				continue
			}

			existing, _ = existing.UnmarkDeep()
			candidate, _ = candidate.UnmarkDeep()
			if !existing.IsWhollyKnown() || !candidate.IsWhollyKnown() {
				continue
			}
			if !existing.RawEquals(candidate) {
				conflicted = true
			}
		}
		if conflicted {
			diags = diags.Append(pending.Conflict())
		}
	}

	return diags
}

// dedupData is the lang.Data behind resolveCrossDirDedup's evaluation
// context. It resolves input variables and local values of the root module
// and fails everything else.
type dedupData struct {
	module     *configs.Module
	vars       terraform.InputValues
	scope      *lang.Scope
	evaluating map[string]bool
}

var _ lang.Data = (*dedupData)(nil)

func (d *dedupData) unavailable(what string, rng tfdiags.SourceRange) (cty.Value, tfdiags.Diagnostics) {
	return cty.DynamicVal, tfdiags.Diagnostics{}.Append(&hcl.Diagnostic{
		Severity: hcl.DiagError,
		Summary:  "Unsupported reference",
		Detail:   fmt.Sprintf("%s cannot be used to decide whether declarations of folded directories are identical.", what),
		Subject:  rng.ToHCL().Ptr(),
	})
}

func (d *dedupData) StaticValidateReferences(refs []*addrs.Reference, self addrs.Referenceable, source addrs.Referenceable) tfdiags.Diagnostics {
	return nil
}

func (d *dedupData) GetInputVariable(addr addrs.InputVariable, rng tfdiags.SourceRange) (cty.Value, tfdiags.Diagnostics) {
	v, ok := d.vars[addr.Name]
	if !ok || v == nil {
		return d.unavailable(fmt.Sprintf("An undeclared %s", addr), rng)
	}
	return v.Value, nil
}

func (d *dedupData) GetLocalValue(addr addrs.LocalValue, rng tfdiags.SourceRange) (cty.Value, tfdiags.Diagnostics) {
	local, ok := d.module.Locals[addr.Name]
	if !ok {
		return d.unavailable(fmt.Sprintf("An undeclared %s", addr), rng)
	}
	if d.evaluating[addr.Name] {
		return d.unavailable(fmt.Sprintf("A circular %s", addr), rng)
	}
	d.evaluating[addr.Name] = true
	defer delete(d.evaluating, addr.Name)
	return d.scope.EvalExpr(local.Expr, cty.DynamicPseudoType)
}

func (d *dedupData) GetPathAttr(addr addrs.PathAttr, rng tfdiags.SourceRange) (cty.Value, tfdiags.Diagnostics) {
	switch addr.Name {
	case "module", "root", "cwd":
		return cty.StringVal(d.module.SourceDir), nil
	}
	return d.unavailable(addr.String(), rng)
}

func (d *dedupData) GetCountAttr(addr addrs.CountAttr, rng tfdiags.SourceRange) (cty.Value, tfdiags.Diagnostics) {
	return d.unavailable(addr.String(), rng)
}

func (d *dedupData) GetForEachAttr(addr addrs.ForEachAttr, rng tfdiags.SourceRange) (cty.Value, tfdiags.Diagnostics) {
	return d.unavailable(addr.String(), rng)
}

func (d *dedupData) GetResource(addr addrs.Resource, rng tfdiags.SourceRange) (cty.Value, tfdiags.Diagnostics) {
	return d.unavailable(addr.String(), rng)
}

func (d *dedupData) GetModule(addr addrs.ModuleCall, rng tfdiags.SourceRange) (cty.Value, tfdiags.Diagnostics) {
	return d.unavailable(addr.String(), rng)
}

func (d *dedupData) GetTerraformAttr(addr addrs.TerraformAttr, rng tfdiags.SourceRange) (cty.Value, tfdiags.Diagnostics) {
	return d.unavailable(addr.String(), rng)
}

func (d *dedupData) GetOutput(addr addrs.OutputValue, rng tfdiags.SourceRange) (cty.Value, tfdiags.Diagnostics) {
	return d.unavailable(addr.String(), rng)
}

func (d *dedupData) GetCheckBlock(addr addrs.Check, rng tfdiags.SourceRange) (cty.Value, tfdiags.Diagnostics) {
	return d.unavailable(addr.String(), rng)
}

func (d *dedupData) GetRunBlock(addr addrs.Run, rng tfdiags.SourceRange) (cty.Value, tfdiags.Diagnostics) {
	return d.unavailable(addr.String(), rng)
}
