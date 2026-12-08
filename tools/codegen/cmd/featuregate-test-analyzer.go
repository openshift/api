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
	"slices"
	"sort"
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

		table := buildPromotionTable(report, release)

		writePromotionMarkdown(md, o.Out, report, verdict, clusterProfiles, table)

		// Only blocking errors fail the job; warnings never do.
		errs = append(errs, verdict.blockingErrors(report.FeatureGate)...)
		featureGateHTMLData = append(featureGateHTMLData, buildHTMLFeatureGate(report, verdict, table))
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
// errors grouped by the variant they belong to, and the non-blocking warnings
// that do not fail the job.
type promotionVerdict struct {
	Sufficient  bool
	Message     string
	ErrorGroups []errorGroup
	Warnings    []string
}

// blockingErrors renders the verdict's error groups as one error per group,
// prefixed with the feature gate name, so the job's failure output carries
// the same per-variant grouping as the reports.
func (v promotionVerdict) blockingErrors(featureGate string) []error {
	errs := make([]error, 0, len(v.ErrorGroups))
	for _, group := range v.ErrorGroups {
		header := fmt.Sprintf("%s: outstanding gate-wide errors:", featureGate)
		if group.Variant != "" {
			header = fmt.Sprintf("%s: outstanding errors on variant %s:", featureGate, group.Variant)
		}
		lines := make([]string, 0, len(group.Errors))
		for _, groupError := range group.Errors {
			lines = append(lines, fmt.Sprintf("  - %s", groupError))
		}
		errs = append(errs, fmt.Errorf("%s\n%s", header, strings.Join(lines, "\n")))
	}
	return errs
}

// errorGroup collects the blocking errors that must be resolved for one
// platform variant, or for the feature gate as a whole when Variant is empty.
type errorGroup struct {
	Variant string // slash-separated display name; empty means gate-wide errors
	Errors  []string
}

// header returns the display label for the group.
func (g errorGroup) header() string {
	if g.Variant == "" {
		return "gate-wide"
	}
	return g.Variant
}

// groupPromotionErrors partitions the promotion's aggregated blocking errors
// into per-variant groups. Attribution uses the per-variant error lists Sippy
// returns alongside the aggregated list: each aggregated error is placed in
// the group of the variant that reports it, and errors no variant reports
// (for example, regressions in jobs owned by the feature gate) are collected
// in a trailing gate-wide group. Variants without attributed errors produce
// no group. The aggregated list remains the authoritative blocking set.
func groupPromotionErrors(promotion *sippy.FeatureGatePromotion) []errorGroup {
	if len(promotion.Errors) == 0 {
		return nil
	}

	variantResults := sortedVariantResults(promotion)
	names := make([]string, len(variantResults))
	reported := make(map[string][]string, len(variantResults))
	for i, variant := range variantResults {
		names[i] = variantDisplayName(variant.column)
		reported[names[i]] = variant.result.Errors
	}

	attributed := make(map[string][]string, len(variantResults))
	var gateWide []string
	for _, promotionError := range promotion.Errors {
		placed := false
		for _, name := range names {
			if slices.Contains(reported[name], promotionError) {
				attributed[name] = append(attributed[name], promotionError)
				placed = true
				break
			}
		}
		if !placed {
			gateWide = append(gateWide, promotionError)
		}
	}

	var groups []errorGroup
	for _, name := range names {
		if len(attributed[name]) > 0 {
			groups = append(groups, errorGroup{Variant: name, Errors: attributed[name]})
		}
	}
	if len(gateWide) > 0 {
		groups = append(groups, errorGroup{Errors: gateWide})
	}
	return groups
}

