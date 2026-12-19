package manifestmerge

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/google/go-cmp/cmp"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/util/sets"

	"path/filepath"

	"github.com/openshift/api/tools/codegen/pkg/generation"
	"github.com/openshift/api/tools/codegen/pkg/utils"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	kerrors "k8s.io/apimachinery/pkg/util/errors"
	"k8s.io/apimachinery/pkg/util/managedfields"
	"k8s.io/klog/v2"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
	"k8s.io/utils/pointer"
	kyaml "sigs.k8s.io/yaml"
)

var (
	DefaultPayloadFeatureGatePath = filepath.Join("payload-manifests", "featuregates")

	allClusterProfiles = []string{
		"include.release.openshift.io/ibm-cloud-managed",
		"include.release.openshift.io/self-managed-high-availability",
	}
)

// Options contains the configuration required for the schemapatch generator.
type Options struct {
	// Disabled indicates whether the schemapatch generator is disabled or not.
	// This default to false as the schemapatch generator is enabled by default.
	Disabled bool

	// Verify determines whether the generator should verify the content instead
	// of updating the generated file.
	Verify bool

	// PayloadFeatureGatePath is a specified path for the featuregate CRD to inform whether particular
	// gates are off or on.
	// If not set, the default "payload-manifests/featuregates" is used.
	PayloadFeatureGatePath string
}

type versionedFilterKey struct {
	version        uint64
	clusterProfile string
	featureSet     string
}

// generator implements the generation.Generator interface.
// It is designed to generate schemapatch updates for a particular API group.
type generator struct {
	disabled               bool
	verify                 bool
	payloadFeatureGatePath string
	allKnownFeatureSets    sets.Set[string]
	targetVersions         []uint64
	versionedFilters       map[versionedFilterKey]ManifestFilter
}

// NewGenerator builds a new schemapatch generator.
func NewGenerator(opts Options) generation.Generator {
	payloadFeatureGatePath := DefaultPayloadFeatureGatePath
	if opts.PayloadFeatureGatePath != "" {
		payloadFeatureGatePath = opts.PayloadFeatureGatePath
	}

	allKnownFeatureSets, err := AllKnownFeatureSets(payloadFeatureGatePath)
	if err != nil {
		panic(err)
	}

	allVersionedFeatureSets, err := AllVersionedFeatureSets(payloadFeatureGatePath)
	if err != nil {
		panic(err)
	}

	targetVersions := knownVersionsFromFeatureSets(allVersionedFeatureSets)
	versionedFilters, err := buildVersionedFilters(allVersionedFeatureSets, targetVersions, allKnownFeatureSets)
	if err != nil {
		panic(err)
	}

	return &generator{
		disabled:               opts.Disabled,
		verify:                 opts.Verify,
		payloadFeatureGatePath: payloadFeatureGatePath,
		allKnownFeatureSets:    allKnownFeatureSets,
		targetVersions:         targetVersions,
		versionedFilters:       versionedFilters,
	}
}

func buildVersionedFilters(allVersioned []VersionedFeatureSet, targetVersions []uint64, allKnownFeatureSets sets.Set[string]) (map[versionedFilterKey]ManifestFilter, error) {
	filters := make(map[versionedFilterKey]ManifestFilter)

	for _, targetVersion := range targetVersions {
		for _, clusterProfile := range allClusterProfiles {
			clusterProfileShortName, err := utils.ClusterProfileToShortName(clusterProfile)
			if err != nil {
				return nil, fmt.Errorf("unrecognized clusterprofile name %q: %w", clusterProfile, err)
			}

			for _, featureSetName := range allKnownFeatureSets.UnsortedList() {
				key := versionedFilterKey{
					version:        targetVersion,
					clusterProfile: clusterProfile,
					featureSet:     featureSetName,
				}
				if featureSetName == "CustomNoUpgrade" {
					filters[key] = customNoUpgradeFilter(clusterProfile)
					continue
				}

				for _, vfs := range allVersioned {
					if vfs.VersionRange.Contains(targetVersion) && vfs.ClusterProfile == clusterProfileShortName && vfs.FeatureSet == featureSetName {
						filters[key] = versionedFeatureSetFilter(vfs.EnabledFeatureGates, clusterProfile, targetVersion)
						break
					}
				}
			}
		}
	}

	return filters, nil
}

// ApplyConfig creates returns a new generator based on the configuration passed.
// If the schemapatch configuration is empty, the existing generation is returned.
func (g *generator) ApplyConfig(config *generation.Config) generation.Generator {
	if config == nil || config.ManifestMerge == nil {
		return g
	}

	return &generator{
		disabled:               config.ManifestMerge.Disabled,
		verify:                 g.verify,
		payloadFeatureGatePath: g.payloadFeatureGatePath,
		allKnownFeatureSets:    g.allKnownFeatureSets,
		targetVersions:         g.targetVersions,
		versionedFilters:       g.versionedFilters,
	}
}

