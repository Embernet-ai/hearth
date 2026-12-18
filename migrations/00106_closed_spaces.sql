-- +goose Up
-- The spaces a person may not enter, as a set, so a list reads it once.
--
-- hearth_restricted_ok answered the question one row at a time: for every document a list looked at it ran a plpgsql
-- function with a recursive walk up the space tree, about 0.4 ms each. Executive is members_only, so the shortcut for "no
-- members_only space at all" no longer applied, and the dashboard's eight document queries (open work, what I follow, five
-- counts, what I finished) each spent about 2.7 seconds on it over 7,700 documents (live 2.53.2, 3.5 to 20 seconds a visit).
-- Only a space inside a members_only subtree can be closed to anybody, so the set is built from those few spaces down, once
-- per statement, and a row is let through when its space is not in it. The answer for any one space is the one
-- hearth_space_ok gives; hearth_restricted_ok stays for the single-row checks.
-- +goose StatementBegin
CREATE FUNCTION hearth_closed_spaces(p_principal text) RETURNS TABLE (id uuid) LANGUAGE sql STABLE AS $$
    WITH RECURSIVE sub AS (
        SELECT s.id FROM spaces s WHERE s.members_only
      UNION
        SELECT c.id FROM spaces c JOIN sub ON c.parent_id = sub.id
    )
    SELECT sub.id FROM sub
     WHERE p_principal IS NOT NULL AND p_principal <> '' AND NOT hearth_space_ok(sub.id, p_principal)
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS hearth_closed_spaces(text);
