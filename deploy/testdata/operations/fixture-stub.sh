#!/usr/bin/env bash

# A recently executed binary may still be busy. Publish a new inode instead
# of opening the running executable for writing.
install_fixture_stub() {
  local target=$1 mode=${2:-0755} sibling
  sibling=$(mktemp "$target.XXXXXXXX")
  cat > "$sibling"
  chmod "$mode" "$sibling"
  mv -f "$sibling" "$target"
}