// Name returns the name of the generator.
func (g *generator) Name() string {
	return "manifestMerge"
}

// GenGroup runs the schemapatch generator against the given group context.
func (g *generator) GenGroup(groupCtx generation.APIGroupContext) ([]generation.Result, error) {
	if g.disabled {
		klog.V(2).Infof("Skipping %q for %s", g.Name(), groupCtx.Name)
		return nil, nil
	}

	errs := []error{}

	for _, version := range groupCtx.Versions {
		action := "Generating"
		if g.verify {
			action = "Verifying"
		}

		klog.Infof("%s %q for for %s/%s", action, g.Name(), groupCtx.Name, version.Name)

		if err := g.genGroupVersion(version); err != nil {
			errs = append(errs, fmt.Errorf("could not run %q generator for group/version %s/%s: %w", g.Name(), groupCtx.Name, version.Name, err))
		}
	}

	if len(errs) > 0 {
		return nil, kerrors.NewAggregate(errs)
	}

	return nil, nil
}

// genGroupVersion runs the manifestMerge generator against a particular version of the API group.
func (g *generator) genGroupVersion(version generation.APIVersionContext) error {
	errs := []error{}

	versionPath := version.Path
	resourcePaths := []string{}

	manualCRDOverridesPath := filepath.Join(versionPath, "manual-override-crd-manifests")
	byFeatureGatePath := filepath.Join(versionPath, "zz_generated.featuregated-crd-manifests")
	generatedOutputPath := filepath.Join(versionPath, "zz_generated.crd-manifests")

	possibleResources, err := os.ReadDir(byFeatureGatePath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, path := range possibleResources {
		if path.IsDir() {
			resourcePaths = append(resourcePaths, filepath.Join(byFeatureGatePath, path.Name()))
		}
	}

	allCRDsToRender := []crdForFeatureSet{}

	for _, resourcePath := range resourcePaths {
		// at this point we have a few paths.  In the end, we want to generate manifests for every (crd, clusterprofile, featureset) tuple.
		// a prefix can be specified to associate with an image that creates these, but we create one file each.
		// to start, we need to be able to diff the result against what we already have to do a meaningful review,
		// so to do this we'll allow an all the tuples to a single file option.
		crdName := filepath.Base(resourcePath)

		// allResourcePaths has our generated path and the manual overrides if they exist
		allResourcePaths := []string{resourcePath}
		manualCRDOverridesForCRDPath := filepath.Join(manualCRDOverridesPath, filepath.Base(resourcePath))
		if _, err := os.ReadDir(manualCRDOverridesForCRDPath); err == nil {
			allResourcePaths = append(allResourcePaths, manualCRDOverridesForCRDPath)
		}

		// again in the future we'll expand to clusterprofile, featureset tuples, but for now all clusterprofiles are considered combined
		// this assumption works for everything *except* for authentication.
		resultingCRDs := []crdForFeatureSet{}
		crdFilenamePattern := ""

		targetVersions := g.targetVersions

		loadedDirs, loadErrs := loadPartialManifestDirs(allResourcePaths)
		if len(loadErrs) > 0 {
			errs = append(errs, loadErrs...)
			continue
		}

		mergedBySelection := map[string]*unstructured.Unstructured{}

		for _, version := range targetVersions {
			for _, clusterProfile := range allClusterProfiles {
				for _, featureSetName := range g.allKnownFeatureSets.UnsortedList() {
					partialManifestFilter, ok := g.versionedFilters[versionedFilterKey{
						version:        version,
						clusterProfile: clusterProfile,
						featureSet:     featureSetName,
					}]
					if !ok {
						// Skip if no feature gate file found for this version/profile/featureset combination
						continue
					}

					selectedFiles, selectErrs := selectPertinentFilesInDirs(loadedDirs, partialManifestFilter)
					if len(selectErrs) > 0 {
						errs = append(errs, selectErrs...)
						continue
					}

					var resultingCRD *unstructured.Unstructured
					if len(selectedFiles) > 0 {
						cacheKey := selectionCacheKey(selectedFiles)
						if cached, ok := mergedBySelection[cacheKey]; ok {
							resultingCRD = cached.DeepCopy()
						} else {
							var mergeErrors []error
							resultingCRD, mergeErrors = mergePertinentFiles(selectedFiles)
							if len(mergeErrors) > 0 {
								errs = append(errs, mergeErrors...)
								continue
							}
							if resultingCRD != nil {
								mergedBySelection[cacheKey] = resultingCRD.DeepCopy()
							}
						}
					}

					// TODO the filename is carried on the CRD, need to work out how to clean up. probably easier once we have a dedicated directory
					if resultingCRD == nil { // this means we didn't find any file that matched the filter this is ok, we have nothing to do.
						unstructuredResultingCRD := &unstructured.Unstructured{}
						unstructuredResultingCRD.GetObjectKind().SetGroupVersionKind(apiextensionsv1.SchemeGroupVersion.WithKind("CustomResourceDefinition"))
						unstructuredResultingCRD.SetAnnotations(map[string]string{
							"CRDNotPresent": fmt.Sprintf("%d", rand.Int31()), // ensures they won't be equal
						})

						resultingCRDs = append(resultingCRDs, crdForFeatureSet{
							crd:            unstructuredResultingCRD,
							featureSet:     sets.New[string](featureSetName),
							clusterProfile: sets.New[string](clusterProfile),
							outputFile:     "",
							noData:         true,
							version:        sets.New[uint64](version),
						})
						continue
					}

					pluralCRDName, _, _ := unstructured.NestedString(resultingCRD.Object, "spec", "names", "plural")
					fileCVORunLevel := resultingCRD.GetAnnotations()["api.openshift.io/filename-cvo-runlevel"]
					fileOperatorName := resultingCRD.GetAnnotations()["api.openshift.io/filename-operator"]
					fileOperatorOrdering := resultingCRD.GetAnnotations()["api.openshift.io/filename-ordering"]
					outputFilePattern := ""
					switch {
					case len(fileCVORunLevel) > 0 && len(fileOperatorName) > 0 && len(fileOperatorOrdering) > 0:
						outputFilePattern = fmt.Sprintf("%s_%s_%s_%sMARKERS.crd.yaml", fileCVORunLevel, fileOperatorName, fileOperatorOrdering, pluralCRDName)
					case len(fileOperatorName) > 0 && len(fileOperatorOrdering) > 0:
						outputFilePattern = fmt.Sprintf("%s_%s_%sMARKERS.crd.yaml", fileOperatorName, fileOperatorOrdering, pluralCRDName)
					case len(fileOperatorName) > 0:
						outputFilePattern = fmt.Sprintf("%s_%sMARKERS.crd.yaml", fileOperatorName, pluralCRDName)
					case len(fileOperatorOrdering) > 0:
						outputFilePattern = fmt.Sprintf("%s_%sMARKERS.crd.yaml", fileOperatorOrdering, pluralCRDName)
					default:
						outputFilePattern = fmt.Sprintf("%sMARKERS.crd.yaml", pluralCRDName)
					}
					fileMarker := fmt.Sprintf("-v%d-%s-%s", version, clusterProfile, featureSetName)
					outputFileBaseName := strings.ReplaceAll(outputFilePattern, "MARKERS", fileMarker)

					if len(crdFilenamePattern) == 0 {
						crdFilenamePattern = outputFilePattern
					}
					if len(outputFileBaseName) == 0 {
						errs = append(errs, fmt.Errorf("crd %q needs '// +openshift:file-pattern=' %v", crdName, resultingCRD.GetAnnotations()))
						continue
					}

					resultingCRD.SetManagedFields(nil)

					annotations := resultingCRD.GetAnnotations()
					if annotations == nil {
						annotations = make(map[string]string)
					}

					for key := range annotations {
						if strings.HasPrefix(key, "api.openshift.io/filename") {
							delete(annotations, key)
						}
						if strings.HasPrefix(key, "feature-gate.release.openshift.io/") {
							delete(annotations, key)
						}
						if strings.HasPrefix(key, "include.release.openshift.io/") {
							delete(annotations, key)
						}
						if strings.HasPrefix(key, "partial-filename.release.openshift.io/") {
							delete(annotations, key)
						}
					}
					for key := range annotations {
						if strings.HasSuffix(key, "-") {
							toRemove := key[:len(key)-1]
							delete(annotations, toRemove)
							delete(annotations, key)
						}
					}
					resultingCRD.SetAnnotations(annotations)

					resultingCRDs = append(resultingCRDs, crdForFeatureSet{
						crd:            resultingCRD,
						featureSet:     sets.New[string](featureSetName),
						clusterProfile: sets.New[string](clusterProfile),
						version:        sets.New[uint64](version),
					})
				}
			}
		}

		// check to see if all the resultingCRDs are the same
		crdsToRender, err := getCRDsToRender(resultingCRDs, crdFilenamePattern, generatedOutputPath, g.allKnownFeatureSets, targetVersions)
		if err != nil {
			errs = append(errs, fmt.Errorf("crd %q failed to compute CRDs to render: %w", crdName, err))
			continue
		}
		allCRDsToRender = append(allCRDsToRender, crdsToRender...)
	}

	// write this doc.go out so we can vendor these directories and copy content
	depGoFilename := filepath.Join(generatedOutputPath, "doc.go")
	versionFromPath := filepath.Base(versionPath)
	groupFromPath := filepath.Base(filepath.Dir(versionPath))
	simplestGoFile := []byte(fmt.Sprintf("package %s_%s_crdmanifests\n", groupFromPath, versionFromPath))
	if !g.verify {
		if err := os.MkdirAll(generatedOutputPath, 0755); err != nil {
			errs = append(errs, fmt.Errorf("failed creating directory: %w", err))
			return kerrors.NewAggregate(errs)
		}
		if err := os.WriteFile(depGoFilename, simplestGoFile, 0644); err != nil {
			errs = append(errs, fmt.Errorf("unable to write dep file: %w", err))
			return kerrors.NewAggregate(errs)
		}
	} else {
		existingContent, err := os.ReadFile(depGoFilename)
		switch {
		case os.IsNotExist(err):
			errs = append(errs, fmt.Errorf("missing doc.go in %v: %w", depGoFilename, err))
		case err != nil:
			errs = append(errs, fmt.Errorf("unable to read dep file: %w", err))
		default:
			if !bytes.Equal(simplestGoFile, existingContent) {
				errs = append(errs, fmt.Errorf("%s content does not match: %v", simplestGoFile, cmp.Diff(simplestGoFile, existingContent)))
			}
		}
	}

	for _, resultingCRD := range allCRDsToRender {
		manifestData, err := kyaml.Marshal(resultingCRD.crd.Object)
		if err != nil {
			errs = append(errs, fmt.Errorf("could not encode file %s: %v", resultingCRD.outputFile, err))
			continue
		}

		if g.verify {
			existingBytes, err := os.ReadFile(resultingCRD.outputFile)
			if err != nil {
				errs = append(errs, fmt.Errorf("could not read file %s: %v", resultingCRD.outputFile, err))
				continue
			}
			if !bytes.Equal(manifestData, existingBytes) {
				diff := utils.Diff(existingBytes, manifestData, resultingCRD.outputFile)

				return fmt.Errorf("API schema for %s is out of date, please regenerate the API schema:\n%s", resultingCRD.outputFile, diff)
			}

			continue
		}

		if err := os.WriteFile(resultingCRD.outputFile, manifestData, 0644); err != nil {
			return fmt.Errorf("could not write manifest %s: %w", resultingCRD.outputFile, err)
		}
	}

	// remove extra content.
	outputResources, err := os.ReadDir(generatedOutputPath)
	switch {
	case g.verify && os.IsNotExist(err):
		// do nothing, may not be a failure if there's nothing to put here
	case err != nil:
		errs = append(errs, fmt.Errorf("failed to read generated output: %w", err))
	}
	for _, curr := range outputResources {
		if curr.IsDir() {
			errs = append(errs, fmt.Errorf("unexpected directory: %q", curr.Name()))
		}
		found := false
		for _, expectedCRD := range allCRDsToRender {
			filename := filepath.Base(expectedCRD.outputFile)
			if curr.Name() == filename {
				found = true
				break
			}
		}
		// always expect the doc.go
		if curr.Name() == "doc.go" {
			found = true
		}

		switch {
		case !found && g.verify:
			errs = append(errs, fmt.Errorf("need to remove: %q", curr.Name()))
		case !found && !g.verify:
			if err := os.Remove(filepath.Join(generatedOutputPath, curr.Name())); err != nil {
				errs = append(errs, fmt.Errorf("failed to remove: %q", curr.Name()))
			}
		}
	}

	return kerrors.NewAggregate(errs)
}

func getCRDsToRender(resultingCRDs []crdForFeatureSet, crdFilenamePattern, outputPath string, allPossibleFeatureSets sets.Set[string], targetVersions []uint64) ([]crdForFeatureSet, error) {
	allCRDsWithData := filterCRDs(resultingCRDs, &HasData{})
	allKnownClusterProfies := clusterProfilesFromCRDs(allCRDsWithData)
	allKnownFeatureSets := featureSetsFromCRDs(allCRDsWithData)
	allKnownFeatureSetsByClusterProfile := featureSetsFromCRDsByClusterProfile(allCRDsWithData, allKnownClusterProfies)

	// Merge CRDs by version.
	// If the data, featureset and clusterprofile are the same, merge the versions to eliminate that dimension
	// as much as possible.
	aggregatedByVersion := []crdForFeatureSet{}
	for _, crd := range allCRDsWithData {
		filtered := filterCRDs(allCRDsWithData, &AndCRDFilter{
			filters: []CRDFilter{
				&HasData{},
				&FeatureSetFilter{
					featureSetName: crd.featureSet,
				},
				&ClusterProfileFilter{
					clusterProfile: crd.clusterProfile,
				},
				&EqualData{
					data: crd.crd,
				},
			},
		})

		// Everything in filtered now has the same data, featureset and clusterprofile.
		// This means we can aggregate the versions.
		toWrite := crd.deepCopy()
		for _, curr := range filtered {
			toWrite.version.Insert(curr.version.UnsortedList()...)
		}

		if !hasMatchingCRD(aggregatedByVersion, *toWrite) {
			aggregatedByVersion = append(aggregatedByVersion, *toWrite)
		}
	}

	// Next aggregate by featureset.
	// If the data, version and clusterprofile are the same, merge the featuresets to eliminate that dimension
	// as much as possible.
	aggregatedByFeatureSet := []crdForFeatureSet{}
	for _, crd := range aggregatedByVersion {
		filtered := filterCRDs(aggregatedByVersion, &AndCRDFilter{
			filters: []CRDFilter{
				&HasData{},
				&ClusterProfileFilter{
					clusterProfile: crd.clusterProfile,
				},
				&VersionFilter{
					targetVersion: crd.version,
				},
				&EqualData{
					data: crd.crd,
				},
			},
		})

		// Everything in filtered now has the same data, version and clusterprofile.
		// This means we can aggregate the featuresets.
		toWrite := crd.deepCopy()
		for _, curr := range filtered {
			toWrite.featureSet.Insert(curr.featureSet.UnsortedList()...)
		}
		if !hasMatchingCRD(aggregatedByFeatureSet, *toWrite) {
			aggregatedByFeatureSet = append(aggregatedByFeatureSet, *toWrite)
		}
	}

	// Next aggregate by clusterprofile.
	// If the data, featureset and version are the same, merge the clusterprofiles to eliminate that dimension
	// as much as possible.
	aggregatedByClusterProfile := []crdForFeatureSet{}
	for _, crd := range aggregatedByFeatureSet {
		filtered := filterCRDs(aggregatedByFeatureSet, &AndCRDFilter{
			filters: []CRDFilter{
				&HasData{},
				&FeatureSetFilter{
					featureSetName: crd.featureSet,
				},
				&VersionFilter{
					targetVersion: crd.version,
				},
				&EqualData{
					data: crd.crd,
				},
			},
		})

		// Everything in filtered now has the same data, featureset and version.
		// This means we can aggregate the clusterprofiles.
		toWrite := crd.deepCopy()
		for _, curr := range filtered {
			toWrite.clusterProfile.Insert(curr.clusterProfile.UnsortedList()...)
		}
		if !hasMatchingCRD(aggregatedByClusterProfile, *toWrite) {
			aggregatedByClusterProfile = append(aggregatedByClusterProfile, *toWrite)
		}
	}

	crdsToWrite := []crdForFeatureSet{}

	for _, crd := range aggregatedByClusterProfile {
		nameComponents := []string{}

		allVersionsSame := crd.version.Equal(sets.New[uint64](targetVersions...))
		if len(crd.version) > 0 && !allVersionsSame {
			versions := crd.version.UnsortedList()
			slices.Sort(versions)
			nameComponents = append(nameComponents, VersionRange(versions).String())
		} else {
			crd.version = sets.New[uint64]()
		}

		allFeatureSetsSame := crd.featureSet.Equal(allKnownFeatureSets)
		allClusterProfilesSame := crd.clusterProfile.Equal(allKnownClusterProfies)

		if !allClusterProfilesSame {
			// In some cases, the feature sets are different across cluster profiles.
			// We might be able to optimise output for a particular cluster profile if the feature sets are the same
			// within the cluster profile.
			allFeatureSetsSame = true
			for _, clusterProfile := range crd.clusterProfile.UnsortedList() {
				allFeatureSetsSame = allFeatureSetsSame && crd.featureSet.Equal(allKnownFeatureSetsByClusterProfile[clusterProfile])
			}

		}

		ann := crd.crd.GetAnnotations()
		_, hasFeatureGateAnnotation := ann["release.openshift.io/feature-gate"]
		if hasFeatureGateAnnotation && allFeatureSetsSame {
			// If all feature sets represent the same data, and there is a feature gate annotation,
			// use this as the preferred way for the CVO to selectively apply the manifest.
			// Clear the feature set here so that manifests are not annotated with the feature set
			// as the two annotations are mutually exclusive..
			crd.featureSet = sets.New[string]()
		} else {
			// If the feature sets are different, then we must output multiple manifests based on the feature set differences.
			// The feature gate annotation (if present) would conflict with this so we must remove it.
			if ann != nil {
				delete(ann, "release.openshift.io/feature-gate")
			}
		}
		crd.crd.SetAnnotations(ann)

		if crd.featureSet.Equal(allPossibleFeatureSets) {
			// If the CRD covers all possible feature sets, then clear the feature set so we don't apply an annotation that is redundant.
			crd.featureSet = sets.New[string]()
		}

		switch {
		case allFeatureSetsSame && allClusterProfilesSame:
			crdFilename := getCRDFilename(crdFilenamePattern, nameComponents)
			crdFullPath := filepath.Join(outputPath, crdFilename)

			crdsToWrite = append(crdsToWrite, crdForFeatureSet{
				crd:            crd.crd.DeepCopy(),
				featureSet:     crd.featureSet,
				clusterProfile: crd.clusterProfile, // Write the clusterprofiles as these must be written to the annotations.
				version:        crd.version,
				outputFile:     crdFullPath,
			})
		case allFeatureSetsSame:
			for _, clusterProfile := range crd.clusterProfile.UnsortedList() {
				clusterProfileShortName, err := utils.ClusterProfileToShortName(clusterProfile)
				if err != nil {
					return nil, fmt.Errorf("unrecognized clusterprofile name %q: %w", clusterProfile, err)
				}
				nameComponents = append(nameComponents, clusterProfileShortName)
				crdFilename := getCRDFilename(crdFilenamePattern, nameComponents)
				crdFullPath := filepath.Join(outputPath, crdFilename)

				crdsToWrite = append(crdsToWrite, crdForFeatureSet{
					crd:            crd.crd.DeepCopy(),
					featureSet:     crd.featureSet,
					clusterProfile: sets.New[string](clusterProfile),
					version:        crd.version,
					outputFile:     crdFullPath,
				})
			}
		case allClusterProfilesSame:
			for _, featureSet := range crd.featureSet.UnsortedList() {
				nameComponents := append(nameComponents, featureSet)
				crdFilename := getCRDFilename(crdFilenamePattern, nameComponents)
				crdFullPath := filepath.Join(outputPath, crdFilename)
				crdsToWrite = append(crdsToWrite, crdForFeatureSet{
					crd:            crd.crd.DeepCopy(),
					featureSet:     sets.New[string](featureSet),
					clusterProfile: crd.clusterProfile, // Write the clusterprofiles as these must be written to the annotations.
					version:        crd.version,
					outputFile:     crdFullPath,
				})
			}
		default:
			for _, clusterProfile := range crd.clusterProfile.UnsortedList() {
				clusterProfileShortName, err := utils.ClusterProfileToShortName(clusterProfile)
				if err != nil {
					return nil, fmt.Errorf("unrecognized clusterprofile name %q: %w", clusterProfile, err)
				}

				for _, featureSet := range crd.featureSet.UnsortedList() {
					nameComponents := append(nameComponents, clusterProfileShortName, featureSet)
					crdFilename := getCRDFilename(crdFilenamePattern, nameComponents)
					crdFullPath := filepath.Join(outputPath, crdFilename)

					crdsToWrite = append(crdsToWrite, crdForFeatureSet{
						crd:            crd.crd.DeepCopy(),
						featureSet:     sets.New[string](featureSet),
						clusterProfile: sets.New[string](clusterProfile),
						version:        crd.version,
						outputFile:     crdFullPath,
					})
				}
			}
		}
	}

	for i := range crdsToWrite {
		annotations := crdsToWrite[i].crd.GetAnnotations()
		if annotations == nil {
			annotations = make(map[string]string)
		}
		for _, clusterProfile := range crdsToWrite[i].clusterProfile.UnsortedList() {
			annotations[clusterProfile] = "true"
		}

		if len(crdsToWrite[i].version) > 0 {
			versions := crdsToWrite[i].version.UnsortedList()
			slices.Sort(versions)

			versionStrings := []string{}
			for _, version := range versions {
				versionStrings = append(versionStrings, fmt.Sprintf("%d", version))
			}

			annotations["release.openshift.io/major-version"] = strings.Join(versionStrings, ",")
		}

		if len(crdsToWrite[i].featureSet) > 0 {
			featureSetStrings := []string{}
			for _, featureSet := range crdsToWrite[i].featureSet.UnsortedList() {
				featureSetStrings = append(featureSetStrings, featureSet)
			}
			slices.Sort(featureSetStrings)

			annotations["release.openshift.io/feature-set"] = strings.Join(featureSetStrings, ",")
		}

		crdsToWrite[i].crd.SetAnnotations(annotations)
	}

	return crdsToWrite, nil
}

func getCRDFilename(crdFilenamePattern string, nameComponents []string) string {
	if len(nameComponents) == 0 {
		return strings.ReplaceAll(crdFilenamePattern, "MARKERS", "")
	}
	return strings.ReplaceAll(crdFilenamePattern, "MARKERS", fmt.Sprintf("-%s", strings.Join(nameComponents, "-")))
}

func hasMatchingCRD(crds []crdForFeatureSet, crd crdForFeatureSet) bool {
	for _, curr := range crds {
		if equality.Semantic.DeepEqual(*curr.crd, *crd.crd) &&
			curr.featureSet.Equal(crd.featureSet) &&
			curr.clusterProfile.Equal(crd.clusterProfile) &&
			curr.version.Equal(crd.version) {
			return true
		}
	}

	return false
}

func clusterProfilesFromCRDs(resultingCRDs []crdForFeatureSet) sets.Set[string] {
	ret := sets.Set[string]{}
	for _, currCRD := range resultingCRDs {
		for _, clusterProfile := range currCRD.clusterProfile.UnsortedList() {
			ret.Insert(clusterProfile)
		}
	}

	return ret
}

func featureSetsFromCRDs(resultingCRDs []crdForFeatureSet) sets.Set[string] {
	ret := sets.Set[string]{}
	for _, currCRD := range resultingCRDs {
		for _, featureSet := range currCRD.featureSet.UnsortedList() {
			ret.Insert(featureSet)
		}
	}
	return ret
}

func featureSetsFromCRDsByClusterProfile(resultingCRDs []crdForFeatureSet, allKnownClusterProfiles sets.Set[string]) map[string]sets.Set[string] {
	ret := map[string]sets.Set[string]{}

	for _, clusterProfile := range allKnownClusterProfiles.UnsortedList() {
		ret[clusterProfile] = featureSetsFromCRDs(filterCRDs(resultingCRDs, &ClusterProfileFilter{clusterProfile: sets.New[string](clusterProfile)}))
	}

	return ret
}

func filterCRDs(resultingCRDs []crdForFeatureSet, filter CRDFilter) []crdForFeatureSet {
	ret := []crdForFeatureSet{}
	for i, currCRD := range resultingCRDs {
		if ok := filter.UseCRD(currCRD); ok {
			ret = append(ret, resultingCRDs[i])
		}
	}

	return ret
}

type crdForFeatureSet struct {
	crd            *unstructured.Unstructured
	featureSet     sets.Set[string]
	clusterProfile sets.Set[string]
	outputFile     string
	noData         bool
	version        sets.Set[uint64] // Major version for versioned generation
}

func (c *crdForFeatureSet) deepCopy() *crdForFeatureSet {
	return &crdForFeatureSet{
		crd:            c.crd.DeepCopy(),
		featureSet:     c.featureSet.Clone(),
		clusterProfile: c.clusterProfile.Clone(),
		outputFile:     c.outputFile,
		noData:         c.noData,
		version:        c.version.Clone(),
	}
}

type partialManifest struct {
	path string
	obj  *unstructured.Unstructured
}

func selectionCacheKey(files []partialManifest) string {
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.path
	}
	return strings.Join(paths, "\x00")
}

