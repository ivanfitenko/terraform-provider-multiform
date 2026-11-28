// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package configs

import (
	"path/filepath"
	"slices"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// This file lets appendFile (module.go) tell whether two declarations of the
// same name - a `provider` block, an `output`, or a `data` resource - one
// already merged in, one just encountered, from two different directories
// of a folded module, declare exactly the same thing. A coincidental
// duplicate across two directories that are each also usable standalone is
// then silently deduplicated instead of rejected, while a duplicate within
// one directory remains the error it always was. As with required_providers,
// an exact match is fine and any discrepancy is a hard error: silently
// picking one declaration over the other could make the merged configuration
// behave differently than either directory would standalone.
//
// `resource` and `module` blocks are deliberately never deduplicated: they
// have an identity (state, lifecycle) that makes "treat two as one" a far
// riskier question than it is for a provider, data or output declaration.
// `variable` blocks need no deduplication since every folded-in directory's
// variables are namespaced to that directory (see variable_namespacing.go).
//
// Comparison has a third, "pending" outcome next to equal and not equal.
// Two expressions are compared by value, so that a literal "us-east-1" and a
// `var.region` that happens to be set to "us-east-1" are recognized as the
// same, but appendFile runs before any variable value exists: they come from
// the CLI, tfvars files and the environment, which only the backend sees.
// Guessing in either direction would be wrong (silently merging things that
// differ, or rejecting things that don't). So a comparison that can't be
// settled statically is recorded in Module.PendingCrossDirEqualities, the
// second declaration is dropped, and whoever has the variable values
// evaluates the pairs and reports a conflict if they turn out to differ -
// see internal/backend/local/multiform_dedup.go.

// ExprPair is one expression of an already-registered declaration paired
// with the corresponding expression of a candidate declaration that was
// dropped as a presumed duplicate.
type ExprPair struct {
	Existing, Candidate hcl.Expression
}

// PendingCrossDirEquality is a cross-directory deduplication comparison that
// could not be decided without evaluating expressions. The candidate
// declaration was dropped from the module on the assumption that every
// pair evaluates to the same value.
type PendingCrossDirEquality struct {
	// Pairs are the expressions that need evaluating to settle the
	// comparison.
	Pairs []ExprPair

	// Conflict builds the diagnostic to report if any pair evaluates to two
	// different values (or can't be shown to be equal).
	Conflict func() *hcl.Diagnostic
}

// isCrossDir reports whether two declarations were made in different
// directories of a folded module, as opposed to being a genuine duplicate
// within one directory.
func (m *Module) isCrossDir(a, b hcl.Range) bool {
	return m.SourceDir != "" && filepath.Dir(a.Filename) != filepath.Dir(b.Filename)
}

// dedupCrossDir acts on the result of comparing a declaration that
// collides with an existing one from another directory. The candidate is
// always dropped by the caller; this returns the diagnostic to report for
// it right away, if any, and records a pending comparison if the result
// is undecided.
func (m *Module) dedupCrossDir(r eqResult, conflict func() *hcl.Diagnostic) *hcl.Diagnostic {
	switch {
	case r.decided() && r.equal:
		return nil
	case r.decided():
		return conflict()
	default:
		m.PendingCrossDirEqualities = append(m.PendingCrossDirEqualities, &PendingCrossDirEquality{
			Pairs:    r.pending,
			Conflict: conflict,
		})
		return nil
	}
}

func conflictDiag(summary, detail string, subject hcl.Range) func() *hcl.Diagnostic {
	return func() *hcl.Diagnostic {
		return &hcl.Diagnostic{
			Severity: hcl.DiagError,
			Summary:  summary,
			Detail:   detail,
			Subject:  &subject,
		}
	}
}

const crossDirConflictAdvice = "Unlike when using explicit modules, directories folded together must declare exactly matching %s, so that the merged configuration cannot drift from what each directory would use when run standalone."

// eqResult is the three-way outcome of comparing two expressions or
// bodies for cross-directory deduplication purposes.
type eqResult struct {
	equal   bool
	pending []ExprPair // non-empty only when equal is false but not yet decided - see the comment at the top of this file
}

func eqEqual() eqResult    { return eqResult{equal: true} }
func eqNotEqual() eqResult { return eqResult{equal: false} }
func eqPending(pairs ...ExprPair) eqResult {
	return eqResult{equal: false, pending: pairs}
}

// decided reports whether this result is final (either equal or
// definitely not equal), as opposed to pending on real evaluation.
func (r eqResult) decided() bool { return r.equal || len(r.pending) == 0 }

// providerConfigsEqual compares a and b for cross-directory deduplication
// purposes: the same attributes (by name, each comparable per
// hclExprEqual) and the same nested blocks (by position, type, labels,
// and recursively-equal body). Bodies that aren't backed by native HCL
// syntax are treated as definitely unequal - not provably identical, so
// they must not be silently merged. Used for both `provider` blocks and
// `data` resources' own Config body.
func providerConfigsEqual(a, b hcl.Body) eqResult {
	sa, ok := a.(*hclsyntax.Body)
	if !ok {
		return eqNotEqual()
	}
	sb, ok := b.(*hclsyntax.Body)
	if !ok {
		return eqNotEqual()
	}
	return hclsyntaxBodiesEqual(sa, sb)
}

func hclsyntaxBodiesEqual(a, b *hclsyntax.Body) eqResult {
	if len(a.Attributes) != len(b.Attributes) || len(a.Blocks) != len(b.Blocks) {
		return eqNotEqual()
	}

	var pending []ExprPair
	for name, attrA := range a.Attributes {
		attrB, ok := b.Attributes[name]
		if !ok {
			return eqNotEqual()
		}
		r := hclExprEqual(attrA.Expr, attrB.Expr)
		if !r.equal {
			if r.decided() {
				return eqNotEqual()
			}
			pending = append(pending, r.pending...)
		}
	}

	// Blocks are compared positionally (order-sensitive) rather than by
	// some order-independent matching - good enough for the common case
	// this exists for (a block copy-pasted as-is across directories),
	// without the complexity of pairing up blocks that happen to repeat.
	for i, blockA := range a.Blocks {
		blockB := b.Blocks[i]
		if blockA.Type != blockB.Type || !slices.Equal(blockA.Labels, blockB.Labels) {
			return eqNotEqual()
		}
		r := hclsyntaxBodiesEqual(blockA.Body, blockB.Body)
		if !r.equal {
			if r.decided() {
				return eqNotEqual()
			}
			pending = append(pending, r.pending...)
		}
	}

	if len(pending) > 0 {
		return eqPending(pending...)
	}
	return eqEqual()
}

// hclExprEqual compares a and b for cross-directory deduplication
// purposes: both nil; both statically evaluate (with no variables/
// functions in scope) to the same cty value; or - if either side fails to
// evaluate that way, e.g. because it references a variable - deferred for
// real evaluation (see eqPending and
// Module.resolvePendingCrossDirEqualities). Deferring rather than
// guessing means a literal value and a variable reference that happens to
// resolve to that same value ARE eventually recognized as equal (true
// cross-directory deduplication "by value", not just by text), while an
// undeclared or genuinely different variable is still caught - just via
// the real evaluator's own diagnostics/comparison, once available,
// instead of a guess made here.
func hclExprEqual(a, b hcl.Expression) eqResult {
	if a == nil || b == nil {
		if a == nil && b == nil {
			return eqEqual()
		}
		return eqNotEqual()
	}
	valA, diagsA := a.Value(nil)
	valB, diagsB := b.Value(nil)
	if diagsA.HasErrors() || diagsB.HasErrors() {
		return eqPending(ExprPair{Existing: a, Candidate: b})
	}
	if valA.RawEquals(valB) {
		return eqEqual()
	}
	return eqNotEqual()
}

// outputsEqual reports whether a and b are equivalent `output`
// declarations for cross-directory deduplication purposes. An output
// with any depends_on or precondition is conservatively treated as
// unequal to anything (not worth the complexity of comparing check
// blocks/traversals here), and the value expression itself is compared
// per hclExprEqual - including its deferred-real-evaluation rule.
func outputsEqual(a, b *Output) eqResult {
	if a.Description != b.Description || a.DescriptionSet != b.DescriptionSet {
		return eqNotEqual()
	}
	if a.Sensitive != b.Sensitive || a.SensitiveSet != b.SensitiveSet {
		return eqNotEqual()
	}
	if a.Ephemeral != b.Ephemeral || a.EphemeralSet != b.EphemeralSet {
		return eqNotEqual()
	}
	if len(a.Preconditions) != 0 || len(b.Preconditions) != 0 {
		return eqNotEqual()
	}
	if len(a.DependsOn) != 0 || len(b.DependsOn) != 0 {
		return eqNotEqual()
	}
	return hclExprEqual(a.Expr, b.Expr)
}

// dataResourcesEqual reports whether a and b are equivalent `data`
// resource declarations for cross-directory deduplication purposes. Only
// the Config body and the count/for_each meta-arguments are
// compared (each via hclExprEqual/providerConfigsEqual, including their
// deferred-real-evaluation rule); a data resource with any depends_on or
// precondition/postcondition, on either side, is conservatively treated
// as unequal (same rationale as outputsEqual: not worth comparing check
// blocks/traversals here).
func dataResourcesEqual(a, b *Resource) eqResult {
	if len(a.Preconditions) != 0 || len(b.Preconditions) != 0 {
		return eqNotEqual()
	}
	if len(a.Postconditions) != 0 || len(b.Postconditions) != 0 {
		return eqNotEqual()
	}
	if len(a.DependsOn) != 0 || len(b.DependsOn) != 0 {
		return eqNotEqual()
	}
	if (a.ProviderConfigRef == nil) != (b.ProviderConfigRef == nil) {
		return eqNotEqual()
	}
	if a.ProviderConfigRef != nil && (a.ProviderConfigRef.Name != b.ProviderConfigRef.Name || a.ProviderConfigRef.Alias != b.ProviderConfigRef.Alias) {
		return eqNotEqual()
	}

	var pending []ExprPair
	for _, r := range []eqResult{
		providerConfigsEqual(a.Config, b.Config),
		hclExprEqual(a.Count, b.Count),
		hclExprEqual(a.ForEach, b.ForEach),
	} {
		if !r.equal {
			if r.decided() {
				return eqNotEqual()
			}
			pending = append(pending, r.pending...)
		}
	}
	if len(pending) > 0 {
		return eqPending(pending...)
	}
	return eqEqual()
}
