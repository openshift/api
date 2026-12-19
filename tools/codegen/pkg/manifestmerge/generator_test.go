package manifestmerge

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/openshift/api/tools/codegen/pkg/generation"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/sets"
	kyaml "sigs.k8s.io/yaml"
)

func Test_mergeCRD2(t *testing.T) {
	type args struct {
		obj   *unstructured.Unstructured
		patch []byte
	}
	tests := []struct {
		name string
		args args
		want []byte
	}{
		{
			name: "version-overlay",
			args: args{
				obj:   readCRDYamlOrDie(t, "testdata/field-overlay/01.yaml"),
				patch: readFileOrDie(t, "testdata/field-overlay/02.yaml"),
			},
			want: readFileOrDie(t, "testdata/field-overlay/expected-01-first.yaml"),
		},
		{
			name: "version-invert",
			args: args{
				obj:   readCRDYamlOrDie(t, "testdata/field-overlay/02.yaml"),
				patch: readFileOrDie(t, "testdata/field-overlay/01.yaml"),
			},
			want: readFileOrDie(t, "testdata/field-overlay/expected-02-first.yaml"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Skip("left these for convenience, but the field manager time needs to be stripped")
			if got, _ := mergeCRD(tt.args.obj, tt.args.patch, "field-manager-a"); !reflect.DeepEqual(got, tt.want) {
				asMap := got.(*unstructured.Unstructured).Object
				outBytes, err := kyaml.Marshal(asMap)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(outBytes, tt.want) {
					t.Errorf("%v", string(outBytes))
				}
			}
		})
	}
}

func readCRDYamlOrDie(t *testing.T, path string) *unstructured.Unstructured {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	ret, err := readCRDYaml(data)
	if err != nil {
		t.Fatal(err)
	}
	return ret
}

