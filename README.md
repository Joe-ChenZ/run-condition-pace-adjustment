# run-condition-pace-adjustment
Polling weather/humidity data for pace adjustment, calculated based on user's given run pace instead of giving them a percentage

## Who it's for

Runners in hot, humid places who train outside with a target pace and want to know how to adjust it for the day: people training for a race, following a plan, or leading a pace group.

The problem: on a hot day the first few minutes feel fine, so you start at your usual pace. Then the heat builds up, and you end up exhausted or cutting the run short. By the time it feels hard, it's too late to fix.

This gives you an adjusted pace before you start, which you can also set as a pace alert on your watch.

It's less useful for short intervals, where it's usually better to keep the pace and take longer rests.

## Status

In progress. The program runs as a server that saves the hourly forecast for each city in use to Postgres. It has an API to create, read, update and delete profiles (a city and target paces), and reading a profile returns its adjusted paces for the next 24 hours. A small web page uses that API. People can turn on alerts, but only a test alert is sent so far.

## How it works

Working now:

1. Every hour, fetch the hourly forecast for each city that has a profile from the [National Weather Service API](https://www.weather.gov/documentation/services-web-api) (US only, no key needed).
2. Save it to Postgres. An hour that's already there is overwritten with the newer forecast. When a profile picks a city with no forecast yet, it's fetched right away.
3. Save each runner's city and target paces as a profile, through the [API](#api).
4. When a profile is read, add temperature and dew point (both °F) for each of the next 24 hours. The higher the sum, the bigger the slowdown, from 0% at 100 or below to 8-10% at 171-180. Above 180 it reports "too hot" instead of a pace.
5. Apply the slowdown to each target pace, and merge neighboring hours that have the same result. The slowdown is a range, so one target pace becomes a fast and a slow end.

Not built yet:

6. Send a notification only when it's warm (temperature + dew point above 120), so cool days stay quiet.

Example paces for a hot day, with a target pace of 9:00-10:00 per mile:

```
houston
5 AM-7 AM    9:16-10:27
8 AM-10 AM   9:24-10:36
11 AM-5 PM   9:32-10:48
```

The percentages are a general rule of thumb for runners, not medical advice.

## Run it locally

You need Go and Docker.

1. Create `.env` (ignored by git):

   ```
   DATABASE_URL=postgres://postgres:dev@localhost:5432/heatpace?sslmode=disable
   TEST_DATABASE_URL=postgres://postgres:dev@localhost:5432/heatpace?sslmode=disable
   WEB_DIR=internal/web
   ```

   `WEB_DIR` is only for development: see [Web page](#web-page). For alerts, add keys too: see [Alerts](#alerts).

2. Load `.env` into your shell. With [direnv](https://direnv.net), run this once and it loads whenever you enter the folder:

   ```sh
   direnv allow
   ```

3. Start Postgres, then the server:

   ```sh
   docker compose up -d
   go run .
   ```

The server creates its tables, adds the cities from `internal/store/cities.csv`, and fetches the forecasts right away, then every hour. Open http://localhost:8080 to use the page. Only cities with a profile are fetched, so a new database has no forecasts until you create a profile.

The list has 3,411 US places with at least 15,000 people, from [GeoNames](https://www.geonames.org) ([CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)), cut down to the columns we need. To add a place, add a line to the file and restart.

To look at the saved forecasts:

```sh
docker compose exec db psql -U postgres heatpace -c "SELECT * FROM hourly_forecasts LIMIT 5"
```

## Tools

None of these are needed to run the server, but they help while working on it.

| Tool | What it's for | Install |
|---|---|---|
| [direnv](https://direnv.net) | loads `.env` when you enter the folder | `sudo apt install direnv`, then [hook it into your shell](https://direnv.net/docs/hook.html) |
| [air](https://github.com/air-verse/air) | restarts the server when you save a `.go` file | `go install github.com/air-verse/air@latest` |
| [golangci-lint](https://golangci-lint.run) | finds mistakes and formats the code | `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0` |

**air:** run `air` instead of `go run .`. If a change doesn't show up, scroll up and look for a build error, because it keeps running the last version that worked. After changing `schema.sql` or `cities.csv`, stop it with Ctrl+C and start it again.

**golangci-lint:** the rules are in `.golangci.yml`, such as at most 120 characters per line.

```sh
golangci-lint run   # reports problems
golangci-lint fmt   # fixes the formatting
```

**Commit hook:** runs golangci-lint before each commit and fixes what it can. If it fixed something, it stops the commit, so you can check the change, `git add` it, and commit again. Turn it on once:

```sh
git config core.hooksPath .githooks
```

**Logs** show where each line was written, such as `source=internal/api/api.go:176`. In VS Code's terminal, Ctrl+click opens it. That's where the error was logged. To find where it started, search the code for the first words of its text, such as `get city`.

## Web page

The page is plain HTML, CSS and JavaScript in `internal/web`, with no build step. The files are built into the program.

For development, set `WEB_DIR=internal/web` in `.env` and start the server from the project's root folder. It then reads the files from that folder, so you only need to refresh the browser to see a change. Don't set it on a real server.

## Alerts

Alerts use web push: the server sends a message to the browser maker's push service (Google, Apple, Mozilla or Microsoft), which delivers it to the phone, even when the page is closed. For now, turning alerts on sends one test alert, and nothing is sent automatically.

It needs a pair of keys. Without them, the server runs without alerts. Make them once per server and add them to `.env`:

```sh
go run ./cmd/pushkeys >> .env
```

Keep the private key secret. With new keys, everyone has to turn alerts on again. On a real server, also set `VAPID_SUBJECT` to its URL, so the push services know who to contact.

Browsers only allow push on HTTPS or `localhost`. On an iPhone, the page also has to be added to the Home Screen and opened from there.

## API

| Route | Does | Success |
|---|---|---|
| `GET /cities?q=aus` | returns up to 10 cities whose name contains the text | 200 and `[{"id": ..., "name": ..., "state": ...}]` |
| `POST /profiles` | creates a profile | 201 and the new ID |
| `GET /profiles/{id}` | returns the profile and its adjusted paces | 200 and the profile |
| `PUT /profiles/{id}` | replaces the city and all the paces | 200, no body |
| `PUT /profiles/{id}/notify` | sets the notification time; the body is `{"notify_at": "20:00", "timezone": "America/Chicago"}` | 200, no body |
| `DELETE /profiles/{id}` | deletes the profile | 200, no body |
| `GET /push/key` | returns the public key for push subscriptions | 200 and `{"key": ...}` |
| `POST /profiles/{id}/push` | turns on alerts for a browser and sends a test alert; the body is its `PushSubscription` | 200, no body |
| `DELETE /profiles/{id}/push` | turns them off; the body is `{"endpoint": ...}` | 200, no body |

`POST /profiles` and `PUT /profiles/{id}` take the same body. Both fields are required:

```json
{"city_id": 1, "paces_secs": [480, 540]}
```

- `city_id` comes from `GET /cities`.
- `paces_secs` is 1 to 5 target paces in seconds per mile, each from 180 (3:00) to 1800 (30:00).

Invalid input or an unknown city returns 400, and an unknown profile returns 404. Errors are plain text.

```sh
curl -d '{"city_id": 1, "paces_secs": [480, 540]}' localhost:8080/profiles
curl localhost:8080/profiles/<id>
curl -X PUT -d '{"city_id": 2, "paces_secs": [500]}' localhost:8080/profiles/<id>
curl -X DELETE localhost:8080/profiles/<id>
```

`GET` returns the profile with its adjustments:

```json
{
  "id": "<id>",
  "city_id": 1,
  "paces_secs": [480],
  "city": "Houston, TX",
  "adjustments": [
    {
      "target_secs": 480,
      "blocks": [
        {
          "start": "2026-07-01T05:00:00-05:00",
          "end": "2026-07-01T07:00:00-05:00",
          "fast_secs": 494,
          "slow_secs": 502,
          "too_hot": false,
          "warm": true
        }
      ]
    }
  ]
}
```

- Times are in the city's time zone. `end` is the start of the last hour, so this block runs until 8 AM.
- `warm` is false when temperature + dew point is 120 or less, so the slowdown is only a few seconds per mile. The page leaves those hours out and says so.
- When `too_hot` is true, `fast_secs` and `slow_secs` are 0.
- `blocks` is empty if the city has no forecast yet, such as when NWS was down when the profile was created. The hourly update tries again.

There are no accounts: anyone who has a profile's ID can read and change it.

## Tests

```sh
go test ./...
```

The database tests need Postgres running and `TEST_DATABASE_URL` set. **Without it they're skipped, and the run still passes**; add `-v` to see what was skipped. Each test uses its own temporary schema, so your local data isn't touched.

For the total coverage, or to see untested lines in the browser:

```sh
go test -coverprofile=coverage.out ./...
go tool cover -func=coverage.out | tail -1
go tool cover -html=coverage.out
```

CI runs the tests against its own Postgres and fails if total coverage is below 70%. It also runs golangci-lint. To run that before each commit, turn on the commit hook: see [Tools](#tools).

## Branches

Work happens on short-lived branches, merged into `main` through a pull request once CI passes. Small fixes, such as a typo, can go straight to `main`.

Branch names are `type/short-description`, in lowercase with hyphens, such as `feat/profile-routes`:

| Type | For |
|---|---|
| `feat` | something new the program can do |
| `fix` | a bug |
| `refactor` | same behavior, reorganized code |
| `chore` | everything else: CI, Docker, docs, dependencies |

## Roadmap

### Done

- [x] Pace adjustment from temperature + dew point
- [x] NWS hourly forecast client, with `httptest` tests
- [x] Rest-of-day pace ranges for multiple locations, grouped by hour
- [x] ntfy client, and a rule for when it's warm enough to notify
- [x] CI: formatting, lint, tests, minimum coverage

### 1. Database

- [x] Postgres running locally with Docker Compose
- [x] Tables: `cities`, `hourly_forecasts`, `profiles`
- [x] Save forecasts: upsert by city and hour
- [x] Forecast tests against a real Postgres, locally and in CI
- [x] Read forecasts for a city between two times
- [x] Save, read, update, and delete profiles, with tests

### 2. Weather job

- [x] Fetch the forecast every hour for every city
- [x] Skip cities that have no profile
- [x] Fetch the forecast right away when a profile picks a city that has none
- [ ] Delete forecasts older than 30 days
- [x] Graceful shutdown: wait for requests in progress before exiting
- [x] Remove `config.json` and its code, now that cities come from the database

### 3. API

- [x] `POST /profiles`, `GET`, `PUT` and `DELETE /profiles/{id}`
- [x] US city list from GeoNames
- [x] `GET /cities?q=`: search cities by name
- [x] Adjusted paces for the next 24 hours in `GET /profiles/{id}`, in the city's time zone

### 4. Notifications

- [x] Turn on web push alerts from the page, with a test alert
- [x] Let people choose the notification time, in their own time zone

Next, the daily alert, in three commits:

- [ ] **Plan it.** Add `next_notify_at TIMESTAMPTZ` to `profiles`, and a `nextNotify(now, hour, minute, loc)` function with a table test: later today, already passed today, and the days the clocks change. Set it when someone saves their time.
- [ ] **Find who is due.** Query the profiles with `next_notify_at <= now()` and their subscriptions, and move a profile on to its next time.
- [ ] **Send it.** Every minute, for each profile that's due: send if any of the next 24 hours is above the limit, skip it if the forecast is too old, and plan the next day either way. Forget browsers that the push service says are gone. Then update the text on the page that says the daily alert isn't ready.

Small things left over:

- [ ] Test `UpdateNotificationTime` in `internal/store`: other profiles don't change, unknown profile, database error
- [ ] Drop `last_notified`, which `next_notify_at` replaces

### 5. Web page

- [x] Sign-up form with a city search, and a credit to GeoNames
- [x] See the paces for the next 24 hours, edit, or delete
- [x] Remember the profile in the browser (`localStorage`), so returning visitors see their paces
- [ ] Move that to a cookie, because Safari can clear `localStorage` after 7 days without a visit

### 6. Deployment

- [ ] Replace the old ntfy topic before making the repo public or sharing it
- [ ] Docker image for the app
- [ ] Host it with HTTPS
- [ ] Share it with testers and ask whether they used the numbers

### Later

- [ ] Alert on sudden warm-ups compared with the last few days, instead of every hot day
- [ ] WBGT from the NWS grid data, to account for sun and wind
- [ ] Check the slowdown against real runs, and adjust it per person from feedback
