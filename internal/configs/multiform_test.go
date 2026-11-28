// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package configs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func loadFolded(t *testing.T, root string, includes ...string) (*Module, string) {
	t.Helper()
	t.Setenv(IncludesEnvVar, strings.Join(includes, "\n"))
	t.Setenv(UseStatesEnvVar, "")
	t.Setenv(PreferredStateEnvVar, "")
	t.Chdir(root)
	mod, diags := NewParser(nil).LoadConfigDir(root)
	if !diags.HasErrors() {
		return mod, ""
	}
	return mod, diags.Error()
}

func TestMultiformIncludesOnlyFoldIntoRoot(t *testing.T) {
	root := writeTree(t, map[string]string{
		"main.tf":                    `resource "null_resource" "root" {}`,
		"a/main.tf":                  `module "m" { source = "./modules/m" }`,
		"a/modules/m/main.tf":        `resource "null_resource" "child" {}`,
		"a/modules/m/nested/main.tf": `resource "null_resource" "nested" {}`,
	})

	mod, errStr := loadFolded(t, root, "a")
	if errStr != "" {
		t.Fatalf("unexpected errors loading the root: %s", errStr)
	}
	if _, ok := mod.ModuleCalls["m"]; !ok {
		t.Fatalf("module call declared in the folded directory was not folded into the root")
	}

	// A child module is loaded through the same parser with the includes
	// still set; it must not try to fold "a" in from under its own path.
	child, diags := NewParser(nil).LoadConfigDir(filepath.Join(root, "a", "modules", "m"))
	if diags.HasErrors() {
		t.Fatalf("unexpected errors loading the child module: %s", diags.Error())
	}
	if len(child.ManagedResources) != 1 {
		t.Fatalf("child module has %d resources, want only its own", len(child.ManagedResources))
	}
}

func TestMultiformFolding(t *testing.T) {
	root := writeTree(t, map[string]string{
		"main.tf": `
variable "region" { default = "root" }
terraform {
  backend "local" { path = "root.tfstate" }
}
`,
		"a/main.tf": `
variable "region" { default = "a" }
resource "null_resource" "a" {
  triggers = { r = var.region }
}
terraform {
  backend "local" { path = "a.tfstate" }
}
`,
		"b/main.tf": `
variable "region" { default = "b" }
resource "null_resource" "b" {
  triggers = { r = var.region }
}
`,
	})

	mod, errStr := loadFolded(t, root, "a", "b")
	if errStr != "" {
		t.Fatalf("unexpected errors: %s", errStr)
	}

	t.Run("variables are namespaced per directory", func(t *testing.T) {
		for _, name := range []string{"region", "a_region", "b_region"} {
			if _, ok := mod.Variables[name]; !ok {
				t.Errorf("missing variable %q; have %v", name, keys(mod.Variables))
			}
		}
		if got := mod.KnownVariableDirs[filepath.Join(root, "a")]; got != "a" {
			t.Errorf("wrong namespace for a: %q", got)
		}
	})

	t.Run("only the root backend is honored", func(t *testing.T) {
		if mod.Backend == nil {
			t.Fatal("root backend was dropped")
		}
		if len(mod.KnownBackends) != 1 {
			t.Errorf("want 1 known backend, got %d", len(mod.KnownBackends))
		}
	})

	t.Run("resources of every directory are present", func(t *testing.T) {
		if len(mod.ManagedResources) != 2 {
			t.Errorf("want 2 resources, got %d", len(mod.ManagedResources))
		}
	})
}