func readFileOrDie(t *testing.T, path string) []byte {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestGenGroupDoesNotProcessSiblingVersions(t *testing.T) {
	tmpDir := t.TempDir()

	featureGateDir := filepath.Join(tmpDir, "featuregates")
	if err := os.MkdirAll(featureGateDir, 0755); err != nil {
		t.Fatal(err)
	}

	featureGateYAML := `apiVersion: config.openshift.io/v1
kind: FeatureGate
metadata:
  name: cluster
  annotations:
    include.release.openshift.io/self-managed-high-availability: "false-except-for-the-config-operator"
    release.openshift.io/feature-set: "Default"
    release.openshift.io/major-version: "4"
spec: {}
status:
  featureGates:
  - enabled: []
    disabled: []
`
	if err := os.WriteFile(filepath.Join(featureGateDir, "featureGate-4-SelfManagedHA-Default.yaml"), []byte(featureGateYAML), 0644); err != nil {
		t.Fatal(err)
	}

	writeMinimalCRD := func(versionPath, plural, kind, version string) {
		t.Helper()
		dir := filepath.Join(versionPath, "zz_generated.featuregated-crd-manifests", plural+".test.openshift.io")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		crdYAML := `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: ` + plural + `.test.openshift.io
  annotations:
    api.openshift.io/filename-cvo-runlevel: "0000_10"
    api.openshift.io/filename-operator: test-operator
    api.openshift.io/filename-ordering: "01"
spec:
  group: test.openshift.io
  names:
    kind: ` + kind + `
    listKind: ` + kind + `List
    plural: ` + plural + `
    singular: ` + strings.ToLower(kind) + `
  scope: Cluster
  versions:
  - name: ` + version + `
    served: true
    storage: true
    schema:
      openAPIV3Schema:
        type: object
`
		if err := os.WriteFile(filepath.Join(dir, "AAA_ungated.yaml"), []byte(crdYAML), 0644); err != nil {
			t.Fatal(err)
		}
	}

	v1Path := filepath.Join(tmpDir, "testgroup", "v1")
	v1alpha1Path := filepath.Join(tmpDir, "testgroup", "v1alpha1")
	writeMinimalCRD(v1Path, "widgets", "Widget", "v1")
	writeMinimalCRD(v1alpha1Path, "gadgets", "Gadget", "v1alpha1")

	groupCtx := generation.APIGroupContext{
		Name: "test.openshift.io",
		Versions: []generation.APIVersionContext{
			{Name: "v1", Path: v1Path},
			{Name: "v1alpha1", Path: v1alpha1Path},
		},
	}

	// First generate manifests for both versions so we have a valid baseline.
	gen := NewGenerator(Options{PayloadFeatureGatePath: featureGateDir})
	if _, err := gen.GenGroup(groupCtx); err != nil {
		t.Fatalf("unexpected error generating group: %v", err)
	}

	// Corrupt only v1alpha1's generated doc.go and run verify across both versions.
	// If genGroupVersion iterated over sibling versionPaths, v1 would also fail
	// with v1alpha1's verification error.
	if err := os.WriteFile(filepath.Join(v1alpha1Path, "zz_generated.crd-manifests", "doc.go"), []byte("package wrong\n"), 0644); err != nil {
		t.Fatal(err)
	}

	verifier := NewGenerator(Options{
		PayloadFeatureGatePath: featureGateDir,
		Verify:                 true,
	})
	_, err := verifier.GenGroup(groupCtx)
	if err == nil {
		t.Fatalf("expected verification error for v1alpha1, got nil")
	}
	errMsg := err.Error()
	if !strings.Contains(errMsg, "test.openshift.io/v1alpha1") {
		t.Errorf("expected verification error to mention test.openshift.io/v1alpha1, got: %s", errMsg)
	}
	if strings.Contains(errMsg, "test.openshift.io/v1:") {
		t.Errorf("unexpected verification error attributed to sibling version test.openshift.io/v1: %s", errMsg)
	}
}

func TestSelectPertinentFilesInDirsEmptyOverrideResetsSelection(t *testing.T) {
	tmpDir := t.TempDir()
	baseDir := filepath.Join(tmpDir, "base")
	overrideDir := filepath.Join(tmpDir, "override")
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(overrideDir, 0755); err != nil {
		t.Fatal(err)
	}

	ungatedYAML := `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: widgets.test.openshift.io
`
	selfManagedOnlyYAML := `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: widgets.test.openshift.io
  annotations:
    include.release.openshift.io/self-managed-high-availability: "true"
`
	if err := os.WriteFile(filepath.Join(baseDir, "AAA_ungated.yaml"), []byte(ungatedYAML), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(overrideDir, "SelfManagedHA.yaml"), []byte(selfManagedOnlyYAML), 0644); err != nil {
		t.Fatal(err)
	}

	loadedDirs, errs := loadPartialManifestDirs([]string{baseDir, overrideDir})
	if len(errs) > 0 {
		t.Fatalf("unexpected load errors: %v", errs)
	}

	// On Hypershift, baseDir matches AAA_ungated.yaml but overrideDir matches nothing,
	// which must suppress the CRD (return empty selection).
	hypershiftFilter := &ClusterProfileFilter{
		clusterProfile: sets.New[string]("include.release.openshift.io/ibm-cloud-managed"),
	}
	selected, errs := selectPertinentFilesInDirs(loadedDirs, hypershiftFilter)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if len(selected) != 0 {
		t.Fatalf("expected empty selection when override dir matches nothing, got %d files", len(selected))
	}

	// On SelfManagedHA, both directories match and must be returned in order.
	selfManagedFilter := &ClusterProfileFilter{
		clusterProfile: sets.New[string]("include.release.openshift.io/self-managed-high-availability"),
	}
	selected, errs = selectPertinentFilesInDirs(loadedDirs, selfManagedFilter)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if len(selected) != 2 {
		t.Fatalf("expected 2 files, got %d", len(selected))
	}
	if filepath.Base(selected[0].path) != "AAA_ungated.yaml" || filepath.Base(selected[1].path) != "SelfManagedHA.yaml" {
		t.Errorf("unexpected file order: %s, %s", selected[0].path, selected[1].path)
	}
}
