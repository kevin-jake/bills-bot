# bills-bot

The household's bills app. It replaces the monthly sticky note: what has to be paid, what each
Bill came to, who settles it and when it is due. It reminds both phones before anything is late,
and keeps the history.

It has two parts:

- a web server in Go (`cmd/bot`) that serves every screen and keeps the data in one SQLite file;
- a thin Android app that shows those screens and keeps the Reminders on the phone itself, so that
  they come even when the server is down. See [android/README.md](./android/README.md).

The words used here and in the code are defined in [CONTEXT.md](./CONTEXT.md). Decisions that would
otherwise be surprising are in [docs/adr](./docs/adr).

**The deployment files still describe the Telegram version.** `deploy/docker-compose.prod.yml`
changes at the cut-over. Until then, do not push `master`: that deploys.

## Settings

All are environment variables, read once at start-up.

| Variable | Default | What it does |
| --- | --- | --- |
| `SQLITE_PATH` | none, required | The database file. The logos are kept beside it, in a folder named `logos`. The image sets it to `/data/bills.db` |
| `LISTEN_ADDR` | `:8080` | Where the web server listens |
| `COOKIE_SECURE` | `true` | Keeps the session cookie off plain `http://`. Set it to `false` only on the home network without TLS, where signing in does not work otherwise |
| `SCHEDULER_ENABLED` | `true` | Opens each month by itself, on the 1st at 08:00 in Manila |
| `API_TOKEN` | empty | Lets a statement reader in, see below. At least 32 characters; empty turns it off |

## Running it locally

```sh
cp .env.example .env            # then set COOKIE_SECURE=false and SCHEDULER_ENABLED=false
mkdir -p data
set -a; . ./.env; set +a
go run ./cmd/bot user Kevin     # asks for a password
go run ./cmd/bot
```

Then open <http://localhost:8080>. The database is created and migrated at start-up, with the
household's Bills already on the list.

With Docker, `docker-compose.local.yml` builds the image from this checkout and keeps its data in
`data-docker/`:

```sh
docker compose -f docker-compose.local.yml up --build
```

Tests: `go vet ./... && go test ./...`

## Accounts

There is no sign-up page. Each person's account is made on the server:

```sh
docker compose exec bot ./bot user Kevin
docker compose exec bot ./bot user Sheena
```

The command asks for a password of at least 10 characters, which shows as it is typed. Running it
again for the same name replaces the password and signs that person out everywhere. A phone stays
signed in for a year.

## Backing up

Back up **both** the database and the logos folder beside it. Copying the database file while the
server runs can miss the latest changes, so use `.backup`:

```sh
mkdir -p data/backup
sqlite3 data/bills.db ".backup 'data/backup/bills.db'"
cp -r data/logos data/backup/   # there is none until the first logo is uploaded
```

Do this before every deployment. Migrations run at start-up and some of them delete data, so the
way back to an older version is the backup.

## Statements

A machine that reads statements can fill in the amount, the Due date or both, for a Bill in the
current month:

```sh
curl -X POST https://<server>/api/bills/<id>/payable \
  -H "Authorization: Bearer $API_TOKEN" \
  -d '{"amount": "2499.50", "due_date": "2027-01-28"}'
```

`<id>` is the number in the address of the Bill's page. The answer is the Payable as it now stands,
or `{"error": "..."}`. A Payable that is already Paid is refused with 409. The change shows on the
Board like any other, and can be undone there.
