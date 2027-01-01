package web

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/emberops"
)

// A person whose EmberOps account may not add a record is told so, with who can grant it. It used to be a bare 500
// "could not create" (live 2027-01-01, a proof user with no Task role).
func TestCreateRefusedByEmberOpsIsForbiddenWithAReason(t *testing.T) {
	denied := fmt.Errorf("emberops: save Task x: %w", &emberops.Error{Status: 403, Type: "PermissionError", Path: "/api/method/emberops_hearth.api.upsert", Message: "no doctype access"})
	if !createRefused(denied) {
		t.Fatalf("a wrapped 403 PermissionError from EmberOps must be a refusal: %v", denied)
	}
	for _, other := range []error{errors.New("database is down"), fmt.Errorf("save: %w", &emberops.Error{Status: 500, Type: "ValidationError"})} {
		if createRefused(other) {
			t.Fatalf("only a permission refusal is a 403, %v is a server fault", other)
		}
	}
	if !strings.Contains(noCreatePermission, "permission") || !strings.Contains(noCreatePermission, "Ask a Hearth administrator") {
		t.Fatalf("the answer must say it is a permission and who can grant it: %q", noCreatePermission)
	}
}
