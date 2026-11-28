resource "multiform_stack" "main" {
  root_dir        = "path/to/root"
  use_states      = "global_and_local"
  preferred_state = "local"
  includes        = ["sample1", "sample2", "sample3"]
}
