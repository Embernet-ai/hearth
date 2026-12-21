package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/schedule"
)

type docRun struct {
	manage, have     bool
	stored, added    int
	addedDoc         schedule.Document
	live, archived   []string
	storeErr, addErr error
}

func (r *docRun) deps() personDocDeps {
	return personDocDeps{
		manages:  func(context.Context, string, string) (bool, error) { return r.manage, nil },
		existing: func(context.Context, string, string) (bool, error) { return r.have, nil },
		liveIDs:  func(context.Context, string, string) ([]string, error) { return r.live, nil },
		archive:  func(_ context.Context, _, _, id string) error { r.archived = append(r.archived, id); return nil },
		store: func(context.Context, string, string, string, personDocInput) (string, error) {
			r.stored++
			return "file-1", r.storeErr
		},
		add: func(_ context.Context, _, _, _ string, d schedule.Document) error {
			r.added++
			r.addedDoc = d
			return r.addErr
		},
	}
}

var pdfInput = personDocInput{Name: "Cybersecurity Awareness Training certificate", Description: "d", Filename: "c.pdf", Data: []byte("%PDF-1.7\nbody")}

func TestPersonDocumentDryRunWritesNothing(t *testing.T) {
	r := &docRun{manage: true}
	var out bytes.Buffer
	if err := filePersonDocument(context.Background(), r.deps(), "o", "a", "p", "p@x", pdfInput, false, &out); err != nil {
		t.Fatal(err)
	}
	if r.stored != 0 || r.added != 0 {
		t.Fatalf("a dry run wrote: stored %d, added %d", r.stored, r.added)
	}
	if !strings.Contains(out.String(), "would file") || !strings.Contains(out.String(), "-apply") {
		t.Errorf("a dry run should say what it would do: %q", out.String())
	}
}

func TestPersonDocumentApplyStoresThenFilesWithTheFileID(t *testing.T) {
	r := &docRun{manage: true}
	in := pdfInput
	exp := time.Date(2027, 11, 15, 0, 0, 0, 0, time.UTC)
	in.Expires = &exp
	var out bytes.Buffer
	if err := filePersonDocument(context.Background(), r.deps(), "o", "a", "p", "p@x", in, true, &out); err != nil {
		t.Fatal(err)
	}
	if r.stored != 1 || r.added != 1 {
		t.Fatalf("stored %d, added %d", r.stored, r.added)
	}
	if r.addedDoc.FileKey != "file-1" || r.addedDoc.Name != in.Name || r.addedDoc.ExpiresOn == nil || !r.addedDoc.ExpiresOn.Equal(exp) {
		t.Errorf("profile document: %+v", r.addedDoc)
	}
	if !strings.Contains(out.String(), "/pdf/file-1") {
		t.Errorf("it should say where the file opens: %q", out.String())
	}
}

func TestPersonDocumentIsRefusedForANonManagerAndWritesNothing(t *testing.T) {
	r := &docRun{manage: false}
	err := filePersonDocument(context.Background(), r.deps(), "o", "a", "p", "p@x", pdfInput, true, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "not a manager") {
		t.Fatalf("a non manager was not refused: %v", err)
	}
	if r.stored != 0 || r.added != 0 {
		t.Fatal("a refused run wrote something")
	}
}

func TestPersonDocumentLeavesAnExistingOneAlone(t *testing.T) {
	r := &docRun{manage: true, have: true}
	var out bytes.Buffer
	if err := filePersonDocument(context.Background(), r.deps(), "o", "a", "p", "p@x", pdfInput, true, &out); err != nil {
		t.Fatal(err)
	}
	if r.stored != 0 || r.added != 0 || !strings.Contains(out.String(), "already has") {
		t.Fatalf("filed twice: stored %d, added %d, %q", r.stored, r.added, out.String())
	}
}

