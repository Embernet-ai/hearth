//go:build js && wasm

// Command sheetswasm is the Sheets formula engine compiled for the browser, so the page and the server work out every
// formula with the same code: one engine, one answer, and every function the server knows is a function the page knows.
//
// The page opens a sheet once, patches the cells an edit changed, and asks for the cells it is drawing. Nothing crosses
// into WebAssembly that did not change, and nothing comes back that was not asked for.
package main

import (
	"encoding/json"
	"strconv"
	"syscall/js"
	_ "time/tzdata" // the sheet's time zone setting needs the zone names in the browser too

	"github.com/Embernet-ai/hearth/internal/sheets"
)

func main() {
	var sess *sheets.Session
	// hearthSheetsOpen(shape, cells) starts a session; it answers how many cells array formulas filled, or "!" on a bad shape.
	js.Global().Set("hearthSheetsOpen", js.FuncOf(func(this js.Value, args []js.Value) any {
		s, err := sheets.Open(args[0].String(), args[1].String())
		if err != nil {
			return "!"
		}
		sess = s
		return strconv.Itoa(s.Spills())
	}))
	// hearthSheetsPatch(cells) writes the changed cells and answers the new count of filled cells.
	js.Global().Set("hearthSheetsPatch", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil {
			return "!"
		}
		sess.Patch(args[0].String())
		return strconv.Itoa(sess.Spills())
	}))
	// hearthSheetsGet(tab, address) is one worked out cell, a kind letter then its value.
	js.Global().Set("hearthSheetsGet", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil {
			return ""
		}
		return sess.Get(args[0].String(), args[1].String())
	}))
	// hearthSheetsGetMany(tab, "A1 B1 ...") is many cells in one crossing, each answer ended by the record separator.
	js.Global().Set("hearthSheetsGetMany", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil {
			return ""
		}
		return sess.GetMany(args[0].String(), args[1].String())
	}))
	// hearthSheetsFormat(code, kind, number, text) is how a value shows under a number format: the text, a separator
	// character, then the color the format asks for.
	js.Global().Set("hearthSheetsFormat", js.FuncOf(func(this js.Value, args []js.Value) any {
		v := sheets.Val{K: 's', S: args[3].String()}
		if args[1].String() == "n" {
			v = sheets.Val{K: 'n', N: args[2].Float()}
		}
		loc := ""
		if len(args) > 4 {
			loc = args[4].String()
		}
		t, c := sheets.DisplayColorIn(v, &sheets.Format{Fmt: args[0].String()}, loc)
		return t + "\x1f" + c
	}))
	// hearthSheetsFormulaLocal(formula, locale, englishNames, toLocal) writes a stored formula the way the sheet's locale
	// types it (names, argument separator, decimal mark), or reads typed text back into the stored English formula.
	js.Global().Set("hearthSheetsFormulaLocal", js.FuncOf(func(this js.Value, args []js.Value) any {
		if args[3].Bool() {
			return sheets.FormulaToLocale(args[0].String(), args[1].String(), args[2].Bool())
		}
		return sheets.FormulaFromLocale(args[0].String(), args[1].String(), args[2].Bool())
	}))
	// hearthSheetsLook(tab, address) is the conditional formatting look of a cell as JSON, or "".
	js.Global().Set("hearthSheetsLook", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil {
			return ""
		}
		return sess.Look(args[0].String(), args[1].String())
	}))
	// hearthSheetsCheck(tab, address, text) is "ok", "warn" or "no" with the rule's help text after a tab character.
	js.Global().Set("hearthSheetsCheck", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil {
			return "ok"
		}
		return sess.Check(args[0].String(), args[1].String(), args[2].String())
	}))
	// hearthSheetsWanted() is what the formulas asked for from outside the sheet, as JSON; hearthSheetsFeed(answers) hands
	// the answers back and answers how many cells array formulas filled.
	js.Global().Set("hearthSheetsWanted", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil {
			return "[]"
		}
		return sess.Wanted()
	}))
	js.Global().Set("hearthSheetsFeed", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil {
			return "!"
		}
		sess.Feed(args[0].String())
		return strconv.Itoa(sess.Spills())
	}))
	js.Global().Set("hearthSheetsFunctions", js.FuncOf(func(this js.Value, args []js.Value) any {
		b, _ := json.Marshal(sheets.FunctionNames())
		return string(b)
	}))
	select {}
}
