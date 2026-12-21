/** The screens that read the width of the window and fill it, instead of sitting in a centered column. The rest of the app keeps its column. */
export const FILL = new Set(['dashboard', 'inbox', 'outbox', 'settings', 'unassigned', 'channels', 'contacts',
  // Social, Forms, Marketing and every CRM window: lists and tables run the full width, records get a side panel, builders put the canvas wide.
  'social', 'forms', 'marketing', 'companies', 'contact', 'company', 'deals', 'deal', 'crmimport', 'imported', 'import', 'crmfavorites', 'followups',
  'notes', 'sites', 'siteview', 'siteeditor', 'forecast', 'salesreports', 'duplicates', 'audiences', 'properties', 'companytypes', 'views', 'maillists']);
export const fills = (template: string) => FILL.has(template);