func TestPersonDocumentRefusesWhatIsNotAPDFOrHasNoName(t *testing.T) {
	r := &docRun{manage: true}
	bad := pdfInput
	bad.Data = []byte("hello, not a pdf")
	if err := filePersonDocument(context.Background(), r.deps(), "o", "a", "p", "p@x", bad, true, &bytes.Buffer{}); err == nil {
		t.Error("a file that is not a PDF was accepted")
	}
	bad = pdfInput
	bad.Name = "  "
	if err := filePersonDocument(context.Background(), r.deps(), "o", "a", "p", "p@x", bad, true, &bytes.Buffer{}); err == nil {
		t.Error("a blank name was accepted")
	}
	bad = pdfInput
	bad.Data = nil
	if err := filePersonDocument(context.Background(), r.deps(), "o", "a", "p", "p@x", bad, true, &bytes.Buffer{}); err == nil {
		t.Error("an empty file was accepted")
	}
	if r.stored != 0 || r.added != 0 {
		t.Fatal("a refused run wrote something")
	}
}

func TestPersonDocumentReportsAStoredFileWhoseProfileRowFailed(t *testing.T) {
	r := &docRun{manage: true, addErr: errors.New("boom")}
	err := filePersonDocument(context.Background(), r.deps(), "o", "a", "p", "p@x", pdfInput, true, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "file-1") {
		t.Fatalf("the stored file id should be in the error so nothing is lost: %v", err)
	}
}

func TestPersonDocumentReplaceFilesTheNewOneAndArchivesTheOld(t *testing.T) {
	r := &docRun{manage: true, have: true, live: []string{"old-1"}}
	in := pdfInput
	in.Replace = true
	var out bytes.Buffer
	if err := filePersonDocument(context.Background(), r.deps(), "o", "a", "p", "p@x", in, true, &out); err != nil {
		t.Fatal(err)
	}
	if r.stored != 1 || r.added != 1 || len(r.archived) != 1 || r.archived[0] != "old-1" {
		t.Fatalf("stored %d, added %d, archived %v", r.stored, r.added, r.archived)
	}
	if !strings.Contains(out.String(), "replaced") {
		t.Errorf("output: %q", out.String())
	}
}

func TestPersonDocumentWithoutReplaceLeavesAnExistingOneAlone(t *testing.T) {
	r := &docRun{manage: true, have: true, live: []string{"old-1"}}
	if err := filePersonDocument(context.Background(), r.deps(), "o", "a", "p", "p@x", pdfInput, true, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if r.stored != 0 || r.added != 0 || len(r.archived) != 0 {
		t.Fatalf("it wrote without -replace: stored %d, added %d, archived %v", r.stored, r.added, r.archived)
	}
}

func TestPersonDocumentReplaceDryRunWritesNothing(t *testing.T) {
	r := &docRun{manage: true, have: true, live: []string{"old-1"}}
	in := pdfInput
	in.Replace = true
	var out bytes.Buffer
	if err := filePersonDocument(context.Background(), r.deps(), "o", "a", "p", "p@x", in, false, &out); err != nil {
		t.Fatal(err)
	}
	if r.stored != 0 || r.added != 0 || len(r.archived) != 0 || !strings.Contains(out.String(), "would replace") {
		t.Fatalf("dry run: %d %d %v %q", r.stored, r.added, r.archived, out.String())
	}
}

func TestPersonDocumentReplaceKeepsTheOldWhenFilingTheNewFails(t *testing.T) {
	r := &docRun{manage: true, have: true, live: []string{"old-1"}, addErr: errors.New("boom")}
	in := pdfInput
	in.Replace = true
	if err := filePersonDocument(context.Background(), r.deps(), "o", "a", "p", "p@x", in, true, &bytes.Buffer{}); err == nil {
		t.Fatal("expected the add failure")
	}
	if len(r.archived) != 0 {
		t.Fatalf("the old one was archived though the new was not filed: %v", r.archived)
	}
}

func TestPersonDocFilenameUsesTheFlagThenTheFileName(t *testing.T) {
	if got := personDocFilename("Cybersecurity-Awareness-Certificate-Eric-Seme.pdf", "/data/file"); got != "Cybersecurity-Awareness-Certificate-Eric-Seme.pdf" {
		t.Errorf("flag: %q", got)
	}
	if got := personDocFilename("", "/data/file"); got != "file" {
		t.Errorf("default: %q", got)
	}
	if got := personDocFilename("../../etc/x.pdf", "/data/file"); got != "x.pdf" {
		t.Errorf("a path in the flag must be cut to its base: %q", got)
	}
}
