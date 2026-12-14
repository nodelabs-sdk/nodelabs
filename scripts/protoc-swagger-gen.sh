#!/usr/bin/env bash

# Regenerates docs/static/openapi.yml, the REST description the node serves,
# from the query and tx services in proto/. Run it in the proto-builder image
# (make proto-swagger-gen): that image has buf, protoc-gen-swagger and
# swagger-combine.

set -eo pipefail

OUT_DIR=./tmp-swagger-gen
CONFIG=./docs/swagger-combine.json
OUTPUT=./docs/static/openapi.yml

# The per-proto documents are removed on the way out, including on failure.
cleanup() {
  rm -rf "$OUT_DIR"
}
trap cleanup EXIT
cleanup

echo "Generating swagger files"
cd proto
# One document per service proto (license/v1, network/v1, distro/v2). x/access
# defines shared types only and has no service.
for proto_file in $(find . -mindepth 3 -maxdepth 3 \( -name 'query.proto' -o -name 'tx.proto' \) | sort); do
  if grep -q "google.api.http" "$proto_file"; then
    buf generate --template buf.gen.swagger.yaml "$proto_file"
  fi
done
cd ..

# Every generated document must be listed in the merge configuration, or its
# routes would be left out without a word.
for file in $(find "$OUT_DIR" -name '*.swagger.json' | sort); do
  if ! grep -q "\"${file}\"" "$CONFIG"; then
    echo >&2 "$file is not listed in $CONFIG"
    exit 1
  fi
done

echo "Combining swagger files"
# A path defined twice fails the merge.
swagger-combine "$CONFIG" -o "$OUTPUT" -f yaml --includeDefinitions true

# The console and clients key on operation ids; refuse a merge that repeats one.
NODE_PATH="$(npm root -g)/swagger-combine/node_modules" node -e '
const yaml = require("js-yaml");
const doc = yaml.load(require("fs").readFileSync(process.argv[1], "utf8"));
const seen = new Map();
for (const [path, ops] of Object.entries(doc.paths)) {
  for (const op of Object.values(ops)) {
    if (seen.has(op.operationId)) {
      console.error(`operation id ${op.operationId} is used by ${seen.get(op.operationId)} and ${path}`);
      process.exit(1);
    }
    seen.set(op.operationId, path);
  }
}
' "$OUTPUT"
