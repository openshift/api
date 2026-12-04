package sippy

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is the canonical location of the Sippy service.
const DefaultBaseURL = "https://sippy.dptools.openshift.org"

// FeatureGateReport is the response of the Sippy feature gate analysis API:
// https://sippy.dptools.openshift.org/api/feature_gates/{FeatureGate}?release={ReleaseVersion}
//
// It carries Sippy's own evaluation of whether a feature gate has enough CI
// coverage to be promoted to the Default feature set.
type FeatureGateReport struct {
	ID              int                   `json:"id"`
	FeatureGate     string                `json:"feature_gate"`
	Release         string                `json:"release"`
	UniqueTestCount int                   `json:"unique_test_count"`
	FirstSeenIn     string                `json:"first_seen_in"`
	Enabled         []string              `json:"enabled"` // e.g. "TechPreviewNoUpgrade:Hypershift"
	MatchingJobs    []string              `json:"matching_jobs"`
	Promotion       *FeatureGatePromotion `json:"promotion"` // pointer: the API may return null
	Links           FeatureGateLinks      `json:"links"`
}

// FeatureGatePromotion is Sippy's promotion analysis for a feature gate.
type FeatureGatePromotion struct {
	Sufficient                bool                     `json:"sufficient"`
	ResultsByVariant          []VariantPromotionResult `json:"results_by_variant"`
	CapabilityTestRegressions []CapabilityRegression   `json:"capability_test_regressions"`
	Warnings                  []string                 `json:"warnings"` // may be null
	Errors                    []string                 `json:"errors"`
}

// VariantPromotionResult is Sippy's analysis for a single platform variant,
// e.g. Architecture:amd64, Platform:aws, Topology:ha.
type VariantPromotionResult struct {
	Variants    map[string]string     `json:"variants"`
	Optional    bool                  `json:"optional"`
	Sufficient  bool                  `json:"sufficient"`
	TestResults []PromotionTestResult `json:"test_results"`
	Warnings    []string              `json:"warnings"`
	Errors      []string              `json:"errors"`
}

// PromotionTestResult is the run summary of a single test within a variant.
type PromotionTestResult struct {
	TestName       string  `json:"test_name"`
	TotalRuns      int     `json:"total_runs"`
	SuccessfulRuns int     `json:"successful_runs"`
	FailedRuns     int     `json:"failed_runs"`
	FlakedRuns     int     `json:"flaked_runs"`
	PassPercent    float64 `json:"pass_percent"`
	Sufficient     bool    `json:"sufficient"`
}

// CapabilityRegression is a test in a job owned by the feature gate whose pass
// rate is below Sippy's threshold.
type CapabilityRegression struct {
	TestName          string  `json:"test_name"`
	WorkingPercentage float64 `json:"working_percentage"`
	Ignored           bool    `json:"ignored"`
}

// FeatureGateLinks are pre-built links to Sippy views for the feature gate.
type FeatureGateLinks struct {
	GateJobTests string `json:"gate_job_tests"`
	GateTests    string `json:"gate_tests"`
	InstallTests string `json:"install_tests,omitempty"`
	UIDetail     string `json:"ui_detail"`
}

// NewClient returns an HTTP client for talking to Sippy. It consolidates the
// transport configuration previously duplicated across call sites.
func NewClient() *http.Client {
	return &http.Client{
		Timeout: 2 * time.Minute,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          100,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true,
			},
		},
	}
}

// BuildFeatureGateURL builds the URL of the Sippy feature gate analysis API
// for the given release and feature gate.
func BuildFeatureGateURL(baseURL, release, featureGate string) string {
	return fmt.Sprintf("%s/api/feature_gates/%s?release=%s",
		strings.TrimSuffix(baseURL, "/"),
		url.PathEscape(featureGate),
		url.QueryEscape(release))
}

