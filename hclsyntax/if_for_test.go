// Copyright IBM Corp. 2014, 2026
// SPDX-License-Identifier: MPL-2.0

package hclsyntax

import (
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/zclconf/go-cty/cty"
)

func TestParseIfBlock(t *testing.T) {
	src := []byte(`
if var.env == "prod" {
    instance_type = "large"
} else if var.env == "staging" {
    instance_type = "medium"
} else {
    instance_type = "small"
}
`)

	file, diags := ParseConfig(src, "test.hop", hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		t.Fatalf("unexpected errors: %s", diags)
	}

	body, ok := file.Body.(*Body)
	if !ok {
		t.Fatalf("expected *Body, got %T", file.Body)
	}

	if len(body.IfBlocks) != 1 {
		t.Fatalf("expected 1 if block, got %d", len(body.IfBlocks))
	}

	ifBlock := body.IfBlocks[0]
	if ifBlock.Condition == nil {
		t.Fatalf("expected condition on if block")
	}
	if len(ifBlock.Body.Attributes) != 1 {
		t.Errorf("expected 1 attribute in if body, got %d", len(ifBlock.Body.Attributes))
	}
	if ifBlock.Else == nil {
		t.Fatalf("expected else block")
	}
	if len(ifBlock.Else.IfBlocks) != 1 {
		t.Fatalf("expected else-if block inside else body, got %d", len(ifBlock.Else.IfBlocks))
	}

	elseIfBlock := ifBlock.Else.IfBlocks[0]
	if len(elseIfBlock.Body.Attributes) != 1 {
		t.Errorf("expected 1 attribute in else-if body, got %d", len(elseIfBlock.Body.Attributes))
	}
	if elseIfBlock.Else == nil {
		t.Fatalf("expected final else block")
	}
	if len(elseIfBlock.Else.Attributes) != 1 {
		t.Errorf("expected 1 attribute in final else body, got %d", len(elseIfBlock.Else.Attributes))
	}
}

func TestParseForBlock(t *testing.T) {
	src := []byte(`
for k, v in var.tags {
    tag {
        name = k
        value = v
    }
}
`)

	file, diags := ParseConfig(src, "test.hop", hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		t.Fatalf("unexpected errors: %s", diags)
	}

	body, ok := file.Body.(*Body)
	if !ok {
		t.Fatalf("expected *Body, got %T", file.Body)
	}
	if len(body.ForBlocks) != 1 {
		t.Fatalf("expected 1 for block, got %d", len(body.ForBlocks))
	}

	forBlock := body.ForBlocks[0]
	if forBlock.KeyVar != "k" {
		t.Errorf("expected key variable 'k', got %q", forBlock.KeyVar)
	}
	if forBlock.ValVar != "v" {
		t.Errorf("expected value variable 'v', got %q", forBlock.ValVar)
	}
	if forBlock.CollExpr == nil {
		t.Fatalf("expected collection expression on for block")
	}
	if len(forBlock.Body.Blocks) != 1 {
		t.Errorf("expected 1 block in for body, got %d", len(forBlock.Body.Blocks))
	}
}

func TestParseForBlockSingleVar(t *testing.T) {
	src := []byte(`
for item in var.items {
    id = item.id
}
`)

	file, diags := ParseConfig(src, "test.hop", hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		t.Fatalf("unexpected errors: %s", diags)
	}

	body, ok := file.Body.(*Body)
	if !ok {
		t.Fatalf("expected *Body, got %T", file.Body)
	}
	if len(body.ForBlocks) != 1 {
		t.Fatalf("expected 1 for block, got %d", len(body.ForBlocks))
	}

	forBlock := body.ForBlocks[0]
	if forBlock.KeyVar != "" {
		t.Errorf("expected empty key variable, got %q", forBlock.KeyVar)
	}
	if forBlock.ValVar != "item" {
		t.Errorf("expected value variable 'item', got %q", forBlock.ValVar)
	}
	if len(forBlock.Body.Attributes) != 1 {
		t.Errorf("expected 1 attribute in for body, got %d", len(forBlock.Body.Attributes))
	}
}

