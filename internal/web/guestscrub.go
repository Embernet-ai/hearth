package web

// What a guest's page data may carry.
//
// A guest sees the work shared with it and nothing about the company around it. The handlers behind the pages a guest may
// open (the lists, a document, search) fill in company-wide lookup data beside the work: every custom field the company
// defined, the list of channels, the time tags, the choices for grouping and columns that are built from those fields. None of
// it is a record, but all of it describes the company, and a guest has no use for it and no business with it. The data is
// cut here, server side, in the one place every page passes through, so a page added tomorrow cannot forget to.
//
// A document's own field values stay (the guest may read the document); only the definitions of fields it holds no value
// for go.

import "github.com/Embernet-ai/hearth/internal/docs"

// scrubForGuest removes the company-wide lookup data from a page built for a guest.
func scrubForGuest(p *page) {
	p.PropDefs = nil
	p.ColumnOpts = nil
	p.GroupOpts = nil
	p.Channels = nil
	p.Tags = nil
	p.Suppliers = nil
	if len(p.Properties) > 0 {
		kept := make([]docs.PropertyDef, 0, len(p.Properties))
		for _, d := range p.Properties {
			if d.Value != "" {
				kept = append(kept, d)
			}
		}
		p.Properties = kept
	}
	// Only the guest's own saved views, never the ones shared with the whole company.
	if len(p.SavedViews) > 0 && p.Identity != nil {
		own := p.SavedViews[:0:0]
		for _, v := range p.SavedViews {
			if v.OwnerID == p.Identity.PrincipalID {
				own = append(own, v)
			}
		}
		p.SavedViews = own
	}
}
