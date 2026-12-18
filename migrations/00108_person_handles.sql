-- +goose Up
-- Every person gets a handle, so chat can find them. The chat picker, the @mention list and a direct message all read principals.handle,
-- and sign-in, SCIM and the people page made a person with no handle at all. Live had 31 active people and none had one, so "New message"
-- found nobody and @ listed nobody. A trigger gives each new person one from their name (first.last, a number on a clash), and the
-- backfill below gives everyone already there the same, so it holds for every way a person is made.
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
CREATE OR REPLACE FUNCTION hearth_principal_handle() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.kind = 'user' AND NEW.handle IS NULL THEN
        NEW.handle := hearth_make_handle(NEW.org_id, NEW.display_name, NEW.id);
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS principals_handle ON principals;
CREATE TRIGGER principals_handle BEFORE INSERT ON principals FOR EACH ROW EXECUTE FUNCTION hearth_principal_handle();

-- +goose StatementBegin
DO $$
DECLARE r record;
BEGIN
    FOR r IN SELECT id, org_id, display_name FROM principals WHERE kind = 'user' AND handle IS NULL ORDER BY created_at LOOP
        UPDATE principals SET handle = hearth_make_handle(r.org_id, r.display_name, r.id) WHERE id = r.id;
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER IF EXISTS principals_handle ON principals;
DROP FUNCTION IF EXISTS hearth_principal_handle();
DROP FUNCTION IF EXISTS hearth_make_handle(uuid, text, uuid);
