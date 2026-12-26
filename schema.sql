-- Runs at every start, so each statement must be safe to repeat.

CREATE TABLE IF NOT EXISTS cities (
	id       INTEGER GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	name     TEXT NOT NULL UNIQUE,
	lat      DOUBLE PRECISION NOT NULL,
	lon      DOUBLE PRECISION NOT NULL,
	timezone TEXT NOT NULL -- such as America/Chicago
);

CREATE TABLE IF NOT EXISTS hourly_forecasts (
	city_id     INTEGER NOT NULL REFERENCES cities(id),
	start_time  TIMESTAMPTZ NOT NULL,
	temp_f      DOUBLE PRECISION NOT NULL,
	dew_point_f DOUBLE PRECISION NOT NULL,
	PRIMARY KEY (city_id, start_time)
);

CREATE TABLE IF NOT EXISTS profiles (
	id            TEXT PRIMARY KEY, -- random, part of the user's private link
	city_id       INTEGER NOT NULL REFERENCES cities(id),
	topic         TEXT NOT NULL, -- random ntfy topic
	notify_at     TIME NOT NULL, -- in the city's time zone
	last_notified DATE,
	paces_secs    INTEGER[] NOT NULL -- target paces, seconds per mile
);


-- default cities 
INSERT INTO cities (name, lat, lon, timezone) VALUES
	('houston', 29.76, -95.37, 'America/Chicago'),
	('austin', 30.27, -97.74, 'America/Chicago')
ON CONFLICT (name) DO NOTHING;
