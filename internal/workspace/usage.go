package workspace

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"time"
)

// UsageRow is one person's use of the workspace in a period.
type UsageRow struct {
	PrincipalID string
	Name        string
	Messages    int
	Documents   int
	Files       int
	FileBytes   int64
	Bookings    int
	Devices     int
	LastSeen    *time.Time
}

// UsageTotals is the organisation's totals.
type UsageTotals struct {
	People       int
	ActivePeople int
	Messages     int
	Documents    int
	Files        int
	StorageBytes int64
}

// Usage is the usage report: what each person did between from and to, and what the organisation holds now. An admin only.
func (s *Service) Usage(ctx context.Context, orgID, actor string, from, to time.Time) ([]UsageRow, UsageTotals, error) {
	var tot UsageTotals
	if err := s.admin(ctx, orgID, actor); err != nil {
		return nil, tot, err
	}
	if to.Before(from) {
		return nil, tot, invalid("the end date is before the start date")
	}
	rows, err := s.db.Query(ctx, `
		SELECT p.id::text, p.display_name,
		  (SELECT count(*) FROM messages m WHERE m.author_id=p.id AND m.created_at >= $2 AND m.created_at < $3),
		  (SELECT count(*) FROM documents d WHERE d.created_by=p.id AND d.created_at >= $2 AND d.created_at < $3),
		  (SELECT count(*) FROM files f WHERE f.uploaded_by=p.id AND f.created_at >= $2 AND f.created_at < $3),
		  (SELECT coalesce(sum(f.size_bytes),0) FROM files f WHERE f.uploaded_by=p.id AND f.created_at >= $2 AND f.created_at < $3),
		  (SELECT count(*) FROM bookings b WHERE (b.booked_by=p.id OR b.host_id=p.id) AND b.starts_at >= $2 AND b.starts_at < $3 AND b.cancelled_at IS NULL),
		  (SELECT count(*) FROM sessions x WHERE x.principal_id=p.id AND x.expires_at > now()) +
		  (SELECT count(*) FROM push_subscriptions ps WHERE ps.principal_id=p.id),
		  (SELECT max(x.last_seen_at) FROM sessions x WHERE x.principal_id=p.id)
		FROM principals p WHERE p.org_id=$1 AND p.kind='user' AND p.status='active' ORDER BY p.display_name`, orgID, from, to)
	if err != nil {
		return nil, tot, fmt.Errorf("workspace: usage: %w", err)
	}
	defer rows.Close()
	var out []UsageRow
	for rows.Next() {
		var r UsageRow
		if err := rows.Scan(&r.PrincipalID, &r.Name, &r.Messages, &r.Documents, &r.Files, &r.FileBytes, &r.Bookings, &r.Devices, &r.LastSeen); err != nil {
			return nil, tot, err
		}
		out = append(out, r)
		tot.People++
		if r.Messages+r.Documents+r.Files+r.Bookings > 0 {
			tot.ActivePeople++
		}
		tot.Messages += r.Messages
		tot.Documents += r.Documents
		tot.Files += r.Files
	}
	if err := rows.Err(); err != nil {
		return nil, tot, err
	}
	if err := s.db.QueryRow(ctx, `SELECT coalesce(sum(size_bytes),0) FROM files WHERE org_id=$1 AND deleted_at IS NULL`, orgID).Scan(&tot.StorageBytes); err != nil {
		return nil, tot, err
	}
	return out, tot, nil
}

// WriteUsageCSV writes the report as CSV.
func WriteUsageCSV(w io.Writer, rows []UsageRow) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"person", "messages", "documents", "files", "file_bytes", "bookings", "devices", "last_seen"}); err != nil {
		return err
	}
	for _, r := range rows {
		seen := ""
		if r.LastSeen != nil {
			seen = r.LastSeen.UTC().Format(time.RFC3339)
		}
		if err := cw.Write([]string{csvSafe(r.Name), strconv.Itoa(r.Messages), strconv.Itoa(r.Documents), strconv.Itoa(r.Files),
			strconv.FormatInt(r.FileBytes, 10), strconv.Itoa(r.Bookings), strconv.Itoa(r.Devices), seen}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