func loadPartialManifestDirs(resourcePaths []string) ([][]partialManifest, []error) {
	loaded := make([][]partialManifest, 0, len(resourcePaths))
	var errs []error

	for _, resourcePath := range resourcePaths {
		dirManifests, currErrs := loadPartialManifestDir(resourcePath)
		errs = append(errs, currErrs...)
		loaded = append(loaded, dirManifests)
	}

	return loaded, errs
}

func loadPartialManifestDir(resourcePath string) ([]partialManifest, []error) {
	partialManifestFiles, err := os.ReadDir(resourcePath)
	if err != nil {
		return nil, []error{err}
	}

	// Sort the manifests such that any combination of feature gates is applied after the gates that it combines.
	// This means that if we have a file that is "foo+bar" and a file that is "foo", the "foo+bar" file will be applied last.
	// This enables more specific handling for combinations of feature gates that affect the same field.
	slices.SortStableFunc(partialManifestFiles, func(a, b os.DirEntry) int {
		aBase := strings.TrimSuffix(filepath.Base(a.Name()), ".yaml")
		bBase := strings.TrimSuffix(filepath.Base(b.Name()), ".yaml")

		if strings.Contains(bBase, "+") && strings.Contains(bBase, aBase) {
			return -1
		}
		if strings.Contains(aBase, "+") && strings.Contains(aBase, bBase) {
			return 1
		}

		return strings.Compare(aBase, bBase)
	})

	loaded := make([]partialManifest, 0, len(partialManifestFiles))
	var errs []error
	for _, entry := range partialManifestFiles {
		path := filepath.Join(resourcePath, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			errs = append(errs, fmt.Errorf("could not read file %s: %w", path, err))
			continue
		}
		obj := &unstructured.Unstructured{Object: map[string]interface{}{}}
		if err := kyaml.Unmarshal(data, &obj.Object); err != nil {
			errs = append(errs, fmt.Errorf("could not unmarshal file %s: %w", path, err))
			continue
		}
		loaded = append(loaded, partialManifest{path: path, obj: obj})
	}

	return loaded, errs
}

