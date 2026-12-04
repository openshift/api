package upstreamgates

const FeatureGateBuilderTemplate =`
	FeatureGate%s = newFeatureGate("%s").
						reportProblemsToJiraComponent("%s").
						contactPerson("%s").
						productScope(kubernetes).
						enhancementPR(%s).
						enable(%s).
						mustRegister()
`

const FeatureGateFileTemplate = `package features

import (
	configv1 "github.com/openshift/api/config/v1"
)

var (
%s
)
`
