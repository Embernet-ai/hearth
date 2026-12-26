package main

// Putting people on a team and taking them off, as a named super admin, through the same teams service the Teams page uses.
//
//	hearthctl team-add -as ADMIN -team "White Team" -email A,B [-apply]
//	hearthctl team-remove -as ADMIN -team "White Team" -email A,B [-apply]
//
// Both are a dry run until -apply. The audit rows (team.member.add and team.member.remove, naming -as) are the page's, and a name
// that is not an active account or a team that does not exist stops the run before anything changes. Adding someone who is
// already on the team, or removing someone who is not, changes nothing and writes nothing.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/teams"
)

func runTeamAdd(ctx context.Context, args []string) error {
	return runTeamMembers(ctx, "team-add", true, args)
}
func runTeamRemove(ctx context.Context, args []string) error {
	return runTeamMembers(ctx, "team-remove", false, args)
}

func runTeamMembers(ctx context.Context, name string, add bool, args []string) error {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the super admin making the change (required)")
	team := fs.String("team", "", "the team's name (required)")
	emails := fs.String("email", "", "the people, emails separated by commas (required)")
	apply := fs.Bool("apply", false, "make the change. Without this nothing changes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || strings.TrimSpace(*team) == "" || *emails == "" {
		return fmt.Errorf("usage: hearthctl %s -as ADMIN -team NAME -email A,B [-apply]", name)
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("a database is required: -dsn or HEARTH_DATABASE_URL")
	}
	pools, err := pg.Open(ctx, pg.DefaultOptions(*dsn))
	if err != nil {
		return err
	}
	defer pools.Close()
	orgID, _, err := soleOwner(ctx, pools)
	if err != nil {
		return err
	}
	actor, err := personByEmail(ctx, pools.Web, orgID, *as)
	if err != nil {
		return err
	}
	return teamMembersDo(ctx, pools, orgID, actor, *team, splitList(*emails), add, *apply, os.Stdout)
}

// teamMembersDo is the work, apart from the flags, so a test can run it against a database it built.
func teamMembersDo(ctx context.Context, pools *pg.Pools, orgID, actor, teamName string, emails []string, add, apply bool, out io.Writer) error {
	held, err := authz.New(pools.Web).Capabilities(ctx, orgID, actor)
	if err != nil {
		return err
	}
	if !held.IsSuperAdmin() {
		return errors.New("only a super admin can change who is on a team")
	}
	svc := teams.New(pools.Web)
	all, err := svc.List(ctx, orgID)
	if err != nil {
		return err
	}
	var tm *teams.Team
	for _, t := range all {
		if strings.EqualFold(t.Name, strings.TrimSpace(teamName)) {
			tm = t
		}
	}
	if tm == nil {
		return fmt.Errorf("there is no team called %q", teamName)
	}
	ids := make([]string, 0, len(emails))
	for _, e := range emails {
		id, err := personByEmail(ctx, pools.Web, orgID, e)
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	members, err := svc.Members(ctx, orgID, tm.ID)
	if err != nil {
		return err
	}
	on := map[string]bool{}
	for _, m := range members {
		on[m.PrincipalID] = true
	}
	changed := 0
	for i, id := range ids {
		switch {
		case add && on[id]:
			fmt.Fprintf(out, "%s is already on %s\n", emails[i], tm.Name)
		case !add && !on[id]:
			fmt.Fprintf(out, "%s is not on %s\n", emails[i], tm.Name)
		case !apply:
			fmt.Fprintf(out, "would %s %s %s %s\n", map[bool]string{true: "add", false: "remove"}[add], emails[i], map[bool]string{true: "to", false: "from"}[add], tm.Name)
			changed++
		default:
			if add {
				err = svc.Add(ctx, orgID, actor, tm.ID, id)
			} else {
				err = svc.Remove(ctx, orgID, actor, tm.ID, id)
			}
			if err != nil {
				return err
			}
			changed++
		}
	}
	if !apply {
		fmt.Fprintf(out, "%d would change; nothing changed, add -apply\n", changed)
		return nil
	}
	after, err := svc.Members(ctx, orgID, tm.ID)
	if err != nil {
		return err
	}
	onNow := map[string]bool{}
	for _, m := range after {
		onNow[m.PrincipalID] = true
	}
	for i, id := range ids {
		if onNow[id] != add {
			return fmt.Errorf("read back: %s is not as asked on %s", emails[i], tm.Name)
		}
	}
	fmt.Fprintf(out, "%d changed on %s, read back (now %d members)\n", changed, tm.Name, len(after))
	return nil
}