// selectPertinentFilesInDirs selects the ordered list of partial manifests across loadedDirs
// that pass filter. If any directory yields no matching files, the accumulated selection is reset
// to empty, preserving the semantics where an unmatched override directory suppresses the CRD.
func selectPertinentFilesInDirs(loadedDirs [][]partialManifest, filter ManifestFilter) ([]partialManifest, []error) {
	var selected []partialManifest
	var errs []error

	for _, dirManifests := range loadedDirs {
		var dirFiles []partialManifest
		for _, m := range dirManifests {
			useManifest, err := filter.UseManifest(m.obj)
			if err != nil {
				errs = append(errs, fmt.Errorf("could not determine whether to use file %s: %w", m.path, err))
				continue
			}
			if !useManifest {
				continue
			}
			dirFiles = append(dirFiles, m)
		}
		if len(dirFiles) == 0 {
			selected = nil
			continue
		}
		selected = append(selected, dirFiles...)
	}

	return selected, errs
}

func mergePertinentFiles(files []partialManifest) (*unstructured.Unstructured, []error) {
	if len(files) == 0 {
		return nil, nil
	}

	unstructuredResultingCRD := &unstructured.Unstructured{}
	unstructuredResultingCRD.GetObjectKind().SetGroupVersionKind(apiextensionsv1.SchemeGroupVersion.WithKind("CustomResourceDefinition"))
	unstructuredResultingCRD.SetAnnotations(map[string]string{
		"api.openshift.io/merged-by-featuregates": "true",
	})

	var resultingCRD runtime.Object = unstructuredResultingCRD
	var errs []error

	for _, f := range files {
		newResult, err := mergeCRDObject(resultingCRD, f.obj, f.path)
		if err != nil {
			errs = append(errs, fmt.Errorf("error applying %q: %w", f.path, err))
			continue
		}

		// I added this to debug which files were being combined part way through the generation
		annotations := newResult.(*unstructured.Unstructured).GetAnnotations()
		annotations[fmt.Sprintf("partial-filename.release.openshift.io/%s", f.path)] = "true"
		newResult.(*unstructured.Unstructured).SetAnnotations(annotations)

		resultingCRD = newResult
	}

	return resultingCRD.(*unstructured.Unstructured), errs
}

