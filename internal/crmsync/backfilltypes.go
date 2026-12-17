package crmsync

// Relationship types, brought into line with what EmberOps already holds.
//
// A Customer in EmberOps is a Customer type on the Hearth company, and a Supplier is a Vendor. The ordinary run does this as it
// goes (union and fromOps), but only as one pass among many and with the whole CRM walked first. This is the pass on its own, for
// the day the types arrive: it reads the Customers and Suppliers, adds the type to the company each one belongs to (by Hearth id,
// then by an exact name that only one company holds), and makes a company where none exists. It only ever adds, a second run adds
// nothing, and without write it changes neither side.

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// BackfillTypes adds the Customer and Vendor types the EmberOps records call for. maker may be nil, in which case a party with no
// Hearth company is reported and left.
func (s *Syncer) BackfillTypes(ctx context.Context, maker CompanyMaker, write bool) (*Report, error) {
	rep := &Report{Write: write}
	s.idx, s.byID, s.adopted, s.mine, s.leadOf = nil, nil, nil, nil, map[string]string{}
	s.union(ctx, rep, write)
	s.fromOps(ctx, rep, maker, write)
	return rep, nil
}

// TypeCheck is what VerifyTypes found: EmberOps's counts, and how many of them Hearth carries the type for.
type TypeCheck struct {
	// Active EmberOps parties per role (disabled ones are not counted), and how many of those have a Hearth company with the matching type.
	Parties map[string]int
	Typed   map[string]int
	// Missing names each party whose Hearth company is absent, ambiguous, or lacks the type.
	Missing []string
	// Hearth companies carrying a type with each accounting role, for the other direction of the count.
	HearthTyped map[string]int
}

// OK says every active EmberOps Customer and Supplier is matched to a Hearth company that carries the type.
func (c *TypeCheck) OK() bool { return len(c.Missing) == 0 }

// VerifyTypes reads both sides and reports; it writes nothing.
func (s *Syncer) VerifyTypes(ctx context.Context) (*TypeCheck, error) {
	s.idx, s.byID = nil, nil
	out := &TypeCheck{Parties: map[string]int{}, Typed: map[string]int{}, HearthTyped: map[string]int{}}
	for _, role := range []string{"customer", "supplier"} {
		rd := roleDoctype[role]
		rows, err := s.all(ctx, rd.dt)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if d, _ := r["disabled"].(float64); d == 1 {
				continue
			}
			name := strings.TrimSpace(fmt.Sprint(r["name"]))
			out.Parties[role]++
			id, _ := r["hearth_id"].(string)
			why := ""
			if id == "" {
				ids, err := s.companiesNamed(ctx, name)
				switch {
				case err != nil:
					return nil, err
				case len(ids) == 0:
					why = "no Hearth company of that name"
				case len(ids) > 1:
					why = fmt.Sprintf("%d Hearth companies share that name", len(ids))
				default:
					id = ids[0]
				}
			}
			if why == "" {
				has, err := s.hasRole(ctx, id, role)
				if err != nil {
					return nil, err
				}
				if has {
					out.Typed[role]++
					continue
				}
				why = "the Hearth company lacks the type"
			}
			out.Missing = append(out.Missing, fmt.Sprintf("%s %s: %s", rd.dt, name, why))
		}
		var n int
		if err := s.db.QueryRow(ctx, `SELECT count(DISTINCT c.id) FROM companies c
			JOIN company_type_links l ON l.company_id = c.id JOIN company_types t ON t.id = l.type_id
			WHERE c.org_id = $1 AND c.deleted_at IS NULL AND t.erp_role = $2`, s.org, role).Scan(&n); err != nil {
			return nil, err
		}
		out.HearthTyped[role] = n
	}
	sort.Strings(out.Missing)
	return out, nil
}
