package opc

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

var reUsedRel = regexp.MustCompile(`r:(?:id|embed|link)="([^"]+)"`)

// Check lists what is wrong with a package: a relationship that leads to a part the file does not have, a part that uses a relationship id its relationships part lacks, and a part with no content type.
func Check(parts map[string][]byte) []string {
	var bad []string
	for name, b := range parts {
		if !strings.HasSuffix(name, ".rels") {
			continue
		}
		owner := path.Join(path.Dir(path.Dir(name)), strings.TrimSuffix(path.Base(name), ".rels"))
		if name == "_rels/.rels" {
			owner = ""
		}
		ids := map[string]bool{}
		for _, r := range ParseRels(b) {
			ids[r.ID] = true
			if r.Mode == "External" {
				continue
			}
			from := owner
			if from == "" {
				from = "x"
			}
			if _, ok := parts[Target(from, r.Target)]; !ok {
				bad = append(bad, fmt.Sprintf("%s: %s leads to %s, which is not in the file", name, r.ID, Target(from, r.Target)))
			}
		}
		if body, ok := parts[owner]; ok && strings.HasSuffix(owner, ".xml") {
			for _, m := range reUsedRel.FindAllSubmatch(body, -1) {
				if !ids[string(m[1])] {
					bad = append(bad, fmt.Sprintf("%s uses %s, which %s does not have", owner, m[1], name))
				}
			}
		}
	}
	ct := string(parts["[Content_Types].xml"])
	for name := range parts {
		if name == "[Content_Types].xml" {
			continue
		}
		ext := strings.TrimPrefix(path.Ext(name), ".")
		if !strings.Contains(ct, `PartName="/`+name+`"`) && !strings.Contains(ct, `Extension="`+ext+`"`) {
			bad = append(bad, name+" has no content type")
		}
	}
	return bad
}
