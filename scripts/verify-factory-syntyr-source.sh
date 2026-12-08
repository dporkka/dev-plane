#!/usr/bin/env bash
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
templates="$root/apps/cli/cmd/application-factory/templates"
export GH_PROMPT_DISABLED=1
repo=dporkka/syntyr-css
commit=e0de60adcb8337cfe545d4b2fa9efff9810ae647
test "$(gh api --hostname github.com "repos/$repo" --jq '[.full_name, .private, .visibility, .license.spdx_id] | @tsv')" = "$(printf '%s\tfalse\tpublic\tMIT' "$repo")"
test "$(gh api --hostname github.com "repos/$repo/commits/$commit" --jq '[.sha, .commit.tree.sha] | @tsv')" = "$(printf '%s\t%s' "$commit" 4b21be4d5d6165a27d3945e83d23280f5862de5c)"
# Compare decoded content in memory; no external bytes are written to the repo.
for path in dist/syntyr.css LICENSE package.json metadata/mobile/syntyr.tokens.json integrations/react-native/tokens.ts; do
 case "$path" in
  dist/syntyr.css) blob=cd2ae8fc6f63f2bb1070a05d22a8b5d22fb75efe; sha=da465516fddf8f9d851738b265c1b55ccba6d53140f146eb19a864bc7dde194d; local_file="$templates/syntyr.css.txt";;
  metadata/mobile/syntyr.tokens.json) blob=e833dc4574ad967d9ac56ae75f04a4ffdabd5dee; sha=77c141bdc555bbf74bd873173571f0a0363936b73efc81bd4f17b3ec3ea4df12; local_file="$templates/syntyr-native.json.txt";;
  integrations/react-native/tokens.ts) blob=b22ab60cc996bec26ae9be772e14ce28c5bc617a; sha=57d0966753bf1eb27dc8365d8f459fe7fa7d2ac98a56c69fecf37e686a1b863a; local_file="$templates/syntyr-native.ts.txt";;
  LICENSE) blob=cfd8e3864d289b9fedb5ae62ae829c0388614daf; sha=42f56369ac06362dbfe433d2d50b178bf74c369a55ea22337ab40fd9433521bf; local_file="$templates/syntyr-license.txt";;
  package.json) blob=16895d2275ed1c7da983ee2bf308c4d93d3fab14; sha=456b4277147381bf6b5d966be3917f3854bd279453b050910abdc6767a66b74b; local_file="";;
 esac
 gh api --hostname github.com "repos/$repo/contents/$path?ref=$commit" | env -u PYTHONOPTIMIZE python3 -c '
import base64, hashlib, json, pathlib, sys
path, blob, expected, local_file = sys.argv[1:]
data = json.load(sys.stdin)
assert data["type"] == "file" and data["sha"] == blob and data["path"] == path
raw = base64.b64decode(data["content"])
assert hashlib.sha256(raw).hexdigest() == expected
assert hashlib.sha1(b"blob " + str(len(raw)).encode() + b"\0" + raw).hexdigest() == blob
if local_file:
    assert pathlib.Path(local_file).read_bytes() == raw
else:
    package = json.loads(raw)
    assert package["name"] == "@syntyr/css" and package["license"] == "MIT"
    assert package["version"] == "0.3.0-alpha.5" and package["exports"]["./syntyr.css"] == "./dist/syntyr.css"
print(f"verified {path} {expected}")
' "$path" "$blob" "$sha" "$local_file"
done
