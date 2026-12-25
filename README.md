# run-condition-pace-adjustment
Polling weather/humidity data for pace adjustment, calculated based on user's given run pace instead of giving them a percentage

## Who it's for

Runners in hot, humid places who train outside with a target pace and want to know how to adjust it for the day: people training for a race, following a plan, or leading a pace group.

The problem: on a hot day the first few minutes feel fine, so you start at your usual pace. Then the heat builds up, and you end up exhausted or cutting the run short. By the time it feels hard, it's too late to fix.

This gives you an adjusted pace before you start, which you can also set as a pace alert on your watch.

It's less useful for short intervals, where it's usually better to keep the pace and take longer rests.

## How it works

1. Fetch the hourly forecast for each location from the [National Weather Service API](https://www.weather.gov/documentation/services-web-api) (US only, no key needed).
2. Add temperature and dew point (both °F). The higher the sum, the bigger the slowdown, from 0% at 100 or below to 8-10% at 171-180. Above 180 it reports "too hot" instead of a pace.
3. Apply the slowdown to the base pace range, and merge neighboring hours that have the same result.

Example output on a hot day, with a base pace of 9:00-10:00 per mile:

```
houston
5 AM-7 AM    9:16-10:27
8 AM-10 AM   9:24-10:36
11 AM-5 PM   9:32-10:48
```

The percentages are a general rule of thumb for runners, not medical advice.

## Usage

Create `config.json` (ignored by git):

```json
{
  "title": "Run pace",
  "locations": [
    { "name": "houston", "lat": 29.76, "lon": -95.37 }
  ]
}
```

`title` is the notification title. A notification is sent only when temperature + dew point is above 120 in the first forecast hour, so cool days stay quiet.

Create `.env` (also ignored by git) with your [ntfy](https://ntfy.sh) topic. Anyone who knows the topic can read the messages, so make it long and random:

```
NTFY_TOPIC=runs-your-random-string
```

Then run (the first command is for bash, the second for fish):

```sh
env $(cat .env) go run .
env (cat .env) go run .
```

## Roadmap

### Done

- [x] Pace adjustment from temperature + dew point
- [x] NWS hourly forecast client, with `httptest` tests
- [x] Rest-of-day pace ranges for multiple locations, grouped by hour
- [x] Push notification through ntfy
- [x] Notify only when it's warm enough to matter
- [x] Settings in `config.json`, ntfy topic in an env var
- [x] CI: formatting, lint, tests

### 1. Database

- [ ] Postgres running locally with Docker Compose
- [ ] Tables: `cities`, `hourly_forecasts`, `profiles`
- [ ] Save and read forecasts: upsert by city and hour, read from the current hour onward
- [ ] Save, read, update, and delete profiles
- [ ] Database tests, locally and in CI

### 2. Weather job

- [ ] Fetch the forecast every hour for each city that has a profile
- [ ] Delete forecasts older than 30 days
- [ ] Graceful shutdown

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
