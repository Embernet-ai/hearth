// hearthctl clickup-gap drop-links: takes the OneDrive and SharePoint links the ClickUp import recorded off their tasks.
//
//	hearthctl clickup-gap drop-links -snapshot-key KEY -dry-run     the counts by space and host, writes nothing
//	hearthctl clickup-gap drop-links -snapshot-key KEY              remove them, one UNDO line each
//
// A link is Hearth's own record on a task (connector_file_links), never a file, and removing one touches Hearth only.
// Each removal prints the whole row as an UNDO line, so it can be put back. The import itself no longer records these links.
package main

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/importer/clickup"
)

type linkRow struct {
	id, doc, name, webURL, item, ext string
}

// dropLinks lists, and unless dry removes, every connector file link the ClickUp import made for a SharePoint or OneDrive
// address. Links a person added in Hearth (item id without the clickup: prefix) and Drive links are left alone.
func dropLinks(ctx context.Context, db *pgxpool.Pool, org string, snap *clickup.Snapshot, dry bool, logf func(string, ...any)) error {
	rows, err := db.Query(ctx, `
		SELECT l.id::text, l.document_id::text, l.name, l.web_url, l.item_id, coalesce(e.external_id,'')
		  FROM connector_file_links l
		  LEFT JOIN external_refs e ON e.org_id = l.org_id AND e.source = 'clickup' AND e.entity_type = 'document'
		       AND e.entity_id = l.document_id AND e.external_id !~ '^(comment|attachment):'
		 WHERE l.org_id = $1 AND l.provider = 'microsoft' AND l.item_id LIKE 'clickup:%'
		 ORDER BY l.created_at`, org)
	if err != nil {
		return err
	}
	var all []linkRow
	for rows.Next() {
		var r linkRow
		if err := rows.Scan(&r.id, &r.doc, &r.name, &r.webURL, &r.item, &r.ext); err != nil {
			rows.Close()
			return err
		}
		if clickup.LinkProvider(r.webURL) == "microsoft" {
			all = append(all, r)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	space := map[string]string{}
	if snap != nil {
		for _, l := range snap.Lists {
			for _, t := range l.Tasks {
				space[t.ExternalID] = l.Space
			}
		}
	}
	bySpace, byHost := map[string]int{}, map[string]int{}
	for _, r := range all {
		s := space[r.ext]
		if s == "" {
			s = "(not in the read)"
		}
		bySpace[s]++
		if u, err := url.Parse(r.webURL); err == nil {
			byHost[strings.ToLower(u.Hostname())]++
		}
	}
	printCounts := func(title string, m map[string]int) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fmt.Println(title)
		for _, k := range keys {
			fmt.Printf("  %-40s %d\n", k, m[k])
		}
	}
	printCounts("OneDrive and SharePoint links by space:", bySpace)
	printCounts("by host:", byHost)
	fmt.Printf("LINKS: %d to remove\n", len(all))
	if dry {
		return nil
	}
	removed := 0
	for _, r := range all {
		tx, err := db.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM external_refs WHERE org_id=$1 AND source='clickup' AND entity_type='file_link' AND entity_id=$2`, org, r.id); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM connector_file_links WHERE org_id=$1 AND id=$2`, org, r.id); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		removed++
		fmt.Printf("UNDO removed link %s doc %s provider microsoft item %s name %q url %s\n", r.id, r.doc, r.item, r.name, r.webURL)
	}
	fmt.Printf("REMOVED: %d links\n", removed)
	return nil
}
