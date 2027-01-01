package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestDocumentMarkdown(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{`<pre><code class="language-go">fmt.Println("ok")</code></pre>`, "```go\nfmt.Println(\"ok\")\n```"},
		{`<pre class="lang-c++">a` + "\x60\x60\x60" + `b</pre>`, "````c++\na```b\n````"},
		{`<pre class="language-invalid&lt;">safe</pre>`, "```\nsafe\n```"},
		{`<table><thead><tr><th>Flag</th><th>Meaning</th></tr></thead><tbody><tr><td>fmt</td><td>a|b</td></tr></tbody></table>`, "| Flag | Meaning |\n| --- | --- |\n| fmt | a\\|b |"},
		{`<table><tr><th>Type</th></tr><tr><td><code>int|string</code></td></tr></table>`, "| Type |\n| --- |\n| int\\|string |"},
		{`<dl><dt>CPU</dt><dd>Two cores</dd><dt>Memory</dt><dd>1.8 GiB</dd></dl>`, "- **CPU**: Two cores\n- **Memory**: 1.8 GiB"},
	} {
		p := auditPage(t, "<main>"+tc.src+"</main>")
		p.Format = "doc-md"
		if err := p.extract(); err != nil || p.Text != tc.want {
			t.Errorf("%v got %q want %q", err, p.Text, tc.want)
		}
	}
}

func TestDocumentFallback(t *testing.T) {
	for _, src := range []string{
		`<table><tr><th>API</th></tr><tr><td colspan="2">value</td></tr></table>`,
		`<table><tr><th>API</th></tr><tr><td><table><tr><td>value</td></tr></table></td></tr></table>`,
		`<a href="/api"><table><tr><th>API</th></tr><tr><td rowspan="2">value</td></tr><tr></tr></table></a>`,
		`<table><tr><td>API</td></tr><tr><td>value</td></tr></table>`,
		`<table><tr><th>API</th></tr><tr><td>value</td><td>extra</td></tr></table>`,
		`<table><caption>Details</caption><tr><th>API</th></tr><tr><td>value</td></tr></table>`,
		`<dl><dt>API</dt><dd>value</dd><dd>extra</dd></dl>`,
		`<dl><dt>API</dt><dd><a href="/v">value</a></dd></dl>`,
	} {
		p := auditPage(t, "<main>"+src+"</main>")
		p.Format = "doc-md"
		if err := p.extract(); err != nil || !strings.Contains(p.Text, "API") || !strings.Contains(p.Text, "value") || strings.Contains(p.Text, "| ---") || strings.Contains(p.Text, "**API**") {
			t.Errorf("%v fallback %q", err, p.Text)
		}
		if !slices.Contains(p.Signals, "format_fallback") || slices.Contains(p.Signals, tableStructureIncomplete) != strings.Contains(src, "<table") {
			t.Errorf("missing or incorrect fallback notice: %v", p.Signals)
		}
	}
}

func TestTableWarningOnStructuredOutput(t *testing.T) {
	const complex = `<table><tr><th>Region</th><th>Units</th></tr><tr><td colspan="2">North</td></tr><tr><td>South</td><td><table><tr><td>28</td></tr></table></td></tr></table>`
	const simple = `<table><tr><th>Region</th><th>Units</th></tr><tr><td>North</td><td>28</td></tr></table>`
	for _, tc := range []struct {
		name, body string
		warning    bool
	}{
		{"complex", complex, true},
		{"simple", simple, false},
		{"hidden", "<div hidden>" + complex + "</div>", false},
	} {
		for _, format := range []string{"json", "jsonl"} {
			t.Run(tc.name+"/"+format, func(t *testing.T) {
				src := "<article><p>Before</p>" + tc.body + "<p>After</p></article>"
				p := auditPage(t, src)
				p.job.Mode = "static"
				p.Format = format
				p.ReportCoverage = true
				if err := p.extract(); err != nil {
					t.Fatal(err)
				}
				var out bytes.Buffer
				printResult(&out, *p.result, format, false, true)
				var got result
				if err := json.Unmarshal(out.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				if slices.Contains(got.Signals, tableStructureIncomplete) != tc.warning {
					t.Fatalf("wrong warnings: %v", got.Signals)
				}
				if got.Coverage != "complete" {
					t.Fatalf("body text coverage: %q", got.Coverage)
				}
				plain := auditPage(t, src)
				plain.Format = "text"
				if err := plain.extract(); err != nil || got.Text != plain.Text {
					t.Fatalf("ordinary text changed: %q / %q (%v)", got.Text, plain.Text, err)
				}
			})
		}
	}
}

func TestDocumentOptIn(t *testing.T) {
	const src = `<main><pre><code class="language-go">x</code></pre><table><tr><th>Flag</th></tr><tr><td>a|b</td></tr></table></main>`
	for _, f := range []string{"text", "json", "jsonl", "md"} {
		p := auditPage(t, src)
		p.Format = f
		if err := p.extract(); err != nil || !strings.Contains(p.Text, "a|b") || strings.Contains(p.Text, "```go") || strings.Contains(p.Text, "| --- |") {
			t.Errorf("ordinary %s output changed: %q, %v", f, p.Text, err)
		}
	}
}

func TestDocumentHints(t *testing.T) {
	const src = `<script type="application/ld+json">secret</script><script type="application/ld+json">secret</script><script id="__NEXT_DATA__" type="application/json">secret</script><main><h1>API</h1></main>`
	for _, mode := range []string{"outline", "section", "default"} {
		p := auditPage(t, src)
		p.WantOutline = mode == "outline"
		if mode == "section" {
			p.Section = 1
		}
		if err := p.extract(); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(p.result)
		if strings.Contains(string(b), "secret") || strings.Contains(string(b), `"structured_data":["json-ld","next-data"]`) != (mode == "outline") {
			t.Errorf("%s: %s", mode, b)
		}
	}
}
