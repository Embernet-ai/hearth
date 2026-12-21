package university

// A finished course files its certificate on the person's profile by itself, so nobody has to claim it or hand it over.
//
// When Complete records a certificate, the platform is asked for it as a PDF (CertificateSource), and the CertificateFiler Hearth was
// started with stores it in Files and adds it to the person's profile documents, named for the course with a real file name
// ("Annual-Safety-Training-Jobsite-Safety-Certificate-Eric-Seme.pdf"). The assignment remembers the file it filed, so a second sweep, a
// second replica or a restart files nothing twice. A failure is logged and retried by the next poll; it never undoes the finish.

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// CertificatePDF is a certificate as the platform prints it.
type CertificatePDF struct {
	Filename string
	PDF      []byte
}

// CertificateSource is a Platform that can hand over a certificate as a PDF.
type CertificateSource interface {
	CertificatePDF(ctx context.Context, certificate string) (*CertificatePDF, error)
}

// CertFile is one certificate to file on a person's profile.
type CertFile struct {
	OrgID, ActorID, PersonID string
	Name, Description        string
	Filename                 string
	PDF                      []byte
	CompletedOn              *time.Time
}

// CertificateFiler stores the PDF and adds it to the person's profile documents, returning the file's id.
type CertificateFiler func(ctx context.Context, c CertFile) (fileID string, err error)

// SetCertificateFiler turns certificate filing on.
func (s *Service) SetCertificateFiler(f CertificateFiler) { s.filer = f }

// fileCertificate files the certificate of one finished assignment, once.
func (s *Service) fileCertificate(ctx context.Context, assignmentID string) error {
	src, ok := s.platform.(CertificateSource)
	if s.filer == nil || !ok {
		return nil
	}
	var a struct {
		org, person, by, title, certificate, filed string
		completedOn                                *time.Time
	}
	err := s.db.QueryRow(ctx, `SELECT org_id::text, principal_id::text, assigned_by::text, course_title, certificate, certificate_file, completed_at
		  FROM university_assignments WHERE id = $1 AND status = 'completed'`, assignmentID).
		Scan(&a.org, &a.person, &a.by, &a.title, &a.certificate, &a.filed, &a.completedOn)
	if err != nil {
		return err
	}
	if a.certificate == "" || a.filed != "" {
		return nil
	}
	pdf, err := src.CertificatePDF(ctx, a.certificate)
	if err != nil {
		return fmt.Errorf("university: read certificate %s: %w", a.certificate, err)
	}
	if pdf == nil || len(pdf.PDF) == 0 {
		return errors.New("university: the platform sent an empty certificate")
	}
	fileID, err := s.filer(ctx, CertFile{OrgID: a.org, ActorID: a.by, PersonID: a.person, Name: a.title + " certificate",
		Description: "Fireball University certificate " + a.certificate + " for " + a.title + ".", Filename: pdf.Filename, PDF: pdf.PDF, CompletedOn: a.completedOn})
	if err != nil {
		return fmt.Errorf("university: file certificate %s: %w", a.certificate, err)
	}
	_, err = s.db.Exec(ctx, `UPDATE university_assignments SET certificate_file = $2 WHERE id = $1 AND certificate_file = ''`, assignmentID, fileID)
	return err
}

// fileCertificates retries every finished assignment whose certificate is not on the profile yet. Called by Poll, so a certificate the
// platform was too slow to print, or a filing that failed, lands on the next sweep.
func (s *Service) fileCertificates(ctx context.Context) {
	if s.filer == nil {
		return
	}
	rows, err := s.db.Query(ctx, `SELECT id::text FROM university_assignments WHERE status = 'completed' AND certificate <> '' AND certificate_file = '' ORDER BY completed_at LIMIT 200`)
	if err != nil {
		s.log.WarnContext(ctx, "university: list certificates to file", "error", err)
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := s.fileCertificate(ctx, id); err != nil {
			s.log.WarnContext(ctx, "university: could not file the certificate", "assignment", id, "error", err)
		}
	}
}
