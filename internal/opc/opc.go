// Package opc is the part of reading and writing an Office file that does not depend on which kind it is: the zip of parts, the relationships between them, and
// writing a changed file so that every part nobody changed goes through byte for byte.
package opc

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"
)

const Header = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

// RelNS is the start of the type address of the relationships Office files use.
const RelNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"

// Rel is one relationship of a part.
type Rel struct{ ID, Type, Target, Mode string }

var (
	reRel       = regexp.MustCompile(`<Relationship\b[^>]*/>`)
	reOverride  = regexp.MustCompile(`<Override\b[^>]*/>`)
	reDefault   = regexp.MustCompile(`<Default\b[^>]*/>`)
	reAttrPN    = regexp.MustCompile(`\bPartName="([^"]+)"`)
	reAttrExt   = regexp.MustCompile(`\bExtension="([^"]+)"`)
	attrRegexps = map[string]*regexp.Regexp{}
)

func attr(m []byte, a string) string {
	re := attrRegexps[a]
	if re == nil {
		re = regexp.MustCompile(`\b` + a + `="([^"]*)"`)
		attrRegexps[a] = re
	}
	r := re.FindSubmatch(m)
	if r == nil {
		return ""
	}
	return string(r[1])
}

// R is an internal relationship.
func R(id, typ, target string) Rel { return Rel{ID: id, Type: typ, Target: target} }

// ParseRels reads a relationships part.
func ParseRels(b []byte) []Rel {
	var out []Rel
	for _, m := range reRel.FindAll(b, -1) {
		out = append(out, Rel{attr(m, "Id"), attr(m, "Type"), attr(m, "Target"), attr(m, "TargetMode")})
	}
	return out
}

// RelsXML writes a relationships part.
func RelsXML(items []Rel) string {
	var b strings.Builder
	b.WriteString(Header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for _, r := range items {
		if r.Mode != "" {
			fmt.Fprintf(&b, `<Relationship Id="%s" Type="%s" Target="%s" TargetMode="%s"/>`, r.ID, r.Type, r.Target, r.Mode)
			continue
		}
		fmt.Fprintf(&b, `<Relationship Id="%s" Type="%s" Target="%s"/>`, r.ID, r.Type, r.Target)
	}
	b.WriteString(`</Relationships>`)
	return b.String()
}

// RelsName is the name of the relationships part of a part.
func RelsName(part string) string {
	return path.Join(path.Dir(part), "_rels", path.Base(part)+".rels")
}

// Target is the part a relationship of from leads to.
func Target(from, t string) string {
	if strings.HasPrefix(t, "/") {
		return strings.TrimPrefix(t, "/")
	}
	return path.Clean(path.Join(path.Dir(from), t))
}

// RelPath is the address of the part to, written from the folder fromDir.
func RelPath(fromDir, to string) string {
	fp := strings.Split(strings.Trim(fromDir, "/"), "/")
	tp := strings.Split(to, "/")
	i := 0
	for i < len(fp) && i < len(tp)-1 && fp[i] == tp[i] {
		i++
	}
	return strings.Repeat("../", len(fp)-i) + strings.Join(tp[i:], "/")
}

// Pkg is an Office file opened for reading.
type Pkg struct {
	Order []string
	Files map[string]*zip.File
	cache map[string][]byte
}

// Open reads a file's list of parts. It reports false when the bytes are not a zip.
func Open(data []byte) (*Pkg, bool) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, false
	}
	p := &Pkg{Files: map[string]*zip.File{}, cache: map[string][]byte{}}
	for _, f := range zr.File {
		if p.Files[f.Name] == nil {
			p.Order = append(p.Order, f.Name)
		}
		p.Files[f.Name] = f
	}
	return p, true
}

// Has reports whether the part is in the file.
func (p *Pkg) Has(name string) bool { return p.Files[name] != nil }

