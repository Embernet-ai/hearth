package scripting

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

func init() {
	RegisterHost("", "util.formatDate", "util.base64Encode", "util.base64Decode", "util.sha256", "util.uuid", "util.parseCsv", "util.formatCsv", "util.sleep",
		"session.user", "store.get", "store.set", "store.delete", "store.keys")
}

// maxSleep keeps Utilities.sleep inside a run's deadline; it exists so a script can wait for a slow record.
const maxSleep = 2 * time.Second

func utilCall(ctx context.Context, name string, raw json.RawMessage) (any, error) {
	switch name {
	case "util.uuid":
		return uuid.NewString(), nil
	case "util.sleep":
		var a []int
		if err := json.Unmarshal(raw, &a); err != nil || len(a) != 1 {
			return nil, errors.New("sleep needs a number of milliseconds")
		}
		d := time.Duration(a[0]) * time.Millisecond
		if d < 0 {
			d = 0
		}
		if d > maxSleep {
			d = maxSleep
		}
		select {
		case <-time.After(d):
		case <-ctx.Done():
		}
		return nil, nil
	case "util.formatCsv":
		var a []json.RawMessage
		if err := json.Unmarshal(raw, &a); err != nil || len(a) != 2 {
			return nil, errors.New("formatCsv needs rows and a delimiter")
		}
		var rows [][]any
		var d string
		if err := json.Unmarshal(a[0], &rows); err != nil || json.Unmarshal(a[1], &d) != nil || len(d) != 1 {
			return nil, errors.New("formatCsv needs rows and a one character delimiter")
		}
		var b strings.Builder
		w := csv.NewWriter(&b)
		w.Comma = rune(d[0])
		for _, r := range rows {
			rec := make([]string, len(r))
			for i, v := range r {
				if v != nil {
					rec[i] = fmt.Sprint(v)
				}
			}
			_ = w.Write(rec)
		}
		w.Flush()
		return b.String(), nil
	}
	var a []string
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, errors.New("these calls take strings")
	}
	switch name {
	case "util.base64Encode":
		if len(a) != 1 {
			break
		}
		return base64.StdEncoding.EncodeToString([]byte(a[0])), nil
	case "util.base64Decode":
		if len(a) != 1 {
			break
		}
		b, err := base64.StdEncoding.DecodeString(a[0])
		if err != nil {
			return nil, errors.New("that is not base64")
		}
		return string(b), nil
	case "util.sha256":
		if len(a) != 1 {
			break
		}
		h := sha256.Sum256([]byte(a[0]))
		return hex.EncodeToString(h[:]), nil
	case "util.parseCsv":
		if len(a) != 2 || len(a[1]) != 1 {
			break
		}
		r := csv.NewReader(strings.NewReader(a[0]))
		r.Comma = rune(a[1][0])
		r.FieldsPerRecord = -1
		rows, err := r.ReadAll()
		if err != nil {
			return nil, errors.New("that is not readable as CSV")
		}
		return rows, nil
	case "util.formatDate":
		if len(a) != 3 {
			break
		}
		t, err := time.Parse(time.RFC3339Nano, a[0])
		if err != nil {
			return nil, errors.New("that is not a date")
		}
		loc, err := time.LoadLocation(a[1])
		if err != nil {
			return nil, errors.New("that is not a time zone")
		}
		return formatPattern(t.In(loc), a[2]), nil
	}
	return nil, errors.New("bad arguments for " + name)
}

// formatPattern writes a time with the letters Apps Script people know: yyyy, MM, dd, HH, mm, ss, and MMM for a month name.
func formatPattern(t time.Time, p string) string {
	r := strings.NewReplacer("yyyy", "2006", "yy", "06", "MMMM", "January", "MMM", "Jan", "MM", "01", "dd", "02", "HH", "15", "hh", "03", "mm", "04", "ss", "05", "a", "PM", "EEE", "Mon", "Z", "-0700")
	return t.Format(r.Replace(p))
}
