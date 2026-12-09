-- +goose Up
-- An On hold stage for deals a salesperson has parked. It is an open stage: the deal is not closed, so closed_at stays unset
-- (deals_set_closed_at only sets it for won, lost and no_response), and taking it off hold puts it back in play.
ALTER TABLE deals DROP CONSTRAINT deals_stage_check;
ALTER TABLE deals ADD CONSTRAINT deals_stage_check CHECK (stage IN
    ('new', 'screening', 'meeting', 'proposal', 'customer', 'on_hold', 'won', 'lost', 'no_response'));

-- +goose Down
-- A deal on hold goes back to Meeting, the stage it most likely left, so the older constraint can be put back.
UPDATE deals SET stage = 'meeting' WHERE stage = 'on_hold';
ALTER TABLE deals DROP CONSTRAINT deals_stage_check;
ALTER TABLE deals ADD CONSTRAINT deals_stage_check CHECK (stage IN
    ('new', 'screening', 'meeting', 'proposal', 'customer', 'won', 'lost', 'no_response'));
