package pki

import (
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	pkiv1alpha1 "github.com/openshift/api/pki/v1alpha1"
)

// GroupName defines the API group for pki.
const GroupName = "pki.openshift.io"

var (
	SchemeBuilder = runtime.NewSchemeBuilder(pkiv1alpha1.Install)
	// Install is a function which adds every version of this group to a scheme
	Install = SchemeBuilder.AddToScheme
)

func Resource(resource string) schema.GroupResource {
	return schema.GroupResource{Group: GroupName, Resource: resource}
}

func Kind(kind string) schema.GroupKind {
	return schema.GroupKind{Group: GroupName, Kind: kind}
}
