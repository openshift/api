package tests

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/envtest/komega"
)

var _ = Describe("ImageRegistry Config storage merge-patch validation", Ordered, func() {
	const crdFilename = "../imageregistry/v1/zz_generated.crd-manifests/00_configs.crd.yaml"

	var (
		crdOptions envtest.CRDInstallOptions
		crd        *apiextensionsv1.CustomResourceDefinition
	)

	BeforeEach(OncePerOrdered, func() {
		Expect(k8sClient).ToNot(BeNil(), "Kubernetes client is not initialised")

		baseCRD, err := loadCRDFromFile(crdFilename)
		Expect(err).ToNot(HaveOccurred())

		crdOptions = envtest.CRDInstallOptions{
			CRDs: []*apiextensionsv1.CustomResourceDefinition{
				baseCRD.DeepCopy(),
			},
		}

		crds, err := envtest.InstallCRDs(cfg, crdOptions)
		Expect(err).ToNot(HaveOccurred())
		Expect(crds).To(HaveLen(1))
		crd = crds[0]
		Expect(envtest.WaitForCRDs(cfg, crds, crdOptions)).To(Succeed())
	})

	AfterEach(func() {
		for _, u := range newUnstructuredsFor(crd) {
			Expect(k8sClient.DeleteAllOf(ctx, u, client.InNamespace("default"))).To(Succeed())
		}
	})

	AfterEach(OncePerOrdered, func() {
		Expect(envtest.UninstallCRDs(cfg, crdOptions)).ToNot(HaveOccurred())
		Eventually(komega.Get(crd), timeout).Should(Not(Succeed()))
	})

	It("rejects a merge patch that adds pvc while emptyDir remains and leaves storage unchanged", func() {
		obj := &unstructured.Unstructured{
			Object: map[string]interface{}{
				"apiVersion": "imageregistry.operator.openshift.io/v1",
				"kind":       "Config",
				"metadata": map[string]interface{}{
					"generateName": "test-",
				},
				"spec": map[string]interface{}{
					"replicas": int64(1),
					"storage": map[string]interface{}{
						"emptyDir": map[string]interface{}{},
					},
				},
			},
		}

		Expect(k8sClient.Create(ctx, obj)).To(Succeed())

		baseline := &unstructured.Unstructured{}
		baseline.SetGroupVersionKind(obj.GroupVersionKind())
		Expect(k8sClient.Get(ctx, objectKey(obj), baseline)).To(Succeed())
		baselineStorage, found, err := unstructured.NestedMap(baseline.Object, "spec", "storage")
		Expect(err).ToNot(HaveOccurred())
		Expect(found).To(BeTrue())

		patch := []byte(`{"spec":{"storage":{"pvc":{"claim":"registry-validation-repro"}}}}`)
		err = k8sClient.Patch(ctx, obj, client.RawPatch(types.MergePatchType, patch))
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue(), "expected Invalid status, got: %v", err)
		Expect(err.Error()).To(ContainSubstring("spec.storage"))
		Expect(err.Error()).To(ContainSubstring("at most one backend may be set; found emptyDir pvc"))

		got := &unstructured.Unstructured{}
		got.SetGroupVersionKind(obj.GroupVersionKind())
		Expect(k8sClient.Get(ctx, objectKey(obj), got)).To(Succeed())
		gotStorage, found, err := unstructured.NestedMap(got.Object, "spec", "storage")
		Expect(err).ToNot(HaveOccurred())
		Expect(found).To(BeTrue())

		baselineJSON, err := json.Marshal(baselineStorage)
		Expect(err).ToNot(HaveOccurred())
		gotJSON, err := json.Marshal(gotStorage)
		Expect(err).ToNot(HaveOccurred())
		Expect(gotJSON).To(MatchJSON(baselineJSON))
	})

	It("accepts a merge patch that clears emptyDir and sets pvc", func() {
		obj := &unstructured.Unstructured{
			Object: map[string]interface{}{
				"apiVersion": "imageregistry.operator.openshift.io/v1",
				"kind":       "Config",
				"metadata": map[string]interface{}{
					"generateName": "test-",
				},
				"spec": map[string]interface{}{
					"replicas": int64(1),
					"storage": map[string]interface{}{
						"emptyDir": map[string]interface{}{},
					},
				},
			},
		}

		Expect(k8sClient.Create(ctx, obj)).To(Succeed())

		patch := []byte(`{"spec":{"storage":{"emptyDir":null,"pvc":{"claim":"registry"}}}}`)
		Expect(k8sClient.Patch(ctx, obj, client.RawPatch(types.MergePatchType, patch))).To(Succeed())

		got := &unstructured.Unstructured{}
		got.SetGroupVersionKind(obj.GroupVersionKind())
		Expect(k8sClient.Get(ctx, objectKey(obj), got)).To(Succeed())

		storage, found, err := unstructured.NestedMap(got.Object, "spec", "storage")
		Expect(err).ToNot(HaveOccurred())
		Expect(found).To(BeTrue())
		_, hasEmptyDir := storage["emptyDir"]
		Expect(hasEmptyDir).To(BeFalse())
		claim, found, err := unstructured.NestedString(got.Object, "spec", "storage", "pvc", "claim")
		Expect(err).ToNot(HaveOccurred())
		Expect(found).To(BeTrue())
		Expect(claim).To(Equal("registry"))
	})
})