// SippyQueryStruct is a Sippy filter query, as accepted by the Sippy UI views.
type SippyQueryStruct struct {
	Items        []SippyQueryItem `json:"items"`
	LinkOperator string           `json:"linkOperator"`
}

// SippyQueryItem is a single filter clause of a SippyQueryStruct.
type SippyQueryItem struct {
	ColumnField   string `json:"columnField"`
	Not           bool   `json:"not"`
	OperatorValue string `json:"operatorValue"`
	Value         string `json:"value"`
}

// BuildSippyTestAnalysisURL builds a link to Sippy's test analysis view for a
// single test on a specific platform variant, used for per-cell drill-downs
// from the promotion report.
func BuildSippyTestAnalysisURL(baseURL, release, testName, topology, cloud, architecture, networkStack, os string) string {
	filterItems := []SippyQueryItem{
		{
			ColumnField:   "name",
			OperatorValue: "equals",
			Value:         testName,
		},
		{
			ColumnField:   "variants",
			Not:           true,
			OperatorValue: "has entry",
			Value:         "never-stable",
		},
		{
			ColumnField:   "variants",
			Not:           true,
			OperatorValue: "has entry",
			Value:         "aggregated",
		},
		{
			ColumnField:   "variants",
			OperatorValue: "has entry",
			Value:         fmt.Sprintf("Topology:%s", topology),
		},
		{
			ColumnField:   "variants",
			OperatorValue: "has entry",
			Value:         fmt.Sprintf("Platform:%s", cloud),
		},
		{
			ColumnField:   "variants",
			OperatorValue: "has entry",
			Value:         fmt.Sprintf("Architecture:%s", architecture),
		},
	}
	if networkStack != "" {
		filterItems = append(filterItems, SippyQueryItem{
			ColumnField:   "variants",
			OperatorValue: "has entry",
			Value:         fmt.Sprintf("NetworkStack:%s", networkStack),
		})
	}
	if os != "" {
		filterItems = append(filterItems, SippyQueryItem{
			ColumnField:   "variants",
			OperatorValue: "has entry",
			Value:         fmt.Sprintf("OS:%s", os),
		})
	}

	filterJSON, err := json.Marshal(SippyQueryStruct{Items: filterItems, LinkOperator: "and"})
	if err != nil {
		return ""
	}

	u, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	u.Path = fmt.Sprintf("sippy-ng/tests/%s/analysis", release)
	q := u.Query()
	q.Set("filters", string(filterJSON))
	q.Set("test", testName)
	u.RawQuery = q.Encode()

	return u.String()
}

// FetchFeatureGateReport fetches Sippy's promotion analysis for the given
// feature gate and release. It fails loudly on unexpected responses: a 404
// yields a dedicated message for gates Sippy has no data for, and the
// response must echo the requested feature gate and release.
func FetchFeatureGateReport(ctx context.Context, client *http.Client, baseURL, release, featureGate string) (*FeatureGateReport, error) {
	reqURL := BuildFeatureGateURL(baseURL, release, featureGate)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request for feature gate %q: %w", featureGate, err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching feature gate analysis for %q: %w", featureGate, err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, fmt.Errorf("sippy has no analysis data for feature gate %q in release %q, it needs TechPreview CI history", featureGate, release)
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return nil, fmt.Errorf("error getting sippy feature gate analysis (status=%d) for: %s", resp.StatusCode, reqURL)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading response body for feature gate %q: %w", featureGate, err)
	}

	report := &FeatureGateReport{}
	if err := json.Unmarshal(body, report); err != nil {
		return nil, fmt.Errorf("unmarshalling feature gate analysis for %q: %w", featureGate, err)
	}

	if report.FeatureGate != featureGate {
		return nil, fmt.Errorf("sippy response feature gate %q does not match requested feature gate %q", report.FeatureGate, featureGate)
	}
	if report.Release != release {
		return nil, fmt.Errorf("sippy response release %q does not match requested release %q", report.Release, release)
	}

	return report, nil
}
