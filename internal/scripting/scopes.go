package scripting

// Scopes are what a person grants a script. A script runs with nothing until the person who runs it has granted the scope its calls
// need, and a grant is per person and per script. UI is always allowed because it can read nothing.
const (
	ScopeDocRead      = "doc.read"
	ScopeDocWrite     = "doc.write"
	ScopeRecordsRead  = "records.read"
	ScopeRecordsWrite = "records.write"
	ScopeFetch        = "fetch"
	ScopeUI           = "ui"
)

// AllScopes is every scope, in the order the permission prompt lists them.
var AllScopes = []string{ScopeDocRead, ScopeDocWrite, ScopeRecordsRead, ScopeRecordsWrite, ScopeFetch, ScopeUI}

// ScopeText is the plain sentence the person sees for a scope.
var ScopeText = map[string]string{
	ScopeDocRead:      "Read the sheet or document the script is in",
	ScopeDocWrite:     "Change the sheet or document the script is in",
	ScopeRecordsRead:  "Read Hearth tasks, documents and people you can already see",
	ScopeRecordsWrite: "Create and change Hearth tasks you can already change",
	ScopeFetch:        "Call web addresses on the hosts you list",
	ScopeUI:           "Show menus, dialogs, sidebars and messages",
}

// ValidScope says whether s is a scope.
func ValidScope(s string) bool {
	_, ok := ScopeText[s]
	return ok
}

// hostScopes maps a host call to the scope it needs. The prefix before the first dot picks the family; a call that is not here is refused,
// so a new host call cannot be reached until it is given a scope on purpose.
var hostScopes = map[string]string{}

// RegisterHost declares (an empty scope is a call that reads nothing about the person's data, such as formatting a date) host calls and the scope each needs. A package that adds calls (the sheet, document and records bridges) names
// them here in its init, which is how a call can never exist without a scope.
func RegisterHost(scope string, calls ...string) {
	if scope != "" && !ValidScope(scope) {
		panic("scripting: unknown scope " + scope)
	}
	for _, c := range calls {
		hostScopes[c] = scope
	}
}

// ScopeFor is the scope a host call needs, and whether the call exists.
func ScopeFor(call string) (string, bool) {
	s, ok := hostScopes[call]
	return s, ok
}
