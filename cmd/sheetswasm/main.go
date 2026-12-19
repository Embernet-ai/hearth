//go:build js && wasm

// Command sheetswasm is the Sheets formula engine compiled for the browser, so the page and the server work out every
// formula with the same code: one engine, one answer, and every function the server knows is a function the page knows.
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/Embernet-ai/hearth/internal/sheets"
)

type out struct {
	K string  `json:"k"`
	N float64 `json:"n,omitempty"`
	S string  `json:"s,omitempty"`
}

func main() {
	js.Global().Set("hearthSheetsEval", js.FuncOf(func(this js.Value, args []js.Value) any {
		g, err := sheets.Parse(args[0].String())
		if err != nil {
			return ""
		}
		all := sheets.TabValues(g)
		m := make(map[string]map[string]out, len(all))
		for tab, vals := range all {
			mt := make(map[string]out, len(vals))
			for a, v := range vals {
				k := string(rune(v.K))
				if v.K == 0 {
					k = ""
				}
				mt[a] = out{K: k, N: v.N, S: v.S}
			}
			m[tab] = mt
		}
		b, _ := json.Marshal(m)
		return string(b)
	}))
	js.Global().Set("hearthSheetsFunctions", js.FuncOf(func(this js.Value, args []js.Value) any {
		b, _ := json.Marshal(sheets.FunctionNames())
		return string(b)
	}))
	select {}
}
