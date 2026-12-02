package crm

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Embernet-ai/hearth/internal/core"
)

// Suppliers are the companies a purchase order can be for: every company the caller can see that is not a customer, which is the
// rule the CRM sync uses to decide what EmberOPS holds as a Supplier. The New purchase order form and the assistant's
// create_purchase_order both choose from this list, so they cannot disagree about who a supplier is.
func Suppliers(ctx context.Context, store Store, orgID string, actor core.Subjects) ([]*Company, error) {
	all, err := store.Companies(ctx, orgID, actor, "", "")
	if err != nil {
		return nil, err
	}
	var out []*Company
	for _, c := range all {
		if c.Kind != "customer" {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// FindSupplier picks one of the suppliers by id, or by name exactly (ignoring case). Nil when none matches.
func FindSupplier(suppliers []*Company, want string) *Company {
	want = strings.TrimSpace(want)
	for _, c := range suppliers {
		if c.ID == want || strings.EqualFold(strings.TrimSpace(c.Name), want) {
			return c
		}
	}
	return nil
}

// SupplierChoices says who the choices are, for a refusal: up to fifteen names, then how many more.
func SupplierChoices(suppliers []*Company) string {
	if len(suppliers) == 0 {
		return "there are no suppliers you can see"
	}
	names := make([]string, 0, len(suppliers))
	for _, c := range suppliers {
		names = append(names, c.Name)
	}
	if len(names) > 15 {
		names = append(names[:15], fmt.Sprintf("and %d more", len(suppliers)-15))
	}
	return "the choices are: " + strings.Join(names, ", ")
}
