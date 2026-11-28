// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package local

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zclconf/go-cty/cty"

	"github.com/hashicorp/terraform/internal/configs"
	"github.com/hashicorp/terraform/internal/terraform"
)

func TestFoldedDirTfvars(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("sub/terraform.tfvars", `region = "from-tfvars"`)
	write("sub/extra.auto.tfvars.json", `{"zone": "from-auto"}`)
	write("sub/ignored.tfvars", `region = "not-loaded"`)

	dir := filepath.Join(root, "sub")
	mod := &configs.Module{KnownVariableDirs: map[string]string{dir: "sub"}}

	vals, diags := foldedDirTfvars(mod)
	if diags.HasErrors() {
		t.Fatalf("unexpected errors: %s", diags.Err())
	}
	if len(vals) != 2 {
		t.Fatalf("want 2 values, got %d", len(vals))
	}

	for name, want := range map[string]string{"sub_region": "from-tfvars", "sub_zone": "from-auto"} {
		v, ok := vals[name]
		if !ok {
			t.Fatalf("missing %s", name)
		}
		iv, diags := v.ParseVariableValue(configs.VariableParseLiteral)
		if diags.HasErrors() {
			t.Fatalf("%s: %s", name, diags.Err())
		}
		if got := iv.Value.AsString(); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
		if iv.SourceType != terraform.ValueFromAutoFile {
			t.Errorf("%s: unexpected source type %v", name, iv.SourceType)
		}
	}
}

func TestResolveLocalBackendPath(t *testing.T) {
	// Covered by the end-to-end runs; here just the pure helper's shapes.
	if got := resolveLocalBackendPath(nullObjectWithPath(t, "x.tfstate"), "/d"); got.GetAttr("path").AsString() != "/d/x.tfstate" {
		t.Errorf("relative path not resolved: %#v", got)
	}
	if got := resolveLocalBackendPath(nullObjectWithPath(t, "/abs/x.tfstate"), "/d"); got.GetAttr("path").AsString() != "/abs/x.tfstate" {
		t.Errorf("absolute path altered: %#v", got)
	}
}

func nullObjectWithPath(t *testing.T, path string) cty.Value {
	t.Helper()
	return cty.ObjectVal(map[string]cty.Value{"path": cty.StringVal(path)})
}
