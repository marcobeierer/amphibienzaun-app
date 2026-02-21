# Spezifikation Amphibienzaun-App (V1)

## 1. Ziel und Rahmen

Die Webanwendung erfasst Amphibienfunde an einem einzelnen Amphibienzaun und stellt die Daten für die Auswertung (CSV/Excel) bereit.

- Technologie-Stack: Go, Go Templates, HTMX, SQLite
- Betriebsform: Webanwendung, als PWA installierbar
- Standortmodell: genau ein Standort (kein Standortfeld pro Meldung)

## 2. Rollen und Zugriff

### 2.1 Datenerfasser

- Können Meldungen über ein Formular erfassen.
- Zugriff nur mit eigenem Passwortschutz für die Formularerhebung.

### 2.2 Admin

- Zugriff auf Admin-Bereich (Liste, Bearbeiten, Löschen, Arten verwalten, CSV-Export).
- Keine Benutzerverwaltung (kein Benutzerkonto-System).
- Eigener Passwortschutz, getrennt vom Formular-Passwort.

### 2.3 Authentifizierung

- Zwei statische Passwörter aus ENV-Variablen:
  - `FORM_PASSWORD` für Formularerhebung
  - `ADMIN_PASSWORD` für Admin-Bereich
- Beide Passwortvergleiche sind **nicht case-sensitive**.
- Nach erfolgreichem Login wird eine rollenbezogene Session per Cookie gesetzt.
- Logout entfernt oder invalidiert die Session.

Autorisierung:

- Formularrouten akzeptieren `form`- oder `admin`-Session.
- Adminrouten akzeptieren nur `admin`-Session.

Hinweis: Die Rollen werden ausschliesslich über Passwort und Session getrennt, weiterhin ohne Benutzerverwaltung.

## 3. Funktionale Anforderungen

### 3.1 Sprache

- Anwendungssprache ist Deutsch (Schweizer Rechtschreibung).
- Umlaute werden normal verwendet (z. B. „Meldungen“, „Löschen“, „über“).
- Keine Internationalisierung (i18n) in V1.

### 3.2 Meldung erfassen

Das Erfassungsformular enthält:

- Datum (Pflicht, vorbelegt mit aktuellem Datum, editierbar)
- Uhrzeit (Pflicht, vorbelegt mit aktueller Uhrzeit, editierbar)
- Zeitraum (Pflicht, Auswahl genau: `Morgens` oder `Abends`)
- Name der meldenden Person (Pflicht)
- Artenspezifische Zähldaten (siehe 3.3)
- Weitere Arten (Freitextfeld, ohne Geschlechtsdifferenzierung)
- Bemerkungen (Freitextfeld)

Validierung:

- Numerische Felder: nur Zahlen, keine negativen Werte
- Pflichtfelder müssen gesetzt sein

Nach erfolgreichem Speichern:

- Erfolgsmeldung anzeigen
- Formular optional auf sinnvolle Defaults zurücksetzen

### 3.3 Arten und Felder je Art

Admins definieren die im Formular erhobenen Amphibienarten.

Pro Art kann konfiguriert werden, welche Zählfelder angezeigt werden:

- Anzahl Paare
- Anzahl Männchen
- Anzahl Weibchen
- Anzahl unbestimmt

Anforderung:

- Nicht jede Art muss alle vier Felder verwenden (z. B. ohne `Paare`).
- Wenn ein Feld für eine Art aktiv ist, wird es im Formular angezeigt und validiert.

### 3.4 Admin-Bereich

Im geschützten Admin-Bereich können Admins:

- Meldungen als Liste einsehen
- Meldungen bearbeiten
- Meldungen löschen (mit Sicherheitsabfrage)
- Artenkonfiguration verwalten (Anlegen, Bearbeiten, Löschen, Feldkonfiguration)
- CSV-Export mit Zeitfilter ausführen

Normale Datenerfasser können Meldungen nicht nachträglich bearbeiten.

### 3.5 CSV-Export

Der Export bietet:

