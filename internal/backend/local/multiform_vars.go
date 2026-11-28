// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package local

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	hcljson "github.com/hashicorp/hcl/v2/json"

	"github.com/hashicorp/terraform/internal/backend/backendrun"
	"github.com/hashicorp/terraform/internal/configs"
	"github.com/hashicorp/terraform/internal/terraform"
	"github.com/hashicorp/terraform/internal/tfdiags"
)

// Terraform's own tfvars auto-loading only ever scans the directory the CLI
// was invoked from, so a value set only in a folded-in directory's own
// terraform.tfvars would be ignored even though that directory's variable
// declarations are folded in. This file reads those files.
//
// Every variable of a folded-in directory is namespaced to that directory
// (see configs.FoldedDirNamespace), while the directory's tfvars use the
// plain names. Values read here are therefore re-keyed to the namespaced
// name, which is what keeps two directories' same-named variables apart.
//
// These values have the lowest precedence of any real source: TF_VAR_*,
// the root's tfvars files and -var/-var-file all win, and only a variable's
// declared default ranks below. To override one folded-in directory's
// variable from the root, use its namespaced name.

func isFoldedAutoVarFile(name string) bool {
	return strings.HasSuffix(name, ".auto.tfvars") || strings.HasSuffix(name, ".auto.tfvars.json")
}

// foldedDirTfvars reads the tfvars files of every folded-in directory that
// declares at least one variable (see configs.Module.KnownVariableDirs) and
// returns their values keyed by namespaced variable name.
func foldedDirTfvars(mod *configs.Module) (map[string]backendrun.UnparsedVariableValue, tfdiags.Diagnostics) {
	var diags tfdiags.Diagnostics
	ret := map[string]backendrun.UnparsedVariableValue{}

	dirs := make([]string, 0, len(mod.KnownVariableDirs))
	for dir := range mod.KnownVariableDirs {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)

	for _, dir := range dirs {
		namespace := mod.KnownVariableDirs[dir]

		var files []string
		for _, name := range []string{"terraform.tfvars", "terraform.tfvars.json"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				files = append(files, filepath.Join(dir, name))
			}
		}
		if infos, err := os.ReadDir(dir); err == nil {
			for _, info := range infos {
				if isFoldedAutoVarFile(info.Name()) {
					files = append(files, filepath.Join(dir, info.Name()))
				}
			}
		}

		for _, file := range files {
			diags = diags.Append(addFoldedTfvarsFromFile(file, namespace, ret))
		}
	}

	return ret, diags
}

func addFoldedTfvarsFromFile(filename string, namespace string, to map[string]backendrun.UnparsedVariableValue) tfdiags.Diagnostics {
	var diags tfdiags.Diagnostics

	src, err := os.ReadFile(filename)
	if err != nil {
		return diags.Append(tfdiags.Sourceless(
			tfdiags.Error,
			"Failed to read variables file",
			fmt.Sprintf("Error while reading %s: %s.", filename, err),
		))
	}

	var f *hcl.File
	var hclDiags hcl.Diagnostics
	if strings.HasSuffix(filename, ".json") {
		f, hclDiags = hcljson.Parse(src, filename)
	} else {
		f, hclDiags = hclsyntax.ParseConfig(src, filename, hcl.Pos{Line: 1, Column: 1})
	}
	diags = diags.Append(hclDiags)
	if f == nil || f.Body == nil {
		return diags
	}

	attrs, hclDiags := f.Body.JustAttributes()
	diags = diags.Append(hclDiags)

	for name, attr := range attrs {
		to[namespace+"_"+name] = unparsedFoldedVariableValue{expr: attr.Expr}
	}

	return diags
}

// unparsedFoldedVariableValue mirrors the command package's unexported
// unparsedVariableValueExpression, which can't be imported from here.
type unparsedFoldedVariableValue struct {
	expr hcl.Expression
}

func (v unparsedFoldedVariableValue) ParseVariableValue(mode configs.VariableParsingMode) (*terraform.InputValue, tfdiags.Diagnostics) {
	var diags tfdiags.Diagnostics
	val, hclDiags := v.expr.Value(nil)
	diags = diags.Append(hclDiags)

	return &terraform.InputValue{
		Value:       val,
		SourceType:  terraform.ValueFromAutoFile,
		SourceRange: tfdiags.SourceRangeFromHCL(v.expr.Range()),
	}, diags
}
