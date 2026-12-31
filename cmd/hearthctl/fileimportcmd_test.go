package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/docs"
)

type importRun struct {
	super, have       bool
	made              int
	madePlan          importPlan
	madeName          string
	audits            []map[string]any
	makeErr, auditErr error
}

func (r *importRun) deps() fileImportDeps {
	return fileImportDeps{
		isSuper:  func(context.Context, string, string) (bool, error) { return r.super, nil },
		existing: func(context.Context, string, *string, string, string) (bool, error) { return r.have, nil },
		make: func(_ context.Context, _, _ string, _ *string, p importPlan, filename string, _ []byte) (string, error) {
			r.made++
			r.madePlan, r.madeName = p, filename
			return "doc-1", r.makeErr
		},
		audit: func(_ context.Context, _, _, _ string, d map[string]any) error {
			r.audits = append(r.audits, d)
			return r.auditErr
		},
	}
}

func imp(name string, data string) fileImportInput {
	return fileImportInput{Filename: name, Reason: "Nidia offboarding", PersonLabel: "danielle@fireballz.ai", SpaceLabel: "Marketing", Data: []byte(data)}
}

func TestPlanByExtension(t *testing.T) {
	cases := []struct {
		name, data, kind string
		keep             bool
	}{
		{"brochure.pdf", "%PDF-1.7\nx", docs.KindPDF, true},
		{"list.csv", "a,b\n1,2\n", docs.KindSheet, false},
		{"notes.md", "# hi", docs.KindDoc, false},
		{"commercial.mp4", "binary", docs.KindDoc, true},
		{"Photos.zip", "PK", docs.KindDoc, true},
		{"standup.loop", "{}", docs.KindDoc, true},
	}
	for _, c := range cases {
		p, err := planFileImport(c.name, "", []byte(c.data))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if p.Kind != c.kind || p.KeepOrig != c.keep {
			t.Errorf("%s: kind %s keep %v, want %s %v", c.name, p.Kind, p.KeepOrig, c.kind, c.keep)
		}
	}
}

func TestPlanTitleComesFromTheNameOrTheFlag(t *testing.T) {
	p, _ := planFileImport("EMBERNET cutsheet.pdf", "", []byte("%PDF-1.4"))
	if p.Title != "EMBERNET cutsheet" {
		t.Errorf("title %q", p.Title)
	}
	p, _ = planFileImport("a.pdf", "Cut sheet", []byte("%PDF-1.4"))
	if p.Title != "Cut sheet" {
		t.Errorf("title %q", p.Title)
	}
}

func TestPlanRefusesAnEmptyFileAndAFakePDF(t *testing.T) {
	if _, err := planFileImport("a.pdf", "", nil); err == nil {
		t.Error("an empty file was accepted")
	}
	if _, err := planFileImport("a.pdf", "", []byte("not a pdf")); err == nil || !strings.Contains(err.Error(), "PDF") {
		t.Errorf("a fake PDF was accepted: %v", err)
	}
	if _, err := planFileImport("a.docx", "", []byte("not a zip")); err == nil {
		t.Error("a broken docx was accepted")
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	r := &importRun{super: true}
	var out bytes.Buffer
	if err := fileImport(context.Background(), r.deps(), "o", "a", "p", nil, imp("a.pdf", "%PDF-1.4"), false, &out); err != nil {
		t.Fatal(err)
	}
	if r.made != 0 || len(r.audits) != 0 || !strings.Contains(out.String(), "would file") || !strings.Contains(out.String(), "-apply") {
		t.Fatalf("made %d audits %d out %q", r.made, len(r.audits), out.String())
	}
}

func TestApplyMakesItAndAuditsWhoRanItAndWhy(t *testing.T) {
	r := &importRun{super: true}
	var out bytes.Buffer
	if err := fileImport(context.Background(), r.deps(), "o", "a", "p", nil, imp("a.pdf", "%PDF-1.4"), true, &out); err != nil {
		t.Fatal(err)
	}
	if r.made != 1 || len(r.audits) != 1 {
		t.Fatalf("made %d audits %d", r.made, len(r.audits))
	}
	a := r.audits[0]
	if a["reason"] != "Nidia offboarding" || a["person"] != "danielle@fireballz.ai" || a["bytes"] != 8 || len(a["sha256"].(string)) != 64 {
		t.Errorf("audit detail %v", a)
	}
	if !strings.Contains(out.String(), "sha256") {
		t.Errorf("the line should carry the hash: %q", out.String())
	}
}

func TestANonSuperAdminIsRefusedAndNothingIsWritten(t *testing.T) {
	r := &importRun{super: false}
	err := fileImport(context.Background(), r.deps(), "o", "a", "p", nil, imp("a.pdf", "%PDF-1.4"), true, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "super admin") || r.made != 0 {
		t.Fatalf("err %v made %d", err, r.made)
	}
}

func TestAReasonIsRequired(t *testing.T) {
	r := &importRun{super: true}
	in := imp("a.pdf", "%PDF-1.4")
	in.Reason = " "
	if err := fileImport(context.Background(), r.deps(), "o", "a", "p", nil, in, true, &bytes.Buffer{}); err == nil || r.made != 0 {
		t.Fatalf("err %v made %d", err, r.made)
	}
}

func TestRunningItTwiceFilesItOnce(t *testing.T) {
	r := &importRun{super: true, have: true}
	var out bytes.Buffer
	if err := fileImport(context.Background(), r.deps(), "o", "a", "p", nil, imp("a.pdf", "%PDF-1.4"), true, &out); err != nil {
		t.Fatal(err)
	}
	if r.made != 0 || !strings.Contains(out.String(), "nothing to do") {
		t.Fatalf("made %d out %q", r.made, out.String())
	}
}

func TestAFailedMakeWritesNoAuditRow(t *testing.T) {
	r := &importRun{super: true, makeErr: context.DeadlineExceeded}
	if err := fileImport(context.Background(), r.deps(), "o", "a", "p", nil, imp("a.pdf", "%PDF-1.4"), true, &bytes.Buffer{}); err == nil || len(r.audits) != 0 {
		t.Fatalf("err %v audits %d", err, len(r.audits))
	}
}
