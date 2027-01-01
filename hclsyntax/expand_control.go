// Copyright IBM Corp. 2014, 2026
// SPDX-License-Identifier: MPL-2.0

package hclsyntax

import (
	"fmt"

	"github.com/hashicorp/hcl/v2"
	"github.com/zclconf/go-cty/cty"
)

// ExpandOption configures [Expand].
type ExpandOption func(*expandSettings)

type expandSettings struct {
	// nestedBlocks controls whether Expand recursively expands if/for inside
	// ordinary nested blocks (resource bodies, etc.). Default true.
	nestedBlocks bool
}

// ExpandNestedBlocks controls recursive expansion into nested block bodies.
//
// Use false when expanding a module/file root at load time so that if/for
// inside resource/data/module bodies remain for later evaluation-time Expand.
// Root-level if/for (and if/for nested directly under those root control
// blocks) are still expanded.
func ExpandNestedBlocks(enabled bool) ExpandOption {
	return func(s *expandSettings) {
		s.nestedBlocks = enabled
	}
}

// Expand evaluates native if/for blocks in body and returns a new body with
// those constructs flattened into ordinary attributes and nested blocks.
//
// By default, nested block bodies are expanded recursively. Pass
// [ExpandNestedBlocks](false) to expand only this body's if/for (and control
// blocks nested under those), leaving ordinary child block bodies untouched.
//
// Non-*hclsyntax.Body values are returned unchanged.
//
// Callers that decode configuration with Content/PartialContent should Expand
// first; otherwise leftover if/for blocks are reported as errors.
func Expand(body hcl.Body, ctx *hcl.EvalContext, opts ...ExpandOption) (hcl.Body, hcl.Diagnostics) {
	native, ok := body.(*Body)
	if !ok {
		return body, nil
	}
	settings := expandSettings{nestedBlocks: true}
	for _, opt := range opts {
		opt(&settings)
	}
	return expandNativeBody(native, ctx, settings)
}

func expandNativeBody(b *Body, ctx *hcl.EvalContext, settings expandSettings) (*Body, hcl.Diagnostics) {
	var diags hcl.Diagnostics

	attrs := make(Attributes, len(b.Attributes))
	for name, attr := range b.Attributes {
		attrs[name] = attr
	}

	blocks := make(Blocks, 0, len(b.Blocks))
	for _, block := range b.Blocks {
		nb := *block
		if settings.nestedBlocks {
			newBody, bodyDiags := expandNativeBody(block.Body, ctx, settings)
			diags = append(diags, bodyDiags...)
			nb.Body = newBody
		}
		blocks = append(blocks, &nb)
	}

	for _, ib := range b.IfBlocks {
		selected, selDiags := selectIfBranch(ib, ctx)
		diags = append(diags, selDiags...)
		if selected == nil {
			continue
		}
		expanded, expDiags := expandNativeBody(selected, ctx, settings)
		diags = append(diags, expDiags...)
		attrs, blocks, diags = mergeExpandedBody(attrs, blocks, expanded, diags)
	}

	for _, fb := range b.ForBlocks {
		iterAttrs, iterBlocks, iterDiags := expandForBlock(fb, ctx, settings)
		diags = append(diags, iterDiags...)
		attrs, blocks, diags = mergeExpandedBody(attrs, blocks, &Body{
			Attributes: iterAttrs,
			Blocks:     iterBlocks,
		}, diags)
	}

	return &Body{
		Attributes:   attrs,
		Blocks:       blocks,
		hiddenAttrs:  copyHidden(b.hiddenAttrs),
		hiddenBlocks: copyHidden(b.hiddenBlocks),
		SrcRange:     b.SrcRange,
		EndRange:     b.EndRange,
	}, diags
}

