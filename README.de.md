# Aleph

[简体中文](README.zh-CN.md) | [繁體中文](README.zh-TW.md) | [English](README.md) | [日本語](README.ja.md) | [한국어](README.ko.md) | [Français](README.fr.md) | **Deutsch**

**Eine App für Filme, Comics, Romane, Dateien, KI-Agenten und Server.** Selbst gehostet, für eine Person und zuerst fürs Smartphone gemacht.

![Startseite: Weiterschauen, mit Sunny in der Ecke](docs/images/en/home.png)

Aleph ist der Eingang zu den Diensten, die du selbst betreibst. Medien und Dateien kommen aus [Lumibox](https://github.com/tsienwan/lumibox), der Host-Status aus [Hostower](https://github.com/tsienwan/hostower), Chats aus Hermes, OpenClaw oder Codex oder über Hostower mit den Agenten auf deinen Hosts. Verbinde nur, was du hast. Wähle eine von vier 3D-Begleiterinnen, die dir beim Schauen und Lesen Gesellschaft leisten.

Der Name ist der erste Buchstabe des hebräischen Alphabets und stammt auch aus der gleichnamigen Erzählung: ein Punkt, von dem aus man alles sieht.

Aktuelle Version: **v0.35.12** (siehe [CHANGELOG.md](CHANGELOG.md)). Eine externe Sicherheitsprüfung gab es noch nicht.

**Aleph mit anderen Diensten nutzen**

Du kannst direkt in Aleph über Prowlarr suchen und Dateien in Lumibox speichern. Dafür brauchst du Hermes nicht. Ab Lumibox v0.7.0 prüft Aleph nach einem Verbindungsabbruch, ob der Auftrag angekommen ist, ohne ihn automatisch erneut zu senden.

## Funktionen

| Bereich | Was du bekommst |
| --- | --- |
| Videos | Spielt deine Bibliothek mit Spulen, Folgen am Stück, Fortschritt sowie externen und eingebetteten Untertiteln. Mit Wiedergabetempo, Bild im Bild, Überspringen von Vor- und Abspann und Sleeptimer. Formate, die der Browser nicht abspielt, werden mit ffmpeg umgewandelt. |
| Comics, Romane, PDFs | Fortlaufend, Einzel- oder Doppelseite, von links nach rechts oder umgekehrt. Romane als txt, md und epub mit Kapiteln, Lesezeichen, Suche im Buch, Vorlesen, Schriftgröße und Hintergrund. |
| Dateien | Dateien in Lumibox durchsuchen, ansehen, hochladen, umbenennen und löschen. Zum Anzeigen oder Einblenden versteckter Ordner brauchst du in Aleph einen Einmalcode oder Passkey. Tresore mit gemeldeter Leerlaufzeit entsperrst du einzeln pro Gerät. Nach bestätigter Löschung eines Videos, Comics oder Romans entfernt Aleph den zugehörigen Fortschritt, Favoriten und Lesezeichen. |
| Suche und Downloads | Strg+K öffnet direkt ein Werk, einen Chat, einen Host oder eine Einstellung. Durchsuche deine Dateien oder deinen eigenen Prowlarr-, Jackett- oder Torznab-Indexer; das Herunterladen übernimmt Lumibox. Auch ein Agent wie Hermes kann für dich suchen und deine Auswahl speichern, aber nur in erlaubten Ordnern. Unter Android kannst du Links an Aleph teilen. Download-Seiten sind nicht enthalten. |
| Werkdetails | Cover, Inhalt, Besetzung und Bewertungen von TMDB, Bangumi oder Open Library; das Cover und eine übliche Infodatei (etwa `movie.nfo`) lassen sich im Ordner des Werks speichern. |
| Mediathek organisieren | Prüfe vor dem Download die Dateinamen und Zielordner und starte unterbrochene Übertragungen erneut. Beim Umbenennen einer Serie kannst du Folgen und Untertitel einbeziehen. Wähle ein Mitglied der Besetzung aus, um weitere Werke mit dieser Person in deiner Mediathek zu sehen. |
| Offline | Das Original lädt der Browser herunter. Unter „Mehr“ kannst du eine Kopie zum Offline-Lesen oder -Ansehen im Browser speichern. Beim Abmelden wird sie entfernt. |
| Agents | Chatte mit Hermes, OpenClaw oder Codex, auch mit Bildern und Dateien. Du siehst die benutzten Werkzeuge, beantwortest ihre Fragen und gibst riskante Schritte selbst frei. Bilder, PDFs, Präsentationen, Dokumente, Tabellen und Webseiten von Hermes öffnest du direkt im Chat. Einzelchats schlagen passende Fähigkeiten vor. Du bestätigst jede Veröffentlichung pro Plattform. Chats lassen sich durchsuchen und als Markdown speichern. Mit einem Hostower-Chat-Token erscheinen hier auch deine Hostower-Chats mit Agenten und du kannst sie fortsetzen; gespeichert bleiben sie in Hostower. |
| Apple-Kurzbefehle | Auf iPhone, iPad und unterstützten Macs stehen 12 Aufgaben zur Wahl. Du kannst etwa eine Nachricht diktieren, deinen Tag planen oder Rechnungen in Lumibox ablegen. |
| Haushaltsbuch | Auf jedem Gerät kannst du Einnahmen und Ausgaben in CNY erfassen. Wähle für jeden Ein- oder Ausgang die Zahlungsart und das Konto getrennt. Prüfe Saldo, Einnahmequellen und Ausgaben nach Kategorie für einen Zeitraum, eine Woche oder einen Monat. |
| Hosts | CPU, Speicher, Festplatte und Datenverkehr deiner Server, mit Warnung bei Ausfall oder wenig Platz. Soll auf einem Host etwas passieren, sag es einem Agenten; Freigaben erfolgen immer in Hostower. Ausgeblendet, bis du es unter **Einstellungen → Allgemein** einschaltest. |
| 3D-Begleiterinnen | Sie sprechen mit dir über die aktuelle Szene oder Seite, merken sich, was du ihnen erzählst, und kennen das Wetter. Du wählst ein OpenAI-kompatibles Chatmodell. Die Kosten pro Tag sind begrenzt. Die Figuren haben keine Werkzeuge und können deine Dateien nicht bearbeiten. |
| Verlauf | Wie lange du jeden Tag schaust und liest und was du beendet hast, nur in deinem eigenen Aleph gespeichert. Wenn du dich nicht entscheiden kannst, wählt er etwas aus. |
| Hinweise | Glocke und Push-Mitteilungen für alles, was dich braucht, neue Folgen, fertige Downloads und neue Anmeldungen. |
| Sicherung und Konto | Exportiere eine verschlüsselte Sicherung oder schicke täglich eine nach Lumibox. Wiederherstellungscodes helfen, wenn der Authenticator weg ist. |
| Oberfläche | Sieben Sprachen, helles und dunkles Design, fünf Akzentfarben, installierbar auf Smartphone und Computer. Beim Seitenwechsel erscheint die obere Leiste wieder. Zum Abmelden und Löschen eines Schlüssels gibt es eigene Schaltflächen. |

## Screenshots

Alle Werke, Hosts und Gespräche in den Screenshots sind erfunden.

**Auf dem Smartphone**

![Auf dem Smartphone](docs/images/en/phone.png)

| **Mit einem Agent chatten und sehen, was er getan hat** | **Alle Hosts auf einen Blick** |
| --- | --- |
| ![Mit einem Agent chatten und sehen, was er getan hat](docs/images/en/agent.png) | ![Alle Hosts auf einen Blick](docs/images/en/hosts.png) |

**Videobibliothek**

![Videobibliothek](docs/images/en/media.png)

Klicke oder ziehe auf der Zeitleiste im Miniplayer, um zu einer Stelle zu springen. Mit den Tasten neben der Wiedergabetaste springst du 10 Sekunden zurück oder vor.

[Miniplayer · Desktop](docs/images/en/mini-player.png) · [Miniplayer · Smartphone](docs/images/en/mini-player-phone.png)

**Dateiaktionen**

Klicke mit der rechten Maustaste auf eine Datei oder einen Ordner oder halte den Eintrag auf dem Touchscreen gedrückt. Auf der Tastatur drückst du Umschalt+F10. In der Raster- und der Listenansicht erscheint dasselbe Menü. Umbenennen und Löschen stehen nur in Ordnern mit Schreibzugriff zur Verfügung. [Menü auf dem Smartphone ansehen](docs/images/en/files-phone.png)

Bestätige deine Identität unter **Einstellungen → Allgemein → Versteckte Ordner anzeigen**. Die Ordner erscheinen an ihrem ursprünglichen Ort. Beim Ausschalten oder nach fünf Minuten Inaktivität werden sie wieder ausgeblendet. Entsperre jeden Tresor separat.

Versteckte Ordner · [Mobil](docs/images/en/hidden-phone.png) · [Desktop](docs/images/en/hidden.png)

![Kontextmenü einer Datei in der Rasteransicht](docs/images/en/files.png)

**Figur auswählen**

Tippe unter **Einstellungen → Figur** auf ein Porträt. Sunny (Claude), Lana (DeepSeek), Frost (ChatGPT) und Stella (Gemini) haben jeweils ein eigenes Aussehen und eigene Bewegungen. Die Namen in Klammern zeigen, woher die Inspiration für das Design stammt. Nur der aktuelle Browser speichert deine Auswahl. Bei einem Wechsel bleiben Chatmodell, Gespräche und Erinnerungen erhalten.

[Figur auf dem Smartphone auswählen](docs/images/en/character-phone.png)

**Kurzbefehle und Haushaltsbuch**

Öffne auf einem unterstützten Apple-Gerät **Einstellungen → Kurzbefehlsammlung**. Aleph enthält Anleitungen zum manuellen Erstellen, aber keine installierbaren Vorlagen. Falls du einen vertrauenswürdigen iCloud-Freigabelink hast, speichere ihn unter **Einrichten**, wähle **Kurzbefehl laden** und bestätige das Hinzufügen in der App „Kurzbefehle“. Prüfe vor dem Senden den Avatar und den Instanznamen des Empfängers.

[Einrichtung am Computer](docs/images/en/shortcut-setup.png) · [Empfänger am Smartphone](docs/images/en/shortcut-recipient-phone.png) · [Sammlung am Smartphone](docs/images/en/shortcuts-phone.png)

Du kannst für jede Aufgabe, die Nachrichten sendet, einen Empfänger auswählen. Wenn du in Hostower Agenten anlegen darfst, kann dein Hauptagent einen Spezialisten vorschlagen. Prüfe den Vorschlag, passe die Einstellungen an und beantrage die Freigabe. Sobald der neue Agent online ist, entscheidest du, ob er die Aufgabe übernehmen soll.

**Zweimal auf die Rückseite tippen und eine Buchung erfassen.** Öffne deine Aleph-Seite über HTTPS und wähle in der Sammlung **Schnellbuchung → Einrichten → Automatisch buchen**. Folge der Anleitung, um den Kurzbefehl in Apples App „Kurzbefehle“ von Hand zu erstellen und dein Gerät zu koppeln. Weise ihn auf dem iPhone unter „Auf Rückseite tippen → Doppeltippen“ zu. Auf dem Mac kannst du ein Tastenkürzel festlegen. Teile keine Kurzbefehle, die deinen Kopplungsschlüssel enthalten.

Führe den Kurzbefehl nur in der Detailansicht einer einzelnen Transaktion aus. Das Gerät macht einen Screenshot, erkennt den Text lokal und sendet den gesamten Bildschirmtext an deine Aleph-Instanz. Das Bild bleibt auf dem Gerät und muss nicht in „Fotos“ gespeichert werden. Eindeutige Einnahmen und Ausgaben in chinesischen Yuan werden direkt gebucht, ohne eine Webseite zu öffnen oder einen Agenten aufzurufen. Bei Unklarheiten oder möglichen Doppelbuchungen bittet dich „Kurzbefehle“ um Bestätigung. Wenn du jede Buchung prüfen möchtest, wähle **Im Web prüfen**.

Gib unter **Einstellungen → Mein Haushaltsbuch** einen Betrag ein oder füge den Text aus einem Screenshot ein. Prüfe vor dem Speichern den Betrag und ob es sich um eine Einnahme oder Ausgabe handelt. Die Buchungen im gewählten Zeitraum lassen sich als unverschlüsselte JSON-Datei exportieren. Ein Agent erhält die Zusammenfassung nur, wenn du sie selbst sendest.

| **Kurzbefehlsammlung** | **Einnahmen, Ausgaben und Saldo** |
| --- | --- |
| ![Kurzbefehlsammlung](docs/images/en/shortcuts.png) | ![Einnahmen, Ausgaben und Saldo](docs/images/en/ledger.png) |

**Hermes kann dich von sich aus anschreiben**

Öffne im Einzelchat mit Hermes **Mehr → Eigenständige Nachrichten**. Die Funktion ist für jeden Agenten zunächst deaktiviert. Du kannst je Agent Nachfragen, Empfehlungen oder Plaudern auswählen und das Prüfintervall, die tägliche Höchstzahl an Nachrichten und die Ruhezeiten festlegen.

Aleph prüft im Hintergrund, auch wenn der Browser geschlossen ist. Jede Prüfung kann Modellkontingent verbrauchen. Der Agent meldet sich nur bei einem passenden Thema und wartet dann auf deine Antwort.

Für eine direkte Verbindung brauchst du `aleph-link` ab Version 1.2.0. Über Hostower ab v0.51.0 funktioniert dies mit verwalteten Hermes-Containern. Das Chat-Token muss die unbeaufsichtigte Ausführung auf diesem Host erlauben. Hosts mit hoher Sensibilität sind ausgenommen.

[Einstellungen auf dem Smartphone](docs/images/en/proactive-phone.png) · [Nachricht auf dem Computer](docs/images/en/proactive.png)

**Beiträge und Videoskripte gemeinsam erstellen**

Bitte im Einzelchat um einen RedNote-Beitrag und ein Douyin-Skript mit denselben Fotos. Im Eingabefeld siehst du die gewählte Fähigkeit und kannst zum normalen Chat wechseln. Unter **Kreativstudio → Gemeinsam erstellen** kannst du direkt verbundene Agenten zuweisen. Wähle RedNote, Douyin, Bilibili, TikTok oder eine eigene Plattform für Beiträge oder Videoskripte.

Eine Plattform durchläuft fünf Schritte von der Planung bis zum fertigen Text. Für 2 bis 8 Plattformen werden Thema und Gestaltung einmal erarbeitet. Jede Fassung wird separat angepasst, geprüft und fertiggestellt. Mit **Vorherige Nachrichten zitieren** wählst du Text und Bilder aus. Nur der erste Agent erhält die Bilder. Lege Format, Länge und Stil unter **Vorgaben** fest. Jeder Schritt erstellt Text in einem neuen Chat. Für die letzten drei Schritte kannst du pro Plattform eigene Assistenten auswählen.

Wenn du die Seite verlässt, pausiert die automatische Übergabe. Im Kreativstudio kannst du plattformübergreifende Projekte ab den übermittelten Schritten fortsetzen. Ungesendete Änderungen gehen verloren. Bearbeite jede Version über **Beitrag speichern** und **Beitrag ansehen**. Bestätige die Veröffentlichung für jede Plattform einzeln.

Unter **Einstellungen → Zugangsdaten → Konten zum Veröffentlichen** lassen sich pro Plattform mehrere Konten mit eigenem Thema anlegen. Für Xiaohongshu und Douyin stehen der optionale [Remote-Browser](docker-compose.browser.yml) und die lokale Chrome-Erweiterung zur Wahl. Unter **Veröffentlichung vorbereiten** das angemeldete Konto, den Text und die Medien prüfen und einmal bestätigen. Zusätzliche Prüfungen der Plattform selbst abschließen. Fehlt die Bestätigung, vor einem neuen Versuch die Beiträge auf der Plattform prüfen. Auf Bilibili und TikTok erfolgt die Veröffentlichung manuell.

Ausgewählte Medien lassen sich vergrößern. Gemeinsame Medien, Referenzen und kontospezifische Fassungen können in einem beschreibbaren Lumibox-Ordner archiviert werden. Die Archivierung löst keine Veröffentlichung aus.

Plattformübergreifendes Projekt · [Mobil](docs/images/en/production-phone.png) · [Desktop](docs/images/en/production.png)

Veröffentlichung · [Mobil](docs/images/en/publish-phone.png) · [Desktop](docs/images/en/publish.png)

Identität bestätigen · [Mobil](docs/images/en/verify-phone.png) · [Desktop](docs/images/en/verify.png)

**Zugangsdaten und eigene Fähigkeiten**

Unter **Einstellungen → Zugangsdaten** siehst du, welche Fähigkeiten mit einem Dienst verknüpft sind. Unter **Fähigkeiten** findest du die jeweils benötigten Dienste. Den Zugriff auf Werkzeuge gibst du für jeden Agenten separat frei.

Wähle hier oder im Entwurf einer Fähigkeit **Zugangsdaten hinzufügen**. Bearer-Token, API-Schlüssel und Konten mit Passwort lassen sich nur verknüpfen. Speichere neue Werte im selben Eintrag. Für eine andere Art oder Dienstadresse legst du einen neuen Eintrag an. `GET /api/v1/settings/credentials` gibt weder Benutzernamen noch Geheimnisse zurück. Eine Verknüpfung gibt Agenten keine Zugangsdaten oder Rechte.

Binde ein Anmelde-Cookie an eine öffentliche HTTPS-Website. Wähle das verknüpfte Cookie in einer gespeicherten Fähigkeit, gib einen Pfad wie `/articles` ein und wähle **Seite lesen**. Nach der Identitätsprüfung fragt Aleph nur diese Website einmal ab und folgt keinen Weiterleitungen. Prüfe die Vorschau auf private Daten und fragwürdige Anweisungen, bevor du sie in einen neuen Chatentwurf übernimmst. Agenten erhalten das Cookie nie. Melde dich bei Bedarf im Browser erneut an. Aleph kann die Cloudflare-Prüfung nicht umgehen.

Unter **Zugangsdaten → Buchquellen** kannst du bis zu 32 Verbindungen getrennt verwalten. Gib für OPDS 1.x oder 2.0 eine öffentliche HTTPS-Katalogadresse ohne Abfrageparameter ein. Bei Angabe der Startseite verwendet Aleph `/opds/`. Lass beide Anmeldefelder bei öffentlichen Katalogen leer. Open Library und Google Books (API-Schlüssel erforderlich) liefern Angaben zur Ausgabe und Links zum Anbieter.

Wähle **Website**, um dich im Browser anzumelden und eine Datei zu beziehen. Bei einer vertrauenswürdigen Website mit passendem HTML-Suchformular unterstützt die **Webformularsuche** den öffentlichen Zugriff, die Anmeldung mit Benutzername und Passwort oder ein Anmelde-Cookie. Melde dich nach Ablauf der Sitzung auf der Website an und aktualisiere das Cookie. Schließe Browserprüfungen dort ab. Bei inkompatiblen Formularen oder Umleitungsschleifen öffne die Website als Webquelle, lade dort die Datei herunter und importiere sie.

Öffne **Bücher und Comics suchen** unter **Comics**, **Romane** oder **Fähigkeiten**. Wähle dein Regal und die gewünschten Quellen aus. Vergleiche Ausgaben und blättere in jeder Quelle einzeln. Auch OPDS-Kataloge ohne Suche kannst du nach Kategorien durchsuchen. Beim Wechsel zwischen Suche, Import und Quellen im selben Fenster bleibt die aktuelle Ergebnisseite erhalten.

Im Einzelchat erkennt Aleph eindeutige Buchsuchen in reinen Textnachrichten lokal. Die Anfrage geht direkt an die Quellen, die du in diesem Browser ausgewählt hast. Gesucht wird nach Titel oder ISBN. Der Assistent erhält die Anfrage nicht. Du kannst die Suche auf dein Regal beschränken. Nennst du eine Quelle, durchsucht Aleph nur passende, ausgewählte Quellen mit Suchfunktion. Suchkarten erscheinen nur im aktuellen Thema dieser Seite. Beim Neuladen oder Themenwechsel verschwinden sie.

Normale Nachrichten gehen weiterhin an den Assistenten. Auf einer Buchkarte des Assistenten startest du die Suche mit **Buchsuche**. Das Öffnen des Chatverlaufs löst keine Suche aus.

Bestätige vor dem Download die Ausgabe, die du herunterladen darfst, den Dateinamen und den Speicherort. Aleph prüft HTTPS-Dateien desselben Ursprungs bis 512 MiB und folgt keinen Weiterleitungen. Rufe eine bereitgestellte Datei innerhalb von 3 Minuten ab oder stelle das Speichern in einem beschreibbaren Lumibox-Ordner in die Warteschlange. Erlaubte Dateien lassen sich vom Gerät, Laufwerk oder aus dem optionalen Eingangsordner einer Quelle importieren. Aleph prüft auf Duplikate und überschreibt keine Dateien. `ebook-library` hilft beim Versionsvergleich und erhält keine Zugangsdaten.

[Buchquellen · Desktop](docs/images/en/book-account.png) · [Buchquellen · Smartphone](docs/images/en/book-account-phone.png) · [Katalog · Desktop](docs/images/en/book-search.png) · [Katalog · Smartphone](docs/images/en/book-search-phone.png) · [Import · Desktop](docs/images/en/book-import.png) · [Import · Smartphone](docs/images/en/book-import-phone.png)

Aleph fasst gleichnamige Comics oder Romane im selben Ordner zusammen, wenn es die Band- oder Kapitelnummern erkennt. Wähle auf der Detailseite einen Band oder wechsle beim Lesen. Jede Datei behält ihren eigenen Lesestand. Die Originaldateien bleiben unverändert.

[Bände auswählen · Desktop](docs/images/en/book-volumes.png) · [Bände auswählen · Smartphone](docs/images/en/book-volumes-phone.png)

Beim vertikalen Scrollen zeigt der Comic-Reader nach einem Sprung zuerst die gewählte Seite an. Dann lädt er benachbarte Seiten einzeln vor. Aleph kürzt Titel nach Möglichkeit und behält Teil-, Band- und Kapitelnummern bei. Über den Stift oben im Reader oder **Buchtitel ändern** auf der Detailseite kannst du den angezeigten Titel ändern oder die automatische Erkennung wiederherstellen. Datei, Lesezeichen und Lesefortschritt bleiben unverändert.

Speichere unverschlüsselte AZW3- und MOBI-Dateien im Originalformat. Lege Comics im Comic-Ordner und Textausgaben im Romanordner ab. Aleph lädt Comicseiten bei Bedarf. Dafür muss dein Speicher das Lesen von Bytebereichen unterstützen. Pro Comic sind bis zu 4.096 Seiten mit jeweils höchstens 32 MiB möglich. Der Reader liest UTF-8-Text ohne Komprimierung oder mit PalmDOC- oder HUFF/CDIC-Komprimierung. Bücher lassen sich unter Umständen nicht öffnen, wenn der entpackte Text ohne Bilder größer als 16 MiB ist oder das Komprimierungswörterbuch fehlerhaft ist. MOBI/KF8-Hybridausgaben werden nicht unterstützt.

[E-Book-Fähigkeit · Desktop](docs/images/en/book-skill.png) · [E-Book-Fähigkeit · Smartphone](docs/images/en/book-skill-phone.png)

Beschreibe die gewünschte Fähigkeit im Einzelchat oder schreibe `/skill` mit deiner Anfrage. Prüfe und bearbeite den Vorschlag vor dem Speichern oder erstelle die Fähigkeit selbst. In einem direkt verbundenen Chat kannst du `Verwende die Fähigkeit "Lesenotizen" für diesen Text` schreiben. Der Agent erhält Textanweisungen. Verknüpfte Zugangsdaten bleiben in Aleph.

Du kannst bis zu 32 eigene Fähigkeiten als Text speichern, bearbeiten und löschen. Aleph verschlüsselt sie, bis zu 50 eigene Zugangsdaten und die Zugangsdaten der Buchquellen lokal. Sicherungen der Einstellungen schließen diese Daten aus. Bei der Wiederherstellung bleiben die lokalen Daten erhalten. Format 42 von `config.json` behält bestehende OPDS-Verbindungen bei und speichert eigene Comictitel nach dem Pfad auf deinem Laufwerk. Wenn du Hosts deaktivierst, blendet Aleph die Fähigkeiten aus, die Hostower benötigen.

**Fähigkeiten für Hermes**

Unter **Einstellungen → Fähigkeiten → Ressourcen finden und speichern** wählst du die Hermes-Instanz und den Assistenten aus. Dort kannst du die Fähigkeit installieren, aktualisieren oder entfernen. Jede Instanz benötigt eine direkte Verbindung mit einem kompatiblen `aleph-link`-Plugin, das die verfügbare Version bestimmt. Du kannst die Zugriffsrechte schon vor dem Update bearbeiten. Installation und Entfernung ändern sie nicht.

Bei mehreren Treffern bittet Aleph den Assistenten, Nummer, Name, Seeder, Größe und Quelle in einer Tabelle zu vergleichen. Das gilt auch für Ergebnisse anderer Assistenten. Auf dem Smartphone steht die Quelle unter dem Namen. Ältere Listen im passenden Format erscheinen ebenfalls als Tabelle. Alle Treffer sind sofort sichtbar. Wenn die Antwort Treffer-IDs enthält, bleiben sie beim Kopieren erhalten.

**Aus einer Tabelle herunterladen**. Tippe am Zeilenende auf das Symbol, um den Treffer im Chat zu prüfen. Ein weiterer Tipp öffnet die ausstehende Anfrage. Nach einer Ablehnung kannst du einen noch gültigen Treffer erneut auswählen und so eine neue Anfrage erstellen. Ist der Treffer abgelaufen, bitte den Assistenten um eine neue Suche. Bei alten Nachrichten ohne Suchprotokoll kannst du nach dem Namen suchen und Quelle und Größe vergleichen. Aleph startet keine Downloads über Links im Antworttext.

**Downloadvorschau prüfen**. Vergleiche die Versionen in deiner Bibliothek. Bei Filmen und Serien kannst du Titel, Jahr, Staffel oder Folge korrigieren oder für Cover und Beschreibung einen anderen Eintrag auswählen. Für den obersten Ordner stehen **Automatisch**, **Nur Titel** und **Titel (Jahr)** zur Wahl. Das Jahr bleibt in den Metadaten erhalten. Du kannst Titelkorrektur und Ordnerformat für diese Verbindung speichern und später zurücksetzen.

[Suchtreffer · Desktop](docs/images/en/resource-candidates.png) · [Suchtreffer · Mobil](docs/images/en/resource-candidates-phone.png) · [Downloadvorschau · Desktop](docs/images/en/save-preview.png) · [Downloadvorschau · Mobil](docs/images/en/save-preview-phone.png)

**Neue Veröffentlichungen**. Abonniere einen Titel in der Suche oder der Vorschau. Die Abos findest du unter **Downloads**. Standardmäßig erhältst du nur eine Benachrichtigung. Wähle eine Staffel und einen Assistenten mit Berechtigung zum automatischen Speichern, um eindeutige Einzelfolgen automatisch zu speichern. Bei Filmen und Serien kannst du den Titel zum Speichern, das Jahr der Metadaten und das Ordnerformat aus der Vorschau übernehmen und später ändern. Suchbegriff und Jahresfilter bleiben davon unabhängig.

**Serien im Chat abonnieren**. Sende `Follow 《Sternenreise》` an einen Assistenten mit Speicherberechtigung. Prüfe die erste Folge und den Zielordner auf der Karte. Bei fortlaufender Nummerierung erkennt Aleph auch Folgen ohne Staffelnummer wie `EP288`. Für ein neues Abo ohne Bestätigung musst du eine gesonderte Berechtigung erteilen und den automatischen Download direkt auf Chinesisch in Kurzzeichen anfordern. Ordner und erste Folge müssen eindeutig feststehen. Änderungen an bestehenden Abos im Chat erfordern immer eine Bestätigung.

[Abos · Desktop](docs/images/en/follows.png) · [Abos · Mobil](docs/images/en/follows-phone.png) · [Abo im Chat · Desktop](docs/images/en/chat-follow.png) · [Abo im Chat · Mobil](docs/images/en/chat-follow-phone.png)

[Vergleichstabelle auf dem Computer](docs/images/en/resource-table.png)

[Sammlung am Computer](docs/images/en/skills.png) · [Sammlung am Smartphone](docs/images/en/skills-phone.png) · [Verwaltung pro Assistent](docs/images/en/skill-details.png) · [Details am Smartphone](docs/images/en/skill-details-phone.png)

**Assistentenzugriff**

Wähle unter **Zugriff gewähren** einen Assistenten unter der Adresse der verbundenen Hermes-Instanz aus. Lege die Rechte fest und klicke auf **Freigeben und verbinden**. Du bleibst dabei in Aleph. Warte ein bis zwei Minuten und teste die Suche in einem neuen Chat.

Bei einer direkten Verbindung zeigt der Standardassistent das Hermes-Logo. Aleph übernimmt den Avatar aus Hostower ab v0.49.0, wenn sich über die Chatverbindung die beidseitige Verknüpfung, die Instanz und der Assistent eindeutig zuordnen lassen. Andernfalls erhält jeder Agent einen festen Ersatzavatar. Die Berechtigungen bleiben getrennt.

- Mit Hostower ab v0.48.0 und der Hermes-Containervorlage 1.1.1-3 kannst du die Verknüpfung unter „Installiert“ bei beiden Apps starten. Hostower richtet Chat und Rückverbindung über ein eigenes Docker-Netz auf demselben Host, einen geprüften Tunnel oder HTTPS ein. Gib den Ressourcenzugriff für jeden Assistenten einzeln frei. Manuelle HTTPS-Verbindungen bleiben erhalten.
- **Eigenständiges Hermes**. Gib unter **Hermes verbinden → Dashboard** die Dashboard-Adresse, das separate Token `HERMES_DASHBOARD_SESSION_TOKEN` und die von Hermes aus erreichbare Aleph-Adresse ein. Das Token gewährt Verwaltungsrechte. Auch ein Gateway mit aktiviertem `aleph-link` lässt sich verbinden.

<p align="center"><img src="docs/images/en/assistants.png" alt="Direkt verbundenen Hermes-Assistenten auf dem Smartphone wählen" width="310" /> <img src="docs/images/en/create-assistant.png" alt="Assistenten auf der gewählten Instanz anlegen" width="310" /></p>

Die manuelle Einrichtung bleibt verfügbar. Mit einem Chat-Token von Hostower ab v0.46.0 kannst du auch Host und Instanz wählen, einen Bot anlegen oder **In Hostower koppeln** nutzen. Der Eigentümer bestätigt die Kopplung in einem eigenen Fenster. Bestehende Rechte und Limits bleiben erhalten. Pro Freigabe sind bis zu 20 Ordner und 1 bis 20 Speichervorgänge pro Stunde möglich (Standard 10). Für alle Assistenten zusammen gilt ein Limit von 20 pro Stunde.

Fehlt beim Bearbeiten eines Bots die Modellliste, wähle **Modelle neu laden**. Aleph behält deine Auswahl bei und prüft die verfügbaren Modelle und den Denkaufwand für jeden Bot und jede Instanz getrennt.

Beim Löschen eines direkten Hermes-Chats werden standardmäßig auch die Sitzung und ihre Verzweigungen in Hermes gelöscht. Deaktiviere **Hermes-Sitzung ebenfalls löschen**, um sie zu behalten. Bei älteren Chats prüft Aleph zuerst die genaue Sitzungs-ID. Ohne Bestätigung durch Hermes bleibt der lokale Chat für einen erneuten Versuch erhalten.

Vergib unter **Download-Suche** für jeden Assistenten einen eigenen Schlüssel. Neue Schlüssel erlauben zunächst nur die Suche, auch ohne Lumibox. Für Downloads wählst du **Jedes Mal fragen** oder **Automatisch speichern** und legst Ordner und Stundenlimit fest. Du kannst jeden Schlüssel einzeln ersetzen oder widerrufen. Schlüssel aus v0.13.0 erlauben weiterhin direktes Speichern, bis du die Berechtigung änderst. Unter **Downloads → Speicheranfragen** kannst du Anfragen annehmen oder ablehnen. Meldet Aleph im selben Ordner einen ähnlichen Download, auch von einem anderen Assistenten, musst du zustimmen. Prüfe bei unklarem Ergebnis zuerst die Downloads.

Lege bevorzugte Ordner für Filme, Serien, Anime, Comics und Romane fest. Öffne bei der Bestätigung das Ordnermenü. Die Empfehlung steht vor den übrigen freigegebenen Ordnern. Du kannst für jeden Download einen anderen Ordner wählen. Gibt es mehrere Ordner und weder eine Empfehlung noch eine Auswahl, wähle vor dem Bestätigen einen aus.

**Downloads im Chat bestätigen**

Bei **Jedes Mal fragen** kannst du in der Karte unter der Antwort einen Ordner auswählen und den Download bestätigen oder ablehnen. Bei delegierten Aufgaben gelten die Rechte, Ordner und Limits des ausführenden Assistenten. Die Karte und **Downloads → Speicheranfragen** bleiben synchron. Kann Aleph die Anfrage keinem Chat sicher zuordnen, bearbeitest du sie unter Downloads.

Bei Filmen und Serien kannst du Titel, Jahr und Cover ändern oder einen direkten Unterordner im freigegebenen Ordner angeben. Prüfe die aktualisierte Vorschau vor der Bestätigung.

[Karte am Computer](docs/images/en/download-card.png) · [Karte am Smartphone](docs/images/en/download-card-phone.png) · [Ähnliche Downloads am Smartphone prüfen](docs/images/en/requests-phone.png)

![Einen ähnlichen Download prüfen](docs/images/en/requests.png)

Für die reine Suche kannst du `aleph -search-only` mit einem eigenen Schlüssel starten. Die Weboberfläche bleibt dabei aus. Details findest du in der [Anleitung auf Chinesisch](docs/guide.md).

## Schnellstart

Du brauchst Docker mit Compose v2.

```sh
git clone https://github.com/tsienwan/aleph.git
cd aleph
docker compose up -d
docker compose logs aleph
```

Öffne <http://127.0.0.1:8660>, gib den Einrichtungscode aus dem Log ein, wähle ein Passwort und füge den Schlüssel einer Authenticator-App hinzu. Verbinde dann deine Dienste in den **Einstellungen**.

Zum Umsehen ohne verbundene Dienste startest du mit Demodaten (benötigt Go 1.26+ und Node 24+):

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph -demo
```

## Von anderen Geräten nutzen

Ohne öffentliche Adresse antwortet Aleph nur auf `127.0.0.1`. Stelle es hinter einen Reverse Proxy mit HTTPS und trage die Adresse in `docker-compose.yml` ein:

```yaml
    command: ["-public-url", "https://aleph.example.com"]
```

Mit Caddy ist das die ganze Konfiguration:

```
aleph.example.com {
    reverse_proxy 127.0.0.1:8660
}
```

Passkeys, die Installation auf dem Startbildschirm, Offline-Kopien, Push-Mitteilungen und automatische Buchungen über Kurzbefehle erfordern HTTPS.

## Startoptionen

| Option | Bedeutung |
| --- | --- |
| `-public-url` | Öffentliche Adresse, zum Beispiel `https://aleph.example.com` |
| `-alt-urls` | Weitere Adressen, unter denen sich Aleph öffnen lässt, durch Leerzeichen oder Kommas getrennt, höchstens 10. Zum Beispiel `https://cn.aleph.example.com`, weitergeleitet über einen schnelleren Rechner. Jede muss https verwenden und eine Subdomain der öffentlichen Adresse sein. Passkeys funktionieren auf allen; angemeldet wird auf jeder einzeln. |
| `-remux-cache-gb` | Cache für fertige, ungenutzte Videos (Standard 5 GiB). Aktive Dateien können das Limit überschreiten. 0 deaktiviert die Umwandlung. Das Limit lässt sich unter **Einstellungen → Allgemein → Servercache** anpassen. |
| `-no-hosts` | Schließt Hosts ganz aus: kein Schalter, kein Tab, keine Einstellungen, und Aleph verbindet sich nicht mit Hostower. Für ein Aleph, das du für jemanden einrichtest, der keine Server verwaltet. |
| `-reset-login` | Löscht Passwort, Authenticator, Passkeys und die Geräte, die Benachrichtigungen erhalten, und beginnt die Einrichtung neu |
| `ALEPH_KEY` | Umgebungsvariable: die Passphrase, mit der Tokens verschlüsselt werden. Im echten Betrieb setzen, sonst liegt der Schlüssel im Datenverzeichnis. |
| `ALEPH_MANAGED_BY` | Umgebungsvariable: das Werkzeug, das Aleph installiert hat und aktualisiert, zum Beispiel `hostower`. Aleph sucht dann nur nach neuen Versionen. |

Sichere das ganze Datenvolume. Darin liegen Einstellungen, Fortschritt, Chats und die Erinnerungen der Figur.

## Updates

Aleph sucht alle 6 Stunden auf GitHub nach einer neuen Version. Installiere sie unter **Einstellungen → Updates** oder schalte dort automatische Updates ein. Aleph prüft jede Signatur und versucht bei einem fehlgeschlagenen Start, die vorige Programmversion zu laden. Wurde Aleph über Hostower installiert, aktualisiere es dort.

**Vor dem Update von v0.18.0** solltest du Aleph stoppen, das gesamte Datenverzeichnis sichern und den bisherigen `ALEPH_KEY` aufbewahren, falls gesetzt. Die verschlüsselte Datei `ledger.json` enthält das Haushaltsbuch und die Einstellungen der Kurzbefehle. Sie fehlt in der regulären Sicherung der Einstellungen. Beim Wechsel von Format 1 auf Format 2 übernimmt Aleph vorhandene Buchungen als Ausgaben. Für eine Rückkehr zur alten Version brauchst du die vollständige Sicherung vor dem Update und den ursprünglichen Schlüssel.

## Sicherheit

- Melde dich mit Passwort und Authenticator-Code oder mit einem Passkey an. Wenn Aleph beim Verknüpfen eines Kontos oder Ändern sensibler Einstellungen nach deiner Identität fragt, nutze einen registrierten Passkey, einen Authenticator-Code oder einen Wiederherstellungscode. Die Bestätigung gilt 5 Minuten in der aktuellen Sitzung.
- Die Tokens externer Dienste bleiben auf dem Server, mit AES-256-GCM verschlüsselt, und gehen nie an den Browser. Wer die Adresse eines Dienstes ändert, muss das Token neu eingeben.
- Mit dem Kopplungsschlüssel lassen sich nur neue Buchungen hinzufügen. Er läuft nach 180 Tagen ab. Bei Verlust des Geräts kannst du ihn unter **Geräte für Buchungen** widerrufen.
- Inhalte aus Dateien, von Agents und anderen Diensten erscheinen als reiner Text oder in einer Sandbox. Nichts wird von fremden CDNs geladen.
- Die Figur sieht erst nach deiner Zustimmung, was du schaust oder liest, und nie, wie die Geschichte weitergeht.

Bitte melde Sicherheitslücken vertraulich: [SECURITY.md](SECURITY.md).

## Dokumentation

| Dokument | Inhalt |
| --- | --- |
| [docs/guide.md](docs/guide.md) | Alle Funktionen im Detail (Chinesisch) |
| [AGENTS.md](AGENTS.md) | Regeln für Menschen und KI-Assistenten, die den Code ändern (Chinesisch) |
| [CHANGELOG.md](CHANGELOG.md) | Versionshinweise |

## Entwicklung

Das Backend ist Go und nutzt nur die Standardbibliothek. Das Frontend ist React mit TypeScript und wird in die Binärdatei eingebettet.

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph
go run ./tools/check
```

`cmd/aleph-node` ist der kleine Knoten, der Codex CLI auf einem anderen Rechner anbindet.

## Danksagung

- Werkdaten und Bilder können von [TMDB](https://www.themoviedb.org/), [Bangumi](https://bgm.tv/) und [Open Library](https://openlibrary.org/) kommen. Dieses Produkt verwendet TMDB und die TMDB-APIs, wird von TMDB aber weder unterstützt noch zertifiziert oder anderweitig genehmigt.
- Wetterdaten von [Open-Meteo](https://open-meteo.com/) (CC BY 4.0).
- Schriften: Inter, Noto Sans SC und Geist Mono (SIL Open Font License).
- Gebaut mit React, three.js, pdf.js, Lucide und Vite.

## Lizenz

[AGPL-3.0](LICENSE)
