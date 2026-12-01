package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"k8s.io/apimachinery/pkg/util/sets"

	"github.com/openshift/api/tools/codegen/pkg/sippy"
	"github.com/openshift/api/tools/codegen/pkg/utils"
)

type FeatureGateTestAnalyzerOptions struct {
	In     io.Reader
	Out    io.Writer
	ErrOut io.Writer

	CurrentFeatureSetDir  string
	PreviousFeatureSetDir string
	OutputDir             string
}

func NewFeatureGateTestAnalyzerOptions(in io.Reader, out, errOut io.Writer) *FeatureGateTestAnalyzerOptions {
	return &FeatureGateTestAnalyzerOptions{
		In:                    in,
		Out:                   out,
		ErrOut:                errOut,
		CurrentFeatureSetDir:  filepath.Join("payload-manifests", "featuregates"),
		PreviousFeatureSetDir: filepath.Join("_tmp", "previous-openshift-api", "payload-manifests", "featuregates"),
	}
}

func NewFeatureGateTestAnalyzerFlagsCommand(in io.Reader, out, errOut io.Writer) *cobra.Command {
	o := NewFeatureGateTestAnalyzerOptions(in, out, errOut)

	cmd := &cobra.Command{
		Use:   "featuregate-test-analyzer",
		Short: "featuregate-test-analyzer checks recently promoted FeatureGates against Sippy's feature gate promotion analysis.",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancelFn := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancelFn()

			if err := o.Complete(); err != nil {
				return err
			}

			if err := o.Validate(); err != nil {
				return err
			}

			return o.Run(ctx)
		},
	}
	o.AddFlags(cmd.Flags())

	return cmd
}

func (o *FeatureGateTestAnalyzerOptions) Validate() error {
	if len(o.CurrentFeatureSetDir) == 0 {
		return fmt.Errorf("--featureset-manifest-path is required")
	}
	if len(o.PreviousFeatureSetDir) == 0 {
		return fmt.Errorf("--previous-featureset-manifest-path is required")
	}
	if _, err := os.ReadDir(o.CurrentFeatureSetDir); err != nil {
		return fmt.Errorf("--featureset-manifest-path cannot be read: %w", err)
	}
	if _, err := os.ReadDir(o.PreviousFeatureSetDir); err != nil {
		return fmt.Errorf("--previous-featureset-manifest-path cannot be read: %w", err)
	}

	return nil
}

func (o *FeatureGateTestAnalyzerOptions) Complete() error {
	artifactDir := os.Getenv("ARTIFACT_DIR")
	if len(artifactDir) > 0 {
		o.OutputDir = artifactDir
	}

	return nil
}

func (o *FeatureGateTestAnalyzerOptions) AddFlags(flags *pflag.FlagSet) {
	flags.StringVar(&o.CurrentFeatureSetDir, "featureset-manifest-path", o.CurrentFeatureSetDir, "path to directory containing the FeatureGate YAMLs for each FeatureGateTestAnalyzer,ClusterProfile tuple.")
	flags.StringVar(&o.PreviousFeatureSetDir, "previous-featureset-manifest-path", o.PreviousFeatureSetDir, "path to directory containing the OLD FeatureGate YAMLs for each FeatureGateTestAnalyzer,ClusterProfile tuple.")
}

func init() {
	rootCmd.AddCommand(NewFeatureGateTestAnalyzerFlagsCommand(os.Stdin, os.Stdout, os.Stderr))
}

