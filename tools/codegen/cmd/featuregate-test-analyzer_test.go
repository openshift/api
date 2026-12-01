package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/util/sets"

	"github.com/openshift/api/tools/codegen/pkg/sippy"
	"github.com/openshift/api/tools/codegen/pkg/utils"
)

func Test_classifyPromotion(t *testing.T) {
	tests := []struct {
		name   string
		report *sippy.FeatureGateReport
		want   promotionVerdict
	}{
		{
			name: "nil promotion is insufficient",
			report: &sippy.FeatureGateReport{
				FeatureGate: "TestGate",
				Release:     "4.19",
			},
			want: promotionVerdict{
				Sufficient: false,
				Message:    "INSUFFICIENT CI testing for \"TestGate\".",
				BlockingErrors: []error{
					fmt.Errorf("TestGate: sippy returned no promotion analysis for release \"4.19\""),
				},
			},
		},
		{
			name: "sufficient with no warnings",
			report: &sippy.FeatureGateReport{
				FeatureGate: "TestGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: true,
				},
			},
			want: promotionVerdict{
				Sufficient: true,
				Message:    "Sufficient CI testing for \"TestGate\".",
			},
		},
		{
			name: "sufficient with warnings is never blocking",
			report: &sippy.FeatureGateReport{
				FeatureGate: "TestGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: true,
					Warnings:   []string{"candidate-tier warning"},
				},
			},
			want: promotionVerdict{
				Sufficient: true,
				Message:    "CI testing issues found for \"TestGate\" (non-blocking warnings).",
				Warnings:   []string{"candidate-tier warning"},
			},
		},
		{
			name: "insufficient with errors",
			report: &sippy.FeatureGateReport{
				FeatureGate: "TestGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: false,
					Errors:     []string{"only 0 tests found, need at least 5 on ha/aws/amd64", "only 3 tests found, need at least 5 on ha/azure/amd64"},
					Warnings:   []string{"candidate-tier warning"},
				},
			},
			want: promotionVerdict{
				Sufficient: false,
				Message:    "INSUFFICIENT CI testing for \"TestGate\".",
				BlockingErrors: []error{
					fmt.Errorf("TestGate: only 0 tests found, need at least 5 on ha/aws/amd64"),
					fmt.Errorf("TestGate: only 3 tests found, need at least 5 on ha/azure/amd64"),
				},
				Warnings: []string{"candidate-tier warning"},
			},
		},
		{
			name: "insufficient with empty errors still fails",
			report: &sippy.FeatureGateReport{
				FeatureGate: "TestGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: false,
				},
			},
			want: promotionVerdict{
				Sufficient: false,
				Message:    "INSUFFICIENT CI testing for \"TestGate\".",
				BlockingErrors: []error{
					fmt.Errorf("TestGate: promotion analysis marked insufficient with no error details"),
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyPromotion(tt.report)

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("classifyPromotion() =\n  %+v\nwant\n  %+v", got, tt.want)
			}
		})
	}
}