func mergeCRD(obj runtime.Object, patchBytes []byte, fieldManager string) (runtime.Object, error) {
	patchObj := &unstructured.Unstructured{Object: map[string]interface{}{}}
	if err := kyaml.Unmarshal(patchBytes, &patchObj.Object); err != nil {
		return nil, fmt.Errorf("unable to unmarshal the patch: %w", err)
	}
	return mergeCRDObject(obj, patchObj, fieldManager)
}

func mergeCRDObject(obj runtime.Object, patchObj *unstructured.Unstructured, fieldManager string) (runtime.Object, error) {
	ssaFieldManager, err := getApplyFieldManager()
	if err != nil {
		return nil, err
	}

	serverSideApplyPatcher := &applyPatcher{
		patchObj: patchObj,
		options: &metav1.PatchOptions{
			Force:        pointer.BoolPtr(true),
			FieldManager: fieldManager,
		},
		fieldManager: ssaFieldManager,
	}

	ret := obj.DeepCopyObject()
	output, err := serverSideApplyPatcher.applyPatchToCurrentObject(ret)
	if err != nil {
		return nil, err
	}

	return output, nil
}

//go:embed crd-schema.json
var crdSchemaJSON []byte

var (
	schemaReadOnce sync.Once
	schemaReadErr  error
	schemaSchema   map[string]*spec.Schema
)

