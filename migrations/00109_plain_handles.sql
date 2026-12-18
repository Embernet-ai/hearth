-- +goose Up
-- Handles are plain letters. 00108 turned every character that is not a to z or a digit into a dot, so Åsa Müller-Ek became
-- sa.m.ller.ek. Accents and ligatures now become their plain letters first (asa.muller.ek), in the trigger's function and for
-- every person whose name has any, so the handle on a fresh install and on an upgrade is the same.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hearth_make_handle(p_org uuid, p_name text, p_self uuid) RETURNS text LANGUAGE plpgsql AS $$
DECLARE
    base text;
    cand text;
    n int := 1;
BEGIN
    -- Accents and ligatures become plain letters first (Åsa Müller-Ek is asa.muller.ek), then every other run of characters is one dot.
    base := replace(replace(replace(replace(replace(replace(replace(replace(coalesce(p_name, ''), 'ß', 'ss'), 'æ', 'ae'), 'Æ', 'ae'), 'œ', 'oe'), 'Œ', 'oe'), 'þ', 'th'), 'Þ', 'th'), 'ẞ', 'ss');
    base := translate(base,
        'àáâãäåāăąçćĉċčďđðèéêëēĕėęěĝğġģĥħìíîïĩīĭįıĵķĺļľłńņňñòóôõöøōŏőŕŗřśŝşšţťŧùúûüũūŭůűųŵýÿŷźżžÀÁÂÃÄÅĀĂĄÇĆĈĊČĎĐÐÈÉÊËĒĔĖĘĚĜĞĠĢĤĦÌÍÎÏĨĪĬĮIĴĶĹĻĽŁŃŅŇÑÒÓÔÕÖØŌŎŐŔŖŘŚŜŞŠŢŤŦÙÚÛÜŨŪŬŮŰŲŴÝŸŶŹŻŽ',
        'aaaaaaaaacccccdddeeeeeeeeegggghhiiiiiiiiijkllllnnnnooooooooorrrsssstttuuuuuuuuuuwyyyzzzaaaaaaaaacccccdddeeeeeeeeegggghhiiiiiiiiijkllllnnnnooooooooorrrsssstttuuuuuuuuuuwyyyzzz');
    base := trim(both '.' from regexp_replace(lower(base), '[^a-z0-9]+', '.', 'g'));
    IF base = '' THEN base := 'person'; END IF;
    base := left(base, 56);
    cand := base;
    WHILE EXISTS (SELECT 1 FROM principals WHERE org_id = p_org AND handle = cand AND id <> p_self) LOOP
        n := n + 1;
        cand := base || '.' || n;
    END LOOP;
    RETURN cand;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE r record;
BEGIN
    FOR r IN SELECT id, org_id, display_name FROM principals WHERE kind = 'user' AND display_name ~ '[^ -~]' ORDER BY created_at LOOP
        UPDATE principals SET handle = hearth_make_handle(r.org_id, r.display_name, r.id) WHERE id = r.id;
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
-- Nothing to undo: the function keeps working with the 00108 trigger either way.
SELECT 1;
