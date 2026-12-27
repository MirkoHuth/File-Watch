# File Watch

Zeigt in Echtzeit, welches Programm auf welche Datei zugreift: lesen, ändern, anlegen, umbenennen, löschen. Schwester-App von Net Watch.

Die App ist auf Englisch. Diese Anleitung nennt die englischen Bezeichnungen, wo es hilft.

## Starten

`FileWatch.exe` doppelklicken und die Nachfrage der Benutzerkontensteuerung bestätigen. Eine Installation ist nicht nötig.

- Ohne Administratorrechte meldet Windows keine Dateizugriffe. Die App bleibt dann leer.
- Die Datei ist nicht signiert. Windows SmartScreen kann deshalb beim ersten Start warnen.
- Benötigt Windows 10 oder 11 (64 Bit) mit der WebView2-Laufzeit. Unter Windows 11 ist sie vorinstalliert.
- `FileWatch.exe --demo` startet mit erfundenen Daten und ändert nichts am PC.
- Beim Schließen läuft File Watch neben der Uhr weiter. Beenden: Rechtsklick auf das Symbol.

## Bereiche

| Bereich | Inhalt |
|---|---|
| Live | Adernpaare zwischen Programmen (grün) und persönlichen Dateien (rot), Netz- und Wechsellaufwerken (blau), Programmdaten (gelb) und Windows (grau). Blau ist Lesen, Orange ist Schreiben |
| Activity | Jede Datei mit Programm, Art des Zugriffs und Menge. Ein Klick zeigt alle Programme, die sie benutzt haben, und wer sie gerade sperrt |
| Programs | Signatur, Hersteller, Zahl der Dateien. „Pause“ friert ein Programm ein |
| Folder map | Welche Ordner am meisten benutzt werden, dazu der freie Platz je Laufwerk |
| Protection | Eigene Regeln als Satz, Ordnerschutz von Windows, blockierte Zugriffe |
| Alerts | Meldungen mit Erklärung und passenden Aktionen |
| History | Datenmengen nach Stunde oder Tag und das Dateiprotokoll (File log) zum Nachschlagen |

## Wovor File Watch warnt

Fremde Programme lesen gespeicherte Passwörter, Cookies, SSH-Schlüssel oder Wallets. Muster von Erpressungssoftware. Massenhaft geänderte, gelöschte oder gelesene persönliche Dateien. Neue Autostart-Einträge und Aufgaben. Änderungen an der hosts-Datei. Programme, die sich als Dokument tarnen. Getarnte Systemprozesse, ungültige Signaturen, unbekannte Programme aus Temp-Ordnern, direkter Zugriff auf Laufwerke, ungewöhnlich viel Schreiblast.

In den ersten 30 Minuten lernt File Watch, welche Programme normal sind. Ein Virenscanner ist es nicht.

## Schützen und eingreifen

- **Regeln** melden einen Zugriff oder halten das Programm danach an. Sie wirken nur, solange File Watch läuft, und erst nach dem ersten Zugriff.
- **Folder protection** schaltet den „Überwachten Ordnerzugriff“ von Windows Defender. Er verhindert Änderungen durch unbekannte Programme, nicht das Lesen, und wirkt auch ohne File Watch. Defender muss der aktive Virenschutz sein.
- **Pause** friert ein Programm ein, bis es fortgesetzt oder beendet wird, auch wenn File Watch geschlossen wird. Windows-Programme lassen sich nicht anhalten.

## Grenzen

- Einzelnen Programmen den Dateizugriff ganz zu verbieten, geht unter Windows nur mit einem eigenen Kernel-Treiber. Darauf verzichtet File Watch.
- Manche Programme blenden Dateien in den Speicher ein. Dann erscheint „read“ ohne Menge, und Schreiben auf diesem Weg kann fehlen.
- Dateien, die schon vor dem Start offen waren, bekommen ihren Namen erst nach einigen Sekunden, manche gar nicht.
- Bei sehr hoher Last kann Windows Ereignisse verwerfen. File Watch zeigt dann einen Hinweis.
- Eigene Zugriffe und die interne Buchhaltung des Dateisystems sind ausgeblendet.

## Daten

Alles liegt in `%LOCALAPPDATA%\FileWatch`. File Watch sendet nichts ins Netz.

Das Dateiprotokoll enthält Dateinamen, aber keine Inhalte: persönliche Dateien vollständig, sonst nur Änderungen. Es wird 7 Tage aufbewahrt, höchstens etwa 150 MB je Tag. Abschalten: Settings, „Keep a file log“.

Zum Entfernen: Autostart (Start with Windows) abschalten, angehaltene Programme fortsetzen, dann die EXE und den Datenordner löschen. Der Ordnerschutz ist eine Windows-Einstellung und bleibt so, wie er zuletzt eingestellt war.

## Quellcode

Im Ordner `quellcode`, gebaut mit `build.bat` (Go ab 1.26). Alle Bibliotheken liegen bei.

- Oberfläche: `ui/`, Ereignisse: `trace.go`, Kern: `engine.go`, Erkennung: `detect.go`, Regeln: `rules.go`, Protokoll: `journal.go`, Ordnernamen: `places.go`, Windows: `win_*.go`
- Bibliotheken: go-webview2, go-winloader, go-ole, golang.org/x/sys, Lizenzen jeweils in `third_party/`.
