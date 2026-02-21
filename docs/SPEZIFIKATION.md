# Spezifikation Amphibienzaun-App (V1)

## 1. Ziel und Rahmen

Die Webanwendung erfasst Amphibienfunde an einem einzelnen Amphibienzaun und stellt die Daten fuer Auswertung (CSV/Excel) bereit.

- Technologie-Stack: Go, Go Templates, HTMX, SQLite
- Betriebsform: Webanwendung, als PWA installierbar
- Standortmodell: genau ein Standort (kein Standortfeld pro Meldung)

## 2. Rollen und Zugriff

### 2.1 Datenerfasser

- Koennen Meldungen ueber ein Formular erfassen.
- Zugriff nur mit eigenem Passwortschutz fuer die Formularerhebung.

### 2.2 Admin

- Zugriff auf Admin-Bereich (Liste, Bearbeiten, Loeschen, Arten verwalten, CSV-Export).
- Keine Benutzerverwaltung (kein Benutzerkonto-System).
- Eigener Passwortschutz, getrennt vom Formular-Passwort.

### 2.3 Authentifizierung

- Zwei statische Passwoerter aus ENV-Variablen:
  - `FORM_PASSWORD` fuer Formularerhebung
  - `ADMIN_PASSWORD` fuer Admin-Bereich
- Beide Passwortvergleiche sind **nicht case-sensitive**.
- Nach erfolgreichem Login wird eine rollenbezogene Session per Cookie gesetzt.
- Logout entfernt/invalidiert die Session.

Autorisierung:

- Formularrouten akzeptieren `form`- oder `admin`-Session.
- Adminrouten akzeptieren nur `admin`-Session.

Hinweis: Die Rollen werden ausschliesslich ueber Passwort und Session getrennt, weiterhin ohne Benutzerverwaltung.

## 3. Funktionale Anforderungen

## 3.1 Meldung erfassen

Das Erfassungsformular enthaelt:

- Datum (Pflicht, vorbelegt mit aktuellem Datum, editierbar)
- Uhrzeit (Pflicht, vorbelegt mit aktueller Uhrzeit, editierbar)
- Zeitraum (Pflicht, Auswahl genau: `Morgens` oder `Abends`)
- Name der meldenden Person (Pflicht)
- Artenspezifische Zaehldaten (siehe 3.2)
- Weitere Arten (Freitextfeld, ohne Geschlechtsdifferenzierung)
- Bemerkungen (Freitextfeld)

Validierung:

- Numerische Felder: nur Zahlen, keine negativen Werte
- Pflichtfelder muessen gesetzt sein

Nach erfolgreichem Speichern:

- Erfolgsmeldung anzeigen
- Formular optional auf sinnvolle Defaults zuruecksetzen

## 3.2 Arten und Felder je Art

Admins definieren die im Formular erhobenen Amphibienarten.

Pro Art kann konfiguriert werden, welche Zaehlfelder angezeigt werden:

- Anzahl Paare
- Anzahl Maennchen
- Anzahl Weibchen
- Anzahl unbestimmt

Anforderung:

- Nicht jede Art muss alle vier Felder verwenden (z. B. ohne `Paare`).
- Wenn ein Feld fuer eine Art aktiv ist, wird es im Formular angezeigt und validiert.

## 3.3 Admin-Bereich

Im geschuetzten Admin-Bereich koennen Admins:

- Meldungen als Liste einsehen
- Meldungen bearbeiten
- Meldungen loeschen (mit Sicherheitsabfrage)
- Artenkonfiguration verwalten (Anlegen, Bearbeiten, Loeschen, Feldkonfiguration)
- CSV-Export mit Zeitfilter ausfuehren

Normale Datenerfasser koennen Meldungen nicht nachtraeglich bearbeiten.

## 3.4 CSV-Export

Der Export bietet:

- Filter nach Zeitraum (`von`/`bis`) in fester Zeitzone `Europe/Zurich`
- Ausgabe als CSV-Datei fuer Excel
- Genau **eine Zeile pro Meldung**

CSV-Spalten (V1):

- `id`
- `datum` (YYYY-MM-DD)
- `uhrzeit` (HH:MM)
- `zeitraum` (`Morgens`/`Abends`)
- `meldende_person`
- Pro Art/Feld eine Spalte nach Schema: `<art>_<feld>`
  - Beispiele: `grasfrosch_paare`, `erdkroete_maennchen`
- `weitere_arten`
- `bemerkungen`
- `created_at`
- `updated_at`

Hinweis: Da Arten adminseitig konfigurierbar sind, ist die Spaltenmenge dynamisch.

## 4. Nicht-funktionale Anforderungen

- Schlanke, robuste Anwendung ohne komplexe Infrastruktur
- SQLite als lokale Persistenz
- Serverseitiges Rendering mit Go Templates; partielle Updates via HTMX
- Responsive UI fuer Mobilgeraete (Datenerfassung primaer mobil)
- PWA-installierbar (Manifest + Service Worker)

## 5. Offline-Verhalten (PWA)

Gewuenscht ist Offline-Erfassung, sofern die Komplexitaet moderat bleibt.

V1-Ansatz (pragmatisch):

