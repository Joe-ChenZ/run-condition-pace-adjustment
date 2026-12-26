# run-condition-pace-adjustment
Polling weather/humidity data for pace adjustment, calculated based on user's given run pace instead of giving them a percentage

## Who it's for

Runners in hot, humid places who train outside with a target pace and want to know how to adjust it for the day: people training for a race, following a plan, or leading a pace group.

The problem: on a hot day the first few minutes feel fine, so you start at your usual pace. Then the heat builds up, and you end up exhausted or cutting the run short. By the time it feels hard, it's too late to fix.

This gives you an adjusted pace before you start, which you can also set as a pace alert on your watch.

It's less useful for short intervals, where it's usually better to keep the pace and take longer rests.

## Status

In progress. The program runs as a server that saves the hourly forecast for each city to Postgres. It doesn't have any pages or API routes yet, and it doesn't send notifications: the pace calculation and ntfy client are written and will be connected again when profiles exist.

## How it works

Working now:

1. Every hour, fetch the hourly forecast for each city from the [National Weather Service API](https://www.weather.gov/documentation/services-web-api) (US only, no key needed).
2. Save it to Postgres. An hour that's already there is overwritten with the newer forecast.

Written, but not connected yet:

3. Add temperature and dew point (both °F). The higher the sum, the bigger the slowdown, from 0% at 100 or below to 8-10% at 171-180. Above 180 it reports "too hot" instead of a pace.
4. Apply the slowdown to the runner's target pace, and merge neighboring hours that have the same result.
5. Send a notification only when it's warm (temperature + dew point above 120), so cool days stay quiet.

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
   NTFY_TOPIC=runs-your-random-string
   ```

   `NTFY_TOPIC` is an [ntfy](https://ntfy.sh) topic. It isn't used yet, but the program won't start without it. Anyone who knows the topic can read its messages, so make it long and random.

2. Load `.env` into your shell. With [direnv](https://direnv.net), run this once and it loads whenever you enter the folder:

   ```sh
   direnv allow
   ```

3. Start Postgres, then the server:

   ```sh
   docker compose up -d
   go run .
   ```

The server creates its tables, adds the cities from `internal/store/schema.sql`, and fetches the forecasts right away, then every hour. It listens on port 8080. To add a city, add it to that file and restart.

To look at the saved forecasts:

```sh
docker compose exec db psql -U postgres heatpace -c "SELECT * FROM hourly_forecasts LIMIT 5"
```

## Tests

```sh
go test ./...
```

The database tests need Postgres running and `TEST_DATABASE_URL` set. **Without it they're skipped, and the run still passes**; add `-v` to see what was skipped. Each test uses its own temporary schema, so your local data isn't touched.

CI runs the tests against its own Postgres and fails if total coverage is below 70%. It also checks formatting and lint. To run those two checks before each commit, with [golangci-lint](https://golangci-lint.run) installed:

```sh
git config core.hooksPath .githooks
```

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
- [ ] Read forecasts from the current hour onward
- [ ] Save, read, update, and delete profiles, with tests

### 2. Weather job

- [x] Fetch the forecast every hour for every city
- [ ] Skip cities that have no profile
- [ ] Delete forecasts older than 30 days
- [X] Graceful shutdown: wait for requests in progress before exiting
- [ ] Remove `config.json` and its code, now that cities come from the database

### 3. API

- [ ] `POST /profiles`: city, paces to track, notification time
- [ ] `GET /profiles/{id}/paces`: today's adjusted paces
- [ ] `PUT /profiles/{id}/paces`: replace the tracked paces
- [ ] `PATCH /profiles/{id}`: change the city or notification time
- [ ] `DELETE /profiles/{id}`

### 4. Notifications

- [ ] Check every minute whose notification time has come, in their city's time zone
- [ ] Send through ntfy only when it's warm, at most once a day per profile

### 5. Web page

- [ ] Sign-up form with a city dropdown
- [ ] Private page to see today's paces, edit, or delete
- [ ] Cookie so returning visitors land on their own page

### 6. Deployment

- [ ] Replace the old ntfy topic before making the repo public or sharing it
- [ ] Docker image for the app
- [ ] Host it with HTTPS
- [ ] Share it with testers and ask whether they used the numbers

### Later

- [ ] Web push, so people don't need the ntfy app
- [ ] Alert on sudden warm-ups compared with the last few days, instead of every hot day
- [ ] WBGT from the NWS grid data, to account for sun and wind
- [ ] Check the slowdown against real runs, and adjust it per person from feedback
