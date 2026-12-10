#!/usr/bin/env bash

# Regenerate PKI helpers and the complete shared OpenAPI schema.
set -o errexit
set -o nounset
set -o pipefail

source "$(dirname "${BASH_SOURCE[0]}")/lib/init.sh"
cd "${SCRIPT_ROOT}"

if [ -z "${CODEGEN:-}" ]; then
  ${TOOLS_MAKE} codegen
  CODEGEN="${TOOLS_OUTPUT}/codegen"
fi

for generator in deepcopy modelname swaggerdocs; do
  "${CODEGEN}" "${generator}" --base-dir "${SCRIPT_ROOT}" --api-group-versions pki.openshift.io/v1
done

# OpenAPI is shared by every group: never restrict this step to PKI alone.
"${CODEGEN}" openapi --base-dir "${SCRIPT_ROOT}"