func getCRDSchema() (map[string]*spec.Schema, error) {
	schemaReadOnce.Do(func() {
		openapiV3CRD := &spec3.OpenAPI{}
		err := json.Unmarshal(crdSchemaJSON, openapiV3CRD)
		if err != nil {
			schemaReadErr = err
			return
		}
		schemaSchema = openapiV3CRD.Components.Schemas
	})
	return schemaSchema, schemaReadErr
}

var (
	fieldManagerOnce sync.Once
	fieldManagerErr  error
	fieldManagerRet  *managedfields.FieldManager
)

func getApplyFieldManager() (*managedfields.FieldManager, error) {
	openAPIModels, err := getCRDSchema()
	if err != nil {
		return nil, err
	}

	fieldManagerOnce.Do(func() {
		typeConverter, err := managedfields.NewTypeConverter(openAPIModels, false)
		if err != nil {
			fieldManagerErr = err
			return
		}
		fieldManager, err := managedfields.NewDefaultCRDFieldManager(
			typeConverter,
			noopConverter{},
			noopDefaulter{},
			noopCreator{},
			apiextensionsv1.SchemeGroupVersion.WithKind("CustomResourceDefinition"),
			apiextensionsv1.SchemeGroupVersion,
			"",
			nil,
		)
		if err != nil {
			fieldManagerErr = err
			return
		}
		fieldManagerRet = fieldManager
	})

	return fieldManagerRet, fieldManagerErr
}

type applyPatcher struct {
	patchObj     *unstructured.Unstructured
	options      *metav1.PatchOptions
	fieldManager *managedfields.FieldManager
}

func (p *applyPatcher) applyPatchToCurrentObject(obj runtime.Object) (runtime.Object, error) {
	force := false
	if p.options.Force != nil {
		force = *p.options.Force
	}
	if p.fieldManager == nil {
		panic("FieldManager must be installed to run apply")
	}

	obj, err := p.fieldManager.Apply(obj, p.patchObj.DeepCopy(), p.options.FieldManager, force)
	if err != nil {
		return obj, err
	}

	return obj, nil
}

func readCRDYaml(data []byte) (*unstructured.Unstructured, error) {
	json, err := kyaml.YAMLToJSON(data)
	if err != nil {
		json = data
	}
	obj, err := runtime.Decode(unstructured.UnstructuredJSONScheme, json)
	if err != nil {
		return nil, err
	}

	return obj.(*unstructured.Unstructured), nil
}