func TestMultiformRequiredProvidersConflict(t *testing.T) {
	root := writeTree(t, map[string]string{
		"main.tf": `
terraform {
  required_providers {
    null = { source = "hashicorp/null", version = "3.2.0" }
  }
}
`,
		"a/main.tf": `
terraform {
  required_providers {
    null = { source = "hashicorp/null", version = "3.2.0" }
  }
}
`,
		"b/main.tf": `
terraform {
  required_providers {
    null = { source = "hashicorp/null", version = "3.3.0" }
  }
}
`,
	})

	if _, errStr := loadFolded(t, root, "a"); errStr != "" {
		t.Fatalf("identical requirements should merge, got: %s", errStr)
	}
	_, errStr := loadFolded(t, root, "a", "b")
	if !strings.Contains(errStr, "Conflicting required providers configuration") {
		t.Fatalf("want conflicting requirement error, got: %q", errStr)
	}
}

func TestMultiformCrossDirDedup(t *testing.T) {
	root := writeTree(t, map[string]string{
		"main.tf": ``,
		"a/main.tf": `
provider "null" {}
output "shared" { value = "x" }
`,
		"b/main.tf": `
provider "null" {}
output "shared" { value = "x" }
`,
		"c/main.tf": `
output "shared" { value = "y" }
`,
	})

	mod, errStr := loadFolded(t, root, "a", "b")
	if errStr != "" {
		t.Fatalf("identical declarations should be deduplicated: %s", errStr)
	}
	if len(mod.ProviderConfigs) != 1 || len(mod.Outputs) != 1 {
		t.Errorf("want 1 provider and 1 output, got %d and %d", len(mod.ProviderConfigs), len(mod.Outputs))
	}

	_, errStr = loadFolded(t, root, "a", "c")
	if !strings.Contains(errStr, "shared") {
		t.Fatalf("differing outputs should conflict, got: %q", errStr)
	}
}

func TestMultiformStateConfig(t *testing.T) {
	tests := []struct {
		use, preferred string
		wantUse        string
		wantPreferred  string
		wantErr        string
	}{
		{"", "", UseStatesGlobal, PreferredStateGlobal, ""},
		{"global_and_local", "local", UseStatesGlobalAndLocal, PreferredStateLocal, ""},
		{"local", "local", UseStatesLocal, PreferredStateLocal, ""},
		{"bogus", "", UseStatesGlobal, PreferredStateGlobal, "Invalid MULTIFORM_USE_STATES"},
		{"", "bogus", UseStatesGlobal, PreferredStateGlobal, "Invalid MULTIFORM_PREFERRED_STATE"},
		{"local", "global", UseStatesLocal, PreferredStateGlobal, "inconsistent"},
		{"global", "local", UseStatesGlobal, PreferredStateLocal, "inconsistent"},
	}
	for _, tc := range tests {
		t.Run(tc.use+"/"+tc.preferred, func(t *testing.T) {
			t.Setenv(UseStatesEnvVar, tc.use)
			t.Setenv(PreferredStateEnvVar, tc.preferred)
			use, preferred, diags := multiformStateConfig()
			if use != tc.wantUse || preferred != tc.wantPreferred {
				t.Errorf("got %q/%q, want %q/%q", use, preferred, tc.wantUse, tc.wantPreferred)
			}
			if tc.wantErr == "" {
				if diags.HasErrors() {
					t.Errorf("unexpected error: %s", diags.Error())
				}
			} else if !diags.HasErrors() || !strings.Contains(diags.Error(), tc.wantErr) {
				t.Errorf("want error containing %q, got %q", tc.wantErr, diags.Error())
			}
		})
	}
}

func TestFoldedDirNamespace(t *testing.T) {
	tests := map[string]string{
		"sample1":      "sample1",
		"some/nested":  "some_nested",
		"with-dash.x":  "with_dash_x",
		"../sibling/d": "___sibling_d",
	}
	for dir, want := range tests {
		if got := FoldedDirNamespace("/root", filepath.Join("/root", dir)); got != want {
			t.Errorf("%q: got %q, want %q", dir, got, want)
		}
	}
}

func keys[V any](m map[string]V) []string {
	var ret []string
	for k := range m {
		ret = append(ret, k)
	}
	return ret
}
