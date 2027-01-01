-- +goose Up

-- auto_debited: the bank collects the Bill by itself, so the household only sends the Relay.
-- due_next_month: the Bill falls due in the month after its Cycle, as the BDO cards do.
ALTER TABLE bills ADD COLUMN auto_debited   INTEGER NOT NULL DEFAULT 0 CHECK (auto_debited IN (0, 1));
ALTER TABLE bills ADD COLUMN due_next_month INTEGER NOT NULL DEFAULT 0 CHECK (due_next_month IN (0, 1));

-- One Payable's corrected Due date, 'YYYY-MM-DD' in Manila. NULL means the Bill's Due day
-- stands. IS rather than =, so that text date() cannot read is refused instead of passing.
ALTER TABLE payables ADD COLUMN due_date TEXT CHECK (due_date IS NULL OR due_date IS date(due_date));

UPDATE bills SET due_day = 15 WHERE name = 'Batelec';
UPDATE bills SET due_day = 28 WHERE name = 'Water';
UPDATE bills SET due_day =  5 WHERE name = 'Internet PLDT';
UPDATE bills SET auto_debited   = 1 WHERE name IN ('BDO Home Loan', 'PSBank Car Loan');
UPDATE bills SET due_next_month = 1 WHERE name IN ('BDO JCB CC', 'BDO Unionpay CC');

-- From here down is a cleanup of the household's data. It finds nothing to do on a fresh
-- database, apart from archiving the three Bills the household no longer tracks.
UPDATE bills SET archived_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
WHERE name IN ('BPI Investment', 'BPI Wealth Builder', 'GCash funds') AND archived_at IS NULL;

-- The household starts afresh in January 2027 and keeps October to December 2026 as history.
-- September was only ever a trial, so it goes whole. The audit trail outlives it, so its events
-- only let go of it.
UPDATE events SET payable_id = NULL
WHERE payable_id IN (SELECT payables.id FROM payables JOIN cycles ON cycles.id = payables.cycle_id
                     WHERE cycles.month = '2026-09');
UPDATE events SET cycle_id = NULL WHERE cycle_id IN (SELECT id FROM cycles WHERE month = '2026-09');
DELETE FROM transfers WHERE cycle_id IN (SELECT id FROM cycles WHERE month = '2026-09');
DELETE FROM payables  WHERE cycle_id IN (SELECT id FROM cycles WHERE month = '2026-09');
DELETE FROM cycles WHERE month = '2026-09';

-- Payables nobody ever entered an amount for: every one of the archived three, and the
-- utilities' from before 2027. One with an amount, or Paid, is history and is kept.
CREATE TEMP TABLE unwanted_payables AS
SELECT payables.id
FROM payables
JOIN bills    ON bills.id = payables.bill_id
JOIN sections ON sections.id = bills.section_id
JOIN cycles   ON cycles.id = payables.cycle_id
WHERE payables.status <> 'paid' AND payables.amount_cents IS NULL
  AND (bills.name IN ('BPI Investment', 'BPI Wealth Builder', 'GCash funds')
       OR (sections.name = 'Utilities' AND cycles.month < '2027-01'));

UPDATE events SET payable_id = NULL WHERE payable_id IN (SELECT id FROM unwanted_payables);
DELETE FROM payables WHERE id IN (SELECT id FROM unwanted_payables);
DROP TABLE unwanted_payables;

-- The November 2026 home loan and December's Batelec were paid but never ticked off. Nobody
-- recorded who or when, so paid_by and paid_at stay NULL: 0 would claim nothing was due.
CREATE TEMP TABLE unticked_payables AS
SELECT payables.id
FROM payables
JOIN bills  ON bills.id = payables.bill_id
JOIN cycles ON cycles.id = payables.cycle_id
WHERE (bills.name, cycles.month) IN (VALUES ('BDO Home Loan', '2026-11'), ('Batelec', '2026-12'))
  AND payables.status <> 'paid' AND payables.amount_cents IS NOT NULL;

-- The event goes in first, while the Payable still reads as it did, in the shape of
-- tracker.PayableState for Undo.
INSERT INTO events (occurred_at, actor_telegram_id, actor_name, action,
                    cycle_id, bill_id, payable_id, before_json, after_json)
SELECT CURRENT_TIMESTAMP, 0, 'system', 'payable.mark_paid', cycle_id, bill_id, id,
       json_object('amount_cents', amount_cents, 'status', status,  'paid_by', NULL, 'paid_at', NULL),
       json_object('amount_cents', amount_cents, 'status', 'paid', 'paid_by', NULL, 'paid_at', NULL)
FROM payables WHERE id IN (SELECT id FROM unticked_payables);

UPDATE payables SET status = 'paid', paid_by = NULL, paid_at = NULL, updated_at = CURRENT_TIMESTAMP
WHERE id IN (SELECT id FROM unticked_payables);
DROP TABLE unticked_payables;

-- Close what that leaves settled. An archived Bill's unpaid lines do not count, as on the Board.
UPDATE cycles SET closed_at = CURRENT_TIMESTAMP
WHERE closed_at IS NULL
  AND EXISTS (SELECT 1 FROM payables WHERE cycle_id = cycles.id AND status = 'paid')
  AND NOT EXISTS (SELECT 1 FROM payables JOIN bills ON bills.id = payables.bill_id
                  WHERE payables.cycle_id = cycles.id AND payables.status <> 'paid'
                    AND bills.archived_at IS NULL);

-- +goose Down

-- The data cleanup is not reversible: September and the deleted Payables are gone, and the
-- archived Bills, the Payables marked Paid and the closed Cycles stay as they are. Restore a backup to get those back.
UPDATE bills SET due_day = NULL WHERE name IN ('Batelec', 'Water', 'Internet PLDT');

ALTER TABLE payables DROP COLUMN due_date;
ALTER TABLE bills DROP COLUMN due_next_month;
ALTER TABLE bills DROP COLUMN auto_debited;