func copyHidden(in map[string]struct{}) map[string]struct{} {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func selectIfBranch(ib *IfBlock, ctx *hcl.EvalContext) (*Body, hcl.Diagnostics) {
	var diags hcl.Diagnostics

	cond, condDiags := ib.Condition.Value(ctx)
	diags = append(diags, condDiags...)
	if condDiags.HasErrors() {
		return nil, diags
	}

	cond, condMarks := cond.Unmark()
	_ = condMarks

	if cond.IsNull() {
		diags = append(diags, &hcl.Diagnostic{
			Severity:    hcl.DiagError,
			Summary:     "Invalid if condition",
			Detail:      "The condition of an if block must not be null.",
			Subject:     ib.Condition.Range().Ptr(),
			Expression:  ib.Condition,
			EvalContext: ctx,
		})
		return nil, diags
	}
	if !cond.Type().Equals(cty.Bool) && !cond.Type().Equals(cty.DynamicPseudoType) {
		diags = append(diags, &hcl.Diagnostic{
			Severity:    hcl.DiagError,
			Summary:     "Invalid if condition",
			Detail:      fmt.Sprintf("The condition of an if block must be true or false, not %s.", cond.Type().FriendlyName()),
			Subject:     ib.Condition.Range().Ptr(),
			Expression:  ib.Condition,
			EvalContext: ctx,
		})
		return nil, diags
	}
	if !cond.IsKnown() {
		diags = append(diags, &hcl.Diagnostic{
			Severity:    hcl.DiagError,
			Summary:     "Unknown if condition",
			Detail:      "The condition of an if block must be known during expansion.",
			Subject:     ib.Condition.Range().Ptr(),
			Expression:  ib.Condition,
			EvalContext: ctx,
		})
		return nil, diags
	}

	if cond.True() {
		return ib.Body, diags
	}
	if ib.Else != nil {
		// else-if is represented as an Else body containing a nested IfBlock.
		if len(ib.Else.IfBlocks) == 1 && len(ib.Else.Attributes) == 0 && len(ib.Else.Blocks) == 0 && len(ib.Else.ForBlocks) == 0 {
			return selectIfBranch(ib.Else.IfBlocks[0], ctx)
		}
		return ib.Else, diags
	}
	return nil, diags
}

func expandForBlock(fb *ForBlock, ctx *hcl.EvalContext, settings expandSettings) (Attributes, Blocks, hcl.Diagnostics) {
	attrs := make(Attributes)
	var blocks Blocks
	var diags hcl.Diagnostics

	coll, collDiags := fb.CollExpr.Value(ctx)
	diags = append(diags, collDiags...)
	if collDiags.HasErrors() {
		return attrs, blocks, diags
	}

	coll, _ = coll.Unmark()
	if coll.IsNull() {
		diags = append(diags, &hcl.Diagnostic{
			Severity:    hcl.DiagError,
			Summary:     "Invalid for collection",
			Detail:      "The collection of a for block must not be null.",
			Subject:     fb.CollExpr.Range().Ptr(),
			Expression:  fb.CollExpr,
			EvalContext: ctx,
		})
		return attrs, blocks, diags
	}
	if !coll.IsKnown() {
		diags = append(diags, &hcl.Diagnostic{
			Severity:    hcl.DiagError,
			Summary:     "Unknown for collection",
			Detail:      "The collection of a for block must be known during expansion.",
			Subject:     fb.CollExpr.Range().Ptr(),
			Expression:  fb.CollExpr,
			EvalContext: ctx,
		})
		return attrs, blocks, diags
	}
	if !coll.CanIterateElements() {
		diags = append(diags, &hcl.Diagnostic{
			Severity:    hcl.DiagError,
			Summary:     "Invalid for collection",
			Detail:      fmt.Sprintf("A for block collection must be a list, set, tuple, map, or object; got %s.", coll.Type().FriendlyName()),
			Subject:     fb.CollExpr.Range().Ptr(),
			Expression:  fb.CollExpr,
			EvalContext: ctx,
		})
		return attrs, blocks, diags
	}

	it := coll.ElementIterator()
	for it.Next() {
		key, val := it.Element()
		childCtx := ctx
		if childCtx == nil {
			childCtx = &hcl.EvalContext{}
		}
		childCtx = childCtx.NewChild()
		childCtx.Variables = map[string]cty.Value{}
		if fb.KeyVar != "" {
			childCtx.Variables[fb.KeyVar] = key
		}
		childCtx.Variables[fb.ValVar] = val

		expanded, expDiags := expandNativeBody(fb.Body, childCtx, settings)
		diags = append(diags, expDiags...)
		// Iterator variables exist only for this iteration. Freeze expressions
		// that may reference them into literals so the expanded body can be
		// evaluated later without the child scope.
		freezeDiags := freezeBodyExprs(expanded, childCtx)
		diags = append(diags, freezeDiags...)
		attrs, blocks, diags = mergeExpandedBody(attrs, blocks, expanded, diags)
	}

	return attrs, blocks, diags
}

func freezeBodyExprs(b *Body, ctx *hcl.EvalContext) hcl.Diagnostics {
	if b == nil {
		return nil
	}
	var diags hcl.Diagnostics

	for name, attr := range b.Attributes {
		val, valDiags := attr.Expr.Value(ctx)
		diags = append(diags, valDiags...)
		b.Attributes[name] = &Attribute{
			Name:        attr.Name,
			Expr:        &LiteralValueExpr{Val: val, SrcRange: attr.Expr.Range()},
			SrcRange:    attr.SrcRange,
			NameRange:   attr.NameRange,
			EqualsRange: attr.EqualsRange,
		}
	}
	for _, block := range b.Blocks {
		diags = append(diags, freezeBodyExprs(block.Body, ctx)...)
	}
	return diags
}

func mergeExpandedBody(attrs Attributes, blocks Blocks, src *Body, diags hcl.Diagnostics) (Attributes, Blocks, hcl.Diagnostics) {
	if src == nil {
		return attrs, blocks, diags
	}
	for name, attr := range src.Attributes {
		if existing, exists := attrs[name]; exists {
			diags = append(diags, &hcl.Diagnostic{
				Severity: hcl.DiagError,
				Summary:  "Attribute redefined",
				Detail: fmt.Sprintf(
					"The argument %q was already set at %s. Each argument may be set only once.",
					name, existing.NameRange.String(),
				),
				Subject: &attr.NameRange,
			})
			continue
		}
		attrs[name] = attr
	}
	blocks = append(blocks, src.Blocks...)
	return attrs, blocks, diags
}
