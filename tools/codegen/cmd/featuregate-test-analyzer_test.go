package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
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
				ErrorGroups: []errorGroup{
					{Errors: []string{"sippy returned no promotion analysis for release \"4.19\""}},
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
			name: "insufficient with unattributed errors",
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
				ErrorGroups: []errorGroup{
					{Errors: []string{"only 0 tests found, need at least 5 on ha/aws/amd64", "only 3 tests found, need at least 5 on ha/azure/amd64"}},
				},
				Warnings: []string{"candidate-tier warning"},
			},
		},
		{
			name: "insufficient with variant-attributed errors",
			report: &sippy.FeatureGateReport{
				FeatureGate: "TestGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: false,
					Errors: []string{
						"only 0 tests found, need at least 5 on hypershift/aws/amd64",
						"only 0 tests found, need at least 5 on ha/aws/amd64",
						"2 tests in jobs owned by this feature gate have a pass rate below 92%",
					},
					ResultsByVariant: []sippy.VariantPromotionResult{
						{
							Variants: map[string]string{"Architecture": "amd64", "Platform": "aws", "Topology": "ha"},
							Errors:   []string{"only 0 tests found, need at least 5 on ha/aws/amd64"},
						},
						{
							Variants: map[string]string{"Architecture": "amd64", "Platform": "aws", "Topology": "external"},
							Errors:   []string{"only 0 tests found, need at least 5 on hypershift/aws/amd64"},
						},
					},
				},
			},
			want: promotionVerdict{
				Sufficient: false,
				Message:    "INSUFFICIENT CI testing for \"TestGate\".",
				ErrorGroups: []errorGroup{
					{Variant: "hypershift/aws/amd64", Errors: []string{"only 0 tests found, need at least 5 on hypershift/aws/amd64"}},
					{Variant: "ha/aws/amd64", Errors: []string{"only 0 tests found, need at least 5 on ha/aws/amd64"}},
					{Errors: []string{"2 tests in jobs owned by this feature gate have a pass rate below 92%"}},
				},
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
				ErrorGroups: []errorGroup{
					{Errors: []string{"promotion analysis marked insufficient with no error details"}},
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

func Test_promotionVerdict_blockingErrors(t *testing.T) {
	verdict := promotionVerdict{
		ErrorGroups: []errorGroup{
			{Variant: "ha/aws/amd64", Errors: []string{"only 0 tests found, need at least 5 on ha/aws/amd64", "bad <tag>"}},
			{Errors: []string{"2 tests in jobs owned by this feature gate have a pass rate below 92%"}},
		},
	}

	got := verdict.blockingErrors("TestGate")

	want := []string{
		"TestGate: outstanding errors on variant ha/aws/amd64:\n  - only 0 tests found, need at least 5 on ha/aws/amd64\n  - bad <tag>",
		"TestGate: outstanding gate-wide errors:\n  - 2 tests in jobs owned by this feature gate have a pass rate below 92%",
	}
	if len(got) != len(want) {
		t.Fatalf("blockingErrors() returned %d errors, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Error() != want[i] {
			t.Errorf("blockingErrors()[%d] = %q, want %q", i, got[i].Error(), want[i])
		}
	}
}

func Test_groupPromotionErrors(t *testing.T) {
	tests := []struct {
		name      string
		promotion *sippy.FeatureGatePromotion
		want      []errorGroup
	}{
		{
			name: "attributes errors to the variants that report them, in table order",
			promotion: &sippy.FeatureGatePromotion{
				Errors: []string{
					"only 0 tests found, need at least 5 on ha/azure/amd64",
					"only 0 tests found, need at least 5 on hypershift/aws/amd64",
					"only 0 tests found, need at least 5 on ha/aws/amd64",
				},
				ResultsByVariant: []sippy.VariantPromotionResult{
					{
						Variants: map[string]string{"Architecture": "amd64", "Platform": "azure", "Topology": "ha"},
						Errors:   []string{"only 0 tests found, need at least 5 on ha/azure/amd64"},
					},
					{
						Variants: map[string]string{"Architecture": "amd64", "Platform": "aws", "Topology": "ha"},
						Errors:   []string{"only 0 tests found, need at least 5 on ha/aws/amd64"},
					},
					{
						Variants: map[string]string{"Architecture": "amd64", "Platform": "aws", "Topology": "external"},
						Errors:   []string{"only 0 tests found, need at least 5 on hypershift/aws/amd64"},
					},
				},
			},
			want: []errorGroup{
				{Variant: "hypershift/aws/amd64", Errors: []string{"only 0 tests found, need at least 5 on hypershift/aws/amd64"}},
				{Variant: "ha/aws/amd64", Errors: []string{"only 0 tests found, need at least 5 on ha/aws/amd64"}},
				{Variant: "ha/azure/amd64", Errors: []string{"only 0 tests found, need at least 5 on ha/azure/amd64"}},
			},
		},
		{
			name: "collects unattributed errors in a trailing gate-wide group",
			promotion: &sippy.FeatureGatePromotion{
				Errors: []string{
					"only 0 tests found, need at least 5 on ha/aws/amd64",
					"2 tests in jobs owned by this feature gate have a pass rate below 92%",
				},
				ResultsByVariant: []sippy.VariantPromotionResult{
					{
						Variants: map[string]string{"Architecture": "amd64", "Platform": "aws", "Topology": "ha"},
						Errors:   []string{"only 0 tests found, need at least 5 on ha/aws/amd64"},
					},
				},
			},
			want: []errorGroup{
				{Variant: "ha/aws/amd64", Errors: []string{"only 0 tests found, need at least 5 on ha/aws/amd64"}},
				{Errors: []string{"2 tests in jobs owned by this feature gate have a pass rate below 92%"}},
			},
		},
		{
			name: "variant names include network stack and os",
			promotion: &sippy.FeatureGatePromotion{
				Errors: []string{"only 0 tests found, need at least 5 on ha/metal/amd64/ipv6"},
				ResultsByVariant: []sippy.VariantPromotionResult{
					{
						Variants: map[string]string{"Architecture": "amd64", "NetworkStack": "ipv6", "OS": "rhel10", "Platform": "metal", "Topology": "ha"},
						Errors:   []string{"only 0 tests found, need at least 5 on ha/metal/amd64/ipv6"},
					},
				},
			},
			want: []errorGroup{
				{Variant: "ha/metal/amd64/ipv6/rhel10", Errors: []string{"only 0 tests found, need at least 5 on ha/metal/amd64/ipv6"}},
			},
		},
		{
			name: "per-variant errors missing from the aggregated list produce no group",
			promotion: &sippy.FeatureGatePromotion{
				Errors: []string{"only 0 tests found, need at least 5 on ha/aws/amd64"},
				ResultsByVariant: []sippy.VariantPromotionResult{
					{
						Variants: map[string]string{"Architecture": "amd64", "Platform": "gcp", "Topology": "ha"},
						Errors:   []string{"only 0 tests found, need at least 5 on ha/gcp/amd64"},
					},
				},
			},
			want: []errorGroup{
				{Errors: []string{"only 0 tests found, need at least 5 on ha/aws/amd64"}},
			},
		},
		{
			name:      "no errors yields no groups",
			promotion: &sippy.FeatureGatePromotion{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := groupPromotionErrors(tt.promotion)

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("groupPromotionErrors() =\n  %+v\nwant\n  %+v", got, tt.want)
			}
		})
	}
}

func Test_writePromotionMarkdown(t *testing.T) {
	tests := []struct {
		name            string
		report          *sippy.FeatureGateReport
		clusterProfiles sets.Set[string]
		table           promotionTable
		wantMarkdown    string
		wantOut         string
	}{
		{
			name: "insufficient with warnings and variant-attributed errors",
			report: &sippy.FeatureGateReport{
				FeatureGate: "TestGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: false,
					Errors:     []string{"only 0 tests found, need at least 5 on ha/aws/amd64"},
					Warnings:   []string{"variant ha/aws/amd64 includes candidate-tier data"},
					ResultsByVariant: []sippy.VariantPromotionResult{
						{
							Variants: map[string]string{"Architecture": "amd64", "Platform": "aws", "Topology": "ha"},
							Errors:   []string{"only 0 tests found, need at least 5 on ha/aws/amd64"},
						},
					},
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

  ha/aws/amd64:

    - only 0 tests found, need at least 5 on ha/aws/amd64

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

  gate-wide:

    - only 0 tests found, need at least 5 on ha/aws/amd64

`,
			wantOut: "INSUFFICIENT CI testing for \"NoLinkGate\".\n",
		},
		{
			name: "with a snapshot table",
			report: &sippy.FeatureGateReport{
				FeatureGate: "TableGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: false,
					Errors:     []string{"only 2 tests found, need at least 5 on ha/metal/amd64"},
					ResultsByVariant: []sippy.VariantPromotionResult{
						{
							Variants: map[string]string{"Architecture": "amd64", "NetworkStack": "ipv6", "Platform": "metal", "Topology": "ha"},
							Errors:   []string{"only 2 tests found, need at least 5 on ha/metal/amd64"},
						},
					},
				},
				Links: sippy.FeatureGateLinks{
					UIDetail: "https://sippy.example.com/sippy-ng/feature_gates/4.19/TableGate",
				},
			},
			clusterProfiles: sets.New[string]("SelfManagedHA"),
			table: promotionTable{
				Columns: []variantColumn{
					{Cloud: "aws", Architecture: "amd64", Topology: "external"},
					{Cloud: "metal", Architecture: "amd64", Topology: "ha", NetworkStack: "ipv6", Optional: true},
				},
				Rows: []promotionTableRow{
					{
						TestName: "[OCPFeatureGate:TableGate] shared test",
						Cells: []tableCell{
							{PassPercent: 100, SuccessfulRuns: 20, TotalRuns: 20, FailedRuns: 0, Failed: false, SippyURL: "https://sippy.example.com/sippy-ng/tests/4.19/analysis?test=shared&variant=hypershift"},
							{PassPercent: 93, SuccessfulRuns: 13, TotalRuns: 14, FailedRuns: 1, Failed: true, SippyURL: "https://sippy.example.com/sippy-ng/tests/4.19/analysis?test=shared&variant=metal"},
						},
					},
					{
						TestName: "metal only test",
						Cells: []tableCell{
							{Failed: true, SippyURL: "https://sippy.example.com/sippy-ng/tests/4.19/analysis?test=metal-only&variant=hypershift"},
							{Failed: true, SippyURL: "https://sippy.example.com/sippy-ng/tests/4.19/analysis?test=metal-only&variant=metal"},
						},
					},
				},
			},
			wantMarkdown: `# TableGate
Promoted to Default in: SelfManagedHA

INSUFFICIENT CI testing for "TableGate".

Sippy promotion analysis: https://sippy.example.com/sippy-ng/feature_gates/4.19/TableGate

**Blocking errors:**

  ha/metal/amd64/ipv6:

    - only 2 tests found, need at least 5 on ha/metal/amd64

| Test | hypershift <br/> aws <br/> amd64 | ha <br/> metal <br/> amd64 <br/> ipv6  |
| :------ | :---: | :---:  |
| [OCPFeatureGate:TableGate] shared test | 100% ( 20 / 20 ) | FAIL <br/> 93% ( 13 / 14 )  |
| metal only test | FAIL <br/> 0% ( 0 / 0 ) | FAIL <br/> 0% ( 0 / 0 )  |

`,
			wantOut: "INSUFFICIENT CI testing for \"TableGate\".\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			md := utils.NewMarkdown("test")
			out := &bytes.Buffer{}

			writePromotionMarkdown(md, out, tt.report, classifyPromotion(tt.report), tt.clusterProfiles, tt.table)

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
        .alert ul { margin: 8px 0 0 0; }
        .error-group { font-weight: bold; list-style-type: none; }
        p.open-in-sippy { margin-top: 8px; }
        .sortable { cursor: pointer; user-select: none; }
        .sortable:hover { background-color: #e9ecef; }
        .sort-indicator::after { content: ' \2195'; opacity: 0.3; font-size: 0.8em; }
        .sort-asc::after { content: ' \2191'; opacity: 1; font-size: 0.8em; }
        .sort-desc::after { content: ' \2193'; opacity: 1; font-size: 0.8em; }
        .fail-cell { background-color: #f8d7da; }
        .pass-cell { background-color: #d4edda; }
        .test-name { max-width: 500px; word-wrap: break-word; font-size: 0.85em; text-align: left; }
        table { width: 100%; border-collapse: collapse; margin-bottom: 2em; }
        th, td { border: 1px solid #dee2e6; padding: 8px; text-align: center; vertical-align: middle; }
        th:first-child, td:first-child { text-align: left; }
        th { background-color: #f8f9fa; }
        .network-stack { font-weight: bold; color: #0056b3; }
        a.cell-link { color: inherit; text-decoration: none; display: block; }
        a.cell-link:hover { text-decoration: underline; }
    </style>
</head>
<body>
<div class="container-fluid">
    <h1>FeatureGate Promotion Summary</h1>
`

const htmlReportSuffix = `
</div>
<script>
document.addEventListener('DOMContentLoaded', function() {
    document.querySelectorAll('th.sortable').forEach(function(th) {
        th.addEventListener('click', function() {
            sortTable(this.dataset.table, parseInt(this.dataset.col), this.dataset.sort, this);
        });
    });
});

var sortStates = {};

function sortTable(tableIdx, colIdx, sortType, header) {
    var table = document.getElementById('table-' + tableIdx);
    if (!table) return;
    var tbody = table.querySelector('tbody');
    var rows = Array.from(tbody.querySelectorAll('tr'));
    var headers = table.querySelectorAll('th');

    var key = tableIdx + '-' + colIdx;
    if (sortStates[key] === 'asc') {
        sortStates[key] = 'desc';
    } else {
        sortStates[key] = 'asc';
    }
    var ascending = sortStates[key] === 'asc';

    headers.forEach(function(h) {
        h.classList.remove('sort-asc', 'sort-desc');
        h.classList.add('sort-indicator');
    });
    header.classList.remove('sort-indicator');
    header.classList.add(ascending ? 'sort-asc' : 'sort-desc');

    rows.sort(function(a, b) {
        var valA, valB;
        if (sortType === 'text') {
            valA = a.cells[colIdx].textContent.trim().toLowerCase();
            valB = b.cells[colIdx].textContent.trim().toLowerCase();
            return ascending ? valA.localeCompare(valB) : valB.localeCompare(valA);
        } else {
            valA = parseInt(a.cells[colIdx].getAttribute('data-pass-percent') || '0', 10);
            valB = parseInt(b.cells[colIdx].getAttribute('data-pass-percent') || '0', 10);
            return ascending ? valA - valB : valB - valA;
        }
    });

    rows.forEach(function(row) { tbody.appendChild(row); });
}
</script>
</body>
</html>
`

func Test_buildHTMLFeatureGate(t *testing.T) {
	tests := []struct {
		name           string
		report         *sippy.FeatureGateReport
		table          promotionTable
		wantAlertClass string
		wantBody       string
	}{
		{
			name: "insufficient gate groups errors by variant in the danger banner",
			report: &sippy.FeatureGateReport{
				FeatureGate: "BadGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: false,
					Errors:     []string{"only 0 tests found, need at least 5 on ha/aws/amd64", "bad <tag>"},
					Warnings:   []string{"candidate-tier data"},
					ResultsByVariant: []sippy.VariantPromotionResult{
						{
							Variants: map[string]string{"Architecture": "amd64", "Platform": "aws", "Topology": "ha"},
							Errors:   []string{"only 0 tests found, need at least 5 on ha/aws/amd64"},
						},
					},
				},
				Links: sippy.FeatureGateLinks{
					UIDetail: "https://sippy.example.com/sippy-ng/feature_gates/4.19/BadGate",
				},
			},
			wantAlertClass: "alert-danger",
			wantBody: `    <h2>BadGate</h2>
    <div class="alert alert-danger">INSUFFICIENT CI testing for &#34;BadGate&#34;.
        <br><strong>Non-blocking warnings:</strong>
        <ul>
            <li>candidate-tier data</li>
        </ul>
        <br><strong>Blocking errors:</strong>
        <ul>
            <li class="error-group">ha/aws/amd64
                <ul>
                    <li>only 0 tests found, need at least 5 on ha/aws/amd64</li>
                </ul>
            </li>
            <li class="error-group">gate-wide
                <ul>
                    <li>bad &lt;tag&gt;</li>
                </ul>
            </li>
        </ul>
    </div>
    <p class="open-in-sippy"><a class="btn btn-primary btn-lg" href="https://sippy.example.com/sippy-ng/feature_gates/4.19/BadGate" target="_blank" rel="noopener">View current results in Sippy</a></p>`,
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
    <div class="alert alert-warning">CI testing issues found for &#34;WarnedGate&#34; (non-blocking warnings).
        <br><strong>Non-blocking warnings:</strong>
        <ul>
            <li>candidate-tier data</li>
        </ul>
    </div>
    <p class="open-in-sippy"><a class="btn btn-primary btn-lg" href="https://sippy.example.com/sippy-ng/feature_gates/4.19/WarnedGate" target="_blank" rel="noopener">View current results in Sippy</a></p>`,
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
    <div class="alert alert-success">Sufficient CI testing for &#34;GoodGate&#34;.
    </div>
    <p class="open-in-sippy"><a class="btn btn-primary btn-lg" href="https://sippy.example.com/sippy-ng/feature_gates/4.19/GoodGate" target="_blank" rel="noopener">View current results in Sippy</a></p>`,
		},
		{
			name: "gate with a snapshot table renders the sortable matrix",
			report: &sippy.FeatureGateReport{
				FeatureGate: "TableGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: false,
					Errors:     []string{"only 2 tests found, need at least 5 on ha/metal/amd64"},
					ResultsByVariant: []sippy.VariantPromotionResult{
						{
							Variants: map[string]string{"Architecture": "amd64", "NetworkStack": "ipv6", "Platform": "metal", "Topology": "ha"},
							Errors:   []string{"only 2 tests found, need at least 5 on ha/metal/amd64"},
						},
					},
				},
				Links: sippy.FeatureGateLinks{
					UIDetail: "https://sippy.example.com/sippy-ng/feature_gates/4.19/TableGate",
				},
			},
			table: promotionTable{
				Columns: []variantColumn{
					{Cloud: "aws", Architecture: "amd64", Topology: "external"},
					{Cloud: "metal", Architecture: "amd64", Topology: "ha", NetworkStack: "ipv6", Optional: true},
				},
				Rows: []promotionTableRow{
					{
						TestName: "[OCPFeatureGate:TableGate] shared test",
						Cells: []tableCell{
							{PassPercent: 100, SuccessfulRuns: 20, TotalRuns: 20, FailedRuns: 0, Failed: false, SippyURL: "https://sippy.example.com/sippy-ng/tests/4.19/analysis?test=shared&variant=hypershift"},
							{PassPercent: 93, SuccessfulRuns: 13, TotalRuns: 14, FailedRuns: 1, Failed: true, SippyURL: "https://sippy.example.com/sippy-ng/tests/4.19/analysis?test=shared&variant=metal"},
						},
					},
					{
						TestName: "metal only test",
						Cells: []tableCell{
							{Failed: true, SippyURL: "https://sippy.example.com/sippy-ng/tests/4.19/analysis?test=metal-only&variant=hypershift"},
							{Failed: true, SippyURL: "https://sippy.example.com/sippy-ng/tests/4.19/analysis?test=metal-only&variant=metal"},
						},
					},
				},
			},
			wantAlertClass: "alert-danger",
			wantBody: `    <h2>TableGate</h2>
    <div class="alert alert-danger">INSUFFICIENT CI testing for &#34;TableGate&#34;.
        <br><strong>Blocking errors:</strong>
        <ul>
            <li class="error-group">ha/metal/amd64/ipv6
                <ul>
                    <li>only 2 tests found, need at least 5 on ha/metal/amd64</li>
                </ul>
            </li>
        </ul>
    </div>
    <table id="table-0">
        <thead>
            <tr>
                <th class="sortable sort-indicator" data-table="0" data-col="0" data-sort="text">Test Name</th>
                <th class="sortable sort-indicator" data-table="0" data-col="1" data-sort="percent">
                    hypershift<br>aws<br>amd64
                </th>
                <th class="sortable sort-indicator" data-table="0" data-col="2" data-sort="percent">
                    ha<br>metal<br>amd64<br><span class="network-stack">ipv6</span><br><em>(Optional)</em>
                </th>
            </tr>
        </thead>
        <tbody>
            <tr>
                <td class="test-name">[OCPFeatureGate:TableGate] shared test</td>
                <td class="pass-cell" data-pass-percent="100"><a class="cell-link" href="https://sippy.example.com/sippy-ng/tests/4.19/analysis?test=shared&amp;variant=hypershift" target="_blank" rel="noopener">100% (20 / 20)</a>
                </td>
                <td class="fail-cell" data-pass-percent="93"><a class="cell-link" href="https://sippy.example.com/sippy-ng/tests/4.19/analysis?test=shared&amp;variant=metal" target="_blank" rel="noopener"><strong>FAIL</strong><br>93% (13 / 14)<br><small>1 failed</small></a>
                </td>
            </tr>
            <tr>
                <td class="test-name">metal only test</td>
                <td class="fail-cell" data-pass-percent="0"><a class="cell-link" href="https://sippy.example.com/sippy-ng/tests/4.19/analysis?test=metal-only&amp;variant=hypershift" target="_blank" rel="noopener"><strong>FAIL</strong><br>0% (0 / 0)</a>
                </td>
                <td class="fail-cell" data-pass-percent="0"><a class="cell-link" href="https://sippy.example.com/sippy-ng/tests/4.19/analysis?test=metal-only&amp;variant=metal" target="_blank" rel="noopener"><strong>FAIL</strong><br>0% (0 / 0)</a>
                </td>
            </tr>
        </tbody>
    </table>
    <p class="open-in-sippy"><a class="btn btn-primary btn-lg" href="https://sippy.example.com/sippy-ng/feature_gates/4.19/TableGate" target="_blank" rel="noopener">View current results in Sippy</a></p>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gate := buildHTMLFeatureGate(tt.report, classifyPromotion(tt.report), tt.table)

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

func Test_buildPromotionTable(t *testing.T) {
	tests := []struct {
		name        string
		report      *sippy.FeatureGateReport
		wantColumns []variantColumn
		wantRows    []promotionTableRow // compared with SippyURLs stripped
	}{
		{
			name: "matrix from results_by_variant",
			report: &sippy.FeatureGateReport{
				FeatureGate: "TableGate",
				Release:     "4.19",
				Promotion: &sippy.FeatureGatePromotion{
					Sufficient: false,
					ResultsByVariant: []sippy.VariantPromotionResult{
						{
							Variants: map[string]string{
								"Architecture": "amd64",
								"Capability":   "TableGate",
								"Platform":     "aws",
								"Topology":     "external",
							},
							// no test results: every cell in this column fails with zero runs
						},
						{
							Variants: map[string]string{
								"Architecture": "amd64",
								"Capability":   "TableGate",
								"Platform":     "metal",
								"NetworkStack": "ipv6",
								"Topology":     "ha",
							},
							Optional: true,
							TestResults: []sippy.PromotionTestResult{
								{TestName: "[OCPFeatureGate:TableGate] shared test", TotalRuns: 20, SuccessfulRuns: 20, FailedRuns: 0, PassPercent: 1, Sufficient: true},
								{TestName: "metal only test", TotalRuns: 2, SuccessfulRuns: 1, FailedRuns: 1, PassPercent: 0.5, Sufficient: false},
							},
						},
						{
							Variants: map[string]string{
								"Architecture": "amd64",
								"Capability":   "TableGate",
								"Platform":     "aws",
								"Topology":     "ha",
							},
							TestResults: []sippy.PromotionTestResult{
								{TestName: "[OCPFeatureGate:TableGate] shared test", TotalRuns: 14, SuccessfulRuns: 13, FailedRuns: 1, PassPercent: 0.93, Sufficient: false},
							},
						},
					},
				},
			},
			wantColumns: []variantColumn{
				{Cloud: "aws", Architecture: "amd64", Topology: "external"},
				{Cloud: "aws", Architecture: "amd64", Topology: "ha"},
				{Cloud: "metal", Architecture: "amd64", Topology: "ha", NetworkStack: "ipv6", Optional: true},
			},
			wantRows: []promotionTableRow{
				{
					TestName: "[OCPFeatureGate:TableGate] shared test",
					Cells: []tableCell{
						{Failed: true},
						{PassPercent: 93, SuccessfulRuns: 13, TotalRuns: 14, FailedRuns: 1, Failed: true},
						{PassPercent: 100, SuccessfulRuns: 20, TotalRuns: 20, FailedRuns: 0},
					},
				},
				{
					TestName: "metal only test",
					Cells: []tableCell{
						{Failed: true},
						{Failed: true},
						{PassPercent: 50, SuccessfulRuns: 1, TotalRuns: 2, FailedRuns: 1, Failed: true},
					},
				},
			},
		},
		{
			name:   "nil promotion yields an empty table",
			report: &sippy.FeatureGateReport{FeatureGate: "NoAnalysisGate", Release: "4.19"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildPromotionTable(tt.report, "4.19")

			if !reflect.DeepEqual(got.Columns, tt.wantColumns) {
				t.Errorf("Columns =\n  %+v\nwant\n  %+v", got.Columns, tt.wantColumns)
			}

			var gotRows []promotionTableRow
			if len(got.Rows) > 0 {
				gotRows = make([]promotionTableRow, len(got.Rows))
				for i, row := range got.Rows {
					gotRows[i].TestName = row.TestName
					gotRows[i].Cells = make([]tableCell, len(row.Cells))
					for j, cell := range row.Cells {
						if cell.SippyURL == "" {
							t.Errorf("cell (%d,%d) has no SippyURL", i, j)
						}
						cell.SippyURL = ""
						gotRows[i].Cells[j] = cell
					}
				}
			}
			if !reflect.DeepEqual(gotRows, tt.wantRows) {
				t.Errorf("Rows =\n  %+v\nwant\n  %+v", gotRows, tt.wantRows)
			}
		})
	}
}

func Test_buildPromotionTable_cellURLs(t *testing.T) {
	report := &sippy.FeatureGateReport{
		FeatureGate: "URLGate",
		Release:     "4.19",
		Promotion: &sippy.FeatureGatePromotion{
			ResultsByVariant: []sippy.VariantPromotionResult{
				{
					Variants: map[string]string{"Architecture": "amd64", "Platform": "aws", "Topology": "external"},
					TestResults: []sippy.PromotionTestResult{
						{TestName: "some test", TotalRuns: 14, SuccessfulRuns: 14, PassPercent: 1, Sufficient: true},
					},
				},
			},
		},
	}

	table := buildPromotionTable(report, "4.19")
	if len(table.Rows) != 1 || len(table.Rows[0].Cells) != 1 {
		t.Fatalf("table shape = %+v, want one row with one cell", table)
	}

	cellURL := table.Rows[0].Cells[0].SippyURL
	u, err := url.Parse(cellURL)
	if err != nil {
		t.Fatalf("failed to parse cell URL %q: %v", cellURL, err)
	}
	if want := "/sippy-ng/tests/4.19/analysis"; u.Path != want {
		t.Errorf("cell URL path = %q, want %q", u.Path, want)
	}
	if got := u.Query().Get("test"); got != "some test" {
		t.Errorf("cell URL test param = %q, want %q", got, "some test")
	}
	// the drill-down must use the raw topology, not the display name
	if !strings.Contains(u.Query().Get("filters"), "Topology:external") {
		t.Errorf("cell URL filters should include the raw external topology, got %q", u.Query().Get("filters"))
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
