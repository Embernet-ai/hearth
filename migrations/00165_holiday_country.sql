-- The country a person is based in, for the days nobody owes a daily report: a federal holiday of that country. Empty means not set, and
-- somebody with none set owes a report on every working day, as before. Only the countries Fireball has staff in are offered (the United
-- States, Mexico, Argentina); the Chile and Bolivia holiday calendars are there to look at and are not a place a person works from.
-- Set by an admin on the person's page. The days themselves are worked out in code (internal/calendar/holidays.go), never stored.

-- +goose Up
ALTER TABLE principals ADD COLUMN IF NOT EXISTS holiday_country text NOT NULL DEFAULT '';
ALTER TABLE principals ADD CONSTRAINT principals_holiday_country_check CHECK (holiday_country IN ('', 'US', 'MX', 'AR'));

-- +goose Down
ALTER TABLE principals DROP CONSTRAINT IF EXISTS principals_holiday_country_check;
ALTER TABLE principals DROP COLUMN IF EXISTS holiday_country;
