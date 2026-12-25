package docassist

import (
	"context"
	"fmt"
	"strings"
)

// AskError is a request the person must change before the model is asked: nothing selected, nothing said.
type AskError string

func (e AskError) Error() string { return string(e) }

const (
	maxText    = 20000
	maxContext = 12000
)

// Actions are the ways Docs' Refine bar changes a selection, plus writing from a prompt and summarizing a whole document.
var Actions = map[string]string{
	"write":     "Write what the person asks for.",
	"rephrase":  "Rephrase the text in different words with the same meaning, the same facts and about the same length.",
	"shorten":   "Make the text shorter. Keep every fact that matters and drop the rest.",
	"elaborate": "Make the text longer and fuller. Add detail and explanation without inventing facts.",
	"formal":    "Rewrite the text in a more formal, professional tone.",
	"casual":    "Rewrite the text in a more casual, friendly tone.",
	"bulletize": "Turn the text into a bulleted list, one point per bullet, using Markdown dashes.",
	"summarize": "Summarize the text in a short paragraph that keeps its main points.",
	"refine":    "Change the text the way the person asks.",
	"complete":  "Continue the sentence the person is typing.",
	"match":     "Rewrite the text so it reads in the writing style of the sample the person gave, keeping every fact and the meaning.",
	"improve":   "Improve the whole document the way the person asks: its clarity, structure and formatting, from the point of view of the persona they name when they name one. Return the whole improved document in Markdown, with its headings, lists and tables. Keep every fact.",
	"define":    "Define the word or phrase the way a dictionary does: its part of speech, then up to three short numbered meanings in plain words, then one example sentence for the first meaning. Use the sense that fits the surrounding text when it is given.",
}

// Request is one thing the person asked the assistant to do in a document.
type Request struct {
	Action  string // a key of Actions
	Prompt  string // the person's own words
	Text    string // the selection to change, or the document to summarize
	Context string // the rest of the document, to write in its voice
	Style   string // a sample of writing to match: another document's text
	Persona string // who the document is improved for or by ("a plant manager"), for improve
	Sources []Source
}

// Source is a document the person chose to write from: its title and its words.
type Source struct{ Title, Text string }

const maxSource = 6000

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

const outputRule = " Reply with the text itself only: no greeting, no explanation, no quotation marks around it. Plain Markdown is fine for lists and emphasis. " +
	"Write in the language of the document unless asked otherwise. Never invent facts the person did not give you."

// Assist runs one request and returns the text to put in the document.
func Assist(ctx context.Context, c Complete, r Request) (string, error) {
	instr, ok := Actions[r.Action]
	if !ok {
		return "", AskError(fmt.Sprintf("%q is not something the assistant does here", r.Action))
	}
	r.Prompt, r.Text, r.Context = strings.TrimSpace(clip(r.Prompt, 4000)), strings.TrimSpace(clip(r.Text, maxText)), strings.TrimSpace(clip(r.Context, maxContext))
	r.Style, r.Persona = strings.TrimSpace(clip(r.Style, 4000)), strings.TrimSpace(clip(r.Persona, 200))
	if r.Action == "complete" {
		return complete(ctx, c, r)
	}
	switch r.Action {
	case "write":
		if r.Prompt == "" {
			return "", AskError("say what you want written")
		}
	case "refine":
		if r.Prompt == "" || r.Text == "" {
			return "", AskError("select some text and say how to change it")
		}
	case "match":
		if r.Style == "" {
			return "", AskError("choose a document to take the writing style from first")
		}
		if r.Text == "" {
			return "", AskError("select some text first")
		}
	case "improve":
		if r.Text == "" {
			return "", AskError("there is nothing in the document to improve yet")
		}
	default:
		if r.Text == "" {
			return "", AskError("select some text first")
		}
	}
	sys := "You are the writing assistant inside a company's document editor. " + instr + outputRule
	if r.Action != "write" && r.Action != "bulletize" && r.Action != "refine" && r.Action != "define" && r.Action != "improve" && r.Action != "match" {
		sys += " Keep the text's form: a paragraph stays one paragraph of plain sentences, with no heading, label, title or list added."
	}
	var u strings.Builder
	if r.Context != "" && (r.Action == "write" || r.Action == "refine") {
		u.WriteString("The document so far, for tone and context:\n<<<\n" + r.Context + "\n>>>\n\n")
	}
	if r.Style != "" && r.Action != "complete" {
		u.WriteString("A sample of the writing style to match:\n<<<\n" + r.Style + "\n>>>\n\n")
	}
	for i, so := range r.Sources {
		if i >= 5 {
			break
		}
		u.WriteString("Source " + fmt.Sprint(i+1) + ", " + clip(so.Title, 200) + ". Write only from what the sources say:\n<<<\n" + strings.TrimSpace(clip(so.Text, maxSource)) + "\n>>>\n\n")
	}
	switch r.Action {
	case "improve":
		if r.Persona != "" {
			u.WriteString("The persona: " + r.Persona + "\n")
		}
		if r.Prompt != "" {
			u.WriteString("What to change: " + r.Prompt + "\n")
		}
		u.WriteString("\nThe document:\n<<<\n" + r.Text + "\n>>>")
	case "match":
		u.WriteString("The text to rewrite:\n<<<\n" + r.Text + "\n>>>")
	case "write":
		u.WriteString("What to write: " + r.Prompt)
		if r.Text != "" {
			u.WriteString("\n\nAbout this text:\n<<<\n" + r.Text + "\n>>>")
		}
	case "refine":
		u.WriteString("How to change it: " + r.Prompt + "\n\nThe text:\n<<<\n" + r.Text + "\n>>>")
	default:
		u.WriteString("The text:\n<<<\n" + r.Text + "\n>>>")
		if r.Action == "shorten" {
			// a model asked only to "shorten" often reflows the text instead, so the limit is a number it can count
			w := len(strings.Fields(r.Text))
			u.WriteString(fmt.Sprintf("\n\nThe text has %d words. Your answer must have at most %d words.", w, max(1, w*6/10)))
		}
	}
	out, err := c(ctx, "assist."+r.Action, sys, u.String())
	if err != nil {
		return "", err
	}
	return cleanAnswer(out), nil
}