// classifyPromotion turns Sippy's promotion analysis into a verdict. The
// policy is deliberately thin: Sippy owns the analysis, so we trust its
// sufficiency flag, group its errors by the variant they belong to, and
// surface its warnings verbatim.
func classifyPromotion(report *sippy.FeatureGateReport) promotionVerdict {
	featureGate := report.FeatureGate

	if report.Promotion == nil {
		return promotionVerdict{
			Sufficient: false,
			Message:    fmt.Sprintf("INSUFFICIENT CI testing for %q.", featureGate),
			ErrorGroups: []errorGroup{
				{Errors: []string{fmt.Sprintf("sippy returned no promotion analysis for release %q", report.Release)}},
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

	errorGroups := groupPromotionErrors(promotion)
	if len(errorGroups) == 0 {
		// Defensive: Sippy marked the promotion insufficient without detailing
		// why. Fail with a generic message rather than silently passing.
		errorGroups = append(errorGroups, errorGroup{
			Errors: []string{"promotion analysis marked insufficient with no error details"},
		})
	}

	return promotionVerdict{
		Sufficient:  false,
		Message:     fmt.Sprintf("INSUFFICIENT CI testing for %q.", featureGate),
		ErrorGroups: errorGroups,
		Warnings:    promotion.Warnings,
	}
}

// writePromotionMarkdown renders a feature gate's promotion verdict and
// snapshot table to the summary markdown and prints the verdict message to out.
func writePromotionMarkdown(md *utils.Markdown, out io.Writer, report *sippy.FeatureGateReport, verdict promotionVerdict, clusterProfiles sets.Set[string], table promotionTable) {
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

	if len(verdict.ErrorGroups) > 0 {
		md.Textf("**Blocking errors:**\n")
		for _, group := range verdict.ErrorGroups {
			md.Textf("  %s:\n", group.header())
			for _, groupError := range group.Errors {
				md.Textf("    - %s\n", groupError)
			}
		}
	}

	writePromotionTableMarkdown(md, table)
}

// promotionTable is the snapshot matrix for one feature gate, shared by the
// markdown and HTML writers.
type promotionTable struct {
	Columns []variantColumn
	Rows    []promotionTableRow
}

// variantColumn is the display-oriented view of one results_by_variant entry.
// Topology keeps the raw Sippy value (e.g. "external"); apply
// topologyDisplayName only when rendering headers.
type variantColumn struct {
	Cloud        string
	Architecture string
	Topology     string
	NetworkStack string
	OS           string
	Optional     bool
}

type promotionTableRow struct {
	TestName string
	Cells    []tableCell // aligned with Columns by index
}

type tableCell struct {
	PassPercent    int // int(pass_percent * 100), straight from the API
	SuccessfulRuns int
	TotalRuns      int
	FailedRuns     int
	Failed         bool // !test_results[].sufficient; a test absent from a variant fails with zero runs
	SippyURL       string
}

// variantResult pairs a display column with the variant analysis it was built
// from, so cells can be filled while iterating columns in sorted order.
type variantResult struct {
	column variantColumn
	result *sippy.VariantPromotionResult
}

type orderedVariantResults []variantResult

func (a orderedVariantResults) Len() int      { return len(a) }
func (a orderedVariantResults) Swap(i, j int) { a[i], a[j] = a[j], a[i] }

func (a orderedVariantResults) Less(i, j int) bool {
	left, right := a[i].column, a[j].column

	if c := strings.Compare(left.Topology, right.Topology); c != 0 {
		return c < 0
	}
	if c := strings.Compare(left.Cloud, right.Cloud); c != 0 {
		return c < 0
	}
	if c := strings.Compare(left.Architecture, right.Architecture); c != 0 {
		return c < 0
	}

	// Map network stacks to an ordered list of strings so that we can define
	// the order rather than them being alphabetical.
	networkStackOrder := map[string]string{
		"":     "0",
		"ipv4": "1",
		"ipv6": "2",
		"dual": "3",
	}
	if c := strings.Compare(networkStackOrder[left.NetworkStack], networkStackOrder[right.NetworkStack]); c != 0 {
		return c < 0
	}

	return strings.Compare(left.OS, right.OS) < 0
}

// sortedVariantResults pairs each results_by_variant entry with its display
// column, ordered the same way as the report table columns.
func sortedVariantResults(promotion *sippy.FeatureGatePromotion) []variantResult {
	variantResults := make([]variantResult, 0, len(promotion.ResultsByVariant))
	for i := range promotion.ResultsByVariant {
		variant := &promotion.ResultsByVariant[i]
		variantResults = append(variantResults, variantResult{
			column: variantColumn{
				Cloud:        variant.Variants["Platform"],
				Architecture: variant.Variants["Architecture"],
				Topology:     variant.Variants["Topology"],
				NetworkStack: variant.Variants["NetworkStack"],
				OS:           variant.Variants["OS"],
				Optional:     variant.Optional,
			},
			result: variant,
		})
	}
	sort.Sort(orderedVariantResults(variantResults))
	return variantResults
}

// variantDisplayName returns the slash-separated display name of a variant
// column, e.g. "hypershift/aws/amd64" or "ha/metal/amd64/ipv6", matching the
// variant descriptions Sippy embeds in its error messages.
func variantDisplayName(column variantColumn) string {
	parts := []string{topologyDisplayName(column.Topology), column.Cloud, column.Architecture}
	if column.NetworkStack != "" {
		parts = append(parts, column.NetworkStack)
	}
	if column.OS != "" {
		parts = append(parts, column.OS)
	}
	return strings.Join(parts, "/")
}

// buildPromotionTable converts the API's results_by_variant into the ordered
// snapshot matrix. It returns the zero value when there is no promotion
// analysis, in which case both writers skip the table section.
func buildPromotionTable(report *sippy.FeatureGateReport, release string) promotionTable {
	if report.Promotion == nil {
		return promotionTable{}
	}

	variantResults := sortedVariantResults(report.Promotion)

	allTests := sets.New[string]()
	for _, variant := range variantResults {
		for _, test := range variant.result.TestResults {
			allTests.Insert(test.TestName)
		}
	}

	table := promotionTable{
		Columns: make([]variantColumn, 0, len(variantResults)),
		Rows:    make([]promotionTableRow, 0, allTests.Len()),
	}
	for _, variant := range variantResults {
		table.Columns = append(table.Columns, variant.column)
	}

	for _, testName := range sets.List(allTests) {
		row := promotionTableRow{
			TestName: testName,
			Cells:    make([]tableCell, len(variantResults)),
		}
		for i, variant := range variantResults {
			cell := tableCell{
				Failed: true, // absent from this variant
				SippyURL: sippy.BuildSippyTestAnalysisURL(
					sippy.DefaultBaseURL, release, testName,
					variant.column.Topology, variant.column.Cloud, variant.column.Architecture,
					variant.column.NetworkStack, variant.column.OS),
			}
			if test := testResultByName(variant.result.TestResults, testName); test != nil {
				cell.PassPercent = int(test.PassPercent * 100)
				cell.SuccessfulRuns = test.SuccessfulRuns
				cell.TotalRuns = test.TotalRuns
				cell.FailedRuns = test.FailedRuns
				cell.Failed = !test.Sufficient
			}
			row.Cells[i] = cell
		}
		table.Rows = append(table.Rows, row)
	}

	return table
}

// topologyDisplayName maps Sippy topology names to their report display names.
func topologyDisplayName(topology string) string {
	if topology == "external" {
		return "hypershift"
	}
	return topology
}

func testResultByName(results []sippy.PromotionTestResult, testName string) *sippy.PromotionTestResult {
	for i := range results {
		if results[i].TestName == testName {
			return &results[i]
		}
	}
	return nil
}

// writePromotionTableMarkdown renders the snapshot matrix as a markdown table.
func writePromotionTableMarkdown(md *utils.Markdown, table promotionTable) {
	if len(table.Columns) == 0 {
		return
	}

	md.NextTableColumn()
	md.Exact("Test ")
	for _, column := range table.Columns {
		md.NextTableColumn()
		columnHeader := fmt.Sprintf("%v <br/> %v <br/> %v ", topologyDisplayName(column.Topology), column.Cloud, column.Architecture)
		if column.NetworkStack != "" {
			columnHeader = columnHeader + fmt.Sprintf("<br/> %v ", column.NetworkStack)
		}
		if column.OS != "" {
			columnHeader = columnHeader + fmt.Sprintf("<br/> OS:%v ", column.OS)
		}
		md.Exact(columnHeader)
	}
	md.EndTableRow()

	md.NextTableColumn()
	md.Exact(":------ ")
	for range table.Columns {
		md.NextTableColumn()
		md.Exact(":---: ")
	}
	md.EndTableRow()

	for _, row := range table.Rows {
		md.NextTableColumn()
		md.Exact(fmt.Sprintf("%s ", row.TestName))

		for _, cell := range row.Cells {
			md.NextTableColumn()
			failString := ""
			if cell.Failed {
				failString = "FAIL <br/> "
			}
			md.Exact(fmt.Sprintf("%s%d%% ( %d / %d ) ", failString, cell.PassPercent, cell.SuccessfulRuns, cell.TotalRuns))
		}
		md.EndTableRow()
	}
	md.Text("")
}

// buildHTMLFeatureGate converts a promotion verdict and snapshot table into
// the data for the HTML summary report. The verdict message is rendered
// verbatim; the alert style reflects the outcome: danger when insufficient,
// warning when the only issues are non-blocking warnings, success otherwise.
func buildHTMLFeatureGate(report *sippy.FeatureGateReport, verdict promotionVerdict, table promotionTable) utils.HTMLFeatureGate {
	alertClass := "alert-success"
	switch {
	case !verdict.Sufficient:
		alertClass = "alert-danger"
	case len(verdict.Warnings) > 0:
		alertClass = "alert-warning"
	}

	errorGroups := make([]utils.HTMLErrorGroup, 0, len(verdict.ErrorGroups))
	for _, group := range verdict.ErrorGroups {
		errorGroups = append(errorGroups, utils.HTMLErrorGroup{
			Label:  group.header(),
			Errors: group.Errors,
		})
	}

	variants := make([]utils.HTMLVariantColumn, 0, len(table.Columns))
	for i, column := range table.Columns {
		variants = append(variants, utils.HTMLVariantColumn{
			Topology:     topologyDisplayName(column.Topology),
			Cloud:        column.Cloud,
			Architecture: column.Architecture,
			NetworkStack: column.NetworkStack,
			OS:           column.OS,
			Optional:     column.Optional,
			ColIndex:     i + 1,
		})
	}

	tests := make([]utils.HTMLTestRow, 0, len(table.Rows))
	for _, row := range table.Rows {
		cells := make([]utils.HTMLTestCell, len(row.Cells))
		for i, cell := range row.Cells {
			cells[i] = utils.HTMLTestCell{
				PassPercent:    cell.PassPercent,
				SuccessfulRuns: cell.SuccessfulRuns,
				TotalRuns:      cell.TotalRuns,
				FailedRuns:     cell.FailedRuns,
				Failed:         cell.Failed,
				SippyURL:       cell.SippyURL,
			}
		}
		tests = append(tests, utils.HTMLTestRow{
			TestName: row.TestName,
			Cells:    cells,
		})
	}

	return utils.HTMLFeatureGate{
		Name:        report.FeatureGate,
		Message:     verdict.Message,
		AlertClass:  alertClass,
		ErrorGroups: errorGroups,
		Warnings:    verdict.Warnings,
		Variants:    variants,
		Tests:       tests,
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
