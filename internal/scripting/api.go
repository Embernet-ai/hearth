package scripting

import (
	_ "embed"
	"regexp"
	"strings"
)

// APIJSON is the catalogue of what a script can call: each global, each object's methods with what they take and return. The editor's suggestions are
// drawn from it, and a test holds it to the prelude, so the list a person sees is the API the runtime really has.
//
//go:embed api.json
var APIJSON []byte

// CustomDoc is one function a script offers to cells: it carries the JSDoc tag @customfunction, so the sheet's formula box suggests it as =NAME( .
type CustomDoc struct {
	Name string `json:"name"`
	Sig  string `json:"sig"`
	Doc  string `json:"doc"`
}

var customDocRE = regexp.MustCompile(`(?s)/\*\*(.*?)\*/\s*(?:async\s+)?function\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*\(([^)]*)\)`)

// CustomDocs lists the functions of the files that carry @customfunction, with what their JSDoc says they do.
func CustomDocs(files []File) []CustomDoc {
	out := []CustomDoc{}
	seen := map[string]bool{}
	for _, f := range files {
		for _, m := range customDocRE.FindAllStringSubmatch(f.Code, -1) {
			if !strings.Contains(m[1], "@customfunction") || m[2][len(m[2])-1] == '_' || seen[strings.ToUpper(m[2])] || reserved[strings.ToUpper(m[2])] {
				continue
			}
			seen[strings.ToUpper(m[2])] = true
			var desc []string
			for _, ln := range strings.Split(m[1], "\n") {
				ln = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(ln), "*"))
				if strings.HasPrefix(ln, "@") {
					break
				}
				if ln != "" {
					desc = append(desc, ln)
				}
			}
			args := strings.Join(strings.Fields(strings.ReplaceAll(m[3], ",", ", ")), " ")
			args = strings.ReplaceAll(args, " ,", ",")
			d := strings.Join(desc, " ")
			if d == "" {
				d = "A custom function from this file's script."
			}
			out = append(out, CustomDoc{Name: strings.ToUpper(m[2]), Sig: strings.ToUpper(m[2]) + "(" + args + ")", Doc: d})
		}
	}
	return out
}
