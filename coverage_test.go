package main

import (
	"strings"
	"testing"
)

func TestArticleCoverage(t *testing.T) {
	p := auditPage(t, "<article><p>正文</p></article>")
	p.job.Mode = "static"
	if err := p.extract(); err != nil || p.Coverage != "" {
		t.Fatal("legacy", p.Coverage, err)
	}
	p.ReportCoverage = true
	if err := p.extract(); err != nil || p.Coverage != "complete" {
		t.Fatal(p.Coverage, err)
	}
	p.Select = "p"
	if err := p.extract(); err != nil || p.Coverage != "unknown" {
		t.Fatal("selection", p.Coverage, err)
	}
	p.Select = ""
	p.job.Mode = "js"
	if err := p.extract(); err != nil || p.Coverage != "unknown" {
		t.Fatal("js", p.Coverage, err)
	}
	p = auditPage(t, "<p>"+strings.Repeat("界", maxText)+"</p>")
	p.job.Mode = "static"
	p.ReportCoverage = true
	p.Signals = make([]string, 12)
	if err := p.extract(); err != nil || p.Coverage != "incomplete" {
		t.Fatal("warning cap", p.Coverage, err)
	}
	p.Coverage = "complete"
	p.fail("expect", nil)
	if p.Coverage != "incomplete" {
		t.Fatal("failed frame")
	}
}
