# amphibienzaun-app

Spezifikation: `docs/SPEZIFIKATION.md`

## Start

Voraussetzungen:

- Go 1.25+

Umgebungsvariablen:

- `FORM_PASSWORD` Passwort für Formularerhebung
- `ADMIN_PASSWORD` Passwort für Admin-Bereich
- `SQLITE_PATH` optional, Standard: `data/app.db`
- `HTTP_ADDR` optional, Standard: `:8080`
- `COOKIE_SECURE` optional (`true`/`false`), Standard: `false`

Server starten:

```bash
go run ./cmd/server
```

Login-Seiten:

- Formular: `http://localhost:8080/login`
- Admin: `http://localhost:8080/admin/login`
