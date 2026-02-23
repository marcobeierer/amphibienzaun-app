# amphibienzaun-app

Spezifikation: `docs/SPEZIFIKATION.md`

## Start

Voraussetzungen:

- Go 1.25+
- Node.js 24+

Umgebungsvariablen:

- `FORM_PASSWORD` Passwort für Formularerhebung
- `ADMIN_PASSWORD` Passwort für Admin-Bereich
- `SITE_NAME` optional, Standard: `Eigen Spiez`
- `SQLITE_PATH` optional, Standard: `data/app.db`
- `HTTP_ADDR` optional, Standard: `:8080`
- `COOKIE_SECURE` optional (`true`/`false`), Standard: `false`

Server starten:

```bash
npm install
npm run build

go run ./cmd/server
SITE_NAME="Beispiel-Erhebungsstelle" FORM_PASSWORD=unsafe-from-pass ADMIN_PASSWORD=unsafe-admin-pass go run ./cmd/server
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

## Formular-Entwurf im Browser

- Das Meldeformular speichert Zwischenstände lokal im Browser bei Feldänderungen, damit Eingaben bei Reload oder Seitenwechsel am selben Tag wiederhergestellt werden können.
- Der Formular-Entwurf wird nach erfolgreichem Speichern oder nach lokalem Offline-Speichern (späteres Hochladen) gelöscht.
- Veraltete Formular-Entwürfe werden am Folgetag automatisch verworfen und nicht mehr ins Formular geladen.
- Der Wert für "Meldende Person" wird zusätzlich separat lokal gespeichert und beim Öffnen des Formulars immer vorausgefüllt.
- Beim Zurücksetzen des Formulars bleibt die lokal gespeicherte meldende Person erhalten und wird danach direkt wieder eingesetzt.

## Offline-Unterstützung (PWA)

- Die App registriert einen Service Worker und kann als Web-App installiert werden.
- Wenn beim Absenden einer Meldung keine Internetverbindung besteht, wird sie lokal gespeichert und als "Nicht hochgeladene Meldung" angezeigt.
- Diese lokal gespeicherten Meldungen können später per Button manuell auf den Server hochgeladen werden.
- Die Upload-Warteschlange `offline-report-queue-v1` bleibt dabei unverändert bestehen, bis Meldungen manuell hochgeladen werden.
- Bei erfolgreichem Upload erscheint eine Erfolgsmeldung; nach dem letzten Upload wird angezeigt, dass alle lokal gespeicherten Meldungen hochgeladen wurden.
- Beim Installieren werden folgende Ressourcen direkt vorab gecacht: `/`, `/login`, `/admin/login`, `/static/app.css`, `/static/app.js`, `/manifest.webmanifest`.
- Weitere GET-Ressourcen werden beim ersten erfolgreichen Laden dynamisch in den Cache übernommen und sind danach offline verfügbar.

Login-Seiten:

- Formular: `http://localhost:8080/login`
- Admin: `http://localhost:8080/admin/login`