// Read is a part's bytes, nil when it is not there.
func (p *Pkg) Read(name string) []byte {
	if b, ok := p.cache[name]; ok {
		return b
	}
	f := p.Files[name]
	if f == nil {
		return nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()
	b, _ := io.ReadAll(io.LimitReader(rc, 256<<20))
	p.cache[name] = b
	return b
}

// Reach lists the parts the relationships lead to from the root of a package, and their relationships parts.
func Reach(have func(string) bool, read func(string) []byte) map[string]bool {
	seen := map[string]bool{}
	var walk func(part, rn string)
	walk = func(part, rn string) {
		if part != "" {
			if seen[part] {
				return
			}
			seen[part] = true
		}
		if have(rn) {
			seen[rn] = true
		}
		for _, r := range ParseRels(read(rn)) {
			if r.Mode == "External" {
				continue
			}
			from := part
			if from == "" {
				from = "x"
			}
			t := Target(from, r.Target)
			if have(t) {
				walk(t, RelsName(t))
			}
		}
	}
	walk("", "_rels/.rels")
	return seen
}

var defaultTypes = map[string]string{
	"png": "image/png", "jpeg": "image/jpeg", "jpg": "image/jpeg", "gif": "image/gif", "webp": "image/webp",
	"svg": "image/svg+xml", "emf": "image/x-emf", "wmf": "image/x-wmf", "bmp": "image/bmp",
}

// Default is the entry to add to ctAdd of Assemble for a file extension, Override for one part.
func Default(ext string) string { return "default:" + strings.ToLower(ext) }

// Override is the content type entry for a part.
func Override(part, contentType string) string { return "override:/" + part + ":" + contentType }

// Assemble writes the changed file. out holds the parts written new or rewritten, remove the parts taken out. Every other part of src is copied as it is, byte for byte.
// A part that only a removed part led to goes too, and no part src had that was not reachable is ever dropped. The content types are brought in line.
func Assemble(src *Pkg, out map[string][]byte, remove map[string]bool, ctAdd []string) ([]byte, error) {
	have := func(nm string) bool { return (src.Has(nm) || out[nm] != nil) && !(remove[nm] && out[nm] == nil) }
	read := func(nm string) []byte {
		if b, ok := out[nm]; ok {
			return b
		}
		if remove[nm] {
			return nil
		}
		return src.Read(nm)
	}
	before := Reach(src.Has, src.Read)
	after := Reach(have, read)
	for nm := range before {
		if !after[nm] && out[nm] == nil {
			remove[nm] = true
		}
	}
	ctB := src.Read("[Content_Types].xml")
	ct := string(ctB)
	for _, m := range reOverride.FindAll(ctB, -1) {
		if pn := reAttrPN.FindSubmatch(m); pn != nil {
			nm := strings.TrimPrefix(string(pn[1]), "/")
			if remove[nm] && out[nm] == nil {
				ct = strings.Replace(ct, string(m), "", 1)
			}
		}
	}
	haveDefault := map[string]bool{}
	for _, m := range reDefault.FindAll(ctB, -1) {
		if e := reAttrExt.FindSubmatch(m); e != nil {
			haveDefault[strings.ToLower(string(e[1]))] = true
		}
	}
	haveOverride := map[string]bool{}
	for _, m := range reOverride.FindAll(ctB, -1) {
		if pn := reAttrPN.FindSubmatch(m); pn != nil {
			haveOverride[string(pn[1])] = true
		}
	}
	var add strings.Builder
	seen := map[string]bool{}
	for _, a := range ctAdd {
		if seen[a] {
			continue
		}
		seen[a] = true
		if ext, ok := strings.CutPrefix(a, "default:"); ok {
			if mime := defaultTypes[ext]; mime != "" && !haveDefault[ext] {
				haveDefault[ext] = true
				fmt.Fprintf(&add, `<Default Extension="%s" ContentType="%s"/>`, ext, mime)
			}
			continue
		}
		rest := strings.TrimPrefix(a, "override:")
		i := strings.Index(rest, ":")
		if i < 0 || haveOverride[rest[:i]] {
			continue
		}
		fmt.Fprintf(&add, `<Override PartName="%s" ContentType="%s"/>`, rest[:i], rest[i+1:])
	}
	if add.Len() > 0 {
		ct = strings.Replace(ct, "</Types>", add.String()+"</Types>", 1)
	}
	if ct != string(ctB) {
		out["[Content_Types].xml"] = []byte(ct)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	written := map[string]bool{}
	for _, nm := range src.Order {
		written[nm] = true
		if b, ok := out[nm]; ok {
			w, err := zw.Create(nm)
			if err != nil {
				return nil, err
			}
			if _, err := w.Write(b); err != nil {
				return nil, err
			}
			continue
		}
		if remove[nm] {
			continue
		}
		if err := zw.Copy(src.Files[nm]); err != nil {
			return nil, err
		}
	}
	var fresh []string
	for nm := range out {
		if !written[nm] {
			fresh = append(fresh, nm)
		}
	}
	sort.Strings(fresh)
	for _, nm := range fresh {
		w, err := zw.Create(nm)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(out[nm]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