func Test_writePromotionMarkdown(t *testing.T) {
	tests := []struct {
		name            string
		report          *sippy.FeatureGateReport
		clusterProfiles sets.Set[string]
		wantMarkdown    string
		wantOut         string
	}{
		{
			name: "insufficient with warnings and errors",
			report: &sippy.FeatureGateReport{
				FeatureGate: "TestGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: false,
					Errors:     []string{"only 0 tests found, need at least 5 on ha/aws/amd64"},
					Warnings:   []string{"variant ha/aws/amd64 includes candidate-tier data"},
				},
				Links: sippy.FeatureGateLinks{
					UIDetail: "https://sippy.example.com/sippy-ng/feature_gates/4.19/TestGate",
				},
			},
			clusterProfiles: sets.New[string]("SelfManagedHA"),
			wantMarkdown: `# TestGate
Promoted to Default in: SelfManagedHA

INSUFFICIENT CI testing for "TestGate".

Sippy promotion analysis: https://sippy.example.com/sippy-ng/feature_gates/4.19/TestGate

**Non-blocking warnings:**

  - variant ha/aws/amd64 includes candidate-tier data

**Blocking errors:**

  - TestGate: only 0 tests found, need at least 5 on ha/aws/amd64

`,
			wantOut: "INSUFFICIENT CI testing for \"TestGate\".\n",
		},
		{
			name: "sufficient with warnings",
			report: &sippy.FeatureGateReport{
				FeatureGate: "WarnedGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: true,
					Warnings:   []string{"candidate-tier warning"},
				},
				Links: sippy.FeatureGateLinks{
					UIDetail: "https://sippy.example.com/sippy-ng/feature_gates/4.19/WarnedGate",
				},
			},
			clusterProfiles: sets.New[string]("SelfManagedHA"),
			wantMarkdown: `# WarnedGate
Promoted to Default in: SelfManagedHA

CI testing issues found for "WarnedGate" (non-blocking warnings).

Sippy promotion analysis: https://sippy.example.com/sippy-ng/feature_gates/4.19/WarnedGate

**Non-blocking warnings:**

  - candidate-tier warning

`,
			wantOut: "CI testing issues found for \"WarnedGate\" (non-blocking warnings).\n",
		},
		{
			name: "sufficient without warnings or errors omits the sections",
			report: &sippy.FeatureGateReport{
				FeatureGate: "GoodGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: true,
				},
				Links: sippy.FeatureGateLinks{
					UIDetail: "https://sippy.example.com/sippy-ng/feature_gates/4.19/GoodGate",
				},
			},
			clusterProfiles: sets.New[string]("SelfManagedHA", "Hypershift"),
			wantMarkdown: `# GoodGate
Promoted to Default in: Hypershift, SelfManagedHA

Sufficient CI testing for "GoodGate".

Sippy promotion analysis: https://sippy.example.com/sippy-ng/feature_gates/4.19/GoodGate

`,
			wantOut: "Sufficient CI testing for \"GoodGate\".\n",
		},
		{
			name: "no cluster profiles or link omits the context lines",
			report: &sippy.FeatureGateReport{
				FeatureGate: "NoLinkGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: false,
					Errors:     []string{"only 0 tests found, need at least 5 on ha/aws/amd64"},
				},
			},
			clusterProfiles: nil,
			wantMarkdown: `# NoLinkGate
INSUFFICIENT CI testing for "NoLinkGate".

**Blocking errors:**

  - NoLinkGate: only 0 tests found, need at least 5 on ha/aws/amd64

`,
			wantOut: "INSUFFICIENT CI testing for \"NoLinkGate\".\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			md := utils.NewMarkdown("test")
			out := &bytes.Buffer{}

			writePromotionMarkdown(md, out, tt.report, classifyPromotion(tt.report), tt.clusterProfiles)

			if got := string(md.ExactBytes()); got != tt.wantMarkdown {
				t.Errorf("markdown mismatch:\ngot:\n%s\nwant:\n%s", got, tt.wantMarkdown)
			}
			if got := out.String(); got != tt.wantOut {
				t.Errorf("stdout mismatch: got %q, want %q", got, tt.wantOut)
			}
		})
	}
}

// The rendered report is a full HTML document. The boilerplate around the
// per-gate markup is shared between tests; each golden pins the exact bytes
// rendered for its content, including html/template escaping.
const htmlReportPrefix = `<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <title>FeatureGate Promotion Summary</title>
    <link rel="stylesheet" href="https://cdnjs.cloudflare.com/ajax/libs/bootstrap/4.6.1/css/bootstrap.min.css"
          integrity="sha512-T584yQ/tdRR5QwOpfvDfVQUidzfgc2339Lc8uBDtcp/wYu80d7jwBgAxbyMh0a9YM9F8N3tdErpFI8iaGx6x5g=="
          crossorigin="anonymous">
    <meta name="viewport" content="width=device-width, initial-scale=1, shrink-to-fit=no">
    <style>
        body { padding: 20px; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; }
        .container-fluid { padding-bottom: 20px; }
        .alert { padding: 12px 20px; margin-bottom: 20px; border-radius: 4px; }
        .alert-success { background-color: #d4edda; border: 1px solid #c3e6cb; color: #155724; }
        .alert-warning { background-color: #fff3cd; border: 1px solid #ffeeba; color: #856404; }
        .alert-danger { background-color: #f8d7da; border: 1px solid #f5c6cb; color: #721c24; }
        h1 { margin-bottom: 24px; }
        h2 { margin-top: 32px; margin-bottom: 12px; }
        h4 { margin-top: 16px; margin-bottom: 8px; }
        ul { margin-bottom: 16px; }
        iframe.sippy-frame { width: 100%; height: 900px; border: 1px solid #dee2e6; }
        p.open-in-sippy { margin-top: 8px; }
    </style>
</head>
<body>
<div class="container-fluid">
    <h1>FeatureGate Promotion Summary</h1>
`

