// Copyright IBM Corp. 2014, 2026
// SPDX-License-Identifier: MPL-2.0

package hclsyntax

import (
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/zclconf/go-cty/cty"
)

func TestExpandPreservesHiddenMetaArguments(t *testing.T) {
	src := `
count = 1
ami   = "ami-123"

if true {
  tags = { Name = "web" }
}
`
	file, diags := ParseConfig([]byte(src), "main.tf", hcl.InitialPos)
	if diags.HasErrors() {
		t.Fatalf("parse: %s", diags.Error())
	}

	_, remain, remainDiags := file.Body.PartialContent(&hcl.BodySchema{
		Attributes: []hcl.AttributeSchema{{Name: "count"}},
	})
	if remainDiags.HasErrors() {
		t.Fatalf("partial content: %s", remainDiags.Error())
	}

	expanded, expDiags := Expand(remain, &hcl.EvalContext{
		Variables: map[string]cty.Value{},
	})
	if expDiags.HasErrors() {
		t.Fatalf("expand: %s", expDiags.Error())
	}

	attrs, attrDiags := expanded.JustAttributes()
	if attrDiags.HasErrors() {
		t.Fatalf("just attributes: %s", attrDiags.Error())
	}
	if _, ok := attrs["count"]; ok {
		t.Fatal("hidden count argument became visible after Expand")
	}
	if _, ok := attrs["ami"]; !ok {
		t.Fatal("expected ami to remain visible after Expand")
	}
	if _, ok := attrs["tags"]; !ok {
		t.Fatal("expected tags from if-block to be visible after Expand")
	}
}
