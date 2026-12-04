package features

import (
	"sort"

	"k8s.io/apimachinery/pkg/util/sets"

	configv1 "github.com/openshift/api/config/v1"
)

// GroupVersionResourcesForFeatureGate is intended to be used to fetch the group-version-resource
// pairings that were explicitly defined for a given feature gate name, for example for upstream
// Kubernetes feature gates that have an OpenShift equivalent gate. This is so that it can be used
// to configure the kube-apiserver with the correct --runtime-config options to enable the API
// versions that a gate depends on.
// The versions are set explicitly at gate definition time; they are not resolved dynamically and
// are validated against the vendored Kubernetes API by unit tests.
// If the provided gate does not exist or has no group-version-resources defined, the return value
// will be nil.
func GroupVersionResourcesForFeatureGate(featureGate configv1.FeatureGateName) []configv1.GroupVersionResource {
	gateStatuses, ok := allFeatureGates[featureGate]
	if !ok {
		return nil
	}

	groupVersionResources := sets.New[configv1.GroupVersionResource]()

	// aggregate the explicitly defined group-version-resources across all gate statuses.
	// Realistically, this should only ever be a single gate status.
	for _, status := range gateStatuses {
		groupVersionResources.Insert(status.groupVersionResources.UnsortedList()...)
	}

	return sortGroupVersionResources(groupVersionResources)
}

// sortGroupVersionResources returns the set's contents as a slice sorted by group, version, and
// resource, so that generated output containing them is deterministic.
func sortGroupVersionResources(groupVersionResources sets.Set[configv1.GroupVersionResource]) []configv1.GroupVersionResource {
	if len(groupVersionResources) == 0 {
		return nil
	}

	ret := groupVersionResources.UnsortedList()
	sort.Slice(ret, func(i, j int) bool {
		if ret[i].Group != ret[j].Group {
			return ret[i].Group < ret[j].Group
		}
		if ret[i].Version != ret[j].Version {
			return ret[i].Version < ret[j].Version
		}
		return ret[i].Resource < ret[j].Resource
	})

	return ret
}