const htmlReportSuffix = `
</div>
</body>
</html>
`

func Test_buildHTMLFeatureGate(t *testing.T) {
	tests := []struct {
		name           string
		report         *sippy.FeatureGateReport
		wantAlertClass string
		wantBody       string
	}{
		{
			name: "insufficient gate renders danger banner, warnings, errors and the sippy iframe",
			report: &sippy.FeatureGateReport{
				FeatureGate: "BadGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: false,
					Errors:     []string{"only 0 tests found, need at least 5 on ha/aws/amd64", "bad <tag>"},
					Warnings:   []string{"candidate-tier data"},
				},
				Links: sippy.FeatureGateLinks{
					UIDetail: "https://sippy.example.com/sippy-ng/feature_gates/4.19/BadGate",
				},
			},
			wantAlertClass: "alert-danger",
			wantBody: `    <h2>BadGate</h2>
    <div class="alert alert-danger">INSUFFICIENT CI testing for &#34;BadGate&#34;.</div>
    <h4>Non-blocking warnings</h4>
    <ul>
        <li>candidate-tier data</li>
    </ul>
    <h4>Blocking errors</h4>
    <ul>
        <li>BadGate: only 0 tests found, need at least 5 on ha/aws/amd64</li>
        <li>BadGate: bad &lt;tag&gt;</li>
    </ul>
    <h4>Sippy analysis</h4>
    <iframe src="https://sippy.example.com/sippy-ng/feature_gates/4.19/BadGate" class="sippy-frame" title="Sippy analysis for BadGate"></iframe>
    <p class="open-in-sippy"><a href="https://sippy.example.com/sippy-ng/feature_gates/4.19/BadGate" target="_blank" rel="noopener">Open in Sippy</a></p>`,
		},
		{
			name: "sufficient gate with warnings renders warning banner",
			report: &sippy.FeatureGateReport{
				FeatureGate: "WarnedGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: true,
					Warnings:   []string{"candidate-tier data"},
				},
				Links: sippy.FeatureGateLinks{
					UIDetail: "https://sippy.example.com/sippy-ng/feature_gates/4.19/WarnedGate",
				},
			},
			wantAlertClass: "alert-warning",
			wantBody: `    <h2>WarnedGate</h2>
    <div class="alert alert-warning">CI testing issues found for &#34;WarnedGate&#34; (non-blocking warnings).</div>
    <h4>Non-blocking warnings</h4>
    <ul>
        <li>candidate-tier data</li>
    </ul>
    <h4>Sippy analysis</h4>
    <iframe src="https://sippy.example.com/sippy-ng/feature_gates/4.19/WarnedGate" class="sippy-frame" title="Sippy analysis for WarnedGate"></iframe>
    <p class="open-in-sippy"><a href="https://sippy.example.com/sippy-ng/feature_gates/4.19/WarnedGate" target="_blank" rel="noopener">Open in Sippy</a></p>`,
		},
		{
			name: "sufficient gate without warnings renders success banner only",
			report: &sippy.FeatureGateReport{
				FeatureGate: "GoodGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: true,
				},
				Links: sippy.FeatureGateLinks{
					UIDetail: "https://sippy.example.com/sippy-ng/feature_gates/4.19/GoodGate",
				},
			},
			wantAlertClass: "alert-success",
			wantBody: `    <h2>GoodGate</h2>
    <div class="alert alert-success">Sufficient CI testing for &#34;GoodGate&#34;.</div>
    <h4>Sippy analysis</h4>
    <iframe src="https://sippy.example.com/sippy-ng/feature_gates/4.19/GoodGate" class="sippy-frame" title="Sippy analysis for GoodGate"></iframe>
    <p class="open-in-sippy"><a href="https://sippy.example.com/sippy-ng/feature_gates/4.19/GoodGate" target="_blank" rel="noopener">Open in Sippy</a></p>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gate := buildHTMLFeatureGate(tt.report, classifyPromotion(tt.report))

			if gate.Name != tt.report.FeatureGate {
				t.Errorf("Name = %q, want %q", gate.Name, tt.report.FeatureGate)
			}
			if gate.AlertClass != tt.wantAlertClass {
				t.Errorf("AlertClass = %q, want %q", gate.AlertClass, tt.wantAlertClass)
			}

			filename := filepath.Join(t.TempDir(), "report.html")
			if err := writeHTMLFromTemplate(filename, []utils.HTMLFeatureGate{gate}); err != nil {
				t.Fatalf("writeHTMLFromTemplate() error = %v", err)
			}
			content, err := os.ReadFile(filename)
			if err != nil {
				t.Fatalf("failed to read rendered report: %v", err)
			}

			if want := htmlReportPrefix + tt.wantBody + htmlReportSuffix; string(content) != want {
				t.Errorf("rendered HTML mismatch:\ngot:  %q\nwant: %q", string(content), want)
			}
		})
	}
}

func Test_writeHTMLFromTemplate_noFeatureGates(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "report.html")
	if err := writeHTMLFromTemplate(filename, nil); err != nil {
		t.Fatalf("writeHTMLFromTemplate() error = %v", err)
	}
	content, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("failed to read rendered report: %v", err)
	}

	want := htmlReportPrefix + "    <p>No new Default FeatureGates found.</p>" + htmlReportSuffix
	if string(content) != want {
		t.Errorf("rendered HTML mismatch:\ngot:  %q\nwant: %q", string(content), want)
	}
}

// newFeatureGateInfo builds a featureGateInfo as readFeatureGate would produce
// it: allFeatureGates carries the enabled/disabled state of every gate the
// manifest knows about.
func newFeatureGateInfo(enabledGates, disabledGates []string) *featureGateInfo {
	info := &featureGateInfo{
		enabled:         sets.NewString(),
		disabled:        sets.NewString(),
		allFeatureGates: map[string]bool{},
	}
	for _, gate := range enabledGates {
		info.enabled.Insert(gate)
		info.allFeatureGates[gate] = true
	}
	for _, gate := range disabledGates {
		info.disabled.Insert(gate)
		info.allFeatureGates[gate] = false
	}
	return info
}

func Test_diffRecentlyEnabledFeatureGates(t *testing.T) {
	tests := []struct {
		name        string
		allProfiles []string
		current     map[string]map[string]*featureGateInfo
		previous    map[string]map[string]*featureGateInfo
		want        map[string]sets.Set[string]
	}{
		{
			name:        "newly enabled, previously enabled and still disabled gates",
			allProfiles: []string{"SelfManagedHA", "Hypershift"},
			current: map[string]map[string]*featureGateInfo{
				"SelfManagedHA": {
					"Default": newFeatureGateInfo([]string{"NewGate", "ExistingGate"}, []string{"StillDisabledGate"}),
				},
				"Hypershift": {
					"Default": newFeatureGateInfo([]string{"SharedGate"}, nil),
				},
			},
			previous: map[string]map[string]*featureGateInfo{
				"SelfManagedHA": {
					"Default": newFeatureGateInfo([]string{"ExistingGate"}, nil),
				},
				"Hypershift": {
					"Default": newFeatureGateInfo([]string{"SharedGate"}, nil),
				},
			},
			want: map[string]sets.Set[string]{
				"NewGate": sets.New[string]("SelfManagedHA"),
			},
		},
		{
			name:        "gate enabled in both profiles",
			allProfiles: []string{"SelfManagedHA", "Hypershift"},
			current: map[string]map[string]*featureGateInfo{
				"SelfManagedHA": {"Default": newFeatureGateInfo([]string{"SharedGate"}, nil)},
				"Hypershift":    {"Default": newFeatureGateInfo([]string{"SharedGate"}, nil)},
			},
			previous: map[string]map[string]*featureGateInfo{
				"SelfManagedHA": {"Default": newFeatureGateInfo(nil, []string{"SharedGate"})},
				"Hypershift":    {"Default": newFeatureGateInfo(nil, []string{"SharedGate"})},
			},
			want: map[string]sets.Set[string]{
				"SharedGate": sets.New[string]("SelfManagedHA", "Hypershift"),
			},
		},
		{
			name:        "missing previous profile counts as newly enabled",
			allProfiles: []string{"Hypershift"},
			current: map[string]map[string]*featureGateInfo{
				"Hypershift": {"Default": newFeatureGateInfo([]string{"SharedGate"}, nil)},
			},
			previous: map[string]map[string]*featureGateInfo{},
			want: map[string]sets.Set[string]{
				"SharedGate": sets.New[string]("Hypershift"),
			},
		},
		{
			name:        "previous profile without Default entry counts as newly enabled",
			allProfiles: []string{"SelfManagedHA"},
			current: map[string]map[string]*featureGateInfo{
				"SelfManagedHA": {"Default": newFeatureGateInfo([]string{"NewGate"}, nil)},
			},
			previous: map[string]map[string]*featureGateInfo{
				"SelfManagedHA": {"TechPreviewNoUpgrade": newFeatureGateInfo(nil, []string{"NewGate"})},
			},
			want: map[string]sets.Set[string]{
				"NewGate": sets.New[string]("SelfManagedHA"),
			},
		},
		{
			name:        "no changes yields an empty map",
			allProfiles: []string{"SelfManagedHA"},
			current: map[string]map[string]*featureGateInfo{
				"SelfManagedHA": {"Default": newFeatureGateInfo([]string{"ExistingGate"}, nil)},
			},
			previous: map[string]map[string]*featureGateInfo{
				"SelfManagedHA": {"Default": newFeatureGateInfo([]string{"ExistingGate"}, nil)},
			},
			want: map[string]sets.Set[string]{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := diffRecentlyEnabledFeatureGates(sets.NewString(tt.allProfiles...), tt.current, tt.previous)

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("diffRecentlyEnabledFeatureGates() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_getRelease(t *testing.T) {
	tests := []struct {
		name        string
		pullBaseRef string
		want        string
	}{
		{
			name:        "release branch 4.19",
			pullBaseRef: "release-4.19",
			want:        "4.19",
		},
		{
			name:        "release branch 4.23",
			pullBaseRef: "release-4.23",
			want:        "4.23",
		},
		{
			name:        "release branch 5.1",
			pullBaseRef: "release-5.1",
			want:        "5.1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PULL_BASE_REF", tt.pullBaseRef)

			got, err := getRelease(context.Background(), nil)
			if err != nil {
				t.Fatalf("getRelease() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("getRelease() = %q, want %q", got, tt.want)
			}
		})
	}
}

func Test_getLatestRelease(t *testing.T) {
	past := time.Now().Add(-30 * 24 * time.Hour)
	older := time.Now().Add(-300 * 24 * time.Hour)
	future := time.Now().Add(30 * 24 * time.Hour)

	tests := []struct {
		name           string
		responseBody   string
		responseStatus int
		want           string
		wantErrSubstr  string
	}{
		{
			name: "picks the latest OCP release that started development across date layouts",
			responseBody: fmt.Sprintf(`{"release_attrs": {
				"4.17": {"development_start": %q, "product": "OCP"},
				"4.18": {"development_start": %q, "product": "OCP"},
				"4.99": {"development_start": %q, "product": "OCP"},
				"okd-latest": {"development_start": %q, "product": "OKD"}
			}}`,
				older.Format(time.RFC3339),  // RFC 3339 layout
				past.Format("2006-01-02"),   // date-only layout
				future.Format(time.RFC3339), // not yet started: excluded
				past.Format("2006-01-02")),  // non-OCP product: excluded
			want: "4.18",
		},
		{
			name:          "no valid releases yields an error",
			responseBody:  `{}`,
			wantErrSubstr: "no valid development releases found",
		},
		{
			name:           "non-200 status yields an error",
			responseBody:   "boom",
			responseStatus: http.StatusInternalServerError,
			wantErrSubstr:  "unexpected status code: 500",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/releases" {
					t.Errorf("request path = %q, want %q", r.URL.Path, "/api/releases")
				}
				status := tt.responseStatus
				if status == 0 {
					status = http.StatusOK
				}
				w.WriteHeader(status)
				_, _ = w.Write([]byte(tt.responseBody))
			}))
			defer server.Close()

			got, err := getLatestRelease(context.Background(), server.Client(), server.URL)
			if tt.wantErrSubstr != "" {
				if err == nil {
					t.Fatalf("getLatestRelease() error = nil, want error containing %q", tt.wantErrSubstr)
				}
				if !strings.Contains(err.Error(), tt.wantErrSubstr) {
					t.Errorf("getLatestRelease() error = %q, want it to contain %q", err.Error(), tt.wantErrSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("getLatestRelease() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("getLatestRelease() = %q, want %q", got, tt.want)
			}
		})
	}
}
