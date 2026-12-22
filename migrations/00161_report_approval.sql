-- +goose Up
-- A daily report is submitted, then approved. Who approves, and who needs no approval, is set in Hearth: each person can have an
-- approver and an "auto-approve reports" flag, and a department can auto-approve every report filed into it (or into a folder inside it).
-- A report from somebody who is auto-approved, or filed into an auto-approving department, is approved the moment it is filed; any
-- other is submitted and waits for its approver, who gets a notification. This trigger is the one place that decides, so the web form,
-- the assistant connector and hearthctl cannot disagree.
ALTER TABLE principals ADD COLUMN report_approver_id uuid;
ALTER TABLE principals ADD COLUMN report_auto_approve boolean NOT NULL DEFAULT false;
ALTER TABLE spaces ADD COLUMN reports_auto_approve boolean NOT NULL DEFAULT false;

CREATE TABLE report_approvals (
    doc_id      uuid        PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    author_id   uuid        NOT NULL,
    approver_id uuid,
    status      text        NOT NULL CHECK (status IN ('submitted', 'approved')),
    auto        boolean     NOT NULL DEFAULT false,
    decided_by  uuid,
    decided_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX report_approvals_waiting_idx ON report_approvals (org_id, approver_id) WHERE status = 'submitted';

-- +goose StatementBegin
CREATE FUNCTION hearth_report_filed() RETURNS trigger AS $$
DECLARE
    auto boolean;
    appr uuid;
    who  text;
BEGIN
    IF NEW.kind <> 'daily_report' THEN RETURN NEW; END IF;
    SELECT p.report_auto_approve, p.report_approver_id, p.display_name INTO auto, appr, who FROM principals p WHERE p.id = NEW.created_by;
    IF NOT COALESCE(auto, false) AND NEW.space_id IS NOT NULL THEN
        WITH RECURSIVE up AS (
            SELECT id, parent_id, reports_auto_approve FROM spaces WHERE id = NEW.space_id
          UNION ALL
            SELECT s.id, s.parent_id, s.reports_auto_approve FROM spaces s JOIN up ON s.id = up.parent_id
        )
        SELECT EXISTS (SELECT 1 FROM up WHERE reports_auto_approve) INTO auto;
    END IF;
    auto := COALESCE(auto, false);
    INSERT INTO report_approvals (doc_id, org_id, author_id, approver_id, status, auto, decided_at)
    VALUES (NEW.id, NEW.org_id, NEW.created_by, appr, CASE WHEN auto THEN 'approved' ELSE 'submitted' END, auto, CASE WHEN auto THEN now() END)
    ON CONFLICT (doc_id) DO NOTHING;
    IF NOT auto AND appr IS NOT NULL AND appr <> NEW.created_by THEN
        INSERT INTO notifications (id, org_id, principal_id, reason, entity_type, entity_id, title, excerpt, actor_id, dedupe_key)
        VALUES (gen_random_uuid(), NEW.org_id, appr, 'changed', 'document', NEW.id,
                'Daily report to approve: ' || COALESCE(who, 'a teammate'), COALESCE(NEW.title, ''), NEW.created_by, 'report-approval:' || NEW.id)
        ON CONFLICT (principal_id, dedupe_key) DO NOTHING;
    END IF;
    RETURN NEW;
END
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- Every report filed before this is approved, so nothing old waits.
INSERT INTO report_approvals (doc_id, org_id, author_id, status, auto, decided_at)
SELECT d.id, d.org_id, d.created_by, 'approved', true, now() FROM documents d WHERE d.kind = 'daily_report' ON CONFLICT DO NOTHING;

CREATE TRIGGER documents_report_filed AFTER INSERT ON documents FOR EACH ROW WHEN (NEW.kind = 'daily_report') EXECUTE FUNCTION hearth_report_filed();

-- +goose Down
DROP TRIGGER IF EXISTS documents_report_filed ON documents;
DROP FUNCTION IF EXISTS hearth_report_filed();
DROP TABLE IF EXISTS report_approvals;
ALTER TABLE spaces DROP COLUMN IF EXISTS reports_auto_approve;
ALTER TABLE principals DROP COLUMN IF EXISTS report_auto_approve;
ALTER TABLE principals DROP COLUMN IF EXISTS report_approver_id;
