// Copyright IBM Corp. 2014, 2026
// SPDX-License-Identifier: MPL-2.0

package hclsyntax

import (
	"fmt"

	"github.com/hashicorp/hcl/v2"
	"github.com/zclconf/go-cty/cty"
)

// Expand evaluates native if/for blocks in body and returns a new body with
// those constructs flattened into ordinary attributes and nested blocks.
//
// Nested block bodies are expanded recursively. Non-*hclsyntax.Body values are
// returned unchanged.
//
// Callers that decode configuration with Content/PartialContent should Expand
// first; otherwise leftover if/for blocks are reported as errors.
func Expand(body hcl.Body, ctx *hcl.EvalContext) (hcl.Body, hcl.Diagnostics) {
	native, ok := body.(*Body)
	if !ok {
		return body, nil
	}
	return expandNativeBody(native, ctx)
}

func expandNativeBody(b *Body, ctx *hcl.EvalContext) (*Body, hcl.Diagnostics) {
	var diags hcl.Diagnostics

	attrs := make(Attributes, len(b.Attributes))
	for name, attr := range b.Attributes {
		attrs[name] = attr
	}

	blocks := make(Blocks, 0, len(b.Blocks))
	for _, block := range b.Blocks {
		newBody, bodyDiags := expandNativeBody(block.Body, ctx)
		diags = append(diags, bodyDiags...)
		nb := *block
		nb.Body = newBody
		blocks = append(blocks, &nb)
	}

	for _, ib := range b.IfBlocks {
		selected, selDiags := selectIfBranch(ib, ctx)
		diags = append(diags, selDiags...)
		if selected == nil {
			continue
		}
		expanded, expDiags := expandNativeBody(selected, ctx)
		diags = append(diags, expDiags...)
		attrs, blocks, diags = mergeExpandedBody(attrs, blocks, expanded, diags)
	}

	for _, fb := range b.ForBlocks {
		iterAttrs, iterBlocks, iterDiags := expandForBlock(fb, ctx)
		diags = append(diags, iterDiags...)
		attrs, blocks, diags = mergeExpandedBody(attrs, blocks, &Body{
			Attributes: iterAttrs,
			Blocks:     iterBlocks,
		}, diags)
	}

	return &Body{
		Attributes: attrs,
		Blocks:     blocks,
		SrcRange:   b.SrcRange,
		EndRange:   b.EndRange,
	}, diags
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

func expandForBlock(fb *ForBlock, ctx *hcl.EvalContext) (Attributes, Blocks, hcl.Diagnostics) {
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

		expanded, expDiags := expandNativeBody(fb.Body, childCtx)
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