func TestExpandIfBlock(t *testing.T) {
	src := []byte(`
static = "keep"

if var.env == "prod" {
  instance_type = "large"
  replicas      = 3
} else if var.env == "staging" {
  instance_type = "medium"
  replicas      = 2
} else {
  instance_type = "small"
  replicas      = 1
}
`)

	file, diags := ParseConfig(src, "test.hop", hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		t.Fatalf("unexpected parse errors: %s", diags)
	}

	ctx := &hcl.EvalContext{
		Variables: map[string]cty.Value{
			"var": cty.ObjectVal(map[string]cty.Value{
				"env": cty.StringVal("prod"),
			}),
		},
	}
	expanded, expDiags := Expand(file.Body, ctx)
	if expDiags.HasErrors() {
		t.Fatalf("unexpected expand errors: %s", expDiags)
	}

	schema := &hcl.BodySchema{
		Attributes: []hcl.AttributeSchema{
			{Name: "static"},
			{Name: "instance_type"},
			{Name: "replicas"},
		},
	}
	content, contentDiags := expanded.Content(schema)
	if contentDiags.HasErrors() {
		t.Fatalf("unexpected content errors: %s", contentDiags)
	}

	gotType, _ := content.Attributes["instance_type"].Expr.Value(nil)
	if !gotType.RawEquals(cty.StringVal("large")) {
		t.Fatalf("instance_type = %#v; want %#v", gotType, cty.StringVal("large"))
	}
	gotReplicas, _ := content.Attributes["replicas"].Expr.Value(nil)
	if !gotReplicas.RawEquals(cty.NumberIntVal(3)) {
		t.Fatalf("replicas = %#v; want %#v", gotReplicas, cty.NumberIntVal(3))
	}
	gotStatic, _ := content.Attributes["static"].Expr.Value(nil)
	if !gotStatic.RawEquals(cty.StringVal("keep")) {
		t.Fatalf("static = %#v; want %#v", gotStatic, cty.StringVal("keep"))
	}
}

func TestExpandNestedBlocksOption(t *testing.T) {
	src := []byte(`
if true {
  resource "aws_s3_bucket" "b" {
    if false {
      skip = true
    }
    bucket = "x"
  }
}
`)
	file, diags := ParseConfig(src, "test.hop", hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		t.Fatalf("parse: %s", diags)
	}

	expanded, expDiags := Expand(file.Body, nil, ExpandNestedBlocks(false))
	if expDiags.HasErrors() {
		t.Fatalf("expand: %s", expDiags)
	}
	body := expanded.(*Body)
	if len(body.IfBlocks) != 0 {
		t.Fatalf("root if should be expanded, still have %d", len(body.IfBlocks))
	}
	if len(body.Blocks) != 1 || body.Blocks[0].Type != "resource" {
		t.Fatalf("expected one resource block, got %#v", body.Blocks)
	}
	if len(body.Blocks[0].Body.IfBlocks) != 1 {
		t.Fatalf("nested if inside resource should remain, got %d", len(body.Blocks[0].Body.IfBlocks))
	}
}

func TestExpandForBlock(t *testing.T) {
	src := []byte(`
for k, v in var.tags {
  tag {
    name  = k
    value = v
  }
}
`)

	file, diags := ParseConfig(src, "test.hop", hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		t.Fatalf("unexpected parse errors: %s", diags)
	}

	ctx := &hcl.EvalContext{
		Variables: map[string]cty.Value{
			"var": cty.ObjectVal(map[string]cty.Value{
				"tags": cty.MapVal(map[string]cty.Value{
					"team": cty.StringVal("platform"),
					"app":  cty.StringVal("hoopoe"),
				}),
			}),
		},
	}
	expanded, expDiags := Expand(file.Body, ctx)
	if expDiags.HasErrors() {
		t.Fatalf("unexpected expand errors: %s", expDiags)
	}

	schema := &hcl.BodySchema{
		Blocks: []hcl.BlockHeaderSchema{
			{Type: "tag"},
		},
	}
	content, contentDiags := expanded.Content(schema)
	if contentDiags.HasErrors() {
		t.Fatalf("unexpected content errors: %s", contentDiags)
	}
	if len(content.Blocks) != 2 {
		t.Fatalf("expected 2 tag blocks, got %d", len(content.Blocks))
	}

	got := map[string]string{}
	for _, block := range content.Blocks {
		inner, innerDiags := block.Body.Content(&hcl.BodySchema{
			Attributes: []hcl.AttributeSchema{
				{Name: "name"},
				{Name: "value"},
			},
		})
		if innerDiags.HasErrors() {
			t.Fatalf("inner content: %s", innerDiags)
		}
		name, _ := inner.Attributes["name"].Expr.Value(ctx)
		value, _ := inner.Attributes["value"].Expr.Value(ctx)
		got[name.AsString()] = value.AsString()
	}
	if got["team"] != "platform" || got["app"] != "hoopoe" {
		t.Fatalf("unexpected tags: %#v", got)
	}
}
