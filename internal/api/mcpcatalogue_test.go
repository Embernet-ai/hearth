package api

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"testing"

	"github.com/Embernet-ai/hearth/internal/agents"
)

// catalogueEntry is one assistant tool as the Fireball Hub needs to know it: the Hub lists a module's tools in a
// manifest and authorises each by name, so the Hub's Hearth module is generated from this file
// (Fireball-Red-Team/fireball-mcp-platform, modules/hearth). The file is the whole set a deployment with every
// app switched on can offer. What one deployment offers is narrower, and the live tools/list is the truth for
// that; this is the superset the Hub has to be able to name.
type catalogueEntry struct {
	Name        string         `json:"name"`
	Write       bool           `json:"write"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema"`
}

func schemaOf(props map[string]any, required []string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// appToolSets is every group AppTools() can add, by the name AppTools() uses for it. TestEveryAppToolGroupIsInTheCatalogue
// reads apptools.go and fails when AppTools() adds a group that is not here, so a new group cannot leave the catalogue
// (and the Hub, which is built from it) behind. Workspace tools went missing that way in 2.40.0.
func appToolSets() map[string][]appTool {
	s := &Service{}
	return map[string][]appTool{
		"archiveTools": archiveTools, "workTools": workTools, "docMakeTools": docMakeTools, "commentTools": commentTools, "timeTools": timeTools,
		"calendarTools": calendarTools, "siteTools": siteTools, "formsTools": s.formsTools(), "socialTools": s.socialTools(),
		"marketingTools": s.marketingTools(), "blocklistTools": s.blocklistTools(), "scriptTools": s.scriptTools(), "workspaceTools": s.workspaceTools(), "mailTools": s.mailTools(), "dailyReportTools": dailyReportTools, "halyardTools": halyardOpenTools,
	}
}

func buildCatalogue() []catalogueEntry {
	var out []catalogueEntry
	// The connector's own tools: a person's writes land directly, so create and update are offered.
	person := &agents.Caller{Person: true, Scopes: []string{agents.ScopeRead, agents.ScopeSuggest, agents.ScopeWrite}}
	for _, t := range agents.NewConnector(nil, nil, nil, nil, false).Tools(person) {
		out = append(out, catalogueEntry{Name: t.Name, Write: t.Name == "create" || t.Name == "update", Description: t.Description,
			InputSchema: map[string]any(t.InputSchema)})
	}
	for _, sets := range [][]crmTool{crmTools, timeOffTools, scheduleTools, machineTools} {
		for _, x := range sets {
			out = append(out, catalogueEntry{Name: x.name, Write: x.write, Description: x.desc, InputSchema: schemaOf(x.props, x.required)})
		}
	}
	var app []appTool
	for _, set := range appToolSets() {
		app = append(app, set...)
	}
	for _, x := range app {
		out = append(out, catalogueEntry{Name: x.name, Write: x.write, Description: x.desc, InputSchema: schemaOf(x.props, x.required)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

const cataloguePath = "../../docs/mcp-catalogue.json"

// TestMCPCatalogueIsCurrent keeps docs/mcp-catalogue.json equal to the tools in the code, so the Hub's module
// cannot fall behind Hearth. After adding or changing a tool: HEARTH_UPDATE_CATALOGUE=1 go test ./internal/api -run MCPCatalogue.
func TestMCPCatalogueIsCurrent(t *testing.T) {
	cat := buildCatalogue()
	seen := map[string]bool{}
	for _, e := range cat {
		if seen[e.Name] {
			t.Fatalf("two tools are named %q", e.Name)
		}
		seen[e.Name] = true
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", " ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(cat); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("HEARTH_UPDATE_CATALOGUE") == "1" {
		if err := os.WriteFile(cataloguePath, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	have, err := os.ReadFile(cataloguePath)
	if err != nil || !bytes.Equal(have, buf.Bytes()) {
		t.Fatalf("docs/mcp-catalogue.json is out of date with the tools in the code: run HEARTH_UPDATE_CATALOGUE=1 go test ./internal/api -run MCPCatalogue (read error: %v)", err)
	}
}

func TestEveryAppToolGroupIsInTheCatalogue(t *testing.T) {
	src, err := os.ReadFile("apptools.go")
	if err != nil {
		t.Fatal(err)
	}
	have := appToolSets()
	found := 0
	for _, m := range regexp.MustCompile(`append\(t\.tools, (?:s\.)?(\w+)(?:\(\))?\.\.\.\)`).FindAllStringSubmatch(string(src), -1) {
		found++
		if _, ok := have[m[1]]; !ok {
			t.Errorf("AppTools() adds %s, which the catalogue does not list: add it to appToolSets in mcpcatalogue_test.go and regenerate docs/mcp-catalogue.json", m[1])
		}
	}
	if found < len(have)-1 {
		t.Errorf("read only %d groups out of AppTools(), want about %d: the pattern no longer matches the code", found, len(have))
	}
}