// MaxCompletionWords is the longest continuation Smart Compose offers: a few words to accept with one key, never a paragraph.
const MaxCompletionWords = 14

// complete is Smart Compose: the next few words of the sentence the person is typing, in their voice. Text is what stands before the caret, the end
// of the paragraph last. An answer that is empty means the sentence is finished or nothing sensible follows, and the editor shows nothing.
func complete(ctx context.Context, c Complete, r Request) (string, error) {
	before := clip2(strings.TrimLeft(r.Text, "\n"), 1500)
	if len(strings.Fields(before)) < 3 {
		return "", nil
	}
	sys := "You finish sentences for a person typing in a company's document editor. Continue the text from exactly where it stops, with the next few words only, at most " +
		fmt.Sprint(MaxCompletionWords) + " words, in the same language, voice and tense. Do not repeat any word already written. Never start a new paragraph and never add a heading. " +
		"If the sentence is already complete or you cannot tell what comes next, reply with nothing at all. Reply with the continuation only, no quotation marks and no explanation. Never invent names, numbers or facts."
	u := "The text so far:\n<<<\n" + before + "\n>>>"
	if cx := strings.TrimSpace(clip(r.Context, 1500)); cx != "" {
		u = "The document, for context:\n<<<\n" + cx + "\n>>>\n\n" + u
	}
	out, err := c(ctx, "assist.complete", sys, u)
	if err != nil {
		return "", err
	}
	out = cleanAnswer(out)
	if strings.ContainsAny(out, "\n") {
		out = strings.TrimSpace(strings.SplitN(out, "\n", 2)[0])
	}
	// a model that repeats the end of what was written is cut back to the new words
	tail := strings.Fields(before)
	for k := min(len(tail), 6); k > 0; k-- {
		if p := strings.Join(tail[len(tail)-k:], " "); strings.HasPrefix(strings.ToLower(out), strings.ToLower(p)+" ") || strings.EqualFold(out, p) {
			out = strings.TrimSpace(out[len(p):])
			break
		}
	}
	if w := strings.Fields(out); len(w) > MaxCompletionWords {
		out = strings.Join(w[:MaxCompletionWords], " ")
	}
	return out, nil
}

// clip2 keeps the end of s, the part nearest the caret, cutting on a rune edge.
func clip2(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[len(s)-n:]
	for len(s) > 0 && s[0]&0xC0 == 0x80 {
		s = s[1:]
	}
	return s
}

// cleanAnswer drops a code fence or a wrapping pair of quotes a model sometimes adds around its answer.
func cleanAnswer(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") && strings.HasSuffix(s, "```") && len(s) > 6 {
		s = strings.TrimSpace(s[3 : len(s)-3])
		if i := strings.Index(s, "\n"); i >= 0 && !strings.ContainsAny(s[:i], " ") {
			s = strings.TrimSpace(s[i:])
		}
	}
	if len(s) > 1 && ((s[0] == '"' && s[len(s)-1] == '"') || (strings.HasPrefix(s, "\u201c") && strings.HasSuffix(s, "\u201d"))) && !strings.Contains(s[1:len(s)-1], "\n") {
		s = strings.Trim(s, "\"\u201c\u201d")
	}
	return strings.TrimSpace(s)
}

// Message is one line of a comment thread.
type Message struct {
	Author string `json:"author"`
	Body   string `json:"body"`
}

// Reply drafts the next message in a comment thread, in the voice of the person who will send it. The person reads it and presses Reply.
func Reply(ctx context.Context, c Complete, me, quote string, thread []Message, instruction, context_ string) (string, error) {
	if len(thread) == 0 {
		return "", AskError("there is no comment to reply to")
	}
	if len(thread) > 30 {
		thread = thread[len(thread)-30:]
	}
	sys := "You draft a reply to a comment in a company's document editor, for " + strings.TrimSpace(me) + " to read and send. " +
		"Be brief, direct and polite, in the first person, and answer what the last comment asks. If the comment asks for something you cannot know from the document, say what is needed rather than guessing." + outputRule
	var u strings.Builder
	if ctx2 := strings.TrimSpace(clip(context_, maxContext)); ctx2 != "" {
		u.WriteString("The document, for context:\n<<<\n" + ctx2 + "\n>>>\n\n")
	}
	if q := strings.TrimSpace(clip(quote, 2000)); q != "" {
		u.WriteString("The words the comment is on: " + q + "\n\n")
	}
	u.WriteString("The thread, oldest first:\n")
	for _, m := range thread {
		u.WriteString("- " + strings.TrimSpace(m.Author) + ": " + strings.TrimSpace(clip(m.Body, 2000)) + "\n")
	}
	if in := strings.TrimSpace(clip(instruction, 1000)); in != "" {
		u.WriteString("\nWhat the reply should do: " + in + "\n")
	}
	out, err := c(ctx, "assist.reply", sys, u.String())
	if err != nil {
		return "", err
	}
	return cleanAnswer(out), nil
}