- Filter nach Zeitraum (`von`/`bis`) in fester Zeitzone `Europe/Zurich`
- Ausgabe als CSV-Datei für Excel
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
- Responsive UI für Mobilgeräte (Datenerfassung primär mobil)
- PWA-installierbar (Manifest + Service Worker)

## 5. Offline-Verhalten (PWA)

Offline-Erfassung ist erwünscht, sofern die Komplexität moderat bleibt.

V1-Ansatz (pragmatisch):

- Wenn offline, werden neue Meldungen lokal zwischengespeichert (IndexedDB oder LocalStorage)
- Sichtbarer Sync-Status pro lokalem Eintrag: `nicht synchronisiert` / `synchronisiert` / `Fehler`
- Bei wiederhergestellter Verbindung automatische oder manuelle Synchronisation
- Konfliktstrategie V1: lokale Offline-Meldungen sind immer neue Datensätze (kein Merge)

Fallback (falls Zeit knapp):

- Zunächst installierbare PWA ohne Offline-Speichern,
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
- `role` TEXT NOT NULL CHECK (`form`,`admin`)
- `created_at` TEXT NOT NULL
- `expires_at` TEXT NOT NULL

## 7. Seiten und Routen (V1)

- `GET /login` Login-Seite Formularerhebung
- `POST /login` Formular-Passwort prüfen, `form`-Session setzen
- `GET /admin/login` Login-Seite Admin
- `POST /admin/login` Admin-Passwort prüfen, `admin`-Session setzen
- `POST /logout` Session beenden (`form`/`admin`)
- `GET /` Erfassungsformular
- `POST /reports` Meldung speichern
- `GET /admin` Admin-Start/Liste
- `GET /admin/reports` Meldungsliste (filterbar)
- `GET /admin/reports/:id/edit` Bearbeiten-Formular
- `POST /admin/reports/:id` Update
- `POST /admin/reports/:id/delete` Löschen
- `GET /admin/species` Artenliste
- `POST /admin/species` Art anlegen
- `POST /admin/species/:id` Art aktualisieren
- `POST /admin/species/:id/delete` Art löschen
- `GET /admin/export.csv?from=YYYY-MM-DD&to=YYYY-MM-DD` CSV-Export
- `GET /manifest.webmanifest` PWA Manifest
- `GET /service-worker.js` Service Worker

HTMX kann für Listen-Refresh, Inline-Edit-Formulare und Feedback-Meldungen genutzt werden.

## 8. Sicherheits- und Betriebsaspekte

- Passwörter liegen nur in ENV (kein Hardcoding)
- Getrennte ENV-Variablen für Formular und Admin
- Case-insensitive Vergleich beider Passwörter
- Session-Cookie: `HttpOnly`, `Secure` (in HTTPS), `SameSite=Lax`
- Basis-CSRF-Schutz für mutierende Requests
- Eingaben serverseitig validieren, auch wenn Frontend bereits validiert
- Zeitzone für alle Datum/Zeit-Operationen: `Europe/Zurich`

## 9. Akzeptanzkriterien (MVP)

- Login mit zwei statischen, case-insensitive Passwörtern funktioniert
- Formularzugriff funktioniert mit Formular- oder Admin-Session
- Admin-Bereich ist nur mit Admin-Session erreichbar
- Datenerfassung mit Pflichtfeldern und nicht-negativen Zahlen funktioniert
- Admin kann Meldungen sehen, bearbeiten und löschen
- Admin kann Arten und je Art aktive Zählfelder konfigurieren
- CSV-Export liefert eine Zeile pro Meldung im gewählten Zeitraum
- Anwendung ist mobil nutzbar und als PWA installierbar
- Offline-Modus zeigt klar an, welche Meldungen noch nicht synchronisiert sind (wenn Offline-Queue umgesetzt)

## 10. Offene Punkte für V1.1 (optional)

- Erweiterte Exportformate (zusätzlich Long-Format)
- Plausibilitätschecks (z. B. obere Grenzwerte)
- Audit-Log für Änderungen im Admin-Bereich