- Wenn offline, werden neue Meldungen lokal zwischengespeichert (IndexedDB oder LocalStorage)
- Sichtbarer Sync-Status pro lokalem Eintrag: `nicht synchronisiert` / `synchronisiert` / `Fehler`
- Bei wiederhergestellter Verbindung automatische oder manuelle Synchronisation
- Konfliktstrategie V1: lokale Offline-Meldungen sind immer neue Datensaetze (kein Merge)

Fallback (falls Zeit knapp):

- Zunaechst installierbare PWA ohne Offline-Speichern,
- danach Erweiterung um Offline-Queue als V1.1.

## 6. Datenmodell (SQLite, Vorschlag)

### 6.1 Tabellen

`species`

- `id` INTEGER PK
- `name` TEXT UNIQUE NOT NULL
- `active` BOOLEAN NOT NULL DEFAULT 1
- `collect_pairs` BOOLEAN NOT NULL DEFAULT 1
- `collect_males` BOOLEAN NOT NULL DEFAULT 1
- `collect_females` BOOLEAN NOT NULL DEFAULT 1
- `collect_unknown` BOOLEAN NOT NULL DEFAULT 1
- `sort_order` INTEGER NOT NULL DEFAULT 0
- `created_at` TEXT NOT NULL
- `updated_at` TEXT NOT NULL

`reports`

- `id` INTEGER PK
- `report_date` TEXT NOT NULL (YYYY-MM-DD)
- `report_time` TEXT NOT NULL (HH:MM)
- `period` TEXT NOT NULL CHECK (`Morgens`,`Abends`)
- `reporter_name` TEXT NOT NULL
- `other_species_text` TEXT NULL
- `notes` TEXT NULL
- `created_at` TEXT NOT NULL
- `updated_at` TEXT NOT NULL

`report_species_counts`

- `id` INTEGER PK
- `report_id` INTEGER NOT NULL FK -> reports(id) ON DELETE CASCADE
- `species_id` INTEGER NOT NULL FK -> species(id)
- `pairs_count` INTEGER NOT NULL DEFAULT 0 CHECK >= 0
- `males_count` INTEGER NOT NULL DEFAULT 0 CHECK >= 0
- `females_count` INTEGER NOT NULL DEFAULT 0 CHECK >= 0
- `unknown_count` INTEGER NOT NULL DEFAULT 0 CHECK >= 0
- UNIQUE (`report_id`, `species_id`)

`sessions` (optional, falls serverseitige Sessions)

- `id` TEXT PK
- `created_at` TEXT NOT NULL
- `expires_at` TEXT NOT NULL

## 7. Seiten und Routen (V1)

- `GET /login` Login-Seite Formularerhebung
- `POST /login` Formular-Passwort pruefen, `form`-Session setzen
- `GET /admin/login` Login-Seite Admin
- `POST /admin/login` Admin-Passwort pruefen, `admin`-Session setzen
- `POST /logout` Session beenden (form/admin)
- `GET /` Erfassungsformular
- `POST /reports` Meldung speichern
- `GET /admin` Admin-Start/Liste
- `GET /admin/reports` Meldungenliste (filterbar)
- `GET /admin/reports/:id/edit` Bearbeiten-Formular
- `POST /admin/reports/:id` Update
- `POST /admin/reports/:id/delete` Loeschen
- `GET /admin/species` Artenliste
- `POST /admin/species` Art anlegen
- `POST /admin/species/:id` Art aktualisieren
- `POST /admin/species/:id/delete` Art loeschen
- `GET /admin/export.csv?from=YYYY-MM-DD&to=YYYY-MM-DD` CSV-Export
- `GET /manifest.webmanifest` PWA Manifest
- `GET /service-worker.js` Service Worker

HTMX kann fuer Listen-Refresh, Inline-Edit-Formulare und Feedback-Meldungen genutzt werden.

## 8. Sicherheits- und Betriebsaspekte

- Passwoerter liegen nur in ENV (kein Hardcoding)
- Getrennte ENV-Variablen fuer Formular und Admin
- Case-insensitive Vergleich beider Passwoerter
- Session-Cookie: `HttpOnly`, `Secure` (in HTTPS), `SameSite=Lax`
- Basis-CSRF-Schutz fuer mutierende Requests
- Eingaben serverseitig validieren, auch wenn Frontend bereits validiert
- Zeitzone fuer alle Datum/Zeit-Operationen: `Europe/Zurich`

## 9. Akzeptanzkriterien (MVP)

- Login mit zwei statischen, case-insensitive Passwoertern funktioniert
- Formularzugriff funktioniert mit Formular- oder Admin-Session
- Admin-Bereich ist nur mit Admin-Session erreichbar
- Datenerfassung mit Pflichtfeldern und non-negativen Zahlen funktioniert
- Admin kann Meldungen sehen, bearbeiten und loeschen
- Admin kann Arten und je Art aktive Zaehlfelder konfigurieren
- CSV-Export liefert eine Zeile pro Meldung im gewaehlten Zeitraum
- Anwendung ist mobil nutzbar und als PWA installierbar
- Offline-Modus zeigt klar an, welche Meldungen noch nicht synchronisiert sind (wenn Offline-Queue umgesetzt)

## 10. Offene Punkte fuer V1.1 (optional)

- Erweiterte Exportformate (zusatzlich Long-Format)
- Plausibilitaetschecks (z. B. obere Grenzwerte)
- Audit-Log fuer Aenderungen im Admin-Bereich
