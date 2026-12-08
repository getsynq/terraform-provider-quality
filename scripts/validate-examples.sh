#!/usr/bin/env bash
# Runs `tofu validate` (or `terraform validate`) on each directory under
# examples/, with a local build of the provider. Each directory gets a
# required_providers block if it has none.
set -euo pipefail

cli="${TF_CLI:-$(command -v tofu || command -v terraform)}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

go build -o "$work/bin/terraform-provider-quality" .
cat > "$work/cli.tfrc" <<RC
provider_installation {
  dev_overrides {
    "registry.opentofu.org/getsynq/quality"  = "$work/bin"
    "registry.terraform.io/getsynq/quality" = "$work/bin"
  }
  direct {}
}
RC

status=0
find examples -name '*.tf' -exec dirname {} \; | sort -u | while read -r dir; do
  target="$work/$dir"
  mkdir -p "$target"
  cp "$dir"/*.tf "$target/"
  if ! grep -qs required_providers "$target"/*.tf; then
    printf 'terraform {\n  required_providers {\n    quality = { source = "getsynq/quality" }\n  }\n}\n' > "$target/zz_providers.tf"
  fi
  if ! (cd "$target" && TF_CLI_CONFIG_FILE="$work/cli.tfrc" "$cli" validate -no-color >"$work/out" 2>&1); then
    echo "FAIL $dir"
    grep -v 'development overrides' "$work/out" | sed 's/^/    /'
    exit 1
  fi
  echo "ok   $dir"
done || status=1
exit $status
