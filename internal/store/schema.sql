-- Runs at every start, so each statement must be safe to repeat.

CREATE TABLE IF NOT EXISTS cities (
	id       INTEGER GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	name     TEXT NOT NULL,
	state    TEXT NOT NULL, -- such as TX
	lat      DOUBLE PRECISION NOT NULL,
	lon      DOUBLE PRECISION NOT NULL,
	timezone TEXT NOT NULL, -- such as America/Chicago
	UNIQUE (name, state)
);

-- When the forecast was last fetched. Empty if it never was.
ALTER TABLE cities ADD COLUMN IF NOT EXISTS forecast_at TIMESTAMPTZ;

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
