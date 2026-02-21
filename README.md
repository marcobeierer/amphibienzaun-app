# amphibienzaun-app

Spezifikation: `docs/SPEZIFIKATION.md`

## Start

Voraussetzungen:

- Go 1.25+
- Node.js 24+

Umgebungsvariablen:

- `FORM_PASSWORD` Passwort für Formularerhebung
- `ADMIN_PASSWORD` Passwort für Admin-Bereich
- `SQLITE_PATH` optional, Standard: `data/app.db`
- `HTTP_ADDR` optional, Standard: `:8080`
- `COOKIE_SECURE` optional (`true`/`false`), Standard: `false`

Server starten:

```bash
npm install
npm run build

go run ./cmd/server
```

Frontend-Assets:

- JavaScript wird mit `esbuild` gebündelt (`cmd/server/static/app.js`)
- Styles werden mit Tailwind CSS gebaut (`cmd/server/static/app.css`)
- HTMX ist im JavaScript-Bundle enthalten

## Datenbank-Migrationen

- Migration-Management erfolgt mit `github.com/golang-migrate/migrate/v4`.
- Migrationen liegen unter `cmd/server/migrations/`.
- Beim Start führt der Server automatisch `up` aus.
- Initiale Migration: `cmd/server/migrations/000001_init.up.sql`.

## Soft Delete

- Löschaktionen im Admin-Bereich archivieren Datensätze per Soft Delete.
- Archivierte Meldungen und Arten können im jeweiligen Admin-Bereich wiederhergestellt werden.

Login-Seiten:

- Formular: `http://localhost:8080/login`
- Admin: `http://localhost:8080/admin/login`