func (o *FeatureGateTestAnalyzerOptions) Run(ctx context.Context) error {
	allCurrentClusterProfiles, _, _, currentByClusterProfileByFeatureSetTestAnalyzer, err := readFeatureGate(ctx, o.CurrentFeatureSetDir)
	if err != nil {
		return err
	}
	_, _, _, previousByClusterProfileByFeatureSetTestAnalyzer, err := readFeatureGate(ctx, o.PreviousFeatureSetDir)
	if err != nil {
		return err
	}

	recentlyEnabledFeatureGatesToClusterProfiles := diffRecentlyEnabledFeatureGates(
		allCurrentClusterProfiles,
		currentByClusterProfileByFeatureSetTestAnalyzer,
		previousByClusterProfileByFeatureSetTestAnalyzer)

	md := utils.NewMarkdown("FeatureGate Promotion Summary")

	if len(recentlyEnabledFeatureGatesToClusterProfiles) == 0 {
		md.Textf("No new Default FeatureGates found.\n")
		fmt.Fprintf(o.Out, "No new Default FeatureGates found.\n")
	}

	client := sippy.NewClient()

	release, err := getRelease(ctx, client)
	if err != nil {
		return fmt.Errorf("couldn't determine release version: %w", err)
	}

	featureGateHTMLData := []utils.HTMLFeatureGate{}
	errs := []error{}
	for _, enabledFeatureGate := range sets.List(sets.KeySet(recentlyEnabledFeatureGatesToClusterProfiles)) {
		clusterProfiles := recentlyEnabledFeatureGatesToClusterProfiles[enabledFeatureGate]
		fmt.Fprintf(o.Out, "Querying Sippy promotion analysis for feature gate %q in release %s\n", enabledFeatureGate, release)

		report, err := sippy.FetchFeatureGateReport(ctx, client, sippy.DefaultBaseURL, release, enabledFeatureGate)
		if err != nil {
			return err
		}

		verdict := classifyPromotion(report)

		writePromotionMarkdown(md, o.Out, report, verdict, clusterProfiles)

		// Only blocking errors fail the job; warnings never do.
		errs = append(errs, verdict.BlockingErrors...)
		featureGateHTMLData = append(featureGateHTMLData, buildHTMLFeatureGate(report, verdict))
	}

	if err := writeArtifacts(o.OutputDir, md.ExactBytes(), featureGateHTMLData); err != nil {
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}

// diffRecentlyEnabledFeatureGates compares the current and previous FeatureGate
// manifests and returns, for each feature gate that went from disabled to
// enabled in the Default feature set, the set of cluster profiles where the
// change happened.
func diffRecentlyEnabledFeatureGates(
	allCurrentClusterProfiles sets.String,
	currentByClusterProfileByFeatureSetTestAnalyzer map[string]map[string]*featureGateInfo,
	previousByClusterProfileByFeatureSetTestAnalyzer map[string]map[string]*featureGateInfo,
) map[string]sets.Set[string] {
	recentlyEnabledFeatureGatesToClusterProfiles := map[string]sets.Set[string]{}

	for _, clusterProfile := range allCurrentClusterProfiles.List() {
		// we only need to check test coverage for current cluster profiles
		currentByFeatureSet := currentByClusterProfileByFeatureSetTestAnalyzer[clusterProfile]
		currentDefaultFeatureGateInfo := currentByFeatureSet["Default"]

		var previousDefaultFeatureGateInfo *featureGateInfo
		if previousByFeatureSet, ok := previousByClusterProfileByFeatureSetTestAnalyzer[clusterProfile]; ok {
			previousDefaultFeatureGateInfo = previousByFeatureSet["Default"]
		}

		currentFeatureGateNames := sets.StringKeySet(currentDefaultFeatureGateInfo.allFeatureGates)
		for _, featureGateName := range currentFeatureGateNames.List() {
			currentFeatureGateEnabled := currentDefaultFeatureGateInfo.allFeatureGates[featureGateName]
			if !currentFeatureGateEnabled {
				continue
			}

			previousFeatureGateEnabled := false
			if previousDefaultFeatureGateInfo != nil {
				previousFeatureGateEnabled = previousDefaultFeatureGateInfo.allFeatureGates[featureGateName]
			}
			if currentFeatureGateEnabled == previousFeatureGateEnabled {
				continue
			}

			// we've gone from false to true.
			if _, ok := recentlyEnabledFeatureGatesToClusterProfiles[featureGateName]; !ok {
				recentlyEnabledFeatureGatesToClusterProfiles[featureGateName] = sets.Set[string]{}
			}
			recentlyEnabledFeatureGatesToClusterProfiles[featureGateName].Insert(clusterProfile)
		}
	}

	return recentlyEnabledFeatureGatesToClusterProfiles
}

// promotionVerdict is the outcome of evaluating a Sippy feature gate report:
// whether the testing is sufficient, the message to surface, the blocking
// errors that fail the job, and the non-blocking warnings that do not.
type promotionVerdict struct {
	Sufficient     bool
	Message        string
	BlockingErrors []error
	Warnings       []string
}

// classifyPromotion turns Sippy's promotion analysis into a verdict. The
// policy is deliberately thin: Sippy owns the analysis, so we trust its
// sufficiency flag and surface its errors and warnings verbatim.
func classifyPromotion(report *sippy.FeatureGateReport) promotionVerdict {
	featureGate := report.FeatureGate

	if report.Promotion == nil {
		return promotionVerdict{
			Sufficient: false,
			Message:    fmt.Sprintf("INSUFFICIENT CI testing for %q.", featureGate),
			BlockingErrors: []error{
				fmt.Errorf("%s: sippy returned no promotion analysis for release %q", featureGate, report.Release),
			},
		}
	}

	promotion := report.Promotion

	if promotion.Sufficient {
		if len(promotion.Warnings) == 0 {
			return promotionVerdict{
				Sufficient: true,
				Message:    fmt.Sprintf("Sufficient CI testing for %q.", featureGate),
			}
		}
		return promotionVerdict{
			Sufficient: true,
			Message:    fmt.Sprintf("CI testing issues found for %q (non-blocking warnings).", featureGate),
			Warnings:   promotion.Warnings,
		}
	}

	blockingErrors := make([]error, 0, len(promotion.Errors))
	for _, promotionError := range promotion.Errors {
		blockingErrors = append(blockingErrors, fmt.Errorf("%s: %s", featureGate, promotionError))
	}
	if len(blockingErrors) == 0 {
		// Defensive: Sippy marked the promotion insufficient without detailing
		// why. Fail with a generic message rather than silently passing.
		blockingErrors = append(blockingErrors, fmt.Errorf("%s: promotion analysis marked insufficient with no error details", featureGate))
	}

	return promotionVerdict{
		Sufficient:     false,
		Message:        fmt.Sprintf("INSUFFICIENT CI testing for %q.", featureGate),
		BlockingErrors: blockingErrors,
		Warnings:       promotion.Warnings,
	}
}

// writePromotionMarkdown renders a feature gate's promotion verdict to the
// summary markdown and prints the verdict message to out.
func writePromotionMarkdown(md *utils.Markdown, out io.Writer, report *sippy.FeatureGateReport, verdict promotionVerdict, clusterProfiles sets.Set[string]) {
	md.Title(1, report.FeatureGate)

	if len(clusterProfiles) > 0 {
		md.Textf("Promoted to Default in: %s\n", strings.Join(sets.List(clusterProfiles), ", "))
	}

	fmt.Fprintf(out, "%s\n", verdict.Message)
	md.Textf("%s\n", verdict.Message)

	if len(report.Links.UIDetail) > 0 {
		md.Textf("Sippy promotion analysis: %s\n", report.Links.UIDetail)
	}

	if len(verdict.Warnings) > 0 {
		md.Textf("**Non-blocking warnings:**\n")
		for _, warning := range verdict.Warnings {
			md.Textf("  - %s\n", warning)
		}
	}

	if len(verdict.BlockingErrors) > 0 {
		md.Textf("**Blocking errors:**\n")
		for _, blockingError := range verdict.BlockingErrors {
			md.Textf("  - %s\n", blockingError.Error())
		}
	}
}

// buildHTMLFeatureGate converts a promotion verdict into the data for the
// HTML summary report. The verdict message is rendered verbatim; the alert
// style reflects the outcome: danger when insufficient, warning when the only
// issues are non-blocking warnings, success otherwise.
func buildHTMLFeatureGate(report *sippy.FeatureGateReport, verdict promotionVerdict) utils.HTMLFeatureGate {
	alertClass := "alert-success"
	switch {
	case !verdict.Sufficient:
		alertClass = "alert-danger"
	case len(verdict.Warnings) > 0:
		alertClass = "alert-warning"
	}

	blockingErrors := make([]string, 0, len(verdict.BlockingErrors))
	for _, blockingError := range verdict.BlockingErrors {
		blockingErrors = append(blockingErrors, blockingError.Error())
	}

	return utils.HTMLFeatureGate{
		Name:        report.FeatureGate,
		Message:     verdict.Message,
		AlertClass:  alertClass,
		Errors:      blockingErrors,
		Warnings:    verdict.Warnings,
		UIDetailURL: report.Links.UIDetail,
	}
}

// writeArtifacts writes the markdown and HTML promotion summaries to
// outputDir. It is a no-op when outputDir is empty.
func writeArtifacts(outputDir string, markdownBytes []byte, featureGateHTMLData []utils.HTMLFeatureGate) error {
	if len(outputDir) == 0 {
		return nil
	}

	errs := []error{}

	filename := filepath.Join(outputDir, "feature-promotion-summary.md")
	if err := os.WriteFile(filename, markdownBytes, 0o644); err != nil {
		errs = append(errs, err)
	}

	htmlFilename := filepath.Join(outputDir, "feature-promotion-summary.html")
	if err := writeHTMLFromTemplate(htmlFilename, featureGateHTMLData); err != nil {
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}

func writeHTMLFromTemplate(filename string, featureGateHTMLData []utils.HTMLFeatureGate) error {
	data := utils.HTMLTemplateData{
		FeatureGates: featureGateHTMLData,
	}

	tmpl, err := template.New("report").Parse(utils.HTMLTemplateSrc)
	if err != nil {
		return fmt.Errorf("error parsing HTML template: %w", err)
	}

	f, err := os.Create(filename)
	if err != nil {
		return fmt.Errorf("error creating HTML file: %w", err)
	}
	defer f.Close()

	if err := tmpl.Execute(f, data); err != nil {
		return fmt.Errorf("error executing HTML template: %w", err)
	}

	return nil
}

// flexibleDateTime wraps time.Time so that JSON values can be decoded from
// either an RFC 3339 timestamp (e.g. "2018-07-11T00:00:00Z") or a bare
// date-only string (e.g. "2018-07-11"). The Sippy /api/releases endpoint
// switched the development_start and ga fields from RFC 3339 timestamps to
// bare dates; supporting both keeps this tool compatible with old and new
// responses.
type flexibleDateTime struct {
	time.Time
}

// UnmarshalJSON decodes the JSON value into the wrapped time.Time, trying the
// RFC 3339 layout first and falling back to the date-only layout ("2006-01-02").
func (f *flexibleDateTime) UnmarshalJSON(data []byte) error {
	s := strings.Trim(string(data), `"`)
	if s == "" || s == "null" {
		return nil
	}

	if t, err := time.Parse(time.RFC3339, s); err == nil {
		f.Time = t
		return nil
	}

	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return fmt.Errorf("cannot parse %q as RFC 3339 or date-only (2006-01-02): %w", s, err)
	}

	f.Time = t
	return nil
}

// getLatestRelease returns the latest release from Sippy.
func getLatestRelease(ctx context.Context, client *http.Client, baseURL string) (string, error) {
	releaseAPI := fmt.Sprintf("%s/api/releases", strings.TrimSuffix(baseURL, "/"))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseAPI, nil)
	if err != nil {
		return "", fmt.Errorf("error creating request for API: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("error fetching data from API: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("error reading response body: %v", err)
	}

	var result struct {
		ReleaseAttrs map[string]struct {
			DevelopmentStart *flexibleDateTime `json:"development_start,omitempty"`
			Product          string            `json:"product,omitempty"`
		} `json:"release_attrs,omitempty"`
	}

	err = json.Unmarshal(body, &result)
	if err != nil {
		return "", fmt.Errorf("error unmarshalling JSON: %v", err)
	}

	latestRelease := ""
	latestReleaseStart := time.Time{}

	for release, releaseAttrs := range result.ReleaseAttrs {
		if releaseAttrs.Product != "OCP" {
			// We only want to consider OCP releases.
			continue
		}

		if releaseAttrs.DevelopmentStart != nil && !releaseAttrs.DevelopmentStart.Time.IsZero() && time.Now().Before(releaseAttrs.DevelopmentStart.Time) {
			// We only want to consider releases that have started development.
			continue
		}

		if releaseAttrs.DevelopmentStart != nil && !releaseAttrs.DevelopmentStart.Time.IsZero() && releaseAttrs.DevelopmentStart.Time.After(latestReleaseStart) {
			latestRelease = release
			latestReleaseStart = releaseAttrs.DevelopmentStart.Time
		}
	}

	if latestRelease == "" {
		return "", fmt.Errorf("no valid development releases found")
	}

	return latestRelease, nil
}

func getRelease(ctx context.Context, client *http.Client) (string, error) {
	// if its not main branch, then use the ENV var to determine the release version
	currentRelease := os.Getenv("PULL_BASE_REF")
	if strings.Contains(currentRelease, "release-") {
		// example: release-4.18, release-4.17
		return strings.TrimPrefix(currentRelease, "release-"), nil
	}
	// means its main branch
	return getLatestRelease(ctx, client, sippy.DefaultBaseURL)
}
