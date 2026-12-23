// @ts-nocheck
// Sends a location form to the server and brings back what a person needs: what was saved, or the message for each field
// that is wrong and how to fix it. The same form still posts normally when a script cannot run.

export interface SiteResult {
  ok: boolean;
  /** Where to go after a save, with the saved message on the page. */
  next?: string;
  message?: string;
  fields?: Record<string, string>;
  error?: string;
}

export async function sendSite(form: HTMLFormElement, fetcher: typeof fetch = fetch): Promise<SiteResult> {
  const body = new URLSearchParams();
  for (const [k, v] of new FormData(form).entries()) if (typeof v === 'string') body.append(k, v);
  let res: Response;
  try {
    res = await fetcher(form.action, {
      method: 'POST',
      headers: { Accept: 'application/json', 'Content-Type': 'application/x-www-form-urlencoded' },
      credentials: 'same-origin',
      body,
    });
  } catch {
    return { ok: false, error: 'Could not reach Hearth. Check the connection and save again.' };
  }
  if (res.ok) {
    const j = await res.json();
    return { ok: true, message: j.message, next: '/schedule/locations?site=' + encodeURIComponent(j.id) + '&done=' + encodeURIComponent(j.message) };
  }
  if (res.status === 422) {
    const j = await res.json();
    return { ok: false, fields: j.fields ?? {}, error: j.error };
  }
  return { ok: false, error: res.headers.get('X-Hearth-Reason') || 'That did not save. Try again.' };
}
