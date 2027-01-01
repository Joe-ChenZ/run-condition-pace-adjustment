-- Runs at every start, so each statement must be safe to repeat.

CREATE TABLE IF NOT EXISTS cities (
	id       INTEGER GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	name     TEXT NOT NULL,
	state    TEXT NOT NULL, -- such as TX, or the country outside the US
	lat      DOUBLE PRECISION NOT NULL,
	lon      DOUBLE PRECISION NOT NULL,
	timezone TEXT NOT NULL, -- such as America/Chicago
	UNIQUE (name, state)
);

-- When the forecast was last fetched. Empty if it never was.
ALTER TABLE cities ADD COLUMN IF NOT EXISTS forecast_at TIMESTAMPTZ;

-- For showing the biggest cities first in a search.
ALTER TABLE cities ADD COLUMN IF NOT EXISTS population INTEGER NOT NULL DEFAULT 0;

-- search_text makes texts easy to compare: lowercase, without accents, periods,
-- commas and apostrophes, and with St for Saint. NFD splits é into e and an
-- accent. translate swaps the letters that NFD can't split, and removes the
-- characters that have no partner in the second text.
CREATE OR REPLACE FUNCTION search_text(t TEXT) RETURNS TEXT LANGUAGE sql IMMUTABLE
RETURN regexp_replace(
	regexp_replace(
		translate(
			replace(replace(replace(normalize(lower(t), NFD), 'ß', 'ss'), 'æ', 'ae'), 'œ', 'oe'),
			'đðøłıəħ–.,''’‘ʻ`', 'ddolieh-'),
		'[\u0300-\u036f]', '', 'g'),
	'\msaint\M', 'st', 'g');

-- Saved with the city, because working it out for every city is slow.
ALTER TABLE cities ADD COLUMN IF NOT EXISTS search_name TEXT
	GENERATED ALWAYS AS (search_text(name || ' ' || state)) STORED;

-- For finding the city of a link.
CREATE INDEX IF NOT EXISTS cities_lower_name ON cities (lower(name), lower(state));

CREATE TABLE IF NOT EXISTS hourly_forecasts (
	city_id     INTEGER NOT NULL REFERENCES cities(id),
	start_time  TIMESTAMPTZ NOT NULL,
	temp_f      DOUBLE PRECISION NOT NULL,
	dew_point_f DOUBLE PRECISION NOT NULL,
	PRIMARY KEY (city_id, start_time)
);

-- Browsers that get the daily heat alert. The paces aren't here: they're in the
-- page's address.
CREATE TABLE IF NOT EXISTS alerts (
	endpoint       TEXT PRIMARY KEY, -- private URL: whoever has it can reach that browser
	p256dh         TEXT NOT NULL, -- the browser's keys, to encrypt messages for it
	auth           TEXT NOT NULL,
	city_id        INTEGER NOT NULL REFERENCES cities(id),
	notify_at      TIME NOT NULL, -- what the person picked, in timezone
	timezone       TEXT NOT NULL, -- the person's, such as America/Chicago
	next_notify_at TIMESTAMPTZ NOT NULL -- when the next alert is due
);

CREATE INDEX IF NOT EXISTS alerts_next_notify_at ON alerts (next_notify_at);

-- For finding the cities in use without reading every alert.
CREATE INDEX IF NOT EXISTS alerts_city_id ON alerts (city_id);
