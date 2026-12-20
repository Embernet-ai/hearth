// The Notebook's cited answers, asked from the top bar's search. What the panel sends, what comes back, and how an answer is split
// into its text and its [n] citations. No DOM in here, so it runs under node's test runner.

export interface ASource {
  N: number;
  EntityType: string;
  Title: string;
  /** Where the source opens: a path in this app. */
  Link: string;
  Excerpt: string;
  /** False when the passage was read but the answer does not cite it. */
  Cited: boolean;
}

export interface AAnswer {
  ID: string;
  Question: string;
  Text: string;
  Sources: ASource[] | null;
  /** "meaning" when passages were ranked by embeddings, "words" when by the words they share with the question. */
  Ranked: string;
  Model: string;
  When: string;
}

export interface AReply {
  /** A model is set up. Off is a sentence, not an error. */
  On: boolean;
  Answer?: AAnswer;
  Error?: string;
}

export interface AHistory {
  On: boolean;
  History: AAnswer[] | null;
}

export type APart = { t: string } | { n: string };

/** The answer text with each [n] marked as a citation, in order. */
export function parts(text: string | undefined): APart[] {
  const out: APart[] = [];
  const t = String(text ?? '');
  const re = /\[(\d{1,3})\]/g;
  let at = 0;
  let m: RegExpExecArray | null;
  while ((m = re.exec(t))) {
    if (m.index > at) out.push({ t: t.slice(at, m.index) });
    out.push({ n: m[1] });
    at = m.index + m[0].length;
  }
  if (at < t.length) out.push({ t: t.slice(at) });
  return out;
}

/** A question asks itself: one that ends in a question mark is answered without a click. Anything else waits for the button. */
export function asksItself(q: string): boolean {
  const t = q.trim();
  return t.length >= 6 && t.endsWith('?');
}

/** Text that reads as a question, so the answer card is offered: a question mark, or a few words that start like one. */
export function looksLikeQuestion(q: string): boolean {
  const t = q.trim();
  if (t.length < 6) return false;
  if (t.endsWith('?')) return true;
  return /^(how|what|why|when|where|who|which|can|does|do|is|are|should|will)\b/i.test(t) && t.split(/\s+/).length >= 3;
}

/** How long a typed question rests before it is asked on its own, so a question is not sent mid-word. */
export const ASK_DELAY_MS = 800;

export type AskFetcher = (url: string, init: RequestInit) => Promise<AReply | AHistory>;

const defaultFetcher: AskFetcher = async (url, init) => {
  const r = await fetch(url, { ...init, credentials: 'same-origin', headers: { Accept: 'application/json' } });
  if (!r.ok) throw new Error(String(r.status));
  return r.json();
};

/** Ask one question. A failure to reach the server is a sentence in the reply, never a thrown error; an aborted ask says nothing. */
export async function ask(q: string, signal: AbortSignal, fetcher: AskFetcher = defaultFetcher): Promise<AReply | null> {
  try {
    const body = new URLSearchParams({ q });
    return (await fetcher('/search/ask', { method: 'POST', body, signal })) as AReply;
  } catch {
    if (signal.aborted) return null;
    return { On: true, Error: 'The Notebook could not be reached right now.' };
  }
}

/** Whether the Notebook is on, and the person's earlier questions. Null when it cannot be read: the card then stays out of the way. */
export async function asked(signal: AbortSignal, fetcher: AskFetcher = defaultFetcher): Promise<AHistory | null> {
  try {
    const h = (await fetcher('/search/asked', { method: 'GET', signal })) as AHistory;
    return { On: !!h.On, History: h.History ?? [] };
  } catch {
    return null;
  }
}
