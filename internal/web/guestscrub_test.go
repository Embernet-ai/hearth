package web

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/timelog"
	"github.com/Embernet-ai/hearth/internal/views"
)

func renderData(t *testing.T, id *auth.Identity, p page) map[string]any {
	t.Helper()
	s := &Server{log: slog.Default()}
	r := httptest.NewRequest(http.MethodGet, "/documents", nil)
	r.Header.Set("Accept", "application/json")
	r = r.WithContext(auth.WithIdentity(r.Context(), id))
	w := httptest.NewRecorder()
	s.render(w, r, "documents", p)
	var out struct {
		Page map[string]any `json:"page"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("render did not return JSON: %v\n%s", err, w.Body.String())
	}
	return out.Page
}

func companyWide() page {
	return page{
		PropDefs:   []docs.PropertyDef{{ID: "1", Key: "acct", Label: "Account Tier"}},
		ColumnOpts: []FieldOption{{Key: "acct", Label: "Account Tier"}},
		GroupOpts:  []FieldOption{{Key: "acct", Label: "Account Tier"}},
		Channels:   []*channels.Channel{{ID: "c1", Name: "exec-only"}},
		Tags:       []timelog.Tag{{ID: "t1", Name: "billable"}},
		Properties: []docs.PropertyDef{{ID: "1", Label: "Account Tier"}, {ID: "2", Label: "Region", Value: "EU"}},
		SavedViews: []*views.View{{ID: "v1", Name: "Everybody's", OwnerID: "someone"}, {ID: "v2", Name: "Mine", OwnerID: "g1"}},
	}
}

// A guest's page data carries the work shared with it and none of the company-wide lookup data: no custom field
// definitions, no channel list, no tags, no column or grouping choices built from those fields, only its own saved views,
// and from a document only the field values that document holds.
func TestAGuestsPageDataCarriesNoCompanyWideLookups(t *testing.T) {
	got := renderData(t, &auth.Identity{PrincipalID: "g1", Contractor: true, Guest: true}, companyWide())
	for _, k := range []string{"PropDefs", "ColumnOpts", "GroupOpts", "Channels", "Tags"} {
		if v, ok := got[k]; ok && v != nil {
			if a, isArr := v.([]any); !isArr || len(a) > 0 {
				t.Errorf("a guest's page carries %s: %v", k, v)
			}
		}
	}
	props, _ := got["Properties"].([]any)
	if len(props) != 1 || props[0].(map[string]any)["Label"] != "Region" {
		t.Errorf("a guest's document carries field definitions it holds no value for: %v", props)
	}
	vs, _ := got["SavedViews"].([]any)
	if len(vs) != 1 || vs[0].(map[string]any)["Name"] != "Mine" {
		t.Errorf("a guest sees saved views that are not its own: %v", vs)
	}
}

// Staff pages are unchanged: the same data reaches them whole.
func TestAStaffPageKeepsItsLookups(t *testing.T) {
	got := renderData(t, &auth.Identity{PrincipalID: "s1"}, companyWide())
	for _, k := range []string{"PropDefs", "ColumnOpts", "GroupOpts", "Channels", "Tags", "Properties", "SavedViews"} {
		if a, _ := got[k].([]any); len(a) == 0 {
			t.Errorf("a staff page lost %s", k)
		}
	}
	if props, _ := got["Properties"].([]any); len(props) != 2 {
		t.Errorf("a staff document lost field definitions: %v", props)
	}
}
