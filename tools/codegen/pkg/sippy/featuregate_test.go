package sippy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBuildFeatureGateURL(t *testing.T) {
	tests := []struct {
		name        string
		baseURL     string
		release     string
		featureGate string
		want        string
	}{
		{
			name:        "standard gate name",
			baseURL:     "https://sippy.example.com",
			release:     "4.19",
			featureGate: "GomaxprocsInjection",
			want:        "https://sippy.example.com/api/feature_gates/GomaxprocsInjection?release=4.19",
		},
		{
			name:        "default base url",
			baseURL:     DefaultBaseURL,
			release:     "5.1",
			featureGate: "AWSDualStackInstall",
			want:        "https://sippy.dptools.openshift.org/api/feature_gates/AWSDualStackInstall?release=5.1",
		},
		{
			name:        "base url with trailing slash",
			baseURL:     "https://sippy.example.com/",
			release:     "4.19",
			featureGate: "Gate",
			want:        "https://sippy.example.com/api/feature_gates/Gate?release=4.19",
		},
		{
			name:        "gate name with reserved characters is escaped",
			baseURL:     "https://sippy.example.com",
			release:     "4.19",
			featureGate: "Foo Bar/Baz",
			want:        "https://sippy.example.com/api/feature_gates/Foo%20Bar%2FBaz?release=4.19",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildFeatureGateURL(tt.baseURL, tt.release, tt.featureGate)
			if got != tt.want {
				t.Errorf("BuildFeatureGateURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNewClient(t *testing.T) {
	client := NewClient()

	if client.Timeout != 2*time.Minute {
		t.Errorf("NewClient().Timeout = %v, want %v", client.Timeout, 2*time.Minute)
	}
	if client.Transport == nil {
		t.Error("NewClient().Transport should not be nil")
	}
}

func TestBuildSippyTestAnalysisURL(t *testing.T) {
	tests := []struct {
		name             string
		release          string
		testName         string
		topology         string
		cloud            string
		architecture     string
		networkStack     string
		os               string
		wantFilterValues []string
	}{
		{
			name:             "hypershift variant uses the raw external topology",
			release:          "4.19",
			testName:         "some feature test",
			topology:         "external",
			cloud:            "aws",
			architecture:     "amd64",
			wantFilterValues: []string{"never-stable", "aggregated", "Topology:external", "Platform:aws", "Architecture:amd64"},
		},
		{
			name:             "self-managed variant without network stack or os",
			release:          "4.19",
			testName:         "another test",
			topology:         "ha",
			cloud:            "vsphere",
			architecture:     "amd64",
			wantFilterValues: []string{"never-stable", "aggregated", "Topology:ha", "Platform:vsphere", "Architecture:amd64"},
		},
		{
			name:             "metal variant with network stack and os",
			release:          "5.1",
			testName:         "metal test",
			topology:         "ha",
			cloud:            "metal",
			architecture:     "amd64",
			networkStack:     "ipv6",
			os:               "rhel10",
			wantFilterValues: []string{"never-stable", "aggregated", "Topology:ha", "Platform:metal", "Architecture:amd64", "NetworkStack:ipv6", "OS:rhel10"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildSippyTestAnalysisURL("https://sippy.example.com", tt.release, tt.testName, tt.topology, tt.cloud, tt.architecture, tt.networkStack, tt.os)
			if got == "" {
				t.Fatal("BuildSippyTestAnalysisURL() returned an empty string")
			}

			u, err := url.Parse(got)
			if err != nil {
				t.Fatalf("failed to parse URL %q: %v", got, err)
			}
			if u.Scheme != "https" || u.Host != "sippy.example.com" {
				t.Errorf("URL scheme/host = %s/%s, want https/sippy.example.com", u.Scheme, u.Host)
			}
			if want := fmt.Sprintf("/sippy-ng/tests/%s/analysis", tt.release); u.Path != want {
				t.Errorf("URL path = %q, want %q", u.Path, want)
			}
			if gotTest := u.Query().Get("test"); gotTest != tt.testName {
				t.Errorf("test query param = %q, want %q", gotTest, tt.testName)
			}

			var filter SippyQueryStruct
			if err := json.Unmarshal([]byte(u.Query().Get("filters")), &filter); err != nil {
				t.Fatalf("failed to unmarshal filters: %v", err)
			}
			if filter.LinkOperator != "and" {
				t.Errorf("linkOperator = %q, want %q", filter.LinkOperator, "and")
			}

			// the first item pins the test name; the rest are variant filters
			if len(filter.Items) == 0 || filter.Items[0].ColumnField != "name" || filter.Items[0].OperatorValue != "equals" || filter.Items[0].Value != tt.testName {
				t.Errorf("first filter item = %+v, want name equals %q", filter.Items[0], tt.testName)
			}
			gotValues := make([]string, 0, len(filter.Items)-1)
			for i, item := range filter.Items[1:] {
				if item.ColumnField != "variants" || item.OperatorValue != "has entry" {
					t.Errorf("variant filter item %+v should be a variants has-entry clause", item)
				}
				// never-stable and aggregated are negated
				wantNot := i < 2
				if item.Not != wantNot {
					t.Errorf("filter item %q Not = %v, want %v", item.Value, item.Not, wantNot)
				}
				gotValues = append(gotValues, item.Value)
			}
			if !reflect.DeepEqual(gotValues, tt.wantFilterValues) {
				t.Errorf("variant filter values = %v, want %v", gotValues, tt.wantFilterValues)
			}
		})
	}
}

// mustMarshal serializes a mock API response for a test server to serve.
func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("failed to marshal mock response: %v", err)
	}
	return body
}

// withUnknownFields round-trips a marshaled report through a generic map and
// injects fields the real API returns but our types do not model, so tests
// verify that decoding tolerates them.
func withUnknownFields(t *testing.T, body []byte, extra map[string]any) []byte {
	t.Helper()
	var generic map[string]any
	if err := json.Unmarshal(body, &generic); err != nil {
		t.Fatalf("failed to unmarshal mock response: %v", err)
	}
	for key, value := range extra {
		generic[key] = value
	}
	return mustMarshal(t, generic)
}

func TestFetchFeatureGateReport(t *testing.T) {
	tests := []struct {
		name           string
		release        string
		featureGate    string
		responseBody   []byte
		responseStatus int
		cancelContext  bool
		wantErrSubstr  string
		want           *FeatureGateReport
		unknownFields  map[string]any
	}{
		{
			name:        "decodes a test-driven promotion report",
			release:     "5.1",
			featureGate: "TestDrivenGate",
			want: &FeatureGateReport{
				FeatureGate:     "TestDrivenGate",
				Release:         "5.1",
				UniqueTestCount: 2,
				FirstSeenIn:     "4.23",
				Enabled:         []string{"TechPreviewNoUpgrade:Hypershift", "TechPreviewNoUpgrade:SelfManagedHA"},
				MatchingJobs:    []string{},
				Promotion: &FeatureGatePromotion{
					Sufficient: false,
					ResultsByVariant: []VariantPromotionResult{
						{
							Variants: map[string]string{
								"Architecture": "amd64",
								"Capability":   "TestDrivenGate",
								"Platform":     "aws",
								"Topology":     "ha",
							},
							TestResults: []PromotionTestResult{
								{
									TestName:       "[OCPFeatureGate:TestDrivenGate] some feature test",
									TotalRuns:      3,
									SuccessfulRuns: 3,
									FailedRuns:     0,
									FlakedRuns:     0,
									PassPercent:    1,
								},
							},
							Errors: []string{"only 3 tests found, need at least 5 on ha/aws/amd64"},
						},
					},
					Warnings: nil, // encodes as JSON null and must decode back to nil
					Errors:   []string{"only 3 tests found, need at least 5 on ha/aws/amd64"},
				},
				Links: FeatureGateLinks{
					GateTests: "https://sippy.example.com/api/tests?release=5.1&filter=FeatureGate:TestDrivenGate",
					UIDetail:  "https://sippy.example.com/sippy-ng/feature_gates/5.1/TestDrivenGate",
				},
			},
		},
		{
			name:        "decodes a job-driven promotion report",
			release:     "4.22",
			featureGate: "JobDrivenGate",
			want: &FeatureGateReport{
				FeatureGate:  "JobDrivenGate",
				Release:      "4.22",
				MatchingJobs: []string{"periodic-ci-openshift-release-main-nightly-4.22-e2e-aws-techpreview"},
				Promotion: &FeatureGatePromotion{
					Sufficient: false,
					ResultsByVariant: []VariantPromotionResult{
						{
							Variants:    map[string]string{"Platform": "aws", "Topology": "ha"},
							Sufficient:  true,
							TestResults: []PromotionTestResult{{TestName: "install should succeed: overall", TotalRuns: 14, SuccessfulRuns: 14, PassPercent: 1, Sufficient: true}},
							Warnings:    []string{"variant ha/aws/amd64 includes test data from candidate-tier jobs"},
						},
					},
					CapabilityTestRegressions: []CapabilityRegression{
						{TestName: "Run multi-stage step openshift-e2e-test", WorkingPercentage: 0},
					},
					Warnings: []string{"variant ha/aws/amd64 includes test data from candidate-tier jobs"},
					Errors:   []string{"2 tests in jobs owned by this feature gate have a pass rate below 92%"},
				},
				Links: FeatureGateLinks{
					GateJobTests: "https://sippy.example.com/api/tests?release=4.22&filter=Capability:JobDrivenGate",
					GateTests:    "https://sippy.example.com/api/tests?release=4.22&filter=FeatureGate:JobDrivenGate",
					InstallTests: "https://sippy.example.com/api/tests?release=4.22&filter=install+should+succeed",
					UIDetail:     "https://sippy.example.com/sippy-ng/feature_gates/4.22/JobDrivenGate",
				},
			},
		},
		{
			name:        "unknown response fields are ignored",
			release:     "4.22",
			featureGate: "BasicGate",
			want: &FeatureGateReport{
				FeatureGate: "BasicGate",
				Release:     "4.22",
				Promotion:   &FeatureGatePromotion{Sufficient: true},
				Links:       FeatureGateLinks{UIDetail: "https://sippy.example.com/sippy-ng/feature_gates/4.22/BasicGate"},
			},
			unknownFields: map[string]any{"first_seen_in_major": 4, "first_seen_in_minor": 21},
		},
		{
			name:        "decodes a report without promotion analysis",
			release:     "4.22",
			featureGate: "NoAnalysisGate",
			want: &FeatureGateReport{
				FeatureGate: "NoAnalysisGate",
				Release:     "4.22",
				Promotion:   nil, // encodes as JSON null and must decode back to nil
			},
		},
		{
			name:           "404 yields a dedicated message for unknown gates",
			release:        "5.1",
			featureGate:    "UnknownGate",
			responseBody:   []byte("not found"),
			responseStatus: http.StatusNotFound,
			wantErrSubstr:  `no analysis data for feature gate "UnknownGate" in release "5.1"`,
		},
		{
			name:           "non-200 status yields an error",
			release:        "5.1",
			featureGate:    "TestDrivenGate",
			responseBody:   []byte("boom"),
			responseStatus: http.StatusInternalServerError,
			wantErrSubstr:  "status=500",
		},
		{
			name:          "malformed JSON yields an unmarshal error",
			release:       "5.1",
			featureGate:   "TestDrivenGate",
			responseBody:  []byte("{not json"),
			wantErrSubstr: "unmarshalling feature gate analysis",
		},
		{
			name:          "feature gate echo mismatch yields an error",
			release:       "5.1",
			featureGate:   "RequestedGate",
			responseBody:  mustMarshal(t, &FeatureGateReport{FeatureGate: "DifferentGate", Release: "5.1"}),
			wantErrSubstr: "does not match requested feature gate",
		},
		{
			name:          "release echo mismatch yields an error",
			release:       "4.19",
			featureGate:   "RequestedGate",
			responseBody:  mustMarshal(t, &FeatureGateReport{FeatureGate: "RequestedGate", Release: "5.1"}),
			wantErrSubstr: "does not match requested release",
		},
		{
			name:          "cancelled context yields an error",
			release:       "5.1",
			featureGate:   "TestDrivenGate",
			cancelContext: true,
			wantErrSubstr: "context canceled",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			responseBody := tt.responseBody
			if responseBody == nil && tt.want != nil {
				responseBody = mustMarshal(t, tt.want)
				if tt.unknownFields != nil {
					responseBody = withUnknownFields(t, responseBody, tt.unknownFields)
				}
			}

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("request method = %q, want GET", r.Method)
				}
				if wantPath := "/api/feature_gates/" + url.PathEscape(tt.featureGate); r.URL.Path != wantPath {
					t.Errorf("request path = %q, want %q", r.URL.Path, wantPath)
				}
				if gotRelease := r.URL.Query().Get("release"); gotRelease != tt.release {
					t.Errorf("release query param = %q, want %q", gotRelease, tt.release)
				}
				status := tt.responseStatus
				if status == 0 {
					status = http.StatusOK
				}
				w.WriteHeader(status)
				_, _ = w.Write(responseBody)
			}))
			defer server.Close()

			ctx := context.Background()
			if tt.cancelContext {
				cancelledCtx, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelledCtx
			}

			report, err := FetchFeatureGateReport(ctx, server.Client(), server.URL, tt.release, tt.featureGate)
			if tt.wantErrSubstr != "" {
				if err == nil {
					t.Fatalf("FetchFeatureGateReport() error = nil, want error containing %q", tt.wantErrSubstr)
				}
				if !strings.Contains(err.Error(), tt.wantErrSubstr) {
					t.Errorf("FetchFeatureGateReport() error = %q, want it to contain %q", err.Error(), tt.wantErrSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("FetchFeatureGateReport() error = %v", err)
			}
			if !reflect.DeepEqual(report, tt.want) {
				t.Errorf("FetchFeatureGateReport() =\n%+v\nwant\n%+v", report, tt.want)
			}
		})
	}
}
