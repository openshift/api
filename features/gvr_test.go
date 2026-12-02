package features

import (
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/apimachinery/pkg/version"
	"k8s.io/client-go/kubernetes/scheme"

	configv1 "github.com/openshift/api/config/v1"
)

// TestGroupVersionResourcesReferenceCurrentVersions verifies that every group-version-resource
// that is explicitly defined on a feature gate exists in the vendored Kubernetes API and
// references the preferred (most mature) version available for the resource, where
// v1 > v1beta* > v1alpha*. When a Kubernetes rebase graduates or removes an API, this test
// fails so that the gate definitions are updated to stop serving the older version.
func TestGroupVersionResourcesReferenceCurrentVersions(t *testing.T) {
	knownVersions := map[schema.GroupResource]sets.Set[string]{}
	for gvk := range scheme.Scheme.AllKnownTypes() {
		plural, _ := meta.UnsafeGuessKindToResource(gvk)
		groupResource := plural.GroupResource()
		if knownVersions[groupResource] == nil {
			knownVersions[groupResource] = sets.New[string]()
		}
		knownVersions[groupResource].Insert(plural.Version)
	}

	for gateName, statuses := range allFeatureGates {
		for _, status := range statuses {
			for gvr := range status.groupVersionResources {
				groupResource := schema.GroupResource{Group: gvr.Group, Resource: gvr.Resource}
				versions, ok := knownVersions[groupResource]
				if !ok {
					t.Errorf("feature gate %q references %s, which is not known to the vendored Kubernetes scheme", gateName, groupResource)
					continue
				}
				if !versions.Has(gvr.Version) {
					t.Errorf("feature gate %q references %s %q, which does not exist in the vendored Kubernetes scheme (known versions: %v)", gateName, groupResource, gvr.Version, versions.UnsortedList())
					continue
				}
				if preferred := preferredVersion(versions); gvr.Version != preferred {
					t.Errorf("feature gate %q references stale version %q of %s; preferred version is %q (v1 > v1beta* > v1alpha*) - update the gate definition, or drop the group-version-resource if the API is now stable and served by default", gateName, gvr.Version, groupResource, preferred)
				}
			}
		}
	}
}

// preferredVersion returns the most mature version in the set, where v1 > v1beta* > v1alpha*.
func preferredVersion(versions sets.Set[string]) string {
	ret := ""
	for v := range versions {
		if ret == "" || version.CompareKubeAwareVersionStrings(v, ret) > 0 {
			ret = v
		}
	}
	return ret
}

// TestGroupVersionResourcesForFeatureGate verifies the by-name lookup returns the explicitly
// defined group-version-resources for a gate and nil for unknown gates.
func TestGroupVersionResourcesForFeatureGate(t *testing.T) {
	expected := []configv1.GroupVersionResource{
		{Group: "coordination.k8s.io", Version: "v1beta1", Resource: "leasecandidates"},
	}

	if got := GroupVersionResourcesForFeatureGate("CoordinatedLeaderElection"); !equalGroupVersionResources(got, expected) {
		t.Errorf("expected %v, got %v", expected, got)
	}

	if got := GroupVersionResourcesForFeatureGate("NoSuchFeatureGate"); got != nil {
		t.Errorf("expected nil for unknown gate, got %v", got)
	}
}

// TestFeatureSetsPopulatesGroupVersionResources verifies that FeatureSets attaches the
// explicitly defined group-version-resources to the feature gate attributes of both the
// enabled and the disabled entries.
func TestFeatureSetsPopulatesGroupVersionResources(t *testing.T) {
	expected := []configv1.GroupVersionResource{
		{Group: "coordination.k8s.io", Version: "v1beta1", Resource: "leasecandidates"},
	}

	techPreview := FeatureSets(minOpenshiftVersion, SelfManaged, configv1.TechPreviewNoUpgrade)
	found := false
	for _, description := range techPreview.Enabled {
		if description.FeatureGateAttributes.Name != "CoordinatedLeaderElection" {
			continue
		}
		found = true
		if got := description.FeatureGateAttributes.GroupVersionResources; !equalGroupVersionResources(got, expected) {
			t.Errorf("expected enabled CoordinatedLeaderElection to carry %v, got %v", expected, got)
		}
	}
	if !found {
		t.Errorf("expected CoordinatedLeaderElection to be enabled in TechPreviewNoUpgrade")
	}

	// Gates without group-version-resources must leave the field unset.
	for _, description := range techPreview.Enabled {
		if description.FeatureGateAttributes.Name == "OpenShiftPodSecurityAdmission" {
			if got := description.FeatureGateAttributes.GroupVersionResources; len(got) != 0 {
				t.Errorf("expected OpenShiftPodSecurityAdmission to carry no group-version-resources, got %v", got)
			}
		}
	}

	defaultFeatureSet := FeatureSets(minOpenshiftVersion, SelfManaged, configv1.Default)
	found = false
	for _, description := range defaultFeatureSet.Disabled {
		if description.FeatureGateAttributes.Name != "CoordinatedLeaderElection" {
			continue
		}
		found = true
		if got := description.FeatureGateAttributes.GroupVersionResources; !equalGroupVersionResources(got, expected) {
			t.Errorf("expected disabled CoordinatedLeaderElection to carry %v, got %v", expected, got)
		}
	}
	if !found {
		t.Errorf("expected CoordinatedLeaderElection to be disabled in Default")
	}
}

func equalGroupVersionResources(a, b []configv1.GroupVersionResource) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
