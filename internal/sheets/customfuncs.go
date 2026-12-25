package sheets

import (
	"encoding/json"
	"strings"
)

// Custom functions: a function a sheet's script defines, used in a cell like any other (=DOUBLE(A1)). The engine cannot run a script, so a call is a request
// like IMPORTRANGE and AI: it works out its arguments, asks for an answer under the key "CUSTOM:NAME", and shows "Loading..." until the page or the server
// has fetched it from the script runtime. The arguments are written as JSON, a number, a boolean, text or, for a range, a list of rows, so the script
// gets the types it would in Apps Script. A built in function of the same name always wins.

// CustomPrefix starts the function name of a request that is a custom function.
const CustomPrefix = "CUSTOM:"

// SetCustoms names the functions the sheet's script defines.
func (f *Feeds) SetCustoms(names []string) {
	f.customs = map[string]bool{}
	for _, n := range names {
		if n = strings.ToUpper(strings.TrimSpace(n)); validFuncName(n) {
			f.customs[n] = true
		}
	}
}

func validFuncName(n string) bool {
	if n == "" || len(n) > 80 || strings.HasSuffix(n, "_") {
		return false
	}
	for i := 0; i < len(n); i++ {
		c := n[i]
		if !(c >= 'A' && c <= 'Z' || c == '_' || c == '$' || (i > 0 && c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

var volatileFuncs = map[string]bool{"NOW": true, "TODAY": true, "RAND": true, "RANDBETWEEN": true, "RANDARRAY": true}

// volatile says whether a call's arguments hold a function whose answer changes by itself. Google leaves such a call on Loading forever; here it is
// an error, which says why, and the page does not ask the server again and again.
func volatile(n *node) bool {
	if n == nil {
		return false
	}
	if n.k == 'f' && volatileFuncs[n.s] {
		return true
	}
	if volatile(n.a) || volatile(n.b) {
		return true
	}
	for _, a := range n.args {
		if volatile(a) {
			return true
		}
	}
	return false
}

// customCall is the cell's answer for a call to a custom function, and whether the name is one.
func (e *Eval) customCall(n *node) (Val, bool) {
	if e.tabs == nil || e.tabs.root.feeds == nil || !e.tabs.root.feeds.customs[n.s] {
		return Val{}, false
	}
	for _, a := range n.args {
		if volatile(a) {
			return errv(ErrValue), true
		}
	}
	args := make([]string, 0, len(n.args))
	for i := range n.args {
		v := e.aval(n, i) // a range stays a block of values
		if v.K == 'e' {
			return v, true
		}
		b, _ := json.Marshal(jsonOf(v))
		args = append(args, string(b))
	}
	return e.feedValue(CustomPrefix+n.s, args), true
}

// jsonOf is a value as a script sees it: a number, a boolean, text, null for an empty cell, or a list of rows for a range.
func jsonOf(v Val) any {
	switch v.K {
	case 'n':
		return v.N
	case 'b':
		return v.N != 0
	case 's':
		return v.S
	case 'e':
		return v.S
	case 'a':
		if v.A == nil {
			return nil
		}
		rows := make([][]any, v.A.R)
		for r := range rows {
			rows[r] = make([]any, v.A.C)
			for c := range rows[r] {
				rows[r][c] = jsonOf(v.A.at(r, c))
			}
		}
		return rows
	}
	return nil
}
