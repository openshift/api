package utils

type HTMLTemplateData struct {
	FeatureGates []HTMLFeatureGate
}

type HTMLFeatureGate struct {
	Name        string
	Message     string
	AlertClass  string
	Errors      []string
	Warnings    []string
	UIDetailURL string
}

// HTMLTemplateSrc renders the feature gate promotion summary report.
//
// Actions use the {{- whitespace-trim marker so that conditionals and ranges
// do not leave blank or whitespace-only lines in the rendered document: each
// block renders as a contiguous run of normally indented lines.
const HTMLTemplateSrc = `<!DOCTYPE html>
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
    {{- if not .FeatureGates}}
    <p>No new Default FeatureGates found.</p>
    {{- end}}
    {{- range $fg := .FeatureGates}}
    <h2>{{$fg.Name}}</h2>
    <div class="alert {{$fg.AlertClass}}">{{$fg.Message}}</div>
    {{- if $fg.Warnings}}
    <h4>Non-blocking warnings</h4>
    <ul>
        {{- range $fg.Warnings}}
        <li>{{.}}</li>
        {{- end}}
    </ul>
    {{- end}}
    {{- if $fg.Errors}}
    <h4>Blocking errors</h4>
    <ul>
        {{- range $fg.Errors}}
        <li>{{.}}</li>
        {{- end}}
    </ul>
    {{- end}}
    {{- if $fg.UIDetailURL}}
    <h4>Sippy analysis</h4>
    <iframe src="{{$fg.UIDetailURL}}" class="sippy-frame" title="Sippy analysis for {{$fg.Name}}"></iframe>
    <p class="open-in-sippy"><a href="{{$fg.UIDetailURL}}" target="_blank" rel="noopener">Open in Sippy</a></p>
    {{- end}}
    {{- end}}
</div>
</body>
</html>
`
