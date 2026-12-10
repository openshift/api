package pki_test

import (
	"testing"

	"github.com/openshift/api"
	pkiv1 "github.com/openshift/api/pki/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/runtime/serializer"
)

func TestInstall(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := api.Install(scheme); err != nil {
		t.Fatal(err)
	}
	decoder := serializer.NewCodecFactory(scheme).UniversalDeserializer()
	for _, kind := range []string{"SigningCert", "SigningCertDefinition", "CABundle", "CABundleDefinition", "CABundleConsumer"} {
		for _, suffix := range []string{"", "List"} {
			kind := kind + suffix
			t.Run(kind, func(t *testing.T) {
				gvk := schema.GroupVersionKind{Group: "pki.openshift.io", Version: "v1", Kind: kind}
				if !scheme.Recognizes(gvk) {
					t.Fatalf("missing registration for %s", gvk)
				}
				if scheme.Recognizes(schema.GroupVersionKind{Group: "tls.openshift.io", Version: "v1", Kind: kind}) {
					t.Fatal("legacy TLS API group is still registered")
				}
				data := []byte(`{"apiVersion":"pki.openshift.io/v1","kind":"` + kind + `"}`)
				if _, decodedGVK, err := decoder.Decode(data, nil, nil); err != nil || *decodedGVK != gvk {
					t.Fatalf("decode: gvk=%v, err=%v", decodedGVK, err)
				}
			})
		}
	}
}

func TestNamespacedReferencesRoundTrip(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := pkiv1.Install(scheme); err != nil {
		t.Fatal(err)
	}
	codecs := serializer.NewCodecFactory(scheme)
	cases := []struct {
		name  string
		data  string
		check func(*testing.T, runtime.Object)
	}{
		{
			name: "Secret",
			data: `{"apiVersion":"pki.openshift.io/v1","kind":"SigningCert","spec":{"signingCertDefinitionRef":{"name":"signer"},"secretRef":{"name":"signer","namespace":"openshift-config"}}}`,
			check: func(t *testing.T, obj runtime.Object) {
				cert := obj.(*pkiv1.SigningCert)
				if cert.Spec.SecretRef == nil || *cert.Spec.SecretRef != (pkiv1.SecretReference{Name: "signer", Namespace: "openshift-config"}) {
					t.Fatalf("unexpected secret reference: %#v", cert.Spec.SecretRef)
				}
				copy := cert.DeepCopy()
				copy.Spec.SecretRef.Namespace = "other"
				if cert.Spec.SecretRef.Namespace != "openshift-config" {
					t.Fatal("deep copy aliases secret reference")
				}
			},
		},
		{
			name: "ConfigMap",
			data: `{"apiVersion":"pki.openshift.io/v1","kind":"CABundleDefinition","spec":{"configMapRef":{"name":"bundle","namespace":"openshift-config"}}}`,
			check: func(t *testing.T, obj runtime.Object) {
				bundle := obj.(*pkiv1.CABundleDefinition)
				if bundle.Spec.ConfigMapRef == nil || *bundle.Spec.ConfigMapRef != (pkiv1.ConfigMapReference{Name: "bundle", Namespace: "openshift-config"}) {
					t.Fatalf("unexpected configmap reference: %#v", bundle.Spec.ConfigMapRef)
				}
				copy := bundle.DeepCopy()
				copy.Spec.ConfigMapRef.Namespace = "other"
				if bundle.Spec.ConfigMapRef.Namespace != "openshift-config" {
					t.Fatal("deep copy aliases configmap reference")
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			obj, _, err := codecs.UniversalDeserializer().Decode([]byte(tc.data), nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := runtime.Encode(codecs.LegacyCodec(pkiv1.GroupVersion), obj)
			if err != nil {
				t.Fatal(err)
			}
			obj, _, err = codecs.UniversalDeserializer().Decode(encoded, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, obj)
		})
	}
}
