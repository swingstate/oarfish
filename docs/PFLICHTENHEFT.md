# Oarfish Pflichtenheft

**GUI-first Management Platform for ARM SBCs and Embedded Linux**

- Dokumentversion: 0.4.50
- Status: Normative Baseline, Umsetzung läuft (Gates G0 bis G7 abgenommen; Reihenfolge der weiteren Arbeit nach D-C101, D-C120 und D-C122 in `docs/ROADMAP.md`)
- Stand: 1. Januar 2027
- Zielrelease: Oarfish MVP 0.1
- Produktfokus: Single-Board-Computer, Edge-Geräte und kleine Linux-Appliances
- Initial verifizierte Plattform: Raspberry Pi Zero 2 W mit Raspberry Pi OS Lite 64-bit
- Verbindliches Folgeziel: Ubuntu Server LTS ARM64 auf Raspberry-Pi- und generischer ARM64-Hardware
- Entwicklung: Implementierungsagent (KI-Coding-Agent) auf macOS
- CI und Distribution: GitHub Actions, GitHub Releases, pull-basierte Installation und GUI-Updates

> Dieses Pflichtenheft ist die normative Produkt- und Implementierungsgrundlage. Die Markdown-Fassung unter `docs/PFLICHTENHEFT.md` ist die Source of Truth. Die Umsetzung erfolgt in abgegrenzten Gates. Ein Gate wird erst begonnen, wenn sein Vorgänger abgenommen wurde.

## 0. Dokumentsteuerung

### 0.1 Management Summary

Oarfish ist eine leichte, vollständig GUI-gesteuerte Management-Plattform für ARM-basierte Single-Board-Computer und kleine Edge-Systeme. Der Produktfokus liegt auf Raspberry Pi, später weiteren ARM64-SBCs und Linux-Appliances. Oarfish ist kein generischer Enterprise-Server-Manager und keine eigene Linux-Distribution.

Die erste Entwicklungs-, Laufzeit- und Abnahmeplattform ist ein Raspberry Pi Zero 2 W mit Raspberry Pi OS Lite 64-bit. Ubuntu Server LTS ARM64 ist ein verbindliches Folgeziel. Hardwareerkennung und Betriebssystemerkennung werden deshalb von Beginn an getrennt. Funktionen werden anhand real erkannter Capabilities aktiviert, nicht anhand starrer Annahmen über Distribution, Benutzername oder Dateipfade.

Die Differenzierung entsteht aus fünf Elementen:

1. **Gerätebewusstsein:** Oarfish erkennt Board, SoC-Familie, Betriebssystem, Sensoren, Bootmedium und verfügbare Hardwarefähigkeiten.
2. **GUI-Vollständigkeit:** Jede als unterstützt ausgewiesene Aufgabe ist ohne Terminal, YAML oder manuelle Dateibearbeitung durchführbar.
3. **Plugin-first Produktmodell:** Der Core bleibt klein. Tailscale, Container Management und Oarfish Assist sind optionale First-Party-Plugins.
4. **Embedded-Tauglichkeit:** Ressourcenverbrauch, microSD-Schreiblast, thermisches Verhalten und Recovery sind verbindliche Anforderungen.
5. **Pull-basierte Distribution:** GitHub Actions baut und testet. GitHub Releases verteilt. Der SBC installiert und aktualisiert selbstständig über verifizierte Release-Artefakte.

Der Raspberry Pi Zero 2 W ist die bewusst knappe Ressourcenbaseline. Builds finden auf dem MacBook oder auf GitHub-hosted Runnern statt, niemals auf dem Zielgerät. Das Zielgerät benötigt im Betrieb weder Node.js noch Python, Datenbank, Git oder Build-Toolchain.

### 0.2 Bestätigte Leitentscheidungen

| ID | Entscheidung | Status |
|---|---|---|
| B-01 | Oarfish fokussiert ARM-SBCs, Edge-Geräte und Embedded Linux. | bestätigt |
| B-02 | Raspberry Pi Zero 2 W mit Raspberry Pi OS Lite 64-bit ist die einzige physische MVP-Referenzplattform. | bestätigt |
| B-03 | Ubuntu Server LTS ARM64 ist ein verbindliches Folgeziel und wird architektonisch von Beginn an berücksichtigt. | bestätigt |
| B-04 | Hardwareprofil und Betriebssystemadapter sind voneinander getrennt. | bestätigt |
| B-05 | Armbian und Rockchip sind wichtige Post-MVP-Ziele, aber keine Voraussetzung für die MVP-Abnahme. | bestätigt |
| B-06 | Tailscale ist ein optionales First-Party-Plugin und keine Core-, Installations- oder Update-Abhängigkeit. | bestätigt |
| B-07 | Container Management ist ein optionales First-Party-Plugin mit Docker- und Podman-Adaptern. | bestätigt |
| B-08 | Oarfish Assist ist ein optionales Plugin für Cloud- oder lokale LLM-Endpunkte. | bestätigt |
| B-09 | Entwicklung erfolgt mit dem Implementierungsagenten auf dem MacBook in kleinen Gates. | bestätigt |
| B-10 | GitHub Actions führt CI, Cross-Builds und Release-Erstellung aus, aber kein Deployment auf den Pi. | bestätigt |
| B-11 | Erstinstallation erfolgt über ein Installationsskript, spätere Updates über die Oarfish-GUI. | bestätigt |
| B-12 | Self-Update, Signaturprüfung, atomare Aktivierung und Rollback gehören zum Core. | bestätigt |

### 0.3 Freigabereihenfolge

1. Dieses Pflichtenheft als Version 0.3 prüfen und als Gate G0 freigeben.
2. Gate G1 mit dem zugehörigen Gate-Prompt für den Implementierungsagenten ausführen.
3. Repository-Skeleton, CI und ARM64-Cross-Build abnehmen.
4. Gate G2 für die GitHub-Release-Pipeline separat beauftragen.
5. Gate G3 für das Installationsskript separat beauftragen.
6. Erst danach Produktfunktionen, Self-Update und Plugins implementieren.
7. Ubuntu Server LTS ARM64 nach stabiler Raspberry-Pi-OS-Basis qualifizieren.
8. Weitere SBC-Familien und Armbian nach dem MVP physisch testen.

### 0.4 Inhaltsübersicht

| Nr. | Abschnitt |
|---:|---|
| 1 | Produktauftrag und Positionierung |
| 2 | Stakeholder, Nutzer und Einsatzkontext |
| 3 | Zielhardware, Betriebssysteme und Supportmodell |
| 4 | Scope und Abgrenzung |
| 5 | Leitende Anwendungsfälle und Aktionsmodell |
| 6 | Funktionale Anforderungen |
| 7 | UX- und Interaktionsanforderungen |
| 8 | Technische Zielarchitektur |
| 9 | GitHub Actions, Releases, Installation und Self-Update |
| 10 | Security, Datenschutz und AI Governance |
| 11 | Nichtfunktionale Anforderungen |
| 12 | Test- und Abnahmekonzept |
| 13 | Betrieb, Recovery und Observability |
| 14 | Schrittweiser Realisierungsplan mit dem Implementierungsagenten |
| 15 | Risiken und Gegenmaßnahmen |
| 16 | Definition of Done |
| 17 | Verbleibende Entscheidungen und Defaultwerte |
| 18 | Glossar, Referenzen und Versionshistorie |

## 1. Produktauftrag und Positionierung

### 1.1 Produktvision

Oarfish macht ARM-SBCs und kleine Edge-Systeme so einfach administrierbar wie ein modernes Consumer-Gerät, ohne technische Kontrolle oder Transparenz zu verlieren. Der Benutzer soll ein Gerät einschalten, Oarfish im Browser öffnen und Zustand, Konnektivität, Anwendungen und Wartungsbedarf verstehen können.

Das Produktversprechen lautet:

> **Powerful, aber vollständig GUI-driven.** Unterstützte Aufgaben benötigen keine Shell, keine Konfigurationsdateien und kein Vorwissen über distributionsspezifische Befehle. Technische Details bleiben einsehbar, sind aber keine Voraussetzung.

### 1.2 Produktkategorie

Oarfish ist eine **lokale Management- und Erweiterungsplattform für SBCs und Embedded Linux**. Oarfish läuft auf einem bereits installierten Linux-System und ergänzt es um:

- verständliche Hardware- und Systemdiagnose,
- sichere, geführte GUI-Workflows,
- optionale Funktionen über Plugins,
- kontrollierte AI-Unterstützung,
- einen reproduzierbaren Installations- und Updatepfad.

Oarfish ist keine Linux-Distribution, kein Image-Builder, kein Kernel-Buildsystem und keine Fleet-Management-Plattform im MVP.

### 1.3 Abgrenzung zu Armbian

Armbian ist eine zentrale Produktanalogie für den SBC-Fokus. Armbian adressiert Betriebssystem-Images, Board-Support, Kernel, Bootloader und Boardkonfiguration. Oarfish setzt darüber als browserbasierte Laufzeitverwaltung an.

| Aspekt | Armbian | Oarfish |
|---|---|---|
| Primäre Aufgabe | OS-Images, Kernel, Bootloader und Board-Support | Laufzeitverwaltung, GUI-Workflows, Plugins und Diagnose |
| Zeitpunkt | Build, Installation und Systemkonfiguration | Betrieb eines bereits laufenden Geräts |
| Hardwaremodell | Board- und SoC-Familienkonfiguration | Runtime Board Profiles und Capability Detection |
| Bedienung | CLI, TUI und Skripting | Browser-GUI mit Progressive Disclosure |
| Ergebnis | Linux auf vielen SBCs nutzbar machen | SBCs sicher und verständlich betreiben |

### 1.4 Strategische Differenzierung

- **Board-aware statt nur Linux-aware:** Oarfish kennt Modell, SoC-Familie, Supportstatus und Hardwarefähigkeiten.
- **OS-offen innerhalb der Zielbasis:** Raspberry Pi OS zuerst, Ubuntu Server LTS ARM64 als verbindliches Folgeziel.
- **Embedded Health:** Temperatur, Frequenz, Throttling, Unterspannung, Bootmedium und Schreiblast sind zentrale Produktobjekte.
- **Plugin-first:** Tailscale, Container und AI sind optionale, klar abgegrenzte Module.
- **Task-oriented UX:** Der Benutzer wählt Ziele statt Dateien oder Kommandos.
- **Sichere Recovery:** Netzwerk-, Update- und Storage-Änderungen benötigen Vorschau, Rückfallweg und Verifikation.
- **Kleine Runtime:** Der Core muss auf einem Zero 2 W sinnvoll laufen.

### 1.5 Messbare Erfolgskriterien

| Dimension | Zielwert für MVP |
|---|---|
| Referenzplattform | Raspberry Pi Zero 2 W mit Raspberry Pi OS Lite 64-bit ist physisch verifiziert. |
| Ubuntu-Bereitschaft | Architektur, Dateipfade, Detection und Adapter benötigen für Ubuntu Server LTS ARM64 keine grundlegende Neustrukturierung. |
| GUI-Komplettheit | Alle freigegebenen Kernaufgaben funktionieren ohne Terminal oder Dateiedit. |
| Hardwareerkennung | Board, OS, Architektur, Kernel und verfügbare Sensoren werden nachvollziehbar erkannt. |
| Performance | Core Idle-RSS Ziel kleiner oder gleich 35 MB, tolerierter Sollwert kleiner oder gleich 45 MB. |
| Installation | Frische Raspberry-Pi-OS-Installation lässt sich über ein geprüftes Installationsskript einrichten. |
| Self-Update | Neue signierte Releases lassen sich über die GUI installieren und bei Fehler automatisch zurückrollen. |
| Erweiterbarkeit | Tailscale, Containers und Oarfish Assist sind vom Core sauber abgegrenzt. |
| Sicherheit | Kein generischer Root-Executor, kein Shell-Tool für das LLM, keine Secrets in UI oder Logs. |
| Nutzbarkeit | Zustand und nächste Handlung sind auf der Dashboard-Seite innerhalb von 30 Sekunden erfassbar. |

## 2. Stakeholder, Nutzer und Einsatzkontext

### 2.1 Rollen

| Rolle | Ziel | Rechte im MVP |
|---|---|---|
| Product Owner | Scope, UX, Prioritäten und Baseline freigeben. | Keine besondere Laufzeitrolle. |
| Geräteadministrator | SBC verstehen, konfigurieren und Anwendungen betreiben. | Lokaler Admin mit bestätigungspflichtigen Aktionen. |
| Entwickler | Code mit dem Implementierungsagenten entwickeln und über GitHub versionieren. | Repository-Zugriff, kein automatischer Zugriff auf Zielgeräte. |
| GitHub Actions | Tests, Build, Paketierung und Release-Erstellung ausführen. | Nur Repository- und Release-Berechtigungen, kein Pi-Zugriff. |
| Installer | Erstinstallation eines verifizierten Release-Bundles. | Einmalig mit explizitem Root-Aufruf auf dem Zielgerät. |
| Update Helper | Geprüfte Oarfish-Releases atomar aktivieren oder zurückrollen. | Eng begrenzte Root-Rechte für Oarfish-Releasepfade und Dienstneustart. |
| Plugin | Optionale Funktion bereitstellen. | Nur deklarierte und genehmigte Capabilities. |
| Oarfish Assist | Diagnosen und Vorschläge liefern. | Nur explizit erlaubte, typisierte Read-Tools im MVP. |

### 2.2 Zielnutzer

- Technisch interessierte Betreiber von Home-Lab- und Smart-Home-Systemen.
- Entwickler, die ARM-SBCs für Prototypen und kleine Dienste einsetzen.
- Kleine Integratoren, die Linux-basierte Edge-Geräte ausliefern.
- Betreiber von Gateways, Sensor-Hubs, Medien- oder Netzwerk-Appliances.
- Nutzer, die Linux-Funktionalität benötigen, aber keine tägliche Shell-Administration wünschen.

### 2.3 Typische Einsatzszenarien

| Szenario | Beispiel |
|---|---|
| Home-Lab-Appliance | Raspberry Pi mit DNS, Reverse Proxy, Home Automation oder Monitoring. |
| Edge Gateway | Kleines ARM-Gerät mit VPN, Netzwerkdiensten und Container-Workloads. |
| Embedded Appliance | Hersteller liefert ein vorkonfiguriertes Gerät mit Oarfish als lokale Managementoberfläche. |
| Entwicklungsboard | Entwickler testet Services auf einem Pi und später weiteren ARM-SBCs. |
| Remote Device | Gerät wird über ein optionales Konnektivitäts-Plugin erreichbar gemacht. |

### 2.4 Systemkontext

| Komponente | Rolle |
|---|---|
| MacBook | Implementierungsagent, lokale Entwicklung, Git-Operationen und optionale lokale Tests. |
| GitHub Repository | Source of Truth für Code, Dokumentation, Issues und Pull Requests. |
| GitHub-hosted Runner | Tests, Frontend-Build, Go-Cross-Build, Checksums und Releases. |
| GitHub Releases | Versionierte, unveränderliche Distributionsartefakte. |
| Raspberry Pi Zero 2 W | Primäre reale Laufzeit-, Integrations- und Abnahmeplattform. |
| Browser | Vollständige Bedienoberfläche von Oarfish. |
| Externer LLM-Endpoint | Optionales Frontier-Modell oder lokales Modell auf einem anderen Rechner. |

Es gibt keinen Self-hosted GitHub Runner auf MacBook oder Pi. GitHub Actions verbindet sich nicht per SSH oder Tailscale zum Zielgerät. Der Installations- und Updateprozess wird vom SBC als HTTPS-Pull gestartet.

## 3. Zielhardware, Betriebssysteme und Supportmodell

### 3.1 Architektur- und Gerätefokus

| Ebene | Status | Bemerkung |
|---|---|---|
| ARM64 / AArch64 | MUSS | Primäre Zielarchitektur. |
| ARMv7 / armhf | Post-MVP | Optionaler Buildpfad, keine MVP-Abnahme. |
| x86_64 | Entwicklung | Lokale Tests möglich, kein primärer Produktfokus. |
| RISC-V 64 | später | Architektur offen halten, keine MVP-Abnahme. |
| OpenWrt / BusyBox | nicht MVP | Eigenes Init-, Paket- und Sicherheitsmodell. |

### 3.2 Hardwarefamilien

| Familie | MVP-Rolle | Supportaussage |
|---|---|---|
| Raspberry Pi / Broadcom BCM27xx | Primär | Zero 2 W ist das einzige physisch verifizierte Referenzgerät. |
| Andere Raspberry-Pi-Modelle ARM64 | Generic, mit Profil Compatible | Compatible, sobald ein Board- oder Familienprofil existiert (Datenänderung). Bis dahin Generic mit den erkannten Pi-Fähigkeiten und ohne board-spezifische Aktionen (3.6). Verified erst nach physischer Verifikation. |
| Rockchip RK35xx und Derivate | Post-MVP | Generic ARM64 oder spätere Boardprofile, keine MVP-Voraussetzung. |
| Allwinner und Amlogic | Post-MVP | Generic ARM64, spätere Community- oder First-Party-Profile. |
| Generic ARM64 | MUSS | Sichere Basisansicht ohne board-spezifische Schreibaktionen. |

### 3.3 Betriebssystembaseline

Oarfish MUSS Raspberry Pi OS Lite 64-bit und später Ubuntu Server LTS ARM64 unterstützen. Die Implementierung und physische MVP-Abnahme beginnen auf Raspberry Pi OS Lite 64-bit mit einem Raspberry Pi Zero 2 W.

Ubuntu Server LTS ARM64 ist ein verbindliches Folgeziel. Architektur, Plattformdetektion, Dateipfade, Benutzerannahmen und Systemadapter müssen von Beginn an so gestaltet werden, dass Ubuntu-Unterstützung keine grundlegende Neustrukturierung erfordert.

| Betriebssystem | Zielstatus | Zeitpunkt |
|---|---|---|
| Raspberry Pi OS Lite 64-bit | Verified | MVP |
| Ubuntu Server LTS ARM64 | Mandatory Compatible, danach Verified | Nach stabiler Pi-OS-Basis |
| Armbian ARM64, Debian- oder Ubuntu-basiert | Compatible / Post-MVP | Nach Ubuntu-Qualifikation |
| Debian ARM64 mit systemd | Generic | Basisfunktionen ohne volle Supportzusage |
| Fedora, RHEL, openSUSE ARM | später | Adapterarchitektur darf Erweiterung nicht blockieren |
| Ubuntu Core | nicht MVP | Separates Immutable- und Snap-Modell erforderlich |
| Alpine / OpenRC | nicht MVP | Kein systemd, separates Architekturmodell erforderlich |

### 3.4 Trennung von Hardware und Betriebssystem

Oarfish modelliert Hardware und Betriebssystem unabhängig:

```text
Hardware Profile
  Raspberry Pi Zero 2 W
  Generic ARM64
  später Rockchip Board
        +
Operating System Adapter
  Raspberry Pi OS
  Ubuntu Server
  später Armbian
        =
Runtime Capability Set
```

Die Hardwareerkennung darf nicht von Raspberry Pi OS abhängen. Ein Raspberry Pi mit Ubuntu Server muss weiterhin als Raspberry Pi erkannt werden. Umgekehrt darf ein Ubuntu-System ohne Pi-spezifische Hardware keine Pi-Aktionen erhalten.

### 3.5 Detection und Capability-Modell

Primäre Quellen:

- `/etc/os-release` für Betriebssystemidentität,
- `/proc`, `/sys`, Device Tree und DMI, soweit vorhanden, für Hardware,
- systemd und D-Bus für Dienste,
- procfs, sysfs und hwmon für Metriken,
- installierte Binaries und Sockets für optionale Fähigkeiten.

Oarfish darf keine festen Annahmen über folgende Werte treffen:

- Benutzername `pi`,
- Home-Verzeichnis `/home/pi`,
- Bootdatei `/boot/config.txt`,
- Verfügbarkeit von `raspi-config` oder `vcgencmd`,
- dhcpcd, NetworkManager, systemd-networkd oder Netplan als einziges Netzwerkbackend.

Raspberry-Pi-spezifische Werkzeuge sind optionale Enhancement Provider. Standard-Linux-Schnittstellen haben Vorrang.

**Host-Inventar (D-C121, ADR 0015 P10).** Der Host kann bereits anderes betreiben: ein VPN, eine Container-Engine, einen Dienst auf einem Port, eine andere Netzwerkverwaltung, eine Firewall. Neben der Erkennung führt der Core ein lesendes Host-Inventar mit typisierten Fakten (Units, Pakete und ihre Herkunft, Schnittstellenarten, Netzwerkbackend, Namensauflösung, belegte Ports, Routen, Firewall-Backend, Container-Engines, andere Verwaltungswerkzeuge). Es liest nur auf Anfrage und vor einer Aktion, ohne Timer und ohne zu schreiben; Root-Lesevorgänge sind typisierte Broker-Operationen. Was nicht lesbar ist, gilt als unbekannt, nie als nicht vorhanden. Regel: erst beobachten, dann handeln. Was Oarfish eingerichtet hat, steht in einem root-eigenen Verzeichnis; alles andere ist fremd und wird nur angezeigt (ORB-PLG-011).

### 3.6 Oarfish Supportstufen

| Stufe | Bedeutung | Abnahmeanforderung |
|---|---|---|
| Verified | Konkrete Board- und OS-Kombination physisch getestet. | Alle ausgewiesenen Kernfunktionen getestet. |
| Compatible | Architektur und OS-Familie werden unterstützt, Kombination noch nicht voll qualifiziert. | Nur nachweislich erkannte Capabilities. |
| Community | Profil wird von der Community gepflegt. | Deutliche Kennzeichnung und eigener Maintainerstatus. |
| Experimental | Funktion oder Profil ist unvollständig. | Opt-in und Warnung. |
| Generic | Kein passendes Boardprofil, Standard-Linux-Fähigkeiten vorhanden. | Keine board-spezifischen Schreibaktionen. |
| Unsupported | Mindestvoraussetzungen fehlen. | Diagnosehinweis, kein unsicherer Teilbetrieb. |

### 3.7 Board- und SoC-Profilmodell

Oarfish verwendet ein zweistufiges Profilmodell für Laufzeitfähigkeiten:

**SoC Family Profile** enthält gemeinsame Sensor-, Frequenz- und Thermal-Eigenschaften.

**Board Profile** ergänzt Hersteller, Modell, Revision, Speicher- und Boottopologie, getestete OS-Kombinationen, Supportstufe und bekannte Einschränkungen.

Profile dürfen keine beliebigen Shellkommandos enthalten. Sie referenzieren ausschließlich versionierte Handler im Core oder in signierten Plugins.

### 3.8 Technische Referenzplattformen

| Referenz | Zweck | Mindestnachweis |
|---|---|---|
| Raspberry Pi Zero 2 W mit Raspberry Pi OS Lite 64-bit | Ressourcenbaseline und MVP-Abnahme | Installation, Dashboard, Systemfunktionen, Self-Update, Rollback und Plugins. |
| Ubuntu Server LTS ARM64 auf Raspberry Pi oder ARM64-Testsystem | Verbindliche Folgequalifikation | OS-Erkennung, APT, systemd, Netzwerkadapter und identisches Release-Bundle. |
| Generic ARM64 Testumgebung | Schnelle automatisierte Tests | API, Frontend, Generic Mode und Adapter-Fixtures. |

## 4. Scope und Abgrenzung

### 4.1 Im MVP enthalten

- Einzelgeräte-Verwaltung für ARM64-SBCs mit systemd.
- Raspberry Pi Zero 2 W mit Raspberry Pi OS Lite 64-bit als Verified-Plattform.
- Architekturvorbereitung für Ubuntu Server LTS ARM64.
- Lokale Anmeldung und sichere Sitzung für einen Administrator, mit einem zuschaltbaren zweiten Faktor (D-C148).
- Geräteerkennung mit Board-, OS-, Kernel- und Architekturinformationen.
- Dashboard mit realen Ressourcen-, Temperatur-, Speicher- und Netzwerkdaten.
- Anzeige von Throttling, CPU-Frequenz und Power-Warnungen, soweit erkannt.
- systemd-Dienste, Journal, Prozesse, Netzwerk- und Storage-Übersicht. Die Journal- und die Prozessansicht gehören zum MVP (ORB-LOG-001, ORB-PRC-001, 6.4; D-C164).
- Zugriff im lokalen Netz über HTTPS mit selbstsigniertem Zertifikat, vom Installer standardmäßig eingeschaltet; eine Installer-Option belässt Oarfish auf Loopback (D-C105).
- Dateizugriff (Files) auf feste, vom Produkt vorgegebene Verzeichnisse: Lesen mit Anmeldung; im Administrationsmodus Ordner anlegen, Umbenennen, Verschieben, Kopieren, Löschen (mit Papierkorb), Hochladen, Textdateien bearbeiten, Verknüpfungen anlegen, Packen und Entpacken und Rechte eigener Einträge ändern (D-C136, D-C144). Netzwerkfreigaben (SMB, NFS) anderer Rechner werden eingebunden und wie ein Laufwerk genutzt (D-C144).
- Verknüpfung des Oarfish-Kontos mit einem Benutzer der Hardware (vorhanden oder neu angelegt, mit eigenem Ordner) und Verwaltung seiner SSH-Schlüssel (D-C149, ADR 0021).
- Laufwerke verwalten: Anzeigen, Ein- und Aushängen, Formatieren und RAID 1 für Laufwerke, die nicht das System tragen, im Administrationsmodus (D-C138, ADR 0018).
- Einstellungsspeicher (H1). Der Verlauf von CPU, Arbeitsspeicher und Temperatur folgt nach dem MVP (D-C101). Davon unberührt ist der begrenzte Verlauf des Plugins Überwachung (6.15, D-C198).
- Sicheres Reboot und Shutdown mit Bestätigung.
- Betriebssystem- und Kernel-Updates über die GUI, nach Anmeldung, als typisierte privilegierte Operation mit Plan, Bestätigung, Ergebnisprüfung und Rollback-Hinweis.
- Plugin Manager mit versionierten Manifesten und Capability-Freigabe.
- First-Party-Plugins für Tailscale, Containers und Backup (Oarfish Assist folgt nach dem MVP, D-C143).
- Apps aus einer signierten App-Liste, die ohne Oarfish-Release aktualisiert wird, mit einem Prüfzeichen je App, Hardware und Betriebssystem; dazu eigene Container aus frei gewählten Images, auch mit Anmeldung bei einer Registry (6.9, D-C147).
- GitHub-Actions-CI und Linux-ARM64-Release-Builds.
- Erstinstallation über `install.sh` aus einem GitHub Release.
- GUI-basierter Self-Update-Prozess mit Signaturprüfung, Healthcheck und Rollback.
- Netzwerk-Einstellungen mit Rückfall: DNS-Server, weiteres WLAN, feste IP-Adresse und Vorrang des Kabels; SSH-Zugang ein- und ausschalten und die Anmeldung mit Passwort festlegen (6.6, D-C171).

### 4.2 Core und First-Party-Plugins

| Bestandteil | Zweck | Deaktivierbar |
|---|---|---|
| Oarfish Core | Dashboard, System, Auth, Audit, Installer-Metadaten und Self-Update. | nein |
| Tailscale Plugin | Remote-Konnektivität und Tailnet-Status. | ja |
| Containers Plugin | Docker- und Podman-Verwaltung. | ja |
| Backup Plugin | Sicherung und Wiederherstellung der Oarfish-Einstellungen (6.14). | ja |
| Überwachung Plugin | Zeitgesteuerte Prüfungen von Oarfish, Betriebssystem, Apps, Laufwerken und Hardware-Sensoren mit Hinweisen (6.15). | ja |
| Oarfish Assist Plugin | LLM-gestützte Diagnose und Erklärungen. | ja |

Der Core muss ohne alle Plugins vollständig starten. Tailscale ist weder für Installation, Updates noch Recovery erforderlich.

### 4.3 Nicht im MVP enthalten

- Eigene Linux-Distribution oder eigenes SBC-Image.
- Kernel-, U-Boot-, Firmware- oder Device-Tree-Buildsystem.
- Physische Rockchip-Qualifikation als Release-Gate.
- Fleet Management und zentrale Steuerung vieler Geräte.
- Kubernetes, Swarm, Nomad oder Cluster-Orchestrierung.
- Öffentlicher Plugin-Marketplace und ungeprüfte Drittplugins.
- Vollständiger Docker-Compose- und Podman-Quadlet-Editor.
- Fremde App-Listen (D-C142) sowie eigene Container mit Zugriff auf Systemordner, Geräteanschlüsse, das Netzwerk des Hosts oder erweiterte Rechte (D-C147).
- Oarfish Assist, mit den Anforderungen aus 6.10 (nach dem MVP, D-C143).
- Installation von Docker durch Oarfish (nach dem MVP, D-C140, D-C162); eine vorhandene Docker-Engine wird gelesen, gestartet und gestoppt.
- Web-Terminal (nach dem MVP, D-C101, D-C162).
- Lokale LLM-Inferenz auf dem Zero 2 W.
- GitHub-Deployment per SSH auf das Zielgerät.
- Self-hosted GitHub Runner auf MacBook oder SBC.
- Öffentliche Internet-Exponierung des Management-UIs als Default.
- Ubuntu Core oder nicht-systemd-basierte Distributionen.
- Ändern des Besitzers (`chown`), frei gewählte Verzeichnisse als Wurzeln in Files, Oarfish als Server von Freigaben (nach dem MVP, 4.4, D-C172), SFTP, WebDAV, FTP und Cloud-Speicher als Ziel (D-C144).
- Access Point, Ändern oder Entfernen der aktiven WLAN-Verbindung, Suchen nach Funknetzen, Firewall-Regeln und eigene Routen (D-C171).
- Cloud-Dienste als Sicherungsziel, zeitgesteuerte Sicherungen und Sicherung der Daten in Apps (6.14, D-C146).
- Frei gewählte Partitionen, Ändern des Systemlaufwerks und andere RAID-Arten als RAID 1.

### 4.4 Ziel nach dem MVP

- Eigene Freigaben auf der Seite Dateien (D-C172, ADR 0029): Stufe 1 ab `v0.2.0` bietet Ordner im Heimnetz über SMB an, mit einem Zugang für das Oarfish-Konto und eigenem Kennwort (ORB-FIL-012 bis ORB-FIL-016). Stufe 2 verwaltet die Benutzer des Systems und ihre Rechte je Freigabe; sie braucht vorher eine eigene Entscheidung.
- Ubuntu Server LTS ARM64 als Verified-Plattform.
- Armbian-Qualifikation und weitere Raspberry-Pi-Modelle.
- Rockchip-, Allwinner- und Amlogic-Boardprofile.
- Signierte externe Plugins und kuratierter Katalog.
- Vollständige Compose- und Quadlet-Workflows.
- Wi-Fi-, Access-Point-, WireGuard- und Firewall-Plugins.
- Read-only RootFS, OverlayFS und SD-Karten-Schonmodus.
- Fleet-Inventar und optionaler zentraler Managementdienst.
- GPIO-, I2C-, SPI-, UART- und HAT-Erweiterungen über Hardware-Plugins.

## 5. Leitende Anwendungsfälle und Aktionsmodell

### 5.1 Anwendungsfälle

| ID | Anwendungsfall | Kurzablauf | Ergebnis |
|---|---|---|---|
| UC-01 | Ersteinrichtung | Admin installiert Oarfish, öffnet die GUI, erstellt ein Konto und prüft die erkannte Plattform. | Geschütztes, einsatzbereites Gerät. |
| UC-02 | Gerät verstehen | Das Dashboard zeigt Boardmodell, OS, Temperatur, Last, Speicher und Warnungen. | Zustand ist ohne Shell verständlich. |
| UC-03 | Thermisches Problem analysieren | Oarfish erkennt hohe Temperatur oder Throttling und zeigt Ursache und Maßnahmen. | Nutzer kann Kühlung oder Last gezielt prüfen. |
| UC-04 | Dienst sicher neu starten | Dienst auswählen, Auswirkungen prüfen, bestätigen und verifizieren. | Aktion und Ergebnis sind auditiert. |
| UC-05 | Tailscale einrichten | Plugin aktivieren, Berechtigungen bestätigen, anmelden und Status prüfen. | Gerät ist optional über das Tailnet erreichbar. |
| UC-06 | Container verwalten | Plugin aktivieren, Engine erkennen, Logs ansehen und Lifecycle steuern. | Workload wird kontrolliert verwaltet. |
| UC-07 | Anwendung bereitstellen | Vorlage wählen, Werte setzen, Plan prüfen und deployen. | Container läuft oder Fehler ist verständlich. |
| UC-08 | AI-Diagnose | Frage stellen, erlaubte Daten sammeln und Antwort mit Quellen erhalten. | Fakten, Vermutungen und Maßnahmen sind getrennt. |
| UC-09 | Plugin verwalten | Pluginrechte prüfen, aktivieren, aktualisieren oder deaktivieren. | Erweiterung bleibt kontrollierbar. |
| UC-10 | Oarfish installieren | Nutzer startet geprüftes `install.sh`, Architektur und OS werden erkannt, Release wird verifiziert. | Oarfish läuft als systemd-Dienst. |
| UC-11 | Oarfish aktualisieren | GUI erkennt neues Release, zeigt Änderungen, installiert und prüft es. | Neue Version läuft oder Rollback ist aktiv. |
| UC-12 | Board ohne Profil | Oarfish startet im Generic Mode und bietet nur sichere Standardfunktionen. | Keine falschen Hardwareaktionen werden angeboten. |

### 5.2 Einheitliches Aktionsmuster

1. Benutzer wählt ein Ziel oder beschreibt es in natürlicher Sprache.
2. Oarfish liest den relevanten Ist-Zustand und prüft Hardware-, OS- und Pluginfähigkeiten.
3. Oarfish zeigt verständliche Optionen und empfohlene Defaults.
4. Oarfish validiert Eingaben und erstellt eine technische Änderungsvorschau.
5. Der Administrator bestätigt eine zustandsändernde Aktion.
6. Oarfish autorisiert, führt aus und verifiziert den neuen Zustand.
7. Ergebnis, Recovery-Hinweis und Audit-Eintrag werden sichtbar gemacht.

### 5.3 Recovery-Prinzip

Änderungen an Netzwerk, Bootpfad, Self-Update oder Storage dürfen nur angeboten werden, wenn Oarfish einen nachvollziehbaren Rückfallweg besitzt. Wenn ein sicherer Rückfallweg fehlt, ist die Aktion read-only oder nicht verfügbar.

Ausnahme: Das Löschen des Inhalts eines Laufwerks, das nicht das System trägt (Formatieren, Spiegel anlegen, ergänzen oder auflösen), hat keinen Rückfallweg. Es ist nur im Administrationsmodus und mit einer eigenen Bestätigung zulässig, die Laufwerk und Inhalt nennt (D-C138, ADR 0018).

## 6. Funktionale Anforderungen

Die folgenden Anforderungen sind verbindliche Grundlage für Implementierung, Tests und Abnahme. MUSS ist zwingend, SOLL ist nur begründet abweichbar, KANN ist optional. Anforderungs-IDs bleiben über Versionen stabil.

### 6.1 Grundprinzipien und Onboarding

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-GEN-001 | Alle als unterstützt ausgewiesenen Administrationsaufgaben müssen vollständig über die Web-GUI ausführbar sein. | MUSS | Für jede Aufgabe existiert ein dokumentierter GUI-Pfad ohne Shell, YAML oder Dateiedit. |
| ORB-GEN-002 | Die Oberfläche muss aufgabenorientierte Begriffe verwenden und Linux-Interna standardmäßig ausblenden. | MUSS | Standardansichten zeigen Ziele, Zustand und Auswirkungen. |
| ORB-GEN-003 | Erweiterte Optionen müssen über Progressive Disclosure verfügbar sein. | MUSS | Erweiterte Felder erscheinen erst nach expliziter Auswahl. |
| ORB-GEN-004 | Oarfish muss Funktionen anhand real erkannter Capabilities aktivieren. | MUSS | Nicht verfügbare Hardware- oder Pluginfunktionen werden nicht als aktive Aktion gezeigt. |
| ORB-GEN-005 | Das Produkt muss vollständig ohne Container- oder AI-Plugin starten. | MUSS | Core-Dashboard, Anmeldung und Plugin Manager funktionieren. |
| ORB-GEN-006 | Die GUI muss Deutsch und Englisch vollständig unterstützen. Die Sprache folgt zunächst der Browsersprache und ist in den Einstellungen änderbar. | SOLL | UI-Texte stammen aus Übersetzungsressourcen; beide Sprachen haben dieselben Schlüssel und sind vollständig übersetzt. |
| ORB-ONB-001 | Der erste Start muss einen geführten Einrichtungsassistenten anbieten. | MUSS | Konto, Binding, Gerätename, erkannte Plattform und optionale Plugins werden in einem Ablauf gezeigt. |
| ORB-ONB-002 | Beim ersten Start muss ein lokales Administratorkonto eingerichtet werden. | MUSS | Ohne Kontoanlage ist kein normaler Verwaltungszugriff möglich. |
| ORB-ONB-003 | Oarfish muss standardmäßig auf Loopback und im lokalen Netz über HTTPS auf privaten Adressen lauschen; eine Installer-Option belässt Oarfish auf Loopback (D-C105). | MUSS | Keine öffentliche Bindung ohne bewusste Warnung und Freigabe. Der Installer schaltet den LAN-Zugriff über HTTPS standardmäßig ein; mit der Option bleibt Oarfish auf Loopback. Das Aus- und Einschalten in den Einstellungen erfolgt nach Anmeldung mit Bestätigung innerhalb weniger Minuten, sonst Rücknahme. |
| ORB-ONB-004 | Plugins dürfen nicht ungefragt installiert oder aktiviert werden. | MUSS | Jede Installation zeigt Paketquelle, Berechtigungen und Auswirkungen. |
| ORB-ONB-005 | AI-Funktionen müssen standardmäßig deaktiviert sein. | MUSS | Ohne Konfiguration erfolgt kein Provider-Aufruf. |
| ORB-ONB-006 | Der Gerätename (der Hostname des Systems) muss im Einrichtungsassistenten und in den Einstellungen geändert werden können (D-C137). | MUSS | Nur ein gültiger Name aus einem DNS-Label wird angenommen. Die Änderung braucht den Administrationsmodus und die Bestätigung innerhalb weniger Minuten, sonst stellt Oarfish den vorherigen Namen wieder her. Die Adressen des Geräts bleiben erreichbar, laufende Sitzungen bleiben bestehen, das Zertifikat nennt den neuen Namen. Kein Gerätename steht in Audit oder Logs. |
| ORB-ONB-007 | Das Oarfish-Konto muss mit einem Benutzer der Hardware verknüpft werden können: mit einem vorhandenen oder einem neu angelegten (D-C149, ADR 0021). | MUSS | Die Wahl steht im Einrichtungsassistenten und auf der Kontoseite; "Später" ist möglich. Ein neu angelegter Benutzer hat einen eigenen Ordner, kein Passwort und keine Systemrechte. Passwörter werden nicht abgeglichen. Oarfish löscht keinen Benutzer und keinen Benutzerordner. |

### 6.2 Board-, OS- und Capability-Erkennung

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-HW-001 | Oarfish muss Boardmodell, Hersteller, SoC-Familie, Architektur, OS und Kernel erkennen. | MUSS | Erkennung ist in API und GUI nachvollziehbar. |
| ORB-HW-002 | Hardwareerkennung und Betriebssystemerkennung müssen voneinander getrennt sein. | MUSS | Raspberry-Pi-Hardware wird unter Raspberry Pi OS und Ubuntu identisch klassifiziert. |
| ORB-HW-003 | Betriebssystemidentität muss primär aus `/etc/os-release` gelesen werden. | MUSS | ID, ID_LIKE, VERSION_ID und PRETTY_NAME werden getestet. |
| ORB-HW-004 | Funktionen müssen anhand realer Capabilities aktiviert werden. | MUSS | Fehlende Tools oder Backends erzeugen keinen fehlerhaften Aktionspfad. |
| ORB-HW-005 | Oarfish darf Benutzername `pi`, `/home/pi` oder ein bestimmtes Netzwerkbackend nicht voraussetzen. | MUSS | Tests mit abweichendem Benutzer und Backend bestehen. |
| ORB-HW-006 | Standard-Linux-Schnittstellen wie procfs, sysfs, hwmon, systemd und journald haben Vorrang. | MUSS | Pi-spezifische Tools sind nur optionale Enhancements. |
| ORB-HW-007 | Ein unbekanntes ARM64-System muss im Generic Mode starten. | MUSS | Core-Dashboard funktioniert, board-spezifische Aktionen fehlen. |
| ORB-HW-008 | Board- und SoC-Profile müssen schema-validiert und datenbasiert sein. | MUSS | Profile enthalten keine freien Shellkommandos. |
| ORB-HW-009 | Supportstatus und bekannte Einschränkungen müssen sichtbar sein. | MUSS | Verified, Compatible, Experimental oder Generic erscheint in der GUI. |
| ORB-HW-010 | Ubuntu Server LTS ARM64 muss als eigener OS-Adapter vorgesehen sein. | MUSS | Architekturtest bestätigt getrennte OS- und Hardwareinterfaces. |

### 6.3 Dashboard, Temperatur, Power und Performance

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-DASH-001 | Das Dashboard muss Hostname, Board, SoC, OS, Uptime, CPU, RAM, Storage und Netzwerk darstellen. | MUSS | Werte stammen vom realen Gerät und werden ohne Vollreload aktualisiert. |
| ORB-DASH-002 | Oarfish muss verfügbare Temperaturquellen anzeigen und sinnvoll benennen. | MUSS | Zero 2 W zeigt mindestens die SoC-Temperatur; weitere Boards werden nur nach Verifikation als unterstützt ausgewiesen. |
| ORB-DASH-003 | Oarfish muss CPU-Frequenz und Governor anzeigen, soweit vom Kernel bereitgestellt. | SOLL | Aktuelle und maximale Frequenz sind nachvollziehbar. |
| ORB-DASH-004 | Board-spezifische Throttling- oder Unterspannungswarnungen müssen angezeigt werden, wenn ein sicherer Adapter existiert. | SOLL | Pi-Warnstatus oder äquivalentes Board-Signal wird korrekt interpretiert. |
| ORB-DASH-005 | Der Systemzustand muss kritische, relevante und informative Hinweise priorisieren. | MUSS | Warnungen nennen Ursache, Auswirkung und nächsten Schritt. |
| ORB-DASH-006 | Metrikabfragen müssen adaptive Intervalle und keine hochfrequente Dauersammlung verwenden. Eine Hintergrundmessung für den Verlauf (Richtwert: etwa alle fünf Minuten, endgültig nach H1) ist nur zulässig, wenn der Administrator sie einschaltet. Die regelmäßigen Prüfungen des Plugins Überwachung (6.15) gelten mit dem Einschalten des Plugins als eingeschaltet im Sinne dieses Satzes; ein Metrikverlauf ist damit nicht eingeschaltet (D-C191). Der begrenzte Verlauf des Plugins Überwachung hat dafür einen eigenen Schalter, anfangs aus (ORB-MON-017, D-C198). | MUSS | Idle-CPU und Schreiblast bleiben innerhalb NFR-Budgets, auch mit eingeschalteter Hintergrundmessung gemessen. |
| ORB-DASH-007 | Oarfish muss laufende Plugins und Anwendungen zusammenfassen. | SOLL | Das Dashboard verlinkt direkt zu Plugin- oder Containerdetails. |
| ORB-DASH-008 | Die Oberfläche soll einen optionalen Verlauf von CPU-Auslastung, Arbeitsspeicher und Temperatur anzeigen können (Richtwert: die letzten 24 Stunden bei etwa fünf Minuten Auflösung; endgültige Werte nach H1 und Messung auf dem Referenzgerät). Die Hintergrundmessung ist standardmäßig aus. Nach dem MVP (D-C101). | SOLL | Ausgeschaltet findet keine Messung ohne Zuschauer statt; eingeschaltet bleiben Idle-CPU und Schreiblast innerhalb der NFR-Budgets (Messung auf dem Referenzgerät). |
| ORB-PWR-001 | Reboot und Shutdown müssen als bestätigungspflichtige GUI-Aktionen verfügbar sein. | MUSS | Aktion wird autorisiert und auditiert. |
| ORB-PWR-002 | Ein Neustart muss wartende Aktionen und verbundene Benutzer sichtbar machen. Verbundene Benutzer sind andere Oarfish-Sitzungen und offene Live-Ansichten; Anmeldesitzungen am Gerät werden nicht gezählt (D-C87). | SOLL | Bestätigungsdialog nennt mögliche Auswirkungen. |

### 6.4 Systemdienste, Journal, Prozesse und Updates

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-SVC-001 | systemd-Dienste müssen filterbar gelistet werden. | MUSS | Name, Status, Startmodus und Kurzbeschreibung sind sichtbar. |
| ORB-SVC-002 | Start, Stop und Neustart müssen mit Auswirkungsbeschreibung und Bestätigung möglich sein. | MUSS | Aktion wird autorisiert, protokolliert und verifiziert. Einmalige Aufgaben (Type=oneshot) und vorübergehend angelegte Dienste verwaltet Oarfish nicht; Vorlagen-Instanzen, die weder laufen noch fehlgeschlagen sind, bietet Oarfish nicht zum Starten an; die genauen Regeln stehen in ADR 0011 (D-C88). |
| ORB-SVC-003 | Kritische Systemdienste müssen besonders gekennzeichnet sein. | SOLL | Netzwerk, SSH, Oarfish und Containerengines zeigen zusätzliche Warnung. Dienste, die den Zugang zum Gerät trennen können (zum Beispiel SSH, Netzwerkpfad, `tailscaled` und der Name im lokalen Netz; die Liste steht in ADR 0011), lassen sich nur neu starten, nicht stoppen (D-C87, D-C88). |
| ORB-LOG-001 | Das Journal muss nach Zeit, Priorität, Unit und Freitext filterbar sein. | SOLL | Filter sind kombinierbar und Ergebnisse werden begrenzt nachgeladen. |
| ORB-LOG-002 | Loganzeige muss Secrets und definierte sensible Muster maskieren. Das gilt für jede Anzeige von Logs und Systemdateien. Namen und Beschreibungen von systemd-Units sind kein Log- oder Systemdateiinhalt; sie werden als begrenzter reiner Text angezeigt (D-C87). | MUSS | Testfälle decken Tokens, Keys und Passwörter ab. |
| ORB-PRC-001 | Oarfish muss Prozesse nach CPU und RAM anzeigen. | SOLL | PID, Benutzer, Prozessname, CPU und RAM werden dargestellt. |
| ORB-OSU-001 | APT-Updates müssen klassifiziert angezeigt werden, sofern die Anzeige ohne Programmaufruf und innerhalb des Speicherbudgets möglich ist. Die Prüfung im Geräte-Spike S1 ist erfolgt: Die Zahl verfügbarer Updates lässt sich ohne Programmaufruf nicht ableiten, daher wird die Anzeige zusammen mit den Operationen für OS-Updates im Entwurfsblock DB1 entworfen (D-C78, D-C103). | SOLL | Sicherheits- und reguläre Updates sind getrennt. |
| ORB-OSU-002 | OS- und Kernel-Updates müssen über die GUI mit Plan, Bestätigung und Ergebnisprüfung ausführbar sein. | MUSS | Pakete, Downloadgröße und Neustartbedarf erscheinen vor Ausführung. |
| ORB-OSU-003 | Kernel-, Bootloader- und Firmware-Updates dürfen nicht als generische Paketaktion behandelt werden. | MUSS | Board- oder OS-spezifische Risiken werden erkannt; unsichere Aktualisierung bleibt read-only. Ausnahme ist nur eine Kombination, die der Eigentümer ausdrücklich freigegeben hat (D-C173: Raspberry Pi Zero 2 W mit Raspberry Pi OS); dort steht vor dem Klick, dass es keinen Rückweg gibt. |

### 6.5 Storage, Bootmedium und Schreiblast

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-STO-001 | Dateisysteme, Mounts, Kapazität und Belegung müssen dargestellt werden. | MUSS | Gerät, Mountpoint, Typ, Gesamtgröße und Nutzung sind sichtbar. |
| ORB-STO-002 | Oarfish muss das wahrscheinlich aktive Boot- und Rootmedium identifizieren. | MUSS | microSD, eMMC, USB, SATA oder NVMe werden soweit erkennbar korrekt zugeordnet. |
| ORB-STO-003 | Removable Media und nicht persistente Mounts müssen markiert werden. | SOLL | Nutzer erkennt, welche Datenträger entfernt werden könnten. |
| ORB-STO-004 | Die GUI muss Hinweise auf geringe freie Kapazität und ungewöhnliche Schreiblast geben können. | SOLL | Schwellwerte sind dokumentiert und führen zu verständlicher Warnung. |
| ORB-STO-005 | Oarfish darf ohne explizite Freigabe keine Partitionierung oder Dateisystemerstellung durchführen. | MUSS | Formatieren und Anlegen eines Spiegels gibt es nur im Administrationsmodus und nach einem Dialog, der Laufwerk und Inhalt nennt. Tests weisen nach: Ein Laufwerk mit Inhalt wird ohne ausdrückliche Löschbestätigung auf der Root-Seite abgelehnt; ein Laufwerk, das sich zwischen Anzeige und Klick geändert hat, ebenso. Eine Aufteilung in mehrere Partitionen wird nicht angeboten. |
| ORB-STO-006 | Storage-Health wird nur angezeigt, wenn der zugrunde liegende Bus und das Tool verlässliche Daten liefern. | MUSS | Keine erfundenen SMART-Werte für microSD oder nicht unterstützte Medien. NVMe-Werte liest Oarfish ohne Zusatzprogramm; für SATA und USB kann das nötige Programm über die Oberfläche installiert werden (ADR 0018). |
| ORB-STO-007 | Eigene Logs und Konfigurationen müssen schreibarm und rotiert sein. | MUSS | Keine unbeschränkte lokale Historie und keine Metrikdatenbank. Ein Verlauf mit fester Obergrenze, der atomar ersetzt wird, ist zulässig. |
| ORB-STO-008 | Das Systemlaufwerk darf nie zum Einrichten angeboten und nie beschrieben werden. | MUSS | Tests weisen es nach für `/` auf SD-Karte, USB, NVMe, einem Spiegel und einem zugeordneten Gerät, für ein nicht bestimmbares `/` (dann wird kein Laufwerk angeboten) und für eine direkte Anfrage. |
| ORB-STO-009 | Ein über Oarfish eingehängtes Laufwerk wird nach einem Neustart wieder eingebunden. | MUSS | Ein fehlendes oder defektes Laufwerk verhindert weder den Systemstart noch den Start von Oarfish. |
| ORB-STO-010 | Ein Spiegel (RAID 1) aus mindestens zwei Laufwerken kann angelegt, überwacht, ergänzt und aufgelöst werden. | MUSS | Nach dem Ausfall eines Laufwerks bleiben die Daten erreichbar und eine Warnung erscheint; nach dem Ergänzen eines neuen Laufwerks ist der Spiegel wieder vollständig. Fehlt nur das Programm dafür, kann es über die Oberfläche installiert werden; fehlt die Unterstützung im Kernel, wird die Funktion nicht angeboten und der Grund genannt. |
| ORB-STO-011 | Die Laufwerksverwaltung muss mit den jeweils vorhandenen Laufwerken arbeiten, unabhängig von Art, Modell, Größe, Anzahl, Board und Distribution. | MUSS | Tests mit keinem, einem, zwei, gemischten und mehr als 16 Laufwerken (NVMe, SATA, USB, eMMC, weitere SD-Karte, virtuell) bestehen; kein Modell- oder Boardname entscheidet, was angeboten wird. |
| ORB-STO-012 | Vorhandene Dateisysteme können eingehängt und Laufwerke mit einem passenden Dateisystem formatiert werden. | MUSS | Ein vorhandenes ext4-, exFAT-, FAT-, NTFS-, Btrfs- oder XFS-Dateisystem wird ohne Änderung des Inhalts eingehängt, soweit der Kernel es unterstützt. Beim Formatieren werden nur Dateisysteme angeboten, die das System anlegen kann, mit einer Vorauswahl nach Art des Laufwerks. |

### 6.6 Netzwerk und Konnektivität

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-NET-001 | Interfaces, Adressen, Linkstatus, Standardroute und DNS müssen sichtbar sein. | MUSS | Aktueller Zustand wird ohne Konfigurationsänderung angezeigt, einschließlich Standardroute und DNS-Servern. |
| ORB-NET-002 | WLAN-Status und Signalstärke sollen angezeigt werden, soweit verfügbar. | SOLL | Zero 2 W zeigt SSID, Signal und Verbindungsstatus ohne Secrets. |
| ORB-NET-003 | Änderungen an primärer Konnektivität benötigen einen Rückfallmechanismus. | MUSS | Ohne sicheren Rückfall wird eine Änderung nicht angeboten. Eine Änderung, die den Zugang kosten kann, wird nach wenigen Minuten ohne Bestätigung auf der Hardware selbst zurückgenommen und übersteht vor der Bestätigung keinen Neustart (D-C171). |
| ORB-NET-004 | Remote-Zugriff ist kein Core-Zwang. | MUSS | Oarfish funktioniert lokal ohne Tailscale, VPN oder Cloudservice. |
| ORB-NET-005 | Plugins dürfen Netzwerkfunktionen nur mit expliziter Capability-Freigabe verändern. | MUSS | Berechtigungsdialog nennt Dienste, Routen und Firewallauswirkungen. |
| ORB-NET-006 | Die DNS-Server müssen zwischen automatisch und eigenen Adressen umgestellt werden können (D-C171). | MUSS | Nur gültige IP-Adressen. Ohne Bestätigung gilt wieder der vorherige Stand. |
| ORB-NET-007 | Ein weiteres WLAN muss hinterlegt und wieder entfernt werden können (D-C171). | MUSS | Die aktive Verbindung bleibt unverändert. Entfernen lassen sich nur von Oarfish hinterlegte Netze. Das WLAN-Passwort steht in keiner Antwort, keinem Audit, keinem Log und keiner Prozessliste. |
| ORB-NET-008 | Die IPv4-Adresse muss zwischen automatisch (DHCP) und fest umgestellt werden können (D-C171). | MUSS | Adresse, Präfix, Router und DNS werden geprüft. Die Änderung gilt erst nach Bestätigung über die neue Einstellung, sonst gilt wieder der vorherige Stand. |
| ORB-NET-009 | Wahlweise soll bei verbundenem Kabel das WLAN ausgeschaltet und ohne Kabelverbindung wieder eingeschaltet werden (D-C171). | SOLL | Standardmäßig aus. Fällt das Kabel weg, der Dienst aus oder startet die Hardware neu, ist das WLAN wieder an. |
| ORB-NET-010 | Der SSH-Zugang der Hardware muss auf der Seite Netzwerk angezeigt und ein- und ausgeschaltet werden können; die SSH-Schlüssel (ORB-AUTH-006) werden dort verwaltet (D-C171). | MUSS | Der Zustand bleibt nach einem Neustart. Einschalten verlangt im Administrationsmodus das Passwort erneut. Die Weboberfläche bleibt in jedem Zustand erreichbar. Fehlt der SSH-Server, installiert ihn das Einschalten aus den Paketquellen des Betriebssystems. |
| ORB-NET-011 | Die SSH-Anmeldung mit Passwort muss aus- und eingeschaltet werden können (D-C171). | MUSS | Ausschalten ist nur möglich, wenn der verknüpfte Benutzer einen SSH-Schlüssel hat. Nach einer Installation durch Oarfish ist die Passwortanmeldung aus; ohne Schlüssel muss sie bewusst eingeschaltet werden. Der wirksame Stand wird nach der Änderung vom SSH-Server abgefragt; weicht er ab, wird die Änderung zurückgenommen und der Grund genannt. |

### 6.7 Plugin-Plattform

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-PLG-001 | Plugins müssen ein versioniertes Manifest mit ID, Version, API-Kompatibilität, Berechtigungen, Plattformen und Abhängigkeiten besitzen. | MUSS | Inkompatible Plugins werden nicht aktiviert. |
| ORB-PLG-002 | Plugins müssen benötigte Capabilities explizit deklarieren. | MUSS | Installation zeigt jede Capability und erfordert Bestätigung. |
| ORB-PLG-003 | Plugins können Navigation, Dashboard, Detailansichten und Workflows beitragen. | MUSS | Mindestens Tailscale und Container Plugin registrieren sichtbare Beiträge. |
| ORB-PLG-004 | Installieren, Aktivieren, Deaktivieren, Aktualisieren und Entfernen müssen GUI-gesteuert sein. | MUSS | Lifecycle benötigt keine Dateibearbeitung. |
| ORB-PLG-005 | Drittcode darf nicht ungeprüft im privilegierten Core laufen. | MUSS | MVP nutzt First-Party-Plugins; externe Plugins bleiben deaktiviert. |
| ORB-PLG-006 | Pluginzustand darf den Core-Start nicht blockieren. | MUSS | Fehlerhaftes Plugin wird isoliert deaktiviert und sichtbar gemeldet. |
| ORB-PLG-007 | Plugins müssen Board-, OS- und Architekturkompatibilität deklarieren. | MUSS | Tailscale- oder Containerplugin wird nur auf unterstützten Plattformen angeboten. |
| ORB-PLG-008 | Pluginupdates müssen atomar und rollbackfähig sein. | SOLL | Fehlerhaftes Update reaktiviert vorherige Version. |
| ORB-PLG-009 | Ein öffentliches Marketplace-Versprechen ist nicht Bestandteil des MVP. | MUSS | UI zeigt ausschließlich real verfügbare First-Party-Plugins. |
| ORB-PLG-010 | Plugin-SDK, Manifest-Schema und Beispielplugin müssen dokumentiert sein. | SOLL | Beispiel lässt sich automatisiert bauen und testen. |
| ORB-PLG-011 | Oarfish und seine Plugins müssen vorhandene Einrichtungen des Hosts vor einer Aktion erkennen und anzeigen und dürfen eine fremde Einrichtung nie stillschweigend übernehmen, ändern oder entfernen (D-C121, ADR 0015 P10). | MUSS | Jedes betroffene Objekt zeigt einen der Zustände nicht vorhanden, fremd, fremd und gesteuert, von Oarfish eingerichtet oder außerhalb geändert; eine fremde Einrichtung wird erst nach einem Dialog gesteuert, der sie benennt, und nie entfernt oder umkonfiguriert; Konflikte werden vor der Änderung mit typisiertem Code abgelehnt. |
| ORB-PLG-012 | Plugins fügen sich nur über die Erweiterungspunkte und Bausteine von `docs/PLUGIN_CONTRACT.md` ein und ersetzen keine Core-Funktion (D-C121). | MUSS | Kein Plugin bringt eigene Skripte, Styles oder HTML in die Oberfläche; Anmeldung, Administrationsmodus, Update, LAN-, Zertifikats- und Sicherheitseinstellungen und ihre Dialoge werden nie ersetzt, überlagert oder nachgeahmt; die Core-Funktion bleibt erreichbar, auch wenn ein Plugin ausfällt. |

### 6.8 First-Party-Plugin Tailscale

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-TS-001 | Tailscale muss als optionales Plugin implementiert werden. | MUSS | Core startet und funktioniert ohne Plugin oder `tailscaled`. |
| ORB-TS-002 | Das Plugin muss Installation, vorhandene Installation und Version unterscheiden. | MUSS | GUI zeigt „nicht installiert“, „installiert“ oder „Update verfügbar“. |
| ORB-TS-003 | Eine Installation darf nur nach expliziter Freigabe und aus einer dokumentierten Paketquelle erfolgen. | MUSS | Paketquelle, Pakete und Dienständerungen sind vorab sichtbar. |
| ORB-TS-004 | Die Anmeldung muss über einen sicheren browser- oder device-basierten Flow erfolgen. | MUSS | Kein dauerhaft gespeicherter Klartext-Auth-Key ist erforderlich. |
| ORB-TS-005 | Plugin muss Node-Status, Tailnet-Name, Tailscale-Adressen und Verbindungszustand anzeigen. | MUSS | Daten stammen vom lokalen Tailscale-Dienst. |
| ORB-TS-006 | Aktivieren, Deaktivieren und Abmelden müssen GUI-gesteuert sein. | MUSS | Ergebnis wird verifiziert und auditiert. |
| ORB-TS-007 | Subnet-Router, Exit Node und Tailscale SSH sind nicht automatisch aktiviert. | MUSS | Erweiterte Funktionen benötigen separate Freigabe und sind im MVP KANN. |
| ORB-TS-008 | Deinstallation muss klar zwischen Plugin und Tailscale-Systempaket unterscheiden. | MUSS | Nutzer kann Plugin entfernen, ohne Tailscale ungefragt zu deinstallieren. |
| ORB-TS-009 | Tailscale darf nicht die einzige Oarfish-Authentifizierung ersetzen. | MUSS | Lokales Oarfish-Konto bleibt erforderlich. |
| ORB-TS-010 | Installation, Self-Update und Recovery dürfen nicht vom installierten Oarfish-Tailscale-Plugin abhängen. | MUSS | Bootstrap, Update und Pluginreparatur bleiben ohne Plugin möglich. |

### 6.9 First-Party-Plugin Containers

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-CNT-001 | Das Containerplugin muss Docker und Podman unabhängig erkennen. | MUSS | Es funktioniert mit einer, beiden oder keiner Engine. |
| ORB-CNT-002 | Beide Engines werden in einer gemeinsamen Anwendungsansicht dargestellt, ohne Semantik zu verfälschen. | MUSS | Engine-Herkunft und Einschränkungen bleiben sichtbar. |
| ORB-CNT-003 | Containerdetails müssen Image, Ports, Volumes, Netzwerke, Health, Ressourcen und Restart-Informationen anzeigen. | MUSS | Verfügbare Engine-Daten sind strukturiert sichtbar. |
| ORB-CNT-004 | Logs und Live-Ressourcenwerte müssen in der GUI verfügbar sein. | MUSS | Begrenzte Logs und ressourcenschonende Live-Daten funktionieren. |
| ORB-CNT-005 | Start, Stop und Neustart müssen bestätigt, autorisiert, protokolliert und verifiziert werden. | MUSS | Status wird nach Aktion erneut gelesen. |
| ORB-CNT-006 | Oarfish darf Socket-Berechtigungen nicht automatisch lockern. | MUSS | Kein automatisches chmod oder pauschales Gruppenmitglied. |
| ORB-CNT-007 | Ein GUI-Assistent muss mindestens eine getestete Anwendungsvorlage bereitstellen. | MUSS | Vorlage kann ohne manuelle Konfigurationsdatei deployed werden. |
| ORB-CNT-008 | Der Assistent muss Ressourcenlimits für kleine SBCs berücksichtigen. | MUSS | Warnung bei offensichtlich ungeeigneter RAM- oder Architekturanforderung. |
| ORB-CNT-009 | Image-Architektur muss vor Deployment gegen Hostarchitektur geprüft werden. | MUSS | Nicht passendes Image wird blockiert oder klar als emuliert markiert. |
| ORB-CNT-010 | Docker Compose und Podman Quadlet bleiben getrennte zukünftige Backends. | SOLL | Keine erzwungene 1:1-Konvertierung. |
| ORB-CNT-011 | Das Plugin darf keine Engine ungefragt installieren. | MUSS | Installation ist eigener, explizit bestätigter Workflow. |
| ORB-CNT-012 | Die angebotenen Apps stehen in einer App-Liste, die der Eigentümer offline signiert und die Oarfish unabhängig vom Release abholt (ADR 0023 A). | MUSS | Eine neue Liste bringt eine neue App-Version ohne Oarfish-Release; eine gefälschte, beschädigte oder ältere Liste wird abgelehnt; eine Liste kann keine Rechte erweitern und keine laufende App stoppen. |
| ORB-CNT-013 | Jede App lässt sich einzeln per Knopf aktualisieren und kehrt bei einem Fehler mit ihren Einstellungen zur vorigen Version zurück. Automatisch aktualisiert wird nur als ausdrückliches Opt-in je App und nur aus der signierten App-Liste (6.15, ORB-MON-013 bis ORB-MON-015, D-C192). | MUSS | Eine absichtlich fehlerhafte Version führt von selbst zur alten Version mit ihren Daten zurück; ohne Platz für die Kopie wird nicht aktualisiert; nichts geschieht ohne Klick oder gespeicherte Einwilligung je App (D-C192). |
| ORB-CNT-014 | Das Zeichen „Verified“ einer App nennt App-Version, Hardware und Betriebssystem und wird nur nach einem Test auf echter Hardware vergeben; es ist unabhängig von der Supportstufe der Hardware (3.6). | MUSS | Zu jedem Zeichen gibt es eine Nachweisdatei nach ADR 0023 C; auf anderer Hardware steht „Auf dieser Hardware nicht geprüft“. |
| ORB-CNT-015 | Eigene Container lassen sich aus einem frei gewählten Image anlegen, über eine Maske mit typisierten, geprüften Feldern. Sie sind immer als „Nicht geprüft“ gekennzeichnet. | MUSS | Ein öffentliches Image aus zwei verschiedenen Registries läuft; Architektur und Größe werden vor dem Download geprüft. |
| ORB-CNT-016 | Eigene Container erhalten nie privilegierten Modus, Host-Netzwerk, Geräte, zusätzliche Capabilities, Engine-Sockets, Ordner des Systems oder anderer Apps oder ganze Laufwerke; vorhandene Ordner auf eingebundenen Laufwerken bekommen sie nur durch Auswahl der Person, standardmäßig nur lesend; sie laufen nie in einer Engine mit Root-Rechten. | MUSS | Für jeden Punkt gibt es einen Test, der die Ablehnung zeigt. |
| ORB-CNT-017 | Zugangsdaten einer Registry liegen nur in einer Datei, die nur root lesen kann; sie werden nie angezeigt, nie zurückgegeben und nie protokolliert und stehen der Engine nur während Prüfung und Download zur Verfügung. | MUSS | Eine Suche nach einem eindeutigen Test-Token in Audit, Betriebsprotokoll, Journal, Ordner des Engine-Benutzers und Seite findet es nicht. |
| ORB-CNT-018 | Bei der Ersteinrichtung von LibreChat fragt das Plugin Benutzername, E-Mail-Adresse und Passwort ab. Nur bei einer leeren Benutzerdatenbank legt es das erste Administratorkonto an; vorhandene Konten bleiben unverändert. Die öffentliche Registrierung ist ab dem ersten Start und nach jedem Update deaktiviert. Update, manueller Rückweg und Wiederanlauf einer Bestandsinstallation ohne Konto werden vor dem Herunterladen, Entfernen oder Kopieren mit `account_required` abgelehnt. | MUSS | Dialog- und Worker-Tests zeigen die Pflichtfelder, das Ausbleiben einer zweiten Kontoerstellung, `ALLOW_REGISTRATION=false`, die Ablehnung leerer Bestände und dass Namenskollisionen keine fremden Container löschen; das Passwort steht weder in Argumenten noch in `app.env`, Audit oder Journal. Der echte Ablauf ist auf der Ubuntu-Karte beziehungsweise unterstützter Hardware mit ausreichend Speicher zu prüfen; die Zero 2 W ist nach ADR 0019 A25 wegen des Speicherbedarfs ausgenommen. |
| ORB-CNT-019 | Jede App der Liste hat eigene Einstellungen in der GUI: Port, Speichergrenze, Loggröße freie Umgebungsvariablen und bis zu vier vorhandene Ordner eines Laufwerks, standardmäßig nur lesend. Von Oarfish gesetzte Werte sind gesperrt, geheime Werte werden nie angezeigt. Bei einem Fehler gelten wieder die vorigen Werte, die Daten bleiben. | MUSS | Apps der Liste, auch mit mehreren Containern; SafeBucket zusätzlich mit Adresse. Eigene Container über dieselbe Maske wie beim Anlegen; Image und Name bleiben (D-C205). Vorhandene Ordner verdecken nie die Ordner der App (D-C208). Das Backup sichert diese Werte mit (D-C206, ORB-BAK-001). |

### 6.10 First-Party-Plugin Oarfish Assist

Nach dem MVP (D-C143): Die Anforderungen dieses Abschnitts gelten unverändert, ihre Abnahme ist nicht Teil des MVP.

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-AI-001 | Oarfish Assist muss vollständig deaktivierbar sein. | MUSS | Deaktivierung beendet Provider-Aufrufe und Hintergrundkommunikation. |
| ORB-AI-002 | Providerabstraktion muss Cloud-Modelle und lokale OpenAI-kompatible Endpunkte unterstützen. | MUSS | Mindestens ein Remote- und ein lokaler Endpoint sind konfigurierbar. |
| ORB-AI-003 | Provider, Endpoint, Modell und Zugangsdaten müssen über die GUI konfigurierbar sein. | MUSS | Verbindungstest benötigt keine manuelle Dateiänderung. |
| ORB-AI-004 | Zugangsdaten müssen serverseitig geschützt und in UI sowie Logs maskiert werden. | MUSS | Schlüssel sind nach Speicherung nicht im Klartext abrufbar. |
| ORB-AI-005 | Das Modell darf nur typisierte Oarfish-Tools aufrufen. | MUSS | Es existiert kein generisches Shell- oder Root-Tool. |
| ORB-AI-006 | Lesezugriff, Diagnose, Vorschlag, Freigabe, Ausführung und Verifikation müssen getrennt sein. | MUSS | Write-Tools sind ohne Freigabe technisch gesperrt. |
| ORB-AI-007 | Hostdaten dürfen nur nach transparenter Zustimmung an externe Provider gesendet werden. | MUSS | GUI zeigt Datenkategorien und Zielprovider. |
| ORB-AI-008 | Secrets müssen vor Modellaufrufen entfernt werden. | MUSS | Automatisierte Redaction-Tests bestehen. |
| ORB-AI-009 | Logs und externe Texte gelten als untrusted content. | MUSS | Prompt-Injection kann keine Tool-Policy erweitern. |
| ORB-AI-010 | Antworten müssen verwendete Hostquellen nennen und Fakten von Vermutungen trennen. | SOLL | Antwort verweist auf Messwerte, Units oder Logs. |
| ORB-AI-011 | Lokale Inferenz darf nicht auf dem Zero 2 W vorausgesetzt werden. | MUSS | Lokales Modell läuft auf separatem Rechner oder stärkerem Gerät. |
| ORB-AI-012 | MVP-Funktionalität ist read-only. | MUSS | AI kann keine reale Zustandsänderung ausführen. |

### 6.11 Authentifizierung, Sicherheit und Audit

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-AUTH-001 | Das MVP muss ein lokales Administratorkonto unterstützen. | MUSS | Anmeldung, Abmeldung und Passwortänderung funktionieren. |
| ORB-AUTH-002 | Sitzungen müssen serverseitig invalidierbar und durch sichere Cookies geschützt sein. | MUSS | HttpOnly, SameSite und angemessene Lebensdauer sind umgesetzt. |
| ORB-AUTH-003 | Anmeldeversuche müssen rate-limitiert werden. | MUSS | Wiederholte Fehlversuche führen zu zeitlicher Begrenzung. |
| ORB-AUTH-004 | Das Konto muss sich mit einem zweiten Faktor schützen lassen: ein Einmalcode aus einer Authenticator-App (TOTP), ohne externen Dienst. Standardmäßig aus (D-C148, ADR 0024). | MUSS | Einschalten mit QR-Code und bestätigendem Code; die Anmeldung verlangt dann Passwort und Code; ein Code gilt nur einmal; Fehlversuche sind rate-limitiert. |
| ORB-AUTH-005 | Der Verlust des Handys darf nicht aussperren. | MUSS | Einmal-Wiederherstellungscodes funktionieren je einmal; ein dokumentierter Weg auf der Hardware schaltet den zweiten Faktor ab, ohne das Konto zu löschen. |
| ORB-AUTH-006 | Die SSH-Schlüssel des verknüpften Benutzers müssen in der GUI angezeigt, hinzugefügt und entfernt werden können (D-C149, ADR 0021). | MUSS | Nur im Administrationsmodus und nur öffentliche Schlüssel; private Schlüssel werden abgelehnt. Bei einem Benutzer, der root werden kann, prüft der Broker beim Hinzufügen zusätzlich das Passwort, und die Oberfläche warnt. Name und Schlüssel stehen weder im Audit noch in Logs. |
| ORB-AUTH-007 | Nach einem Code darf der Browser auf Wunsch 30 Tage als vertraut gelten; dort genügt dann das Passwort (D-C165, ADR 0024 T12). | SOLL | Nicht vorausgewählt; das Passwort wird weiter verlangt; vertraute Browser sind sichtbar und entfernbar; Passwortänderung und Abschalten des zweiten Faktors beenden jedes Vertrauen. |
| ORB-SEC-001 | Core und Webprozess müssen unprivilegiert laufen. | MUSS | Dedizierter Benutzer ohne Login-Shell und ohne pauschale sudo-Rechte. |
| ORB-SEC-002 | Privilegierte Operationen müssen über einen eng begrenzten Broker erfolgen. | MUSS | Nur definierte, typisierte, validierte und auditierte Operationen eines privilegierten Systemdienstes sind verfügbar; der Katalog wächst ohne Installer-Lauf (D-C101). |
| ORB-SEC-003 | Der Broker muss Board- und Plugin-Capabilities prüfen. | MUSS | Nicht freigegebene Operationen werden technisch abgelehnt. |
| ORB-SEC-004 | Zustandsändernde Webanfragen müssen gegen CSRF und unerlaubte Herkunft geschützt sein. | MUSS | Sicherheitstests bestehen. |
| ORB-SEC-005 | Konfigurations- und Secret-Dateien müssen restriktive Rechte verwenden. | MUSS | Dateien sind maximal 0600 oder begründet enger freigegeben. |
| ORB-SEC-006 | Administrative Aktionen müssen auditiert werden. | MUSS | Zeit, Benutzer, Plugin, Aktion, Ziel, Ergebnis und Korrelations-ID sind vorhanden. |
| ORB-SEC-007 | Audit und Logs dürfen keine Secrets enthalten. | MUSS | Redaction-Tests bestehen. |
| ORB-SEC-008 | Drittanbieter-GitHub-Actions müssen auf unveränderliche Commit-SHAs gepinnt werden. | MUSS | Workflow-Review findet keine unversionierten produktiven Actions. |
| ORB-SEC-009 | Abhängigkeiten und Artefakte müssen automatisiert geprüft werden. | SOLL | Go-, npm-, SBOM- und Vulnerability-Checks laufen in CI. |
| ORB-SEC-010 | Oarfish darf nicht automatisch einen öffentlichen Managementport öffnen. | MUSS | Öffentliche Bindung erfordert explizite Konfiguration und Warnung. Der Installer schaltet den LAN-Zugriff über HTTPS standardmäßig ein; eine Installer-Option belässt Oarfish auf Loopback (D-C105). Das Aus- und Einschalten in der GUI erfolgt nach Anmeldung mit Bestätigung innerhalb weniger Minuten, sonst Rücknahme (D-C101 Punkt 4); die Einzelheiten folgen aus D-D10. |
| ORB-SEC-011 | Bei einer Bindung an eine Adresse außerhalb von Loopback bedient Oarfish ausschließlich HTTPS. Der Fingerabdruck des Zertifikats ist in der Installer-Ausgabe und in den Einstellungen sichtbar. | MUSS | Ein Start mit nicht-lokaler Adresse ohne TLS schlägt fehl; der Fingerabdruck ist an beiden Stellen sichtbar. Wann eine Bindung außerhalb von Loopback besteht, regelt ORB-SEC-010. |
| ORB-SEC-012 | Eine Root-Aktion erfordert eine angemeldete Sitzung und den Administrationsmodus: Nach einmaliger Eingabe des Passworts sind Root-Aktionen für eine einstellbare Dauer ohne erneute Abfrage möglich (5 bis 60 Minuten oder bis zum Abmelden, Standard 15 Minuten; D-C155); Änderungen an Netzwerk- oder Zertifikatseinstellungen brauchen zusätzlich die Bestätigung innerhalb weniger Minuten (D-C105). Eine Abfrage ohne Argumente, die nur einen Zustand meldet, ist keine Root-Aktion und braucht nur die Sitzung (D-C108, ADR 0014). Das Lesen in Files (Listen, Ansehen und Herunterladen innerhalb der festen Wurzeln, 6.13) braucht ebenfalls nur die Sitzung (D-C136). Ebenso das Lesen der Journal-Ansicht (ORB-LOG-001) mit festen Filtern und maskierter Ausgabe (ORB-LOG-002; D-C166, ADR 0027). Kein generischer privilegierter Shell-Executor; ein Assistenz-Plugin erhält nie Root-Rechte. | MUSS | Sicherheitstests weisen Aktionen ohne Sitzung, ohne Administrationsmodus bzw. ohne Bestätigung ab. |
| ORB-SEC-011 | Bei einer Bindung an eine Adresse außerhalb von Loopback bedient Oarfish ausschließlich HTTPS. Der Fingerabdruck des Zertifikats ist in der Installer-Ausgabe und in den Einstellungen sichtbar. Reines HTTP auf dem HTTPS-Port wird auf HTTPS weitergeleitet; ausgeliefert wird darüber nur das öffentliche Zertifikat der eigenen Zertifizierungsstelle, solange sie eingeschaltet ist (D-C167). | MUSS | Ein Start mit nicht-lokaler Adresse ohne TLS schlägt fehl; der Fingerabdruck ist an beiden Stellen sichtbar. Wann eine Bindung außerhalb von Loopback besteht, regelt ORB-SEC-010. |
| ORB-SEC-012 | Eine Root-Aktion erfordert eine angemeldete Sitzung und den Administrationsmodus: Nach einmaliger Eingabe des Passworts sind Root-Aktionen für eine einstellbare Dauer ohne erneute Abfrage möglich (5 bis 60 Minuten oder bis zum Abmelden, Standard 15 Minuten; D-C155); Änderungen an Netzwerk- oder Zertifikatseinstellungen brauchen zusätzlich die Bestätigung innerhalb weniger Minuten (D-C105). Eine Abfrage ohne Argumente, die nur einen Zustand meldet, ist keine Root-Aktion und braucht nur die Sitzung (D-C108, ADR 0014). Das Lesen in Files (Listen, Ansehen und Herunterladen innerhalb der festen Wurzeln, 6.13) braucht ebenfalls nur die Sitzung (D-C136). Kein generischer privilegierter Shell-Executor; ein Assistenz-Plugin erhält nie Root-Rechte. | MUSS | Sicherheitstests weisen Aktionen ohne Sitzung, ohne Administrationsmodus bzw. ohne Bestätigung ab. |

### 6.12 GitHub Actions, Releases, Installation und Self-Update

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-CICD-001 | Pull Requests müssen Linting, Unit-Tests, Frontend-Checks und ARM64-Build ausführen. | MUSS | PR-Pipeline ist reproduzierbar grün. |
| ORB-CICD-002 | Builds müssen auf GitHub-hosted Runnern oder lokal auf dem MacBook erfolgen. | MUSS | Auf dem SBC sind keine Buildtools oder Runner installiert. |
| ORB-CICD-003 | Frontend muss gebaut und in ein Go-Binary eingebettet werden. | MUSS | Zielgerät benötigt kein Node.js. |
| ORB-CICD-004 | CI muss mindestens `linux/arm64` erzeugen. | MUSS | Artefakt startet in ARM64-Smoke-Test oder Fixture. |
| ORB-CICD-005 | GitHub Actions darf nicht direkt auf den Pi deployen. | MUSS | Kein SSH-Key, Pi-Host oder Tailscale-Deploypfad im Workflow. |
| ORB-REL-001 | Ein versionierter Tag muss einen Release-Workflow auslösen können. | MUSS | Release enthält Binary, Manifest, Checksums und Signatur. |
| ORB-REL-002 | Release-Artefakte müssen Commit, Version, Architektur, Mindestanforderungen und SHA-256 ausweisen. | MUSS | Manifest ist maschinenlesbar und geprüft. Im MVP prüft der Updater Architektur, Betriebssystem, Libc, die Mindestversion der installierten Version (`requirements.min_installed_version`) und das Protokoll des Update Helpers (`requirements.helper_protocol`); Kernel- und Speicherminima folgen nach einer Messung (ADR 0010). |
| ORB-REL-003 | Release-Artefakte müssen kryptografisch signiert werden. | MUSS | Installer und Updater lehnen ungültige Signaturen ab. |
| ORB-INS-001 | Erstinstallation muss über ein kleines, lesbares Installationsskript möglich sein. | MUSS | Frisches Raspberry Pi OS Lite 64-bit wird erfolgreich eingerichtet. |
| ORB-INS-002 | Installer muss OS, Architektur, systemd, freien Speicher und benötigte Basistools prüfen. | MUSS | Ungeeignete Systeme werden ohne Teilerfolg abgelehnt. |
| ORB-INS-003 | Installer muss einen dedizierten Systembenutzer, Verzeichnisse und systemd-Unit anlegen. | MUSS | Dienst läuft unprivilegiert und startet nach Reboot. |
| ORB-INS-004 | Installer muss Release und Signatur vor Aktivierung prüfen. | MUSS | Manipuliertes Paket wird nicht installiert. |
| ORB-UPD-001 | Oarfish muss neue Releases über GitHub Releases erkennen können. | MUSS | GUI zeigt installierte und verfügbare Version. Ein Update-Hinweis beim Aufruf der Oberfläche prüft höchstens einmal je 24 Stunden, nur mit gültiger Sitzung und ohne Timer, solange das Plugin Überwachung (6.15) ausgeschaltet ist; mit aktivem Plugin läuft die Prüfung zusätzlich nach dessen Zeitplan (D-C191, ADR 0031), installieren bleibt ein Klick (ORB-UPD-002); die Oberfläche zeigt ihn erst, wenn ein für den Benutzer sichtbarer Ausschalter existiert (ADR 0010, A11.1, D-C68). |
| ORB-UPD-002 | Update muss durch den Administrator in der GUI bestätigt werden. | MUSS | Kein automatisches Upgrade ohne Policy und Freigabe im MVP. |
| ORB-UPD-003 | Update muss in ein Staging- und danach versioniertes Release-Verzeichnis installieren. | MUSS | Aktive Version bleibt bis zur finalen Aktivierung unverändert. |
| ORB-UPD-004 | Aktivierung muss atomar über den `current`-Symlink erfolgen. | MUSS | Kein halb aktualisierter Zustand. |
| ORB-UPD-005 | Nach Aktivierung müssen Dienst und Health-Endpunkte geprüft werden. | MUSS | Update gilt nur bei erfolgreichem Healthcheck als erfolgreich. |
| ORB-UPD-006 | Bei Fehler muss automatisch zur vorherigen gesunden Version zurückgerollt werden. | MUSS | Rollback-Test besteht. |
| ORB-UPD-007 | Der privilegierte Update Helper darf nur Oarfish-Releases verwalten. | MUSS | Kein generischer Shell- oder Paketmanagerzugriff. |
| ORB-UPD-008 | Tailscale darf für Installation, Release-Erkennung oder Update nicht erforderlich sein. | MUSS | Vollständiger Test ohne Tailscale besteht. |
| ORB-UPD-009 | Der Administrator muss den Updatekanal in der GUI wählen können: stable, preview (Beta) oder dev. | MUSS | Die Wahl braucht den Administrationsmodus und wird protokolliert. Ein Gerät im Kanal stable oder preview bekommt kein dev-Release angeboten. Ein Kanalwechsel installiert nie eine ältere Version (D-C175). |

### 6.13 Files

Files ist ein Dateimanager mit zwei Fenstern auf festen Wurzeln (ADR 0017, D-C136). Files ist ein Plugin des Release und nach Installation und Update ausgeschaltet (D-C158). Die Wurzeln des ersten Release sind `/home`, `/media`, `/mnt` und `/srv`. Mit der Anmeldung liest Files nur (Listen, Ansehen, Herunterladen); im Administrationsmodus kommen Ordner anlegen, Umbenennen, Verschieben, Kopieren, Löschen und Hochladen dazu. Dateiinhalte werden nicht maskiert. Das Lesen wird im Schritt F2 gebaut, alles Weitere im Schritt F3 (D-C144): Ändern, Papierkorb, Bearbeiten von Textdateien, Packen, Rechte und Netzwerkfreigaben.

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-FIL-001 | Files zeigt Verzeichnisse und Dateien nur aus einer festen, vom Release vorgegebenen Liste von Wurzeln; ohne Administrationsmodus nur lesend. | MUSS | Die Liste der Wurzeln ist einkompiliert (`home`, `media`, `mnt`, `srv`; ADR 0017 F-1). Eine Anfrage nennt eine Wurzel-Kennung und einen relativen Pfad; eine unbekannte Kennung und ein absoluter Pfad werden abgelehnt. Ohne Administrationsmodus zeigt die Oberfläche kein Bedienelement zum Ändern. Eine fehlende Wurzel erscheint nicht. |
| ORB-FIL-002 | Eine feste Sperrliste (unter anderem `/etc`, `/usr`, `/boot`, `/opt/oarfish`, `/var/lib/oarfish*`, Secrets, `/proc`, `/sys`, `/dev`) ist nie lesbar oder schreibbar. | MUSS | Tests weisen nach: Die Sperrliste und die Namensregeln für Secrets (Schlüssel-Ordner und Namensliste, ADR 0017 F-2 und R1.3) gelten auf der Root-Seite für jede Operation und jedes Pfadelement; ein gesperrter Eintrag wird weder gelistet noch gelesen noch geändert, auch nicht über einen Mount oder Bind-Mount; Gerätedateien, Sockets und FIFOs werden nie geöffnet. |
| ORB-FIL-003 | Pfade werden kanonisiert; kein Verlassen einer Wurzel, auch nicht über Symlinks. | MUSS | Tests weisen nach: `..`, absolute Pfade, Symlinks, Mount-Übergänge außerhalb der Mount-Regel und ein Austausch während des Zugriffs führen nie aus der Wurzel; Symlinks werden gelistet, aber nie verfolgt; Namen mit Steuerzeichen oder ungültigem UTF-8 werden abgelehnt (ADR 0017 F-3). Das gilt für Quelle und Ziel jeder Operation. |
| ORB-FIL-004 | Jeder Zugriff geschieht über eine typisierte, auditierte Operation; Übertragungen werden gestreamt und nach Größe begrenzt. Dateiinhalte werden nicht maskiert (D-C136). | MUSS | Listen, Ansehen und Herunterladen sind Operationen des Katalogs und brauchen die Sitzung. Jeder Zugriff steht im Audit mit Operation, Wurzel, Ergebnis und Korrelations-ID, ohne Pfad und ohne Namen; Listen- und Ansichtszugriffe dürfen je Wurzel und Minute zu einem Eintrag mit Anzahl zusammengefasst werden, jeder Download und jede ändernde Operation hat einen eigenen Eintrag. Grenzen: 1 MiB für die Ansicht, 1 GiB und 30 Minuten je Download, 200 Einträge je Antwort; kein Prozess hält mehr als einen Teil von 64 KiB. |
| ORB-FIL-005 | Wurzeln, die zu einem Plugin gehören, erscheinen nur bei aktivem Plugin. | SOLL | Eine Wurzel mit Plugin-Kennung wird nur gelistet und nur bedient, solange das Plugin aktiv ist; ein Test mit einer Testtabelle weist beide Fälle nach. Das erste Release enthält keine Plugin-Wurzel. |
| ORB-FIL-006 | Ändernde Funktionen (Ordner anlegen, Umbenennen, Verschieben, Kopieren, Löschen, Hochladen, Bearbeiten von Textdateien, Verknüpfung anlegen, Packen, Entpacken, Rechte eigener Einträge ändern) gibt es nur im Administrationsmodus und nur innerhalb der Wurzeln. Sie laufen nie als root, sondern mit den Rechten des Besitzers des Zielordners. Versteckte Einträge (Name beginnt mit einem Punkt) können mit einem Schalter angezeigt und gelesen, aber nie geändert werden. | MUSS | Sicherheitstests weisen nach: ohne Administrationsmodus wird jede ändernde Operation abgelehnt; ein Ordner, der root gehört, ein versteckter und ein gesperrter Eintrag werden nie geändert; nichts wird ohne zweite Bestätigung überschrieben; Löschen und Überschreiben nennen die Anzahl der Einträge. Die Operationen stehen in ADR 0017 A3 und A3.14 (D-C144); der Besitzer eines Eintrags wird nie geändert. |
| ORB-FIL-007 | Löschen verschiebt in einen Papierkorb auf demselben Dateisystem; seine Größe ist ein einstellbarer Prozentsatz des Speichers (Vorgabe 5 %, 0 schaltet ihn aus). | MUSS | Tests weisen nach: ein Eintrag, der unter die Grenze passt, ist wiederherstellbar; bei Überschreitung werden die ältesten Einträge entfernt, mindestens 256 MiB bleiben frei; ein Eintrag, der nicht passt, wird erst nach einer zweiten Bestätigung endgültig gelöscht; der Papierkorb ist nur über seine Operationen erreichbar (ADR 0017 A3.5). |
| ORB-FIL-008 | Netzwerkfreigaben (SMB und NFS Version 4) anderer Rechner werden im Administrationsmodus vom Broker unter `/mnt/<Name>` eingehängt und in Files wie ein Laufwerk genutzt. Es werden nur Adressen privater Bereiche zugelassen, SMB 1 gibt es nie. | MUSS | Tests weisen nach: öffentliche Adressen, Loopback und die eigene Adresse werden abgelehnt (`share_host_not_allowed`); die Einhängung ist `nodev`, `nosuid`, `noexec`; ein Eintrag ist nur durch Oarfish änderbar, wenn Oarfish ihn angelegt hat (ADR 0020 N-3, N-4). |
| ORB-FIL-009 | Das Kennwort einer Freigabe liegt nur in einer Datei, die nur root lesen kann; es wird nie angezeigt, nie zurückgegeben und nie protokolliert. | MUSS | Eine Suche nach einem eindeutigen Test-Kennwort in Audit, Betriebsprotokoll, Ergebnisdateien, Journal und Seite findet es nicht (ADR 0020 N-6). |
| ORB-FIL-010 | Eine nicht erreichbare Freigabe hält weder den Systemstart noch Files auf. | MUSS | Mit ausgeschaltetem Server startet das System ohne Verzögerung, die Freigabe erscheint als „nicht erreichbar“, und der Broker meldet eine Freigabe erreichbar, bevor ein Worker sie berührt (ADR 0020 N-5 und Ergebnisse des Spikes). |
| ORB-FIL-011 | Files ist ein Plugin und standardmäßig ausgeschaltet. Ohne aktives Plugin gibt es keinen Menüeintrag, und Dienst und Broker lehnen jede Datei- und Freigabe-Operation ab, ohne einen Worker zu starten. Ausschalten trennt die Freigaben; ihre Liste, ihre Kennwörter und der Papierkorb bleiben. | MUSS | Tests weisen für jede Operation die Ablehnung bei fehlendem, ausgeschaltetem und nicht berechtigtem Plugin nach; eine Freigabe, die gerade benutzt wird, hält das Ausschalten nicht auf und wird genannt; Backup sichert und stellt Freigaben auch ohne Files wieder her. |

**Eigene Freigaben (nach dem MVP, Stufe 1 ab `v0.2.0`, D-C172, ADR 0029):**

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-FIL-012 | Im Administrationsmodus kann ein Ordner aus den Wurzeln von Files als SMB-Freigabe im Heimnetz angeboten, geändert und beendet werden. Vorgabe ist „Nur lesen“. | MUSS | Tests weisen nach: ohne Administrationsmodus wird jede Änderung abgelehnt; Beenden löscht keine Datei; Freigabe und Zugriff funktionieren von macOS und Windows auf beiden Referenzgeräten. |
| ORB-FIL-013 | Der Zugang trägt den Namen des Oarfish-Kontos und ein eigenes Kennwort. Es gibt keinen Gastzugang. Das Kennwort wird nie angezeigt, zurückgegeben oder protokolliert. | MUSS | Gast, falsches Kennwort und Namen anderer Benutzer werden abgelehnt; das Passwort des Oarfish-Kontos wird als Freigabe-Kennwort abgelehnt; eine Suche nach einem eindeutigen Test-Kennwort in Audit, Protokollen, Ergebnisdateien und Seite findet es nicht. |
| ORB-FIL-014 | Nicht freigegeben werden: ein ganzes Benutzerverzeichnis, Ordner von root, gesperrte Orte, eingebundene Freigaben anderer Rechner und Einstellungen von Apps. Versteckte Einträge und Verknüpfungen sind über eine Freigabe nicht erreichbar. | MUSS | Die Root-Seite prüft das beim Erstellen und vor jedem Start; Tests weisen jeden Fall nach. |
| ORB-FIL-015 | Der Dateiserver läuft nur, solange es eine Freigabe gibt, und nimmt nur Verbindungen aus privaten Netzen physischer Schnittstellen an, nicht aus dem Tailnet. | MUSS | Ohne Freigabe ist kein Port offen; Verbindungen aus öffentlichen und Tailnet-Adressen werden abgelehnt; nur SMB 3.1.1 wird angeboten. |
| ORB-FIL-016 | Eine vorhandene Samba-Einrichtung wird nie verändert. | MUSS | Läuft ein fremder Dateiserver, erstellt Oarfish keine Freigabe und nennt den Grund; Konfiguration, Kennwörter und Dienste sind danach unverändert. |

### 6.14 Backup und Wiederherstellung

Backup ist ein First-Party-Plugin (D-C146): Wer es nicht braucht, lässt es aus, und der Core läuft ohne es. Es sichert nur Oarfish, nicht das Betriebssystem und kein Abbild der Karte. Entwurf und Entscheidungen im Einzelnen folgen in einem ADR im Entwurfsstopp BK0.

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-BAK-001 | Das Plugin sichert die Einstellungen von Oarfish, das Administratorkonto, den Zustand und die Liste der Plugins, die Netzwerkfreigaben von Files, die Vorgaben der Apps, die Einstellungen je App (ORB-CNT-019, mit dem Schalter für automatische Updates) und die Einstellungen von Monitoring in eine einzige Sicherungsdatei. Was gesichert wird, ist eine feste Liste im Code, keine frei gewählten Pfade. | MUSS | Eine Sicherung enthält genau die Einträge der Liste; Betriebssystem, Caches, Betriebsprotokolle und Dateien auf Laufwerken und Freigaben fehlen. |
| ORB-BAK-002 | Die Sicherungsdatei ist immer verschlüsselt, mit einem Kennwort, das die Person bei jeder Sicherung eingibt; es wird nirgends gespeichert und ist nicht das Anmeldekennwort. Eine unverschlüsselte Sicherung gibt es nicht. | MUSS | Die Datei enthält ohne Kennwort keinen lesbaren Wert; ein falsches Kennwort ergibt einen klaren Fehler ohne Teilergebnis. |
| ORB-BAK-003 | Ziele: Download im Browser, ein angeschlossenes Laufwerk und eine eingebundene Netzwerkfreigabe von Files (6.13). Cloud-Dienste sind nicht Teil des MVP. | MUSS | Auf jedes der drei Ziele lässt sich schreiben und von dort wiederherstellen; kein Zugangsdatum zu einem Cloud-Dienst liegt auf dem Gerät. |
| ORB-BAK-004 | Sichern und Wiederherstellen laufen nur von Hand, im Administrationsmodus, über feste, geprüfte Vorgänge des Brokers; es gibt keinen Zeitplan. | MUSS | Es gibt keine Aufgabe, die ohne Klick sichert; die Vorgänge stehen im Katalog des Brokers. |
| ORB-BAK-005 | Die Wiederherstellung ist ein Assistent wie bei einem Umzug: Datei wählen, Kennwort, Vorschau des Inhalts, Bestätigung. Sie funktioniert auch auf neuer Hardware (zum Beispiel nach einem Kartenschaden); hardwaregebundene Dinge wie das Zertifikat werden dabei neu erstellt. | MUSS | Eine Sicherung eines Geräts lässt sich auf einem frisch installierten anderen Gerät einspielen; danach stimmen Konto, Einstellungen und Freigaben, und das Zertifikat ist neu. |
| ORB-BAK-006 | Vor dem Einspielen sichert Oarfish den aktuellen Zustand selbst. Schlägt die Prüfung nach dem Einspielen fehl, kehrt es zum vorigen Zustand zurück. Eine Sicherung aus einer neueren Version wird abgelehnt, eine aus einer älteren eingespielt. | MUSS | Ein absichtlich beschädigtes Backup lässt das Gerät unverändert; eine neuere Version wird mit klarer Meldung abgelehnt. |
| ORB-BAK-007 | Ändert sich eine Einstellung, die gesichert wird, zeigt Oarfish „Einstellungen noch nicht gesichert“ im Menü oben rechts oder im linken Menü, mit einer Schaltfläche zum Sichern. Der Hinweis lässt sich in den Einstellungen ein- und ausschalten und verschwindet nach einer Sicherung. | MUSS | Nach einer Änderung erscheint der Hinweis, nach einer Sicherung nicht mehr; ausgeschaltet erscheint er nie. |
| ORB-BAK-008 | Das Anmeldekennwort, der Schlüssel des Brokers und Zugangsdaten der Apps verlassen das Gerät nur verschlüsselt in der Sicherungsdatei; sie erscheinen nie im Log, im Audit oder in der Oberfläche. | MUSS | Tests und Durchsicht von Log, Audit und Antworten der Oberfläche finden keinen Klartext. |
| ORB-BAK-009 | Die Oberfläche kennzeichnet klar, dass die Daten in den Apps (Container) nicht in der Sicherung der Einstellungen sind: beim Sichern, in der Vorschau und im Bericht der Wiederherstellung. | MUSS | An allen drei Stellen steht der Satz sichtbar, nicht nur in einer Hilfe. |

### 6.15 First-Party-Plugin Überwachung

Überwachung ist ein First-Party-Plugin des Releases (D-C190): Wer es nicht braucht, lässt es aus, und der Core läuft ohne es. Solange es ausgeschaltet ist, findet keine seiner Prüfungen statt. Es prüft nach einem Zeitplan — Oarfish, das Betriebssystem, Apps, Laufwerke, Temperatur, Lüfter und Strom —, merkt sich das letzte Ergebnis und zeigt, was Aufmerksamkeit braucht. Entwurf im Einzelnen in ADR 0031 (als Vorschlag).

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-MON-001 | Das Plugin „Überwachung“ (Kennung `monitor`) ist ein First-Party-Plugin des Releases und standardmäßig ausgeschaltet (D-C190, wie Files D-C158). Der Core läuft ohne es vollständig; solange es ausgeschaltet ist, laufen keine seiner Prüfungen und es schreibt nichts. | MUSS | Mit ausgeschaltetem Plugin finden keine zeitgesteuerten Prüfungen statt; der Core startet und läuft ohne das Plugin. |
| ORB-MON-002 | Der Core betreibt genau einen Scheduler mit einer festen, im Code stehenden Job-Tabelle, ein Job nach dem anderen. Eine Person wählt je Job nur Ein/Aus und ein Intervall aus einer geschlossenen Liste; es gibt kein Cron, keine Befehle und keinen Job, den ein Plugin oder eine Anfrage hinzufügen kann. Der Scheduler läuft nur, solange das Plugin aktiv ist; das Ausschalten stoppt ihn und entfernt seine Hinweise. | MUSS | Die Job-Tabelle steht im Code; ein Test weist nach, dass keine Anfrage und kein Plugin einen Job hinzufügt; ausgeschaltet läuft kein Job. |
| ORB-MON-003 | Der Zustand liegt in `/var/lib/oarfish/monitor.json`: Einstellungen, letzte Ausführung, letztes Ergebnis und nächste Ausführung je Job. Die Datei ist schema-versioniert, größenbegrenzt und atomar geschrieben. Geschrieben wird sofort bei einer Änderung einer Einstellung, eines Zustands oder eines Befunds (neu, weg oder andere Stufe); ein anderer Messwert eines anstehenden Befunds zählt wie eine Zeitänderung; ein Lauf eines Jobs mit einem Intervall unter einer Stunde, der nur Zeiten oder gute Messwerte geändert hat, wird höchstens einmal pro Stunde geschrieben, Jobs mit Intervallen von Stunden oder Tagen schreiben ihre Laufzeiten sofort (korrigiert 2027-01-01: Zeiten ändern sich bei jedem Lauf). Ein Neustart des Core löscht die Befunde nicht, nur das Ausschalten oder Entfernen des Plugins. Eine unlesbare Datei oder ein unbekanntes Schema bedeutet Standardeinstellungen; automatische Updates laufen dann nicht. Ein Rückschritt auf ein Release ohne das Plugin startet sauber. | MUSS | Test mit injizierter Uhr und defekter Datei: Standardwerte, kein automatisches Update; ein Test zählt die Schreibzugriffe über 24 simulierte Stunden (höchstens etwa einer pro Stunde bei reinen Zeitänderungen, sofort bei einem Befund). |
| ORB-MON-004 | Kein Job läuft in den ersten 10 Minuten nach dem Start. Danach läuft ein überfälliger Job genau einmal nach; überfällige Jobs laufen mit Jitter nacheinander, nie mehr als ein Lauf je Job (kein Nachhol-Schub, aber Hardware, die oft aus ist, lässt einen wöchentlichen oder monatlichen Job nicht verhungern). Die Läufe sind mit Jitter verteilt. Vor dem Stellen der Uhr wird nichts nach Wanduhr zeitlich gesteuert. Ein beschäftigtes oder gesperrtes System (Update von Oarfish, apt, eine laufende Operation) verschiebt den Job; das ist kein Fehler. Das Zeitfenster des automatischen Updates (ORB-MON-014) gilt weiterhin. | MUSS | Unit-Tests mit injizierter Uhr: Start, überfällige Jobs (genau ein Lauf je Job, nacheinander), Uhrsprung, beschäftigtes System. |
| ORB-MON-005 | Die Jobs und ihre Intervalle sind eine geschlossene Liste: Temperatur, Lüfter, Strom, Plattenplatz und RAID-Zustand alle 5 Minuten (Wahl 5, 15, 60 Minuten), aus den Dateien, die dafür nötig sind, nicht aus dem vollen Metrik-Sampler; Laufwerksgesundheit alle 6 Stunden (6 oder 24 Stunden) über `storage.health`, eine schlafende Platte wird nie geweckt; neue Oarfish-Version täglich (täglich oder wöchentlich) über die vorhandene Update-Prüfung auf dem gewählten Kanal; neue App-Liste alle 7 Tage (1, 3, 7, 14 oder 30 Tage) über Download und `apps.list_accept`; OS-Paketstand täglich über `os.check` (ORB-MON-009); App-Zustand alle 5 Minuten über das erweiterte `containers.list` (ORB-MON-010); automatische App-Updates als eigener Job im Zeitfenster 03:00 bis 05:00 lokale Zeit (ORB-MON-014), mit dem Stand der akzeptierten App-Liste und der gespeicherten Einwilligung je App; dieser Job braucht das Containers-Plugin. | MUSS | Jeder Job nutzt die genannte Quelle; die Intervalle sind die der Liste, keine freien Werte. |
| ORB-MON-006 | Geprüft wird nur, was die Hardware hat. Was nicht vorhanden ist (kein Lüfter, kein SMART auf microSD, keine Spannungsüberwachung), wird als „nicht vorhanden“ gezeigt, nie als „in Ordnung“; ein Strom-Check wird nicht behauptet, wo der Kernel nichts meldet. | MUSS | Szenario-Tests je fehlender Quelle; kein „in Ordnung“ aus fehlenden Daten. |
| ORB-MON-007 | Befunde erscheinen in den Dashboard-Hinweisen, auch ohne zuvor geöffnete Seite, mit der Zeit der Messung; die Schwellen von `backend/internal/metrics/alerts.go` werden wiederverwendet. Die Live-Messung gewinnt (korrigiert 2027-01-01): Ein gespeicherter Befund einer Regel, die der Live-Sampler selbst misst (Temperatur, Unterspannung, Plattenplatz, RAID u. a.), ersetzt oder ergänzt die Live-Liste nie; aus dem Speicher erreichen die Hinweise nur, was der Sampler nicht wissen kann (neue Oarfish-Version, Laufwerksgesundheit, stiller Hinweis). Eine Laufwerkswarnung wird als Befund des Jobs mit ihrer Messzeit gespeichert und überlebt einen Neustart; die Cache-Messung desselben Laufwerks wird nicht ein zweites Mal gemeldet. Eine gespeicherte Versionsmeldung, deren Version nicht neuer als die laufende ist, wird verworfen. Ein Befund geht mit der nächsten guten Messung. Ein fehlgeschlagener Check ist nach drei Fehlversuchen ein eigener stiller Hinweis, nie „alles in Ordnung“. | MUSS | Szenario-Tests: Befund kommt und geht; die Live-Messung gewinnt über einen gespeicherten Befund; drei Fehlversuche erzeugen den stillen Hinweis; die Zeit der Messung steht dabei; ein Neustart löscht keine Befunde. |
| ORB-MON-008 | Das Plugin heißt in beiden Sprachen „Monitoring“. Seine Ansicht ist ein Bereich der Seite Aktivität, solange es aktiv ist (D-C202, kein eigener Menüeintrag): die Checks in den Bereichen nach ORB-MON-019, je Check mit Zustand, je Bereich mit letztem Lauf und „Jetzt prüfen“; Intervalle und Einstellungen stehen in einem Dialog. Die Seite ist eine kompilierte Core-Seite, die in Tabelle C-8 des Plugin-Vertrags gelistet ist wie bei Files (Owner-Entscheidung 2026-12-31), weil der Zustand im Dienst liegt und kein Plugin-Prozess nötig ist; die C-8-Zeile mit ihrem maschinenlesbaren Gegenstück und ihrem eigenen Entscheidungseintrag kommt in den Pull Request, der die Seite baut (M1). | MUSS | Die Ansicht ist über Aktivität und über „Öffnen“ auf der Seite Erweiterungen erreichbar; „Jetzt prüfen“ führt genau die Checks dieses Bereichs aus; Texte Deutsch und Englisch mit gleichen Schlüsseln, Deutsch in Sie-Form. |
| ORB-MON-009 | `os.check` (Proof Session) frischt die Paketlisten auf und macht den Plan, installiert nichts; root-seitig höchstens einmal in 12 Stunden für den Scheduler-Pfad. `os.apply` bleibt im Administrationsmodus mit eigener Simulation. Der Job hat den Standard täglich; die Paket-Sperre und unattended-upgrades werden respektiert; „Neustart nötig“ wird gemeldet, wenn der Zustand es schon weiß. Installieren bleibt ein Klick. Der Broker lehnt `os.check` ab, solange `monitor` nicht aktiv ist und die Capability hält — geprüft, bevor irgendetwas gestartet wird, Not-Schalter eingeschlossen (Plugin aus heißt auch root-seitig aus). | MUSS | Root-seitiger Test: ein zweites `os.check` innerhalb 12 h wird abgelehnt; bei gesperrter Paketliste kommt `os_busy`, keine Sperre wird entfernt; mit ausgeschaltetem Plugin oder fehlender Capability lehnt der Broker ab, bevor etwas startet. |
| ORB-MON-010 | Die Antwort von `containers.list` (Proof Session) wird um Health, Restart-Zähler und „sollte laufen“ erweitert (ADR 0019 A27: Was eine Person gestoppt hat, ist kein Fehler). Nichts aus Environment, Command, Labels oder Logs. Der Job hat den Standard alle 5 Minuten; ein Alarm kommt für eine App, die laufen sollte und nicht läuft, unhealthy ist oder immer wieder neu startet. Ein automatischer Neustart durch Oarfish findet nicht statt. | MUSS | Tests: von der Person gestoppte App kein Alarm; nicht laufende Soll-App, unhealthy und Restart-Schleife je ein Alarm; keine Engine-Felder außerhalb der Allow-List. |
| ORB-MON-011 | Für eigene Container löst ein Lese-Vorgang den gespeicherten Tag zu einem Digest auf und meldet nur „neue Version“. Ein per Digest gepinntes Image wird nicht geprüft. | MUSS | Test: Tag mit neuem Digest meldet den Hinweis; Digest-gepinntes Image meldet nichts. |
| ORB-MON-012 | Der App-Dialog bekommt einen kurzen Block „Updates“: installierte Version, verfügbare Version oder „Aktuell (geprüft am …)“, die Schaltfläche „Aktualisieren“ (gleiche Bestätigung und Fortschritt wie in der Liste heute), „Jetzt prüfen“ und den Schalter „Automatisch aktualisieren“ mit einem Satz, was er tut. Der Dialog beim Einschalten sagt, dass der Rückweg die Einstellungen der App deckt, nicht Fotos, Musik oder andere Inhaltsordner, und dass nach dem nächsten Update die ältere Version weg ist. Das Intervall ist der App-Listen-Job, einer für alle Apps; der Dialog nennt es und verlinkt dorthin. Der Dialog wird umgruppiert (zwei Spalten oder Tabs), nicht einfach länger. | MUSS | Dialog-Test: alle Elemente vorhanden; „Aktuell“ nie aus alten oder fehlenden Daten; auf einem MacBook-Bildschirm so wenig Scrollen wie möglich. |
| ORB-MON-013 | `containers.auto_set` (Proof Admin) speichert je App die Einwilligung, root-eigen; das Entfernen einer App entfernt sie. `containers.auto_update` (Proof Session) wird abgelehnt, solange keine Einwilligung gespeichert ist, die App nicht aus der signierten Liste kommt oder die Liste keine andere Version hat; es führt das vorhandene Update mit seinem Rückweg aus. Der Dienst kann kein Image benennen. Der Broker lehnt `containers.auto_update` ab, solange `monitor` nicht aktiv ist und die Capability hält und das Containers-Plugin aktiv ist (Not-Schalter eingeschlossen, bevor irgendetwas gestartet wird). Die Root-Seite speichert die abgelehnte Version (Digest) je App, root-eigen, nach „Zurück zur vorigen Version“, nach `update_rolled_back`, `update_failed` oder einem Stromausfall während eines automatischen Laufs; `containers.auto_update` lehnt diese Version ab. Eine neuere Version in der Liste oder ein Update per Klick löscht den Eintrag; er hängt nicht von `monitor.json` ab. | MUSS | Root-Tests: ohne Einwilligung, für eigenen Container, für Docker, nach einem Rollback, für eine gespeicherte abgelehnte Version: alles abgelehnt; Einwilligung nur mit Grant; mit ausgeschaltetem Plugin lehnt der Broker ab, bevor etwas startet; eine neuere Listen-Version oder ein Klick-Update löscht die abgelehnte Version. |
| ORB-MON-014 | Automatische Updates gibt es nur für Apps der signierten Liste, niemals einen neueren Tag eines Herstellers; eigene Container bekommen nur den Hinweis. Das System, Oarfish selbst und Engines werden nie automatisch aktualisiert. Das Zeitfenster ist nachts 03:00 bis 05:00 lokale Zeit, eine App nach der anderen; außerhalb wartet es. | MUSS | Tests mit injizierter Uhr: innerhalb und außerhalb des Fensters; eigene Container, System und Oarfish werden nie automatisch aktualisiert. |
| ORB-MON-015 | Eine zurückgerollte (`update_rolled_back`), fehlgeschlagene (`update_failed`) oder durch einen Stromausfall während eines automatischen Laufs unterbrochene Version wird nicht automatisch erneut versucht — sie ist die in ORB-MON-013 gespeicherte abgelehnte Version; der Hinweis sagt das, die Person entscheidet. Nie eine Schleife. Übersprungen wird mit klarem Grund auf der Seite: von der Person gestoppte App, zu wenig Platz oder Speicher, LibreChat ohne Konto, jede Ablehnung des Workers. Jede automatische Ausführung und jedes Ein-/Ausschalten der Einwilligung bekommen einen Audit-Eintrag, bei der Ausführung mit dem Akteur „scheduler“. | MUSS | Test: Eine fehlerhafte neue Version kehrt mit ihren Daten zur alten zurück und wird nicht erneut versucht; Audit-Einträge vorhanden; Überspring-Gründe stehen auf der Seite. |
| ORB-MON-016 | Sicherheit und Ressourcen: kein generischer privilegierter Executor, keine Shell, kein Pfad, Image oder Befehl vom Aufrufer; jede neue Root-Operation ist typisiert, ratenbegrenzt, aufgezeichnet und mit feindlicher Eingabe getestet. Ein übernommener Dienst kann automatische Updates nicht einschalten oder eine App ohne gespeicherte Einwilligung aktualisieren. Kein Geheimnis, Token oder Log-Inhalt in `monitor.json`, Hinweisen, Audit oder Testdaten. Die Budgets ORB-NFR-001 bis ORB-NFR-003 gelten auf dem Zero 2 W; gemessen wird auf beiden Boards (Leerlauf-RSS und CPU mit Plugin aus und ein, Dauer und Speicher je Job, geschriebene Bytes pro Tag, eine schlafende Platte bleibt schlafend, soweit eine SATA-/USB-Platte vorhanden ist). | MUSS | Die genannten Root-Tests und Messungen liegen vor; `make lint`, `make test`, Größenbudgets und CI sind grün. |
| ORB-MON-017 | Der Verlauf des Plugins hat einen Schalter, anfangs aus. Ausgeschaltet wird nichts gespeichert, weder im Arbeitsspeicher noch auf der Karte, und Ausschalten löscht das Gespeicherte. Er nutzt nur die Messungen der ohnehin laufenden Jobs. Die letzten 24 Stunden liegen nur im Arbeitsspeicher; 30 Tage liegen mit einem Wert je Tag und Reihe in einer größenbegrenzten, atomar ersetzten Datei, geschrieben höchstens einmal je Tag und beim geordneten Beenden. Lücken bleiben Lücken; eine fehlende Quelle ist „nicht vorhanden“ (D-C198). | MUSS | Tests mit injizierter Uhr: ausgeschaltet keine Datei; Obergrenze; höchstens ein Schreibvorgang je Tag im Betrieb; defekte Datei ergibt leeren Verlauf; Schreiblast auf dem Referenzgerät gemessen. |
| ORB-MON-018 | Eine Schätzung, wann ein Dateisystem voll ist, erscheint erst ab 7 Tageswerten dieses Dateisystems, nur bei steigendem Füllstand und als Schätzung formuliert. | MUSS | Tests: 6 Werte keine Aussage, fallender oder gleicher Stand keine Schätzung. |
| ORB-MON-019 | Die Seite zeigt drei Bereiche: Hardware, Speicher, Updates und Software. Der Speicher ist nach Laufwerk oder RAID gegliedert, je mit den Ordnern darauf; ein volles oder fehlerhaftes Laufwerk nennt die betroffenen Ordner, und die SMART-Werte sind je Laufwerk einsehbar. Auf einem Bildschirm mit 1440 × 900 sind alle ohne Scrollen sichtbar, nebeneinander stehende Karten schließen bündig ab, auf dem Telefon stehen die Bereiche untereinander. Diagramme nutzen die Schwellen aus `alerts.go`, brauchen keine neue Abhängigkeit und tragen keine Bedeutung allein durch Farbe. | MUSS | Screenshots hell und dunkel, Desktop und Telefon; Größenbudgets eingehalten. |
| ORB-MON-020 | Arbeitsspeicher und Prozessor werden je Plugin gezeigt, auf der Karte des Plugins und in Aktivität, der Verlauf mit dem Schalter aus ORB-MON-017: Container als Summe seiner App-Container (je App aufklappbar), Tailscale als sein Dienst, Plugins im Oarfish-Dienst als „Teil von Oarfish“ ohne Zahl. Schätzungen sind als solche gekennzeichnet; Unlesbares ist „nicht vorhanden“, nie null (D-C199). | MUSS | Szenario-Tests je Fall; keine Zahl für ein nicht einzeln messbares Plugin. |
| ORB-MON-021 | Die Warnschwellen für CPU-Temperatur und Speicherplatz (je Hinweis und kritisch) sind in den Einstellungen des Monitorings einstellbar, in festen Grenzen (40 bis 90 °C, 50 bis 99 %, kritisch über Hinweis). Standard sind die Werte von `alerts.go`. Ist das Plugin aus, gilt der Standard (D-C203). | MUSS | Hinweise im Dashboard, Diagramm und Balken nutzen die gesetzten Werte; Werte außerhalb der Grenzen werden abgelehnt. |
| ORB-MON-022 | Der Speicherort des Verlaufs wird in den Einstellungen des Monitorings genannt und ist wählbar: Standard ist der Ordner `oarfish-monitoring` auf dem Systemlaufwerk; ein von Oarfish eingebundenes Laufwerk mit wählbarem Ordnernamen bekommt einmal am Tag eine Kopie, nur mit Admin-Modus wählbar und nur, solange das Plugin an ist (ADR 0031 M13). |

## 7. UX- und Interaktionsanforderungen

### 7.1 Gestaltungsprinzipien

- **Gerät zuerst:** Board, Zustand und Fähigkeiten stehen vor abstrakten Linux-Komponenten.
- **Aufgabe vor Technik:** „Remote-Zugriff einrichten“ statt „tailscaled konfigurieren“.
- **Progressive Disclosure:** Standardpfade zeigen wenige sichere Entscheidungen.
- **Sichere Defaults:** Oarfish wählt konservative Werte und erklärt Abweichungen.
- **Klarer Supportstatus:** Verified, Compatible, Community, Experimental oder Generic ist sichtbar.
- **Keine Fake-Funktion:** Nicht implementierte oder nicht getestete Funktionen werden nicht als aktiv dargestellt.
- **Direktes Feedback:** Lade-, Erfolgs-, Fehler- und Recovery-Zustände sind sichtbar.
- **Einheitliche Bestätigung:** Ziel, Auswirkung, Berechtigung und Rückfallweg erscheinen vor kritischen Aktionen.

### 7.2 Informationsarchitektur

Das Hauptmenü ist eine flache Liste ohne Gruppenüberschriften (D-C135, ersetzt die Gruppen aus D-C71). Die Einträge stehen in dieser Reihenfolge:

| Eintrag | Inhalt |
|---|---|
| Dashboard | Zustand, Hinweise, Karten und, nach dem MVP und falls eingeschaltet, Verlauf. |
| Hardware | Modell, SoC, OS, Kernel, Supportstatus, Fähigkeiten, Sensoren und Bootmedium (früher "Gerät"). |
| Speicher | Dateisysteme, Bootmedium, Belegung und Schreiblast-Hinweis; nur lesend. |
| Netzwerk | Schnittstellen, Standardroute, DNS und WLAN-Anzeige; Beitrag von Tailscale. |
| Aktivität | Dienste, Neustart, Reboot und Shutdown; Journal und Prozesse (D-C164). |
| Erweiterungen | Die eine Seite, auf der alle Plugins verwaltet werden: Berechtigungen, Versionen, Updates und Kompatibilität; Oarfish Assist erscheint als Beitrag, wenn das Plugin aktiv ist. Eine Erweiterung mit eigener Seite hat in ihrer Zeile den Link "Öffnen". |
| Einstellungen | Konto, Sprache, Zugriff und HTTPS, Update-Hinweis und, nach dem MVP, Verlauf; dazu der Bereich "Update" mit dem Oarfish-Update (9.5). |

Weitere Regeln der Navigation (D-C135):

- Update ist kein Menüeintrag, sondern ein Bereich der Seite Einstellungen; der Update-Hinweis führt direkt dorthin.
- Die Seite einer Erweiterung behält ihre Adresse `#/x/<id>/<view>` und hat keinen eigenen Menüeintrag. Solange sie offen ist, gilt Erweiterungen als aktueller Eintrag, und die Seite hat einen Link zurück zu Erweiterungen.
- Eine Erweiterung bekommt keinen Menüeintrag, wenn das Pflichtenheft ihn nicht festlegt. Die geplante Ausnahme ist "Apps" (Beitrag des Containerplugins: Anwendungen, Templates, Logs und Lifecycle; G10, noch nicht gebaut). Die zweite Ausnahme ist "Dateien" (Plugin Files, 6.13, D-C158): Der Eintrag steht nach Speicher, solange das Plugin aktiv ist, und führt auf die Seite `#/files` des Kerns.

Einträge erscheinen erst, wenn die Funktion existiert (7.1, "Keine Fake-Funktion"). Die Umsetzung der Navigation ist ein eigener Schritt (U1); bis dahin gilt die vorhandene Oberfläche.

### 7.3 Plugin-UX

Ein Plugin muss sich wie ein nativer Produktbestandteil anfühlen. Es darf dennoch nie verschleiern, dass zusätzliche Systempakete, Dienste oder Netzwerkänderungen erforderlich sind.

Der Installationsdialog zeigt mindestens:

1. Zweck und Hersteller.
2. Unterstützte Boards, OS und Architekturen.
3. Benötigte Oarfish-Capabilities.
4. Zu installierende Systempakete oder Dienste.
5. Netzwerk- und Sicherheitsauswirkungen.
6. Deinstallations- und Recovery-Verhalten.
7. Was das Host-Inventar gefunden hat: eine vorhandene Installation, andere Anbieter derselben Funktion, Firewall und Netzwerkverwaltung (D-C121).

Der Dialog nennt zuerst in einfachen Sätzen, was das Plugin darf, nach einem Update nur das Neue. Änderungen an Paketen, Diensten oder am Netzwerk stehen immer in diesem ersten Teil. Die übrigen Angaben stehen im selben Dialog unter „Details“, das zunächst geschlossen ist (D-C154). Wartet ein Plugin auf eine Bestätigung, sagen das auch seine Seite und seine Abschnitte und führen zum Dialog.

Beim Plugin Tailscale zeigt der Installationsdialog zusätzlich die mitinstallierte Abhängigkeit `iptables`, falls sie fehlt, den Dienst, der sofort gestartet wird, das Hochladen von Protokollen an den Hersteller und die weiteren Wirkungen des Dienstes auf das Gerät (ADR 0016 T8, D-C129).

Wie Plugins sich einfügen, verhalten und aussehen, regelt der Plugin-Vertrag `docs/PLUGIN_CONTRACT.md` mit eigener Version (D-C121).

### 7.4 GUI-Vollständigkeitsregel

Eine Funktion gilt erst dann als fertig, wenn:

- der gesamte Happy Path über die GUI möglich ist,
- Validierungsfehler verständlich dargestellt werden,
- ein Fehler- und Recovery-Pfad existiert,
- der technische Ist-Zustand nach der Aktion erneut gelesen wird,
- die Dokumentation keinen Shell-Schritt als normalen Produktpfad verlangt.

## 8. Technische Zielarchitektur

### 8.1 Komponenten

| Komponente | Aufgabe |
|---|---|
| Oarfish Web UI | Svelte 5, TypeScript, responsive GUI; stellt Plugin-Beiträge mit den Bausteinen des Plugin-Vertrags dar. |
| Oarfish Core | Go-HTTP-Server, Auth, API, Eventstream, Capability Registry und Plugin Registry. |
| Hardware Detector | Board, SoC, Architektur, Device Tree und Sensoren erkennen. |
| OS Detector und Adapter | `/etc/os-release`, Raspberry Pi OS, Ubuntu Server und generische Debian-Familie. |
| System Adapters | systemd, journald, procfs, sysfs, APT, Netzwerk und Storage. |
| Board Profile Registry | SoC- und Boardprofile, Supportstatus und Capability Mapping. |
| Privilege Broker | Eng begrenzte, typisierte privilegierte Operationen. |
| Update Manager (unprivilegiert) | Release-Erkennung, Download in den Cache, Vorabprüfung und Status. |
| Update Helper | Root-eigene, eng begrenzte Aktivierung und Rollback. |
| Plugin Host | Lifecycle, Manifestprüfung, Beiträge nach `docs/PLUGIN_CONTRACT.md` und Capability-Bindung; lässt jedes Plugin als eigenen unprivilegierten Prozess über den Broker starten (ADR 0015). |
| Host Inventory | Lesende, typisierte Fakten über den Host vor jeder Aktion, Zustand jedes betroffenen Objekts (3.5, ADR 0015 P10). |
| First-Party-Plugins | Tailscale, Containers und Oarfish Assist. |
| Audit | Strukturierte Ereignisse über journald oder append-only Datei. |

### 8.2 Runtime- und Dateilayout

| Pfad | Zweck |
|---|---|
| `/opt/oarfish/releases/<version>` | Versionierte, unveränderliche Releases. |
| `/opt/oarfish/current` | Atomarer Symlink auf aktives Release. |
| `/opt/oarfish/components/<id>/` | Unveränderliche Komponentensätze des Update Helpers: Binärdatei und Unit-Dateien des Helpers; `<id>` ist die Version des Releases, das genau diese Bytes zuerst geliefert hat (ADR 0010, U5, U15). |
| `/opt/oarfish/components/active`, `/opt/oarfish/components/known-good` | Atomare Symlinks auf je einen Komponentensatz: `active` für Binärdatei sowie Socket- und Dienst-Unit des Helpers, `known-good` für die Recover-Unit und deren Binärdatei. Beide sind unabhängig von `current` (ADR 0010, U15). |
| `/etc/oarfish/secrets/` | Restriktiv geschützte Secrets, die der Betreiber bereitstellt; der Dienst liest sie nur. |
| `/var/lib/oarfish/` | Pluginzustand, Profile und kleine persistente Daten, auch alle vom Dienst geschriebenen Geheimnisse und Zustände (Administratorkonto, Setup-Token, Auditdatei), weil der Dienst unter `/etc` nicht schreiben kann (`ProtectSystem=strict`), sowie Einstellungen, Verlaufsschnappschuss und TLS-Zertifikat samt Schlüssel (Rechte 0600). Der Verlaufsschnappschuss ist beschlossen, aber noch nicht umgesetzt. |
| `/var/lib/oarfish/settings.json` | Validierte Hauptkonfiguration (D-C169). Schema 3: `lan`, `pending`, `notice` und `update_notice` (ADR 0012 N8, D-C118, D-C119). Eigentümer ist der Dienstbenutzer, Rechte 0600; der Dienst schreibt sie atomar, der Installer schreibt sie ebenfalls als Dienstbenutzer. |
| `/var/lib/oarfish/tls/` | Selbst erzeugtes Zertifikat und Schlüssel des Dienstes (Ordner 0700, Dateien 0600, ADR 0012 N3). |
| `/var/lib/oarfish-broker/` | Root-eigener Zustand des Privilege Broker (0700): Passwort-Verifier, Betriebsprotokoll, Auftrags- und Ergebnisordner der Worker (ADR 0014). |
| `/run/oarfish-broker/` | Flüchtiger Zustand des Privilege Broker, darunter die Freigaben des Administrationsmodus (`grants/`, 0700). |
| `/var/lib/oarfish-broker/plugins/` | Root-eigenes Register der Plugins: installiert, aktiv, erteilte Capabilities (0600). Umgesetzt in G8.2 (ADR 0015 A4), vom Dienst gelesen seit G8.3 (A5). |
| `/var/lib/oarfish-broker/managed.json` | Root-eigenes Verzeichnis dessen, was Oarfish auf dem Host eingerichtet hat (0600, atomar geschrieben). Umgesetzt in G8.2 (ADR 0015 A4). |
| `/var/lib/private/oarfish-plugin-<id>/` | Zustand eines Plugins, nur für seinen Prozess lesbar (0700), höchstens 1 MiB. Umgesetzt in G8.2 und G8.3 (ADR 0015 A4, A5; `StateDirectory=` mit `DynamicUser=yes`). |
| `/run/oarfish/plugins/` | Je Plugin ein Socket des Dienstes, über den das Plugin mit dem Core spricht (0600). Umgesetzt in G8.3 (ADR 0015 A5; Kanal K1, `OpenFile=`, geprüft in G8.1, A2). |
| `/etc/oarfish/no-plugins` | Notfallschalter: als Root angelegt, schaltet er alle Plugins ab (13.3). Umgesetzt in G8.2 (Broker) und G8.3 (Dienst und Oberfläche), ADR 0015 A4, A5. |
| `/var/lib/oarfish-update/` | Root-eigener Zustand des Update Helpers (D-C58, ADR 0010); der unprivilegierte Dienst kann ihn nicht ändern. |
| `/var/cache/oarfish/` | Wiederherstellbare Caches und Release-Downloads. |
| `/run/oarfish/` | Sockets, Locks und ephemere Zustände. |
| `/usr/libexec/oarfish-update-helper` | Eng begrenzter privilegierter Update Helper; Symlink auf `/opt/oarfish/components/active/oarfish-update-helper`, vom Installer einmal angelegt. |
| `/etc/systemd/system/` (Unit-Links) | Unit-Dateien von Oarfish und Update Helper als Symlinks in die Baumstruktur unter `/opt/oarfish`: `oarfish.service` auf `/opt/oarfish/current/oarfish.service`, die Units des Helpers auf `components/active` beziehungsweise `components/known-good`. Der Installer legt sie und die Wants-Links an; der Update Helper ändert sie nicht (ADR 0010, U5, A5). |
| `/run/oarfish-update/` | Socket des Update Helpers (`helper.sock`); root-eigenes Verzeichnis, damit der unprivilegierte Dienst den Socket weder ersetzen noch löschen kann (ADR 0010, U2). |
| journald | Strukturierte Laufzeit- und Auditlogs mit Rotation. Das Journal kann flüchtig sein: auf Raspberry Pi OS Lite liegt es im Arbeitsspeicher (`Storage=volatile`, an einem Gerät beobachtet) und überlebt keinen Neustart. Dauerhafte Nachweise eines Updates sind der Zustand des Update Helpers und der Auditeintrag des Dienstes (ADR 0010, U8). |

### 8.3 Hardware- und OS-Abstraktion

Die Core-Interfaces müssen Hardware und Betriebssystem getrennt modellieren. Ein Adapter darf nur seinen Verantwortungsbereich kennen. Beispielhafte Zielstruktur:

```text
internal/platform/
  detector/
  hardware/
    generic_arm64.go
    raspberry_pi.go
  operating_system/
    debian_family.go
    raspberry_pi_os.go
    ubuntu.go
  packages/
    apt.go
  network/
    network_manager.go
    networkd.go
    netplan.go
  services/
    systemd.go
```

Diese Struktur ist eine Architekturgrenze, keine Verpflichtung, alle Adapter bereits in Gate G1 zu implementieren.

### 8.4 Board Profile Registry

Profile werden als versionierte, schema-validierte Daten ausgeliefert. Ein Profil kann im Core-Bundle oder in einem signierten Profilpaket liegen. Das Schema enthält keine freien Kommandos.

Minimalfelder:

- `profile_id`, `version`, `vendor`, `model`, `soc_family`,
- `compatible_patterns`, `os_constraints`, `kernel_constraints`,
- `support_tier`, `maintainers`, `tested_combinations`,
- `capabilities`, `sensor_bindings`, `storage_hints`,
- `known_limitations`, `documentation_links`.

### 8.5 Pluginmodell

Im MVP sind Plugins First-Party und Teil des Oarfish-Release: Manifest, Texte und Code stecken im Programm `oarfish`, laufen aber als eigener Prozess (D-C121, ADR 0015). Jedes Plugin ist ein unprivilegierter Prozess mit wechselndem Benutzer, den der Broker bei Bedarf startet; es öffnet keine Schnittstelle, sondern erhält eine Verbindung zum Core, und es beendet sich ohne Anfrage nach kurzer Zeit. Höchstens zwei Plugins laufen gleichzeitig. Privilegierte Aktionen laufen nie im Plugin: der Core prüft jeden Aufruf und fragt den Broker im Namen des Plugins; der Broker prüft Register, Obergrenze und Host-Zustand. Die Oberfläche eines Plugins besteht aus den Bausteinen des Plugin-Vertrags `docs/PLUGIN_CONTRACT.md`, die der Core mit seinen eigenen Komponenten zeichnet.

Das spätere Zielmodell für externe Plugins (nach dem MVP) nutzt dasselbe Prozessmodell, dasselbe Manifest und denselben Vertrag und ergänzt signierte Pakete, einen vom Eigentümer signierten Katalog mit Obergrenzen und Schutzprofil je Plugin und eine atomare Installation (ADR 0015 P11).

### 8.6 Privilege Broker und Update Helper

Der Broker stellt keine allgemeine Shell bereit. Er und der Update Helper bilden den privilegierten Systemdienst (Zusammenlegung im Entwurfsblock zu prüfen, D-C101). Er implementiert eine feste Allowlist, zum Beispiel:

- `service.restart(unit)`
- `system.reboot()`
- `tailscale.login(flow_id)`
- `container.restart(engine, container_id)`

Der Update Helper ist separat und darf ausschließlich:

- ein bereits heruntergeladenes, signiertes Oarfish-Bundle prüfen,
- Release-Verzeichnisse unter `/opt/oarfish/releases` verwalten,
- den `current`-Symlink atomar umschalten,
- `oarfish.service` neu starten,
- einen Rollback auf eine bekannte gesunde Version ausführen,
- den eigenen Zustand führen,
- den Zustand von `oarfish.service` lesen,
- die eigene Binärdatei und die zugehörigen Unit-Dateien aus einem signierten Oarfish-Release nach den Regeln von ADR 0010 (U15) austauschen,
- sowie Binärdatei und Units des Privilege Broker (`oarfish-broker`, `oarfish-broker.socket`, `oarfish-broker.service`) als Teil desselben Komponentensatzes austauschen (D-C87, ADR 0010 A19; umgesetzt in G7.3).

### 8.7 API- und Ereignismodell

- Versionierte REST-Endpunkte unter `/api/v1`.
- Server-Sent Events für Metriken, Status und Workflowfortschritt.
- Korrelations-ID für jede zustandsändernde Aktion.
- Typisierte Fehler mit Nutzertext, technischem Code und Recovery-Hinweis.
- OpenAPI-Spezifikation aus Code oder gemeinsamem Schema.
- Plugin-API wird separat versioniert.

### 8.8 Konfiguration und Persistenz

Das MVP verwendet keine externe Datenbank. Konfigurationen werden typisiert, validiert und atomar geschrieben. Sessions können im Arbeitsspeicher liegen und werden bei Neustart invalidiert. Auditdaten werden rotiert gespeichert.

### 8.9 Technologiestack

- Go, bevorzugt Standardbibliothek und kleine, geprüfte Abhängigkeiten.
- Svelte 5, TypeScript und Vite nur für Entwicklung und Build.
- `go:embed` für statische Frontendassets.
- `CGO_ENABLED=0` für portable ARM64-Cross-Builds, solange keine zwingende Abhängigkeit dagegen spricht.
- Keine Node.js-, Python- oder Datenbank-Runtime auf dem Zielgerät.
- Kein mandatory Container für Oarfish selbst.

## 9. GitHub Actions, Releases, Installation und Self-Update

### 9.1 Grundprinzip

Der Delivery Flow ist pull-basiert:

```text
MacBook
  Implementierungsagent und lokale Entwicklung
        |
        | git push
        v
GitHub Repository
        |
        | GitHub Actions
        v
Tests, Frontend-Build, ARM64-Build und Release
        |
        | HTTPS Pull
        v
Raspberry Pi
  install.sh für Erstinstallation
  Oarfish GUI für spätere Updates
```

GitHub Actions kennt keine IP-Adresse, keinen SSH-Key und keine Anmeldedaten des Pi. Es gibt keinen Self-hosted Runner auf MacBook oder SBC.

### 9.2 Workflow-Struktur

| Workflow | Trigger | Zweck |
|---|---|---|
| `ci.yml` | Pull Request, Push auf `main` | Go- und Frontend-Checks, Tests, Linting und Linux-ARM64-Cross-Build. |
| `release.yml` | Versionstag oder manueller Release-Start | Reproduzierbarer Build, Manifest, Checksums, Signatur und GitHub Release. |

Die Schema-, Fixture- und Match-Tests der Boardprofile laufen in `ci.yml`; einen eigenen Workflow dafür gibt es nicht (D-C103). Ein Workflow für SSH-Deployment auf reale Geräte ist ausdrücklich nicht vorgesehen.

### 9.3 Release-Artefakte

Das erste Releaseformat ist ein signiertes tar.gz-Bundle für Linux ARM64. Ein Release enthält mindestens:

```text
oarfish_<version>_linux_arm64.tar.gz
manifest.json
checksums.txt
checksums.txt.sig
install.sh
release-keys.json
release-keys.json.sig.<Root-Schlüssel-ID>
```

Die Liste der gültigen Release-Schlüssel und ihre Signaturen gehören ab TR1 zum Release (ADR 0013); das Bundle trägt dann auch die Signatur seines Komponentensatzes (`component-set.sig`).

Später können ARMv7, AMD64 und native Pakete hinzukommen. Das tar-basierte Bundle bleibt der kleinste gemeinsame Nenner für Installer und Updater.

### 9.4 Erstinstallation

Das Installationsskript:

1. erkennt Kernel, Architektur und `/etc/os-release`,
2. prüft systemd, freien Speicher und benötigte Basistools,
3. ermittelt das passende Release-Artefakt,
4. lädt Bundle, Manifest, Checksums und Signatur,
5. prüft Hash und Signatur,
6. legt Benutzer, Verzeichnisse und systemd-Unit an,
7. installiert nach `/opt/oarfish/releases/<version>`,
8. setzt `/opt/oarfish/current` atomar,
9. startet Oarfish und prüft `/healthz`,
10. zeigt Version und lokale URL an.

Das Skript muss klein, lesbar, idempotent und ohne versteckte Telemetrie sein.

### 9.5 GUI-basierter Self-Update-Prozess

Unter `System > Oarfish Update` zeigt die GUI:

- installierte Version,
- verfügbare Version,
- Updatekanal,
- Release Notes,
- Downloadgröße,
- Signaturstatus,
- erforderliche Migrationen,
- Rollbackfähigkeit.

Nach Bestätigung:

1. Release-Metadaten abrufen,
2. Architektur und Mindestversion prüfen,
3. Bundle in Staging herunterladen,
4. Hash und Signatur prüfen,
5. Konfiguration und freien Speicher prüfen,
6. neues Release-Verzeichnis anlegen,
7. vorherige gesunde Version als Rollbackziel markieren,
8. `current` atomar umschalten,
9. Dienst neu starten,
10. Healthcheck und kurze Sanity-Prüfung ausführen,
11. bei Fehler automatisch zurückrollen,
12. Ergebnis auditiert anzeigen.

Die Gesundheitsprüfung eines Updates umfasst den Weg der Person (bei LAN-Zugriff HTTPS auf der LAN-Adresse, Anmeldeseite, Anmelde-API), nicht nur `/healthz` (D-C101 Punkt 4).

### 9.6 Releasekanäle

- Es gibt die Kanäle `stable`, `preview` (Beta) und `dev`, wählbar in der GUI (ORB-UPD-009, D-C175).
- Ohne eigene Wahl gilt der Kanal der installierten Version: stabil bei `stable`, Beta bei `preview`, Entwicklungsstand bei `dev`.
- Ein Entwicklungsstand trägt `dev` im Versionszusatz und das Tag `dev-<Version>`; ältere Oarfish-Versionen bieten ihn nicht an.
- Plugins und Boardprofile besitzen eigene Versionen, müssen aber mit dem Core kompatibel sein.

### 9.7 Repository-Sichtbarkeit und Downloadzugriff

Gate G1 kann in einem privaten Repository erfolgen. Spätestens vor dem produktnahen Installer muss ein anonym lesbarer Releasekanal festgelegt werden. Der bevorzugte Zielzustand ist ein öffentliches GitHub-Repository mit öffentlichen Releases.

Ein privater Releasekanal mit dauerhaftem GitHub-Token auf dem Pi ist nicht die Defaultarchitektur. Falls er für frühe Entwicklung erforderlich ist, muss er als zeitlich begrenzter Entwicklungsmodus dokumentiert und später entfernt werden.

### 9.8 Signierung und Supply Chain

- Release-Builds laufen aus versionierten Tags.
- Actions verwenden minimale `permissions`.
- Drittanbieter-Actions werden auf unveränderliche Commit-SHAs gepinnt.
- `checksums.txt` wird mit einem Ed25519-basierten Release-Schlüssel signiert. Gültig ist er nur, wenn ihn die Liste der gültigen Release-Schlüssel nennt, die zwei von drei Root-Schlüsseln signiert haben (ADR 0013).
- Installer und Updater betten die drei öffentlichen Root-Schlüssel ein, keinen Release-Schlüssel. Ein Release-Schlüssel lässt sich mit einer neuen Liste widerrufen.
- Der Komponentensatz (Update Helper, Privilege Broker und ihre Units) braucht zusätzlich die Signatur des offline gehaltenen Komponentenschlüssels.
- Kein privater Schlüssel wird im Repository gespeichert. Root-Schlüssel und Komponentenschlüssel liegen nie auf GitHub.
- Installer und Updater vertrauen nicht allein auf HTTPS oder einen SHA-256-Wert aus derselben Downloadquelle.

## 10. Security, Datenschutz und AI Governance

### 10.1 Sicherheitsgrenzen

1. Browser ist nicht vertrauenswürdig.
2. Plugin ist nicht automatisch privilegiert.
3. LLM-Ausgabe ist nicht vertrauenswürdig.
4. Logs, Containerinhalte und externe Texte sind nicht vertrauenswürdig.
5. Boardprofil ist Datenquelle, kein ausführbarer Code.
6. Privilegierte Änderung erfolgt ausschließlich über den privilegierten Systemdienst (Update Helper und Privilege Broker, Zusammenlegung im Entwurfsblock zu prüfen, D-C101).
7. Update Helper und normaler Oarfish-Webprozess sind strikt voneinander getrennt.

### 10.2 Plugin-Berechtigungen

Beispielhafte Capabilities:

- `system.read`
- `service.read`
- `service.control:tailscaled`
- `package.install:tailscale`
- `network.read`
- `network.routes.write`
- `container.read`
- `container.control`
- `ai.context.read`

Berechtigungen müssen eng, verständlich und widerrufbar sein. Eine Capability darf nicht durch einen allgemeineren Shellzugriff ersetzt werden.

Das geschlossene Vokabular steht in ADR 0015 P4 (D-C121); hinzu kommen unter anderem `host.read:<Bereich>`, `package.remove:<ref>`, `container.deploy` und, reserviert, `files.source`. Jede Operation braucht genau eine Capability. `network.routes.write` wird im MVP nicht erteilt. Nie einem Plugin erteilt werden: Neustart und Herunterfahren, der Administrationsmodus, das Oarfish-Update, LAN- und Zertifikatseinstellungen und die Core-Operationen für Files und das Betriebssystem.

### 10.3 AI-Datenklassen

| Klasse | Beispiel | Standard |
|---|---|---|
| Öffentlich | Boardmodell, OS-Version, Oarfish-Version | nach Konfiguration teilbar |
| Betriebsdaten | CPU, Temperatur, Dienststatus, Logauszüge | explizite Zustimmung bei Cloudprovider |
| Sensibel | Hostnamen, IPs, Container- und Prozessnamen | standardmäßig minimieren |
| Secret | Tokens, Passwörter, private Schlüssel, Umgebungssecrets | niemals an Modell senden |

### 10.4 Supply-Chain-Anforderungen

- Lockfiles und reproduzierbare Builds.
- SBOM pro Release.
- Checksums und verpflichtende kryptografische Signaturen.
- Dependency- und Vulnerability-Scanning.
- Gepinnte Actions.
- Reviewpflicht für Änderungen an Broker, Profilen und Pluginmanifesten.
- Keine Installation aus unkontrollierten Curl-Pipes im Produktpfad.

### 10.5 Datenschutz

- Keine Telemetrie ohne Opt-in.
- Kein Cloudkonto für lokalen Betrieb erforderlich.
- Tailscale- und AI-Plugins sind optional.
- Diagnoseexporte entfernen Secrets und ermöglichen Vorschau vor Download.
- Auditdaten besitzen definierte Retention und Rotation.

## 11. Nichtfunktionale Anforderungen

| ID | Anforderung | Prio | Abnahmekriterium |
|---|---|---|---|
| ORB-NFR-001 | Oarfish Core Idle-RSS auf Zero 2 W soll 35 MB nicht überschreiten; 45 MB ist tolerierter SOLL-Grenzwert. | SOLL | Messung nach fünf Minuten Idle dokumentiert. |
| ORB-NFR-002 | Gesamter Oarfish-Prozesssatz soll im normalen Betrieb unter 80 MB Peak-RSS bleiben. | SOLL | Dashboard-, Log- und Plugin-Test bleibt im Budget. Plugin-Prozesse zählen zum Oarfish-Prozesssatz, die von ihnen verwalteten Fremddaemons nicht (D-C121). |
| ORB-NFR-003 | Idle-CPU soll unter 1 Prozent eines Kerns im Fünf-Minuten-Mittel liegen. | SOLL | Reproduzierbare Messung. |
| ORB-NFR-004 | Kaltstart bis `readyz` soll auf Zero 2 W unter zwei Sekunden liegen. | SOLL | Hardware-Abnahmeprotokoll dokumentiert den Wert. |
| ORB-NFR-005 | ARM64-Release inklusive Frontend soll unter 35 MB bleiben. | SOLL | CI dokumentiert Größe. |
| ORB-NFR-006 | Komprimiertes initiales Frontendbundle soll unter 750 KB bleiben. | SOLL | Bundlebudget in CI. |
| ORB-NFR-007 | Oarfish muss bei 512 MB RAM ohne dauerhafte Swap-Aktivität nutzbar bleiben. | MUSS | Abnahmetest auf Zero 2 W. |
| ORB-NFR-008 | Zielgerät benötigt keine Node.js-, Python- oder DB-Runtime. | MUSS | Frische Installation bestätigt. |
| ORB-NFR-009 | Schreiblast auf microSD muss minimiert werden. | MUSS | Keine hochfrequente Persistenz; Logs rotiert; Messung dokumentiert. |
| ORB-NFR-010 | Core-Funktionen müssen nach Ersteinrichtung ohne Internet funktionieren. | MUSS | Offline-Test besteht. |
| ORB-NFR-011 | UI-Kernpfade müssen tastaturbedienbar und auf WCAG 2.2 AA ausgelegt sein. | SOLL | Automatisierter und manueller Test. |
| ORB-NFR-012 | UI muss auf aktuellem Chromium, Firefox und Safari funktionieren. | SOLL | Smoke-Tests bestehen. |
| ORB-NFR-013 | Konfigurationsänderungen müssen validiert und atomar gespeichert werden. | MUSS | Unterbrechung hinterlässt keine unlesbare Konfiguration. |
| ORB-NFR-014 | Oarfish muss mit zeitweise instabiler WLAN-Verbindung umgehen. | MUSS | UI reconnectet; keine beschädigten Aktionen. |
| ORB-NFR-015 | Generic Mode muss auf unbekanntem ARM64-System sicher funktionieren. | MUSS | Keine board-spezifische Aktion, Core-Dashboard verfügbar. |
| ORB-NFR-016 | Profile und Plugins müssen getrennt vom Core aktualisierbar sein. | SOLL | Versionierte Bundles und Kompatibilitätsprüfung. Im MVP folgen die First-Party-Plugins der Core-Version (bewusste Abweichung, D-C121, ADR 0015 P2); getrennte Plugin-Updates kommen mit externen Plugins. |
| ORB-NFR-017 | Tailscale- und andere Fremddaemons zählen nicht zum Oarfish-Core-RSS, müssen aber in Ressourcenansicht sichtbar sein. | MUSS | UI trennt Oarfish und externe Dienste; Plugin-Prozesse erscheinen als Teil von Oarfish (D-C121). |

## 12. Test- und Abnahmekonzept

### 12.1 Testpyramide

| Ebene | Inhalt |
|---|---|
| Unit | Parser, OS-Erkennung, Hardwareerkennung, Profile, Policies, Manifest und Adapter. |
| Contract | REST, SSE, Plugin API, Broker, Update Manager und Providerinterfaces. |
| Integration | systemd, journald, APT, Netzwerkbackends, Docker, Podman und Tailscale in kontrollierten Umgebungen. |
| UI | Kernworkflows, Accessibility, Fehlerzustände, responsive Layouts und Update-Dialoge. |
| Hardware | Raspberry Pi Zero 2 W mit Raspberry Pi OS Lite 64-bit. |
| Release | GitHub Release, Installer, atomare Aktivierung, Healthcheck und Rollback. |
| Compatibility | Ubuntu Server LTS ARM64 nach der MVP-Basis. |

### 12.2 Hardware- und OS-Testmatrix

| Gerät | OS | Pflicht vor MVP |
|---|---|---|
| Raspberry Pi Zero 2 W | Raspberry Pi OS Lite 64-bit | ja |
| Raspberry Pi oder ARM64-Testsystem | Ubuntu Server LTS ARM64 | nein für MVP, verbindliches Folgeziel |
| Generic ARM64 Testumgebung | Debian- oder Ubuntu-Familie | ja für Generic Mode und Fixtures |
| Rockchip-Board | Armbian oder Ubuntu | nein, Post-MVP |
| ARMv7-Gerät | Debian-basiert | nein |

### 12.3 Abnahmetests

| ID | Test | Erwartetes Ergebnis |
|---|---|---|
| AT-001 | CI-Grundprüfung | Lint, Tests, Frontend und ARM64-Build sind grün. |
| AT-002 | OS-Erkennung Pi OS | Raspberry Pi OS wird aus `/etc/os-release` korrekt erkannt. |
| AT-003 | Hardwareerkennung Pi | Zero 2 W, Architektur, Kernel und Sensoren werden korrekt erkannt. |
| AT-004 | Hardware-OS-Trennung | Pi-Hardware und OS-Adapter können unabhängig getestet werden. |
| AT-005 | Generic Mode | Unbekanntes ARM64-System bleibt sicher nutzbar. |
| AT-006 | Installer | Frisches Pi OS wird aus signiertem Release erfolgreich installiert. |
| AT-007 | Reboot | Oarfish startet automatisch und bleibt erreichbar. |
| AT-008 | Reale Metriken | CPU, RAM, Temperatur, Storage und Uptime stimmen innerhalb Toleranz. |
| AT-009 | Serviceaktion | Bestätigung, Autorisierung, Aktion, Verifikation und Audit sind vollständig. |
| AT-010 | Update-Erkennung | GUI zeigt ein neueres kompatibles Release an. |
| AT-011 | Erfolgreiches Update | Neues Release wird atomar aktiviert und Healthcheck ist grün. |
| AT-012 | Rollback | Absichtlich fehlerhaftes Release aktiviert automatisch die vorherige Version. |
| AT-013 | Manipuliertes Release | Installer und Updater lehnen ungültige Signatur ab. |
| AT-014 | Tailscale nicht installiert | Plugin zeigt Setup-Zustand, Core funktioniert. |
| AT-015 | Tailscale Setup | Installation oder Anbindung, Login und Status funktionieren. |
| AT-016 | Keine Containerengine | Plugin zeigt Nicht-verfügbar-Zustand, Core bleibt nutzbar. |
| AT-017 | Containerengine | Liste, Details, Logs und Lifecycle funktionieren. |
| AT-018 | AI ohne Provider | Kein Netzwerkaufruf, nur Setup-Workflow. |
| AT-019 | AI read-only | Nur freigegebene Daten, keine Zustandsänderung und kein Shellzugriff. |
| AT-020 | Pluginfehler | Fehlerhaftes Plugin blockiert den Core nicht. |
| AT-021 | Ressourcenbudget | Messwerte werden dokumentiert und MUSS-Grenzen eingehalten. |
| AT-022 | microSD-Schreiblast | Keine unbeschränkten Logs oder hochfrequente Schreibschleifen. |
| AT-023 | Secrets | Keys erscheinen nicht in UI, Browserstorage, Journal oder Action-Logs. |
| AT-024 | GUI-Komplettheit | Kein normaler Produktpfad benötigt Shell, YAML oder Dateiedit. |
| AT-025 | Accessibility | Kernpfade funktionieren ohne Maus. |
| AT-026 | Offline-Betrieb | Core funktioniert nach Setup ohne Internet. |
| AT-027 | Ubuntu Architecture Readiness | Adaptergrenzen und Fixtures zeigen, dass Ubuntu ohne Core-Rewrite integrierbar ist. |
| AT-028 | LAN-Zugriff über HTTPS | Fingerabdruck sichtbar, kein Start ohne TLS bei nicht-lokaler Adresse. |
| AT-029 | Files | Kein Verlassen der Wurzel, Sperrliste, Symlinks; Ändern nur im Administrationsmodus und nie als root; Papierkorb; Archive ohne Ausbruch; veraltetes Speichern wird abgelehnt (ORB-FIL-006, -007). |
| AT-031 | Netzwerkfreigaben | Einhängen nur privater Adressen, Kennwort nirgends lesbar, nicht erreichbare Freigabe blockiert nichts, Lesen und Schreiben auf beiden Karten gegen echte SMB- und NFS-Gegenstellen (ORB-FIL-008 bis -010). |
| AT-032 | App-Liste, App-Update, Prüfzeichen | Neue Liste ohne Release, Ablehnung falscher Listen, Update und Rückkehr mit Daten auf beiden Karten; Nachweisdateien der Apps des MVP. |
| AT-033 | Eigene Container | Öffentliches und privates Image, Ablehnung aller Punkte von ORB-CNT-016, Test-Token nirgends lesbar, auf beiden Karten. |
| AT-034 | Zweiter Faktor | Anmeldung mit Code und mit Wiederherstellungscode, kein Code zweimal, Rückweg auf der Hardware, kein Geheimnis in Audit oder Log. |
| AT-035 | Vertrauter Browser | Ohne Code nur mit Cookie und Passwort, Ablauf nach 30 Tagen, Entfernen und Passwortänderung wirken. |
| AT-036 | Netzwerk-Einstellungen | Auf beiden Referenzkarten: jede Änderung einmal bestätigt, einmal ohne Bestätigung zurückgenommen, einmal durch Stromtrennen vor der Bestätigung zurückgesetzt; kein Passwort in Audit, Log oder Prozessliste. |
| AT-037 | SSH-Zugang | Auf beiden Referenzkarten: aus und ein, auch nach Neustart; Passwortanmeldung aus und ein; Anmeldung mit Schlüssel bleibt möglich; ungültige Konfiguration wird nicht aktiv; Einschalten ohne installierten SSH-Server installiert ihn, ohne dass dabei eine nicht gewählte Passwortanmeldung offen ist. |
| AT-038 | Eigene Freigaben (nach dem MVP) | Erstellen, Lesen, Schreiben und Beenden von macOS und Windows, verbotene Ordner, Gast und falsches Kennwort, Neustart, fremdes Samba bleibt unberührt (ORB-FIL-012 bis -016). |
| AT-030 | Verlauf (nach dem MVP, D-C101) | Schreiblast und Leerlauf-CPU mit eingeschalteter Hintergrundmessung. |
| AT-039 | LibreChat-Ersteinrichtung | Auf der Ubuntu-Karte beziehungsweise unterstützter Hardware mit ausreichend Speicher, nicht auf der Zero 2 W (ADR 0019 A25): erstes Admin-Konto mit leeren Benutzerdaten, vorhandenes Konto bleibt bei erneutem Hinzufügen unverändert, Registrierung nach Start und Update zu, leerer Bestand wird mit `account_required` abgelehnt; Passwort nirgends lesbar (ORB-CNT-018). |
| AT-040 | Einstellungen je App | Auf beiden Karten mit einer signierten App-Liste: Port und Speicher ändern, Variable setzen und ändern, gesperrte Variable ablehnen, Rückfall bei nicht antwortender App, Stromausfall während des Speicherns; App mit Funk-Stick, HTTPS-App und Netzfilter-App. |

### 12.4 Nachweisführung

- Jede MUSS-Anforderung wird mindestens einem Test zugeordnet.
- GitHub Actions archiviert Testberichte, Buildgrößen und Release-Metadaten.
- Hardwaremessungen nennen Gerät, Revision, OS, Kernel, Commit und Messmethode.
- Nicht physisch verifizierte Kombinationen erhalten nie den Status Verified.
- Nicht implementierte Funktionen werden klar ausgeschlossen und nicht als funktionierende Beta dargestellt.

## 13. Betrieb, Recovery und Observability

### 13.1 Health und Diagnose

- `/healthz`: Prozess lebt und Kerninitialisierung ist abgeschlossen. Die Antwort darf die Oarfish-Version nennen; sie gehört zur Datenklasse "Öffentlich" (10.3) und ist kein Gerätedatum (D-C57).
- `/readyz`: Konfiguration, Profile und erforderliche lokale Ressourcen sind bereit.
- `/api/v1/about`: Version, Commit, Builddatum, Architektur, Boardprofil und Plugins.
- Die Gesundheitsprüfung eines Updates umfasst den Weg der Person (bei LAN-Zugriff HTTPS auf der LAN-Adresse, Anmeldeseite, Anmelde-API), nicht nur `/healthz` (D-C101 Punkt 4).
- Strukturierte Logs mit Level, Komponente, Plugin und Korrelations-ID.
- Diagnosepaket mit Vorschau und Secret-Redaction.

### 13.2 Backup und Wiederherstellung

Sicherung und Wiederherstellung der Oarfish-Einstellungen sind im MVP ein First-Party-Plugin mit Oberfläche (6.14, D-C146). Der frühere dokumentierte Kopierweg (D-C69) entfällt dadurch.

Ein vollständiges Gerätebackup mit Betriebssystem ist nicht Teil des MVP, ebenso nicht die Sicherung der Daten in Apps.

### 13.3 Recovery-Modi

- Start ohne Plugins durch Recovery-Flag: die als Root angelegte Datei `/etc/oarfish/no-plugins` (D-C121).
- Fallback auf vorheriges Oarfish-Release.
- Deaktivierung eines fehlerhaften Plugins ohne UI-Zugriff über eng dokumentierten Notfallpfad: dieselbe Datei schaltet alle Plugins ab; Core und Broker beachten sie. Sie ist ein Recovery-Pfad, kein normaler Produktpfad.
- Zurücksetzen der Netzwerkbindung auf Loopback.
- Keine automatische Änderung von Bootloader oder Partitionstabelle.

### 13.4 Updates

Oarfish Core, Profile und Plugins besitzen getrennte Versionen. Der Core-Updater ist kein Plugin. Er muss auch dann funktionieren, wenn alle Plugins deaktiviert sind.

Ein Core-Update zeigt Herkunft, Signaturstatus, Kompatibilität, Migrationshinweise und Rollbackfähigkeit. Der Updater speichert keine dauerhaften GitHub-Credentials für den normalen öffentlichen Releasepfad.

## 14. Schrittweiser Realisierungsplan mit dem Implementierungsagenten

### 14.1 Arbeitsmodus

Nach Freigabe erhält der Implementierungsagent keinen allumfassenden Implementierungsauftrag. Jede Session bearbeitet genau ein Gate oder ein klar abgegrenztes Teilpaket. Am Ende stehen getesteter Code, aktualisierte Dokumentation, ein sauberer Commit und ein messbares Exit-Kriterium.

Die dauerhaften Regeln für den Implementierungsagenten stehen in `docs/AGENT_RULES.md` (Entscheidung D-C79). Der Agent liest diese Datei zu Beginn jeder Session vollständig; ein Gate-Prompt ergänzt sie um den Umfang des Gates und hebt keine Regel auf. Die Datei nennt weder Werkzeug noch Hersteller.

Der Implementierungsagent muss vor jeder Arbeit:

1. Dieses Pflichtenheft, `docs/AGENT_RULES.md` und den aktuellen Gate-Prompt lesen.
2. Bestehenden Code und CI-Status prüfen.
3. Nur den freigegebenen Scope implementieren.
4. Tests und Abnahmekriterien ausführen.
5. Keine nächste Stage ungefragt beginnen.

### 14.2 Stage-Gates

| Gate | Ziel | Lieferumfang | Exit-Kriterium |
|---|---|---|---|
| G0 | Pflichtenheft | Scope, Plattformbaseline, Delivery Flow und Pluginmodell. | Version 0.3 freigegeben. |
| G1 | Repository und CI | Repo-Struktur, Go/Svelte-Skeleton, Tests, ARM64-Build und Docs. | CI grün, kein Release und kein Deployment. |
| G2 | Release Pipeline | Signiertes Linux-ARM64-Bundle, Manifest, Checksums und GitHub Release. | Release aus Tag reproduzierbar erstellt. |
| G3 | Installer | `install.sh`, OS- und Architekturprüfung, systemd-Installation und Healthcheck. | Frisches Pi OS erfolgreich installiert. |
| G4 | Oarfish Core und Board Detection | OS-, Hardware- und Capability-Erkennung, Generic Mode und Geräteseite. | Pi korrekt erkannt, Ubuntu-Adaptergrenze vorhanden. |
| G5 | Embedded Dashboard | CPU, RAM, Temperatur, Frequenz, Storage, Netzwerk und Alerts. | Reale Daten innerhalb Budgets. |
| G5.1 | Lokaler Zugriffsschutz und Audit-Grundlage | Erstkonto-Einrichtung (ORB-ONB-002), lokales Administratorkonto mit Anmeldung, Abmeldung und Passwortänderung (ORB-AUTH-001), serverseitig invalidierbare Sitzungen mit sicheren Cookies (ORB-AUTH-002), Rate-Limit für Anmeldeversuche (ORB-AUTH-003), CSRF- und Herkunftsschutz (ORB-SEC-004), restriktive Datei-Rechte (ORB-SEC-005), Audit-Log (ORB-SEC-006) ohne Secrets (ORB-SEC-007). G5.1 bleibt auf Loopback beschränkt; die explizite Konfiguration für nicht-lokale Bindung behandelt der Design-Stopp D-D10 vor dem MVP-Release (D-C48, ADR 0009). Design-Stopp mit ADR zu Passwort-Hashing, Sitzungsspeicher, Audit-Speicher unter Berücksichtigung der microSD-Schreiblast und Erstkonto-Einrichtung. | Zustandsändernde Endpunkte lehnen Anfragen ohne gültige Sitzung und ohne CSRF-Schutz ab; Audit-Einträge enthalten keine Secrets; Anmeldung auf dem Raspberry Pi verifiziert. |
| G6 | Self-Update | GUI, Update Manager, Signaturprüfung, atomare Aktivierung und Rollback. Update Helper als separater privilegierter Prozess. Teilschritte G6.0 bis G6.10 nach ADR 0010 (D-C53, D-C63). | Erfolgs- und Fehlerupdate auf Pi verifiziert. G6 ist erst mit G6.10 abgeschlossen. |
| G6.10 | Austausch von Update Helper und Units durch GUI-Update | Eigene Bestätigung, Prüfung der Unit-Dateien gegen fest einkompilierte Regeln, Rollback des Helpers, Schlüsselregel (D-C54, D-C60, ADR 0010, U15). | Austausch von Update Helper und Units mit dem Produktionsschlüssel auf dem Pi verifiziert; Fehlerfälle nachgewiesen und gekennzeichnet. |
| G7 | System Core | Dienste, Journal, Prozesse, Reboot und Shutdown. Privilege Broker mit fester Allowlist (ORB-SEC-002). Journal und Prozesse gehören zum MVP (D-C164). | Sicherer Dienstneustart End-to-End. Reboot und Shutdown auf dem Referenzgerät nachgewiesen (Nachweisklasse D, D-C87). |
| G8 | Plugin Runtime | Manifest, Lifecycle, Capability-Modell und Beispielplugin. Capability-Prüfung im Broker (ORB-SEC-003). Host-Inventar und Plugin-Vertrag. Teilschritte G8.1 bis G8.3 nach ADR 0015 P9 (D-C121). | Fehlerhaftes Plugin blockiert Core nicht. |
| G9 | Tailscale Plugin | Setup, Login, Status, Enable/Disable und Audit. Installation per GUI über eine typisierte Broker-Aktion (eigener Entwurfsstopp). | Realer Workflow auf Pi. |
| ST2 | Laufwerke verwalten | Laufwerke zeigen, formatieren, ein- und aushängen, RAID 1 (ADR 0018, D-C138); nach dem Release mit F2 und vor G10. | ORB-STO-005 und ORB-STO-008 bis -012 nachgewiesen. |
| G10 | Containers Plugin | Engine Detection, Liste, Details, Logs und Lifecycle; danach App-Liste, App-Updates und eigene Container (ADR 0023, D-C147). | Mindestens eine reale Engine verifiziert. |
| BK1 | Backup Plugin | Sicherung und Wiederherstellung der Oarfish-Einstellungen (6.14, D-C146); Entwurfsstopp BK0 davor; nach G10 und vor G13. | ORB-BAK-001 bis -009 nachgewiesen. |
| G11 | Oarfish Assist | Provider-Setup, Read-only Tools, Redaction und UI. | Nach dem MVP (D-C143). Reale read-only Diagnose. |
| G12 | Ubuntu Qualification | Ubuntu Server LTS ARM64 Adapter und physische oder gleichwertige Qualifikation. | Nach dem MVP (D-C101); im MVP Vorbereitung (16 Punkt 10) und die Qualifizierung von Ubuntu 26.04 in `v0.1.0-alpha.35` (D-C168). |
| G13 | Hardening und MVP | Security Review, UX, Performance, Dokumentation und Release. | Alle MVP-MUSS-Abnahmen bestanden. |
| Post-MVP | Weitere SBCs | Armbian, Rockchip und weitere Boardfamilien. | Je Board dokumentierter Supportstatus. |

G6 beginnt erst, wenn G5.1 PASS ist. G7 beginnt erst, wenn G6 einschließlich G6.10 abgenommen ist.

Die Reihenfolge der weiteren Arbeit nach D-C101 Punkt 5, D-C103, D-C104, D-C120 und D-C122 ist: C2, kurze Ubuntu-Probe UBU0, der Schritt UF1 mit N1 und ST1 (D-C104), Entwurfsblock DB1 (D-D10, D-D12, privilegierter Systemdienst, Operationen für OS-Updates; Entscheidungen D-C105 bis D-C108, ADR 0012 bis 0014 angenommen), eine Transition TR1, F1 und F2 (Files, lesend), H1 (Einstellungsspeicher), SET1; danach nach D-C120 und D-C122: Entwurf G8.0, G8, visuelle Überarbeitung VR1 (VR0, VR1a, VR1b; nach G8.3 und vor G9.0, D-C122), Entwurf G9.0 und G9, F1, F2 und F3 (Files; D-C136), ONB1, ST2 (Laufwerke verwalten; D-C138), Container-Probe ENG0 mit dem Entwurfsstopp vor G10, G10, BK1 (Backup; D-C146, Entwurfsstopp BK0), OS- und Kernel-Updates über die GUI (OSU1, Entwurf in DB1, Umsetzung nach TR1), G13; G11 folgt nach dem MVP (D-C143); die Gate-Kennungen bleiben unverändert. Die Zuordnung zu den Releases bis zum MVP (`v0.1.0-alpha.35` bis `-alpha.38`) steht in D-C162. Neben den Gates gibt es Entwurfsstopps ohne Gate-Kennung: D-D10 (LAN-Zugriff und HTTPS; standardmäßig eingeschaltet, D-C105; entschieden mit ADR 0012, D-C106), H1 (Einstellungsspeicher; der Verlauf folgt nach dem MVP) und F1 (Files, lesend). Ihre Ergebnisse stehen in `docs/ROADMAP.md` und `docs/DECISIONS.md`.

### 14.3 Prompt-Struktur für den Implementierungsagenten

Jeder Gate-Prompt enthält:

- Rolle und Ziel der Session,
- verbindliche Quelldokumente,
- In-Scope- und Out-of-Scope-Liste,
- erwartete Dateien und Architekturgrenzen,
- Test- und Abnahmekriterien,
- Regeln für Git und GitHub Actions,
- Abschlussformat mit Ergebnissen und offenen Punkten.

Gate-Prompts werden außerhalb des Repositorys geführt; im Repository gelten dieses Pflichtenheft, die ADRs und die Regeldatei `docs/AGENT_RULES.md`. Ein Gate-Prompt beginnt mit dem Hinweis, diese Datei zuerst zu lesen, und wiederholt die dauerhaften Regeln nicht; er enthält aber jeden gatespezifischen Wert, den der Agent braucht, weil private Dokumente für ihn nicht sichtbar sind. Die Aktualisierung der Statuszeile des Gates in `docs/ROADMAP.md` gehört zur Definition of Done jedes Gates und jeder Aufgabe.

## 15. Risiken und Gegenmaßnahmen

| ID | Risiko | Bewertung | Gegenmaßnahme |
|---|---|---|---|
| R-01 | Zu breiter Board-Support ohne reale Hardwaretests | hoch | Supportstufen, Verified nur mit physischem Nachweis, Generic Mode. |
| R-02 | Raspberry-Pi-OS-Sonderfälle werden in den Core hartcodiert | hoch | Hardware- und OS-Trennung, Capability Detection, Ubuntu-Fixtures. |
| R-03 | Ressourcenlimit des Zero 2 W | hoch | Single Binary, keine DB, adaptive Intervalle und harte Budgets. |
| R-04 | microSD-Verschleiß | hoch | Logrotation, kein Metrics Store, Schreibbündelung und Caches. |
| R-05 | Instabiles WLAN während Update | hoch | Vollständiger Download vor Aktivierung, atomarer Symlink und Rollback. |
| R-06 | Release Supply Chain wird kompromittiert | hoch | Signaturprüfung, minimale Actions-Rechte, gepinnte Actions und reproduzierbare Metadaten. |
| R-07 | Privates Repository erschwert Installer und Updates | mittel | Vor Gate G2 öffentlichen Releasekanal festlegen, kein dauerhaftes Token als Default. |
| R-08 | Tailscale wird unbeabsichtigt Core-Abhängigkeit | mittel | Pluginvertrag und Installations- sowie Update-Test ohne Tailscale. |
| R-09 | Docker-Socket führt zu Root-Aequivalent | hoch | Explizite Warnung, separater Adapter, keine automatische Rechteerweiterung. |
| R-10 | Plugin Supply Chain | hoch | MVP nur First-Party, Signaturmodell vor externen Plugins. |
| R-11 | LLM-Halluzination oder Prompt Injection | hoch | Read-only MVP, typisierte Tools, Redaction und Quellen. |
| R-12 | Kernel-, Netzwerk- und Bootunterschiede zwischen Pi OS und Ubuntu | hoch | Capability Detection und getrennte OS-Adapter, keine festen Pfade. |
| R-13 | Scope Creep durch Armbian- und Boardvielfalt | hoch | Pi Zero 2 W als einziges MVP-Gate, weitere Boards Post-MVP. |
| R-14 | Plugin-UI wirkt inkonsistent | mittel | Gemeinsames Designsystem, UI-Slots und Reviewregeln. |

## 16. Definition of Done für das MVP

Der MVP gilt als abgenommen, wenn:

1. Ein GitHub-Repository mit vollständiger, versionierter Dokumentation existiert.
2. Pull Requests automatisierte Tests, Linting und Linux-ARM64-Build durchlaufen.
3. Ein signiertes Linux-ARM64-Release aus einem Versionstag erstellt werden kann.
4. `install.sh` Oarfish auf einem frischen Raspberry Pi OS Lite 64-bit installiert.
5. Oarfish nach Reboot automatisch startet und erreichbar ist.
6. Ein neues Release über die GUI erkannt, installiert und verifiziert werden kann.
7. Ein fehlerhaftes Update automatisch auf die vorherige gesunde Version zurückrollt.
8. Raspberry Pi Zero 2 W mit Raspberry Pi OS Lite 64-bit als Verified dokumentiert ist.
9. Hardware- und OS-Erkennung getrennt implementiert sind.
10. Ubuntu Server LTS ARM64 ohne grundlegenden Core-Umbau integrierbar ist und durch Fixtures oder Adaptertests vorbereitet wurde.
11. Board, OS, Kernel, Sensoren und Supportstatus korrekt angezeigt werden.
12. Dashboard sowie Dienste (Anzeigen, Neustart), Reboot und Shutdown auf realer Hardware funktionieren.
13. Tailscale als optionales Plugin eingerichtet (einschließlich Installation), gesteuert und deaktiviert werden kann.
14. Containerplugin mit mindestens einer realen Engine funktioniert.
15. (Entfällt für das MVP, D-C143: Oarfish Assist folgt danach.)
16. Core ohne Tailscale, Containerengine und AI-Provider vollständig startet.
17. GUI-Kernpfade kein Terminal, YAML oder Dateiedit benötigen und nach der Erstinstallation kein Installer-Lauf, ssh oder Shell nötig ist.
18. Ressourcen-, Schreiblast- und Startzeitmessungen die MUSS-Grenzen einhalten.
19. Security Review für Auth, Broker, Plugins, Updatepfad, Container, TLS-Zugriff und Files dokumentiert ist.
20. Es keinen bekannten kritischen oder hohen unbehandelten Security-Fund im MVP-Pfad gibt.
21. Die Netzwerkansicht Standardroute und DNS zeigt.
22. Oarfish im lokalen Netz über HTTPS erreichbar ist.
23. Files feste Wurzeln zeigt, Dateien ansehen und herunterladen lässt, im Administrationsmodus die Funktionen von ORB-FIL-006 und -007 hat und Netzwerkfreigaben nach ORB-FIL-008 bis -010 einbindet.
24. Das Backup Plugin Einstellungen sichert und auf neuer Hardware wiederherstellt (ORB-BAK-001 bis -009).
24. Betriebssystem-Updates über die GUI ohne Shell ausführbar sind.
25. Ein zweiter Faktor nach ORB-AUTH-004 und -005 zuschaltbar ist.

## 17. Verbleibende Entscheidungen und Defaultwerte

Keine der folgenden Entscheidungen blockiert Gate G1. Sie werden spätestens vor dem genannten Gate verbindlich getroffen.

| ID | Entscheidung | Default / Empfehlung | Fällig |
|---|---|---|---|
| D-01 | Repository-Name | `oarfish` | G1 |
| D-02 | Repository-Sichtbarkeit | G1 zunächst privat, vor produktnahem Installer öffentlicher Releasekanal | G2 |
| D-03 | Lizenz | Vor Öffnung des Repositories entscheiden, Apache-2.0 ist technischer Default | G2 |
| D-04 | Release-Signierung | Ed25519-basiert, bevorzugt Minisign-kompatibel | G2 |
| D-05 | Dev-OS | Raspberry Pi OS Lite 64-bit auf Zero 2 W | bestätigt |
| D-06 | Ubuntu-Ziel | Ubuntu Server LTS ARM64, nicht Ubuntu Core | bestätigt |
| D-07 | MVP-Authentifizierung | Lokales Single-Admin-Konto mit sicherer Session | G5.1 |
| D-08 | Erste Containerengine | Nach Ressourcen- und Supporttest auf dem Pi entscheiden | G10 |
| D-09 | AI-Provider | OpenAI-kompatibler Remote-Endpoint plus Ollama-kompatibler lokaler Endpoint | G11 |
| D-10 | ARMv7 | Kein erster Release, später optional | Post-MVP |
| D-11 | UI-Sprache | Deutsch als Default, Englisch technisch vorbereitet | bestätigt |
| D-12 | Produktbezeichnung | `Oarfish, SBC and Embedded Linux Management` | bestätigt |

Das erste physische Rockchip-Testgerät ist keine offene MVP-Entscheidung. Es wird erst relevant, wenn eine konkrete Rockchip-Kombination den Status Verified erhalten soll.

## 18. Glossar, Referenzen und Versionshistorie

### 18.1 Glossar

| Begriff | Bedeutung |
|---|---|
| SBC | Single-Board-Computer, zum Beispiel Raspberry Pi oder Rockchip-Board. |
| SoC | System-on-Chip, zentrale Prozessor- und Peripherieplattform eines Boards. |
| Board Profile | Oarfish-Datenmodell für ein konkretes Board. |
| OS Adapter | Betriebssystemspezifische Implementierung, getrennt vom Hardwareprofil. |
| Capability | Eng definierte, technisch überprüfbare Fähigkeit eines Systems oder Plugins. |
| Generic Mode | Sicherer Betrieb ohne spezifisches Boardprofil. |
| Plugin | Optionales Oarfish-Modul mit Manifest und expliziten Berechtigungen. |
| Privilege Broker | Eng begrenzter Prozess für autorisierte Systemaktionen. |
| Update Helper | Eng begrenzter Root-Helper für Oarfish-Aktivierung und Rollback. |
| Verified | Physisch getestete Board- und OS-Kombination. |
| Pull-Update | Das Zielgerät lädt ein Release selbstständig, statt von CI aus bespielt zu werden. |

### 18.2 Normative Dokumente im Repository

| Datei | Zweck |
|---|---|
| `docs/PFLICHTENHEFT.md` | Verbindliche Produkt- und Systemanforderungen. |
| `docs/AGENT_RULES.md` | Dauerhafte Regeln für den Implementierungsagenten (D-C79). |
| `docs/adr/` | Architekturentscheidungen und ihre Begründung. |
| `docs/PLUGIN_CONTRACT.md` | Plugin-Vertrag: wie Plugins sich einfügen, verhalten und aussehen; eigene Version, Änderung nur mit Entscheidung (D-C121). |
| `README.md` | Einstieg, Build und Projektstatus. |

### 18.3 Informative Referenzen

- Armbian Documentation: https://docs.armbian.com/
- Raspberry Pi Documentation: https://www.raspberrypi.com/documentation/
- Ubuntu Server Documentation: https://documentation.ubuntu.com/server/
- GitHub Actions Documentation: https://docs.github.com/actions
- GitHub Releases REST API: https://docs.github.com/rest/releases
- Tailscale Documentation: https://tailscale.com/kb/

### 18.4 Versionshistorie

| Version | Datum | Änderung |
|---|---|---|
| 0.1 | 21. Oktober 2026 | Initialer Entwurf mit generischem Linux- und Single-Host-Fokus. |
| 0.2 | 21. Oktober 2026 | Fokus auf ARM-SBCs, Board Profiles und First-Party-Plugins. |
| 0.3 | 22. Oktober 2026 | Pi Zero 2 W als einziges MVP-Referenzgerät, Raspberry Pi OS zuerst, Ubuntu Server LTS ARM64 als verbindliches Folgeziel, pull-basierte GitHub-Releases, Installationsskript und GUI-Self-Update; Self-hosted Runner und Push-Deployment entfernt. |
| 0.3.1 | 23. Oktober 2026 | Produkt von Orbit in Oarfish umbenannt (Name, Binary, Pfade, Repository). Anforderungs-IDs `ORB-*` bleiben unverändert. |
| 0.3.2 | 27. Oktober 2026 | Abschnitt 3.2: Andere Raspberry-Pi-Modelle sind Compatible, sobald ein Board- oder Familienprofil existiert; bis dahin Generic mit den erkannten Pi-Fähigkeiten (Entscheidung D-C26, ADR 0007). |
| 0.3.3 | 27. Oktober 2026 | Abschnitt 14.2: neues Gate G5.1 "Lokaler Zugriffsschutz und Audit-Grundlage" zwischen G5 und G6, G6 setzt G5.1 PASS voraus (D-C27); Update Helper in G6, Privilege Broker in G7, Capability-Prüfung im Broker in G8 (D-C28); bis G5.1 PASS keine nicht-lokale Listen-Adresse (D-C29); Abschnitt 17: D-07 fällig in G5.1; Abschnitt 6.4: Anforderungs-IDs ORB-UPD-001 bis 003 in ORB-OSU-001 bis 003 umbenannt, Abschnitt 6.12 unverändert (D-C30); Kopfzeile: Status und Stand aktualisiert. |
| 0.3.4 | 28. Oktober 2026 | Abschnitt 8.2: Zeilen `/etc/oarfish/secrets/` und `/var/lib/oarfish/` präzisiert; vom Dienst geschriebene Geheimnisse und Zustände (Konto, Setup-Token, Audit) liegen unter `/var/lib/oarfish`, `/etc/oarfish/secrets/` bleibt für vom Betreiber bereitgestellte, nur gelesene Secrets (D-C47, ADR 0009); Abschnitt 14.2, Zeile G5.1: explizite Konfiguration für nicht-lokale Bindung aus dem Lieferumfang entfernt, G5.1 bleibt auf Loopback beschränkt, die Bindung behandelt der Design-Stopp D-D10 vor dem MVP-Release (D-C48, ADR 0009); Kopfzeile: Stand aktualisiert. |
| 0.3.5 | 2. November 2026 | Abschnitt 8.1: Update Manager als unprivilegiert gekennzeichnet (Erkennung, Download in den Cache, Vorabprüfung); Abschnitt 8.2: neue Zeile `/var/lib/oarfish-update/` für den root-eigenen Zustand des Update Helpers, "Updatezustand" aus der Zeile `/var/lib/oarfish/` entfernt (D-C58); Abschnitt 8.6: Aufgaben des Update Helpers um eigenen Zustand, Lesen des Dienstzustands und Austausch der eigenen Komponenten ergänzt (D-C54); Abschnitt 9.6: Prerelease-Regel (D-C59); Abschnitt 10.1 Punkt 6: Broker oder Update Helper; Abschnitt 13.1: `/healthz` darf die Version nennen (D-C57); ORB-REL-002: Abnahmespalte nennt die Prüfungen des MVP; Abschnitt 14.2: Zeile G6 um die Teilschritte G6.0 bis G6.10 ergänzt, neue Zeile G6.10, G7 beginnt erst nach G6.10 (D-C63); Kopfzeile: Dokumentversion und Stand aktualisiert (D-C62, ADR 0010). |
| 0.3.6 | 3. November 2026 | Abschnitt 8.2: Komponentenbaum des Update Helpers ergänzt (`/opt/oarfish/components/<id>/`, Links `active` und `known-good`, `/usr/libexec/oarfish-update-helper` als Link auf `components/active`, Unit-Links in `/etc/systemd/system`, `/run/oarfish-update/` für den Socket des Helpers) und Hinweis, dass das Journal flüchtig sein kann (Konflikt C10 aus ADR 0010, nach den Beobachtungen aus G6.1); Kopfzeile: Dokumentversion und Stand aktualisiert (D-C64, ADR 0010). |
| 0.3.7 | 3. November 2026 | Kopfzeile, Abschnitte 0.2 (B-09), 0.3, 0.4, 2.1, 2.4, 9.1 und 14: Name des Entwicklungswerkzeugs durch "Implementierungsagent" ersetzt, Titel von Abschnitt 14 und Eintrag in der Inhaltsübersicht angepasst; Abschnitt 14.1: Der Implementierungsagent liest dieses Pflichtenheft und den aktuellen Gate-Prompt, der Verweis auf die lokale Regeldatei entfällt; Abschnitt 14.3: Verweis auf den ersten Gate-Prompt ersetzt durch den Satz, dass Gate-Prompts außerhalb des Repositorys geführt werden; Abschnitt 18.2: Zeilen für die lokale Regeldatei des Agenten und für das Verzeichnis der Gate-Prompts entfernt; Kopfzeile: Dokumentversion aktualisiert (D-C65). |
| 0.4.0 | 6. November 2026 | Anforderungen des Entscheidungspakets R1 (D-C69 bis D-C76, ADR 0008, Ergänzung nach R1): Abschnitt 4.1 und 4.3 (LAN-Zugriff über HTTPS, Files lesend, optionaler Verlauf; Schreiben in Files, WLAN ändern, OS-Updates ausführen und Datenträgerverwaltung nicht im MVP); ORB-GEN-006 (Deutsch und Englisch vollständig, Sprache folgt dem Browser); ORB-DASH-006 und neu ORB-DASH-008 (optionaler Verlauf, Hintergrundmessung nur auf Einschalten); ORB-LOG-001 von MUSS auf SOLL, ORB-LOG-002 für jede Anzeige von Logs und Systemdateien; ORB-OSU-001 unter Bedingung, ORB-OSU-002 nach dem MVP; ORB-STO-007 und ORB-NFR-009 (Verlauf mit fester Obergrenze, Schreibhäufigkeit nach Medientyp); ORB-NET-001 (Standardroute und DNS) und ORB-NET-003 (WLAN nur anzeigen); ORB-ONB-003 und ORB-SEC-010 (Bindung außerhalb von Loopback nur durch Wahl beim Installieren), neu ORB-SEC-011 (nur HTTPS bei nicht-lokaler Bindung); ORB-UPD-001 (Update-Hinweis, in Übereinstimmung mit ADR 0010, A11.1); neuer Abschnitt 6.13 mit ORB-FIL-001 bis ORB-FIL-005; Abschnitt 7.2 (neue Navigation, erster Eintrag "Dashboard" statt "Home", auch in 1.5, 4.1, UC-02, ORB-DASH-001 und ORB-DASH-007); Abschnitt 8.2 (Einstellungen, Verlaufsschnappschuss, TLS-Zertifikat); Abschnitt 12.3 (AT-028 bis AT-030); Abschnitt 13.2 (Sicherung als dokumentierter Kopierweg); Abschnitt 14.2 (Reserve in G7, Installation in G9, Umsetzungsreihenfolge G10, G9, G11, Entwurfsstopps D-D10, H1 und F1); Abschnitt 16 (Punkte 12, 13 und 19 angepasst, neue Punkte 21 bis 23); Kopfzeile: Dokumentversion, Status (Gates G0 bis G5.1) und Stand. Die Wurzeln von Files, Intervalle und Schreibzahlen des Verlaufs, die WLAN- und DNS-Quelle sowie die Anzeige von Betriebssystem-Updates sind offen. Nichts davon ist auf einem Gerät verifiziert. |
| 0.4.1 | 6. November 2026 | Abschnitt 6.4, ORB-OSU-001: Ergebnis des Geräte-Spikes S1 (Anzeige verfügbarer Updates nicht ohne Programmaufruf möglich, nicht im MVP-Umfang, kann nach G7 folgen; D-C78, ADR 0008, Ergänzung nach S1); Kopfzeile: Dokumentversion. Sonst unverändert. |
| 0.4.2 | 7. November 2026 | Abschnitt 14.1 und 14.3 sowie 18.2: Die dauerhaften Regeln für den Implementierungsagenten stehen als `docs/AGENT_RULES.md` im Repository (D-C79, ändert D-C65 Teil 1); Gate-Prompts verweisen darauf und wiederholen die Regeln nicht; Statuszeile in `docs/ROADMAP.md` gehört zur Definition of Done. Kopfzeile: Dokumentversion und Stand. Sonst unverändert. |
| 0.4.3 | 23. November 2026 | Entscheidungen zum Entwurfsstopp G7.0 (D-C87, ADR 0011 Ergänzung A1, ADR 0010 A19, ADR 0009 A7): Abschnitt 6.3, ORB-PWR-002: verbundene Benutzer sind andere Oarfish-Sitzungen und offene Live-Ansichten, keine Anmeldesitzungen am Gerät (D-C87, Punkt 11); Abschnitt 6.4, ORB-SVC-003: Dienste, die den Zugang trennen können (SSH, Netzwerkpfad, `tailscaled`), nur neu starten, nicht stoppen (D-C87, Punkt 6); Abschnitt 6.4, ORB-LOG-002: Namen und Beschreibungen von Units sind kein Log- oder Systemdateiinhalt (D-C87, Punkt 17); Abschnitt 8.6: Binärdatei und Units des Privilege Broker im Komponentensatz des Update Helpers (D-C87, Punkt 2); Abschnitt 14.2, G7: Exit-Kriterium um Reboot und Shutdown auf dem Referenzgerät erweitert (D-C87, Punkt 15); Kopfzeile: Dokumentversion und Stand. Abschnitt 8.2 folgt in G7.3. Nichts davon ist umgesetzt oder auf einem Gerät verifiziert. |
| 0.4.4 | 23. November 2026 | Entscheidungen zu den Befunden des Geräte-Spikes G7.1 (D-C88, ADR 0011 Ergänzung A3): Abschnitt 6.4, ORB-SVC-002: Abnahmespalte nennt einmalige Aufgaben, vorübergehend angelegte Dienste und nicht laufende Vorlagen-Instanzen, die Oarfish nicht anbietet (D-C88, Punkte 7 und 8); Abschnitt 6.4, ORB-SVC-003: die Beispiele für Dienste, die den Zugang trennen können, um den Namen im lokalen Netz ergänzt, die Liste steht in ADR 0011, Entscheidungsverweis D-C87 und D-C88 (D-C88, Punkt 11); Kopfzeile: Dokumentversion, Statuszeile (Gates G0 bis G6 abgenommen, G7 läuft) und Stand. Sonst unverändert. Der Installer-Rahmen (D-C87, Punkt 16) bleibt offen. Nichts davon ist umgesetzt oder auf einem Gerät verifiziert. |
| 0.4.5 | 27. November 2026 | Kopfzeile: Dokumentversion, Status (G7 abgenommen, D-C100; Reihenfolge nach D-C101) und Stand. Sonst unverändert; die Änderungen, die D-C101 am Inhalt nahelegt, sind dem Eigentümer vorgeschlagen und nicht eingetragen. |
| 0.4.6 | 27. November 2026 | Änderungen nach D-C101 und D-C103 (Entscheidung des Eigentümers vom 27. November 2026): Abschnitt 4.1 (Betriebssystem- und Kernel-Updates über die GUI, Einstellungsspeicher statt Verlauf), 4.3 (OS-Updates aus der Liste entfernt), 6.4 (ORB-OSU-001 ohne "nach G7", ORB-OSU-002 MUSS), 6.11 (ORB-SEC-002, ORB-SEC-010, ORB-SEC-011, neu ORB-SEC-012), 8.6 und 10.1 Punkt 6 (privilegierter Systemdienst), 9.2 (kein Workflow `profiles.yml`), 9.5 und 13.1 (Gesundheitsprüfung über den Weg der Person), 12.3 (AT-030 nach dem MVP), 14.2 (G12 nach dem MVP, neue Reihenfolge) und 16 (Punkt 17 ergänzt, neu Punkt 24); ORB-DASH-008, 7.2: Verlauf nach dem MVP. Nichts davon ist umgesetzt oder auf einem Gerät verifiziert. |
| 0.4.7 | 28. November 2026 | Abschnitt 14.2: N1 und ST1 kommen vor DB1, zusammen mit dem Korrekturschritt UF1, in einem Schritt (D-C104, Entscheidung des Eigentümers vom 27. November 2026). Keine Anforderung ändert sich. |
| 0.4.8 | 28. November 2026 | Änderungen nach D-C105 (Entscheidungen des Eigentümers vom 28. November 2026): Abschnitt 4.1, ORB-ONB-003 und ORB-SEC-010 (der Installer schaltet den LAN-Zugriff über HTTPS standardmäßig ein, eine Installer-Option belässt Oarfish auf Loopback, Änderung in den Einstellungen mit Bestätigung, sonst Rücknahme); ORB-SEC-011: nur der Satz zur Bindung in der Abnahmespalte verweist jetzt auf ORB-SEC-010, die Anforderung ist unverändert; ORB-SEC-012 (Administrationsmodus von 15 Minuten; eine Zustandsabfrage ohne Argumente ist keine Root-Aktion, D-C108); Abschnitt 14.2 (Inhalt von DB1, D-D10 entschieden); Kopfzeile: Dokumentversion. ADR 0012 bis 0014 sind angenommen (D-C106 bis D-C108). Nichts davon ist umgesetzt oder auf einem Gerät verifiziert. |
| 0.4.9 | 29. November 2026 | Abschnitt 9.3 (die Liste der gültigen Release-Schlüssel, ihre Signaturen und die Signatur des Komponentensatzes gehören ab TR1 zum Release) und 9.8 (Root-Schlüssel statt eines eingebetteten Release-Schlüssels, Komponentenschlüssel) nach ADR 0013 und D-C109; Kopfzeile: Dokumentversion und Stand. Der Code ist seit TR1a umgesetzt, es gibt noch keine Liste und keinen signierten Komponentensatz (TR1d). Nichts davon ist auf einem Gerät verifiziert. |
| 0.4.10 | 5. Dezember 2026 | Abschnitt 8.2: `settings.json` und `tls/` sind umgesetzt und haben eigene Zeilen, neue Zeilen für die Ordner des Privilege Broker (`/var/lib/oarfish-broker/`, `/run/oarfish-broker/`); Kopfzeile: Dokumentversion und Stand. Beschreibt den Stand von `main`, keine geänderte Anforderung. |
| 0.4.11 | 5. Dezember 2026 | Abschnitt 8.2: die Zeile `settings.json` nennt Schema 3 mit seinen Schlüsseln, Eigentümer, Rechte und atomares Schreiben (SET1-FIX1); Kopfzeile: Dokumentversion. Beschreibt den Stand des Codes, keine geänderte Anforderung. |
| 0.4.12 | 8. Dezember 2026 | Entscheidungen zum Entwurfsstopp G8.0 (D-C121, ADR 0015 angenommen, Plugin-Vertrag normativ): Abschnitt 3.5 (Host-Inventar, erst beobachten, dann handeln); 6.7 (neu ORB-PLG-011 Host-Wahrnehmung und ORB-PLG-012 Einfügen nur über den Vertrag, keine Core-Funktion ersetzt); 7.3 (Punkt 7: Befund des Host-Inventars im Installationsdialog; Verweis auf den Vertrag); 8.1 (Web UI, Plugin Host, neue Zeile Host Inventory); 8.2 (neue Zeilen für Plugin-Register, Verzeichnis des Eingerichteten, Plugin-Zustand, Plugin-Sockets und Notfallschalter, als nicht umgesetzt gekennzeichnet); 8.5 (Prozessmodell und Vertrag; Ziel für externe Plugins); 10.2 (Vokabular und nie erteilte Rechte); 11 (ORB-NFR-002, -016 mit Abweichung für Plugins im MVP, -017); 13.3 (Notfallschalter); 14.2 (Zeile G8 mit Teilschritten G8.1 bis G8.3, Reihenfolge nach D-C120); 18.2 (Plugin-Vertrag); Kopfzeile. Nichts davon ist umgesetzt oder auf einem Gerät verifiziert. |
| 0.4.13 | 13. Dezember 2026 | Abschnitt 14.2: die visuelle Überarbeitung VR1 (mit VR0, VR1a und VR1b) steht nach G8.3 und vor G9.0 statt vor G13 (D-C122, Entscheidung des Eigentümers vom 12. Dezember 2026); Kopfzeile: Dokumentversion, Status und Stand. Keine Anforderung ändert sich. |
| 0.4.14 | 14. Dezember 2026 | Abschnitt 8.2: die Zeilen für Plugin-Register, Verzeichnis des Eingerichteten, Plugin-Zustand, Plugin-Sockets und Notfallschalter sagen, in welchem Schritt sie umgesetzt sind (G8.2, G8.3; D-C124, ADR 0015 A4 und A5); Kopfzeile: Dokumentversion und Stand. Beschreibt den Stand des Codes, keine geänderte Anforderung; nichts ist auf einem Gerät verifiziert. |
| 0.4.15 | 18. Dezember 2026 | Abschnitt 7.3: was der Installationsdialog beim Plugin Tailscale zusätzlich zeigt (ADR 0016 T8 und T12, G9.2; D-C129); Kopfzeile: Dokumentversion und Stand. Die Anforderung beschreibt den gebauten Dialog; nichts davon ist auf einem Gerät verifiziert. |
| 0.4.16 | 21. Dezember 2026 | Abschnitt 7.2: flaches Hauptmenü ohne Gruppen (Dashboard, Hardware, Speicher, Netzwerk, Aktivität, Erweiterungen, Einstellungen); "Gerät" heißt "Hardware"; Update ist ein Bereich der Seite Einstellungen; Seiten von Erweiterungen haben keinen eigenen Menüeintrag und sind über "Öffnen" auf der Seite Erweiterungen erreichbar (D-C135, Entscheidung des Eigentümers vom 20. Dezember 2026, ersetzt Abschnitt 7.2 und D-C71 Punkt 1 für die Navigation); Kopfzeile: Dokumentversion und Stand. Beschreibt die gebaute Navigation, keine neue Funktion; nichts davon ist auf einem Gerät verifiziert. |
| 0.4.17 | 22. Dezember 2026 | Entscheidungen zum Entwurfsstopp F1 (D-C136, ADR 0017 angenommen): Abschnitt 4.1 und 4.3 (Files liest mit Anmeldung und ändert im Administrationsmodus; Bearbeiten im Browser bleibt außerhalb des MVP); 6.13 (Überschrift und Einleitung: Dateimanager mit zwei Fenstern, vier feste Wurzeln, keine Maskierung von Dateiinhalten; Abnahmekriterien von ORB-FIL-001 bis -005; ORB-FIL-004 ohne Maskierung; neu ORB-FIL-006 für ändernde Funktionen, nie als root); ORB-SEC-012 (das Lesen in Files braucht nur die Sitzung); 7.2 (Files ohne "nur lesend"); 12.3 (AT-029); 14.2 (Schritt F3); 16 (Punkt 23); Kopfzeile: Dokumentversion und Stand. Ändert D-C75 Punkt 2. Nichts davon ist umgesetzt oder auf einem Gerät verifiziert. |
| 0.4.18 | 22. Dezember 2026 | Entscheidung zum Gerätenamen (D-C137, ADR 0014 A9, ADR 0012 A7): Abschnitt 6.1, neu ORB-ONB-006 (der Gerätename kann im Einrichtungsassistenten und in den Einstellungen geändert werden, mit Administrationsmodus, Bestätigung und Rücknahme); ORB-ONB-001 bleibt unverändert; Kopfzeile: Dokumentversion. Nichts davon ist auf einem Gerät verifiziert. |
| 0.4.19 | 22. Dezember 2026 | Entscheidung zur Laufwerksverwaltung (D-C138, ADR 0018 angenommen): Abschnitt 4.1 und 4.3 (Anzeigen, Ein- und Aushängen, Formatieren und RAID 1 gehören zum MVP, frei gewählte Partitionen und das Systemlaufwerk nicht); 5.3 (Ausnahme mit eigener Bestätigung); 6.5 (Abnahmekriterien von ORB-STO-005 und -006; neu ORB-STO-008 bis -012); 14.2 (Schritt ST2 vor G10); Kopfzeile: Dokumentversion. Nichts davon ist umgesetzt oder auf einem Gerät verifiziert. |
| 0.4.20 | 24. Dezember 2026 | Entscheidung zu Oarfish Assist (D-C143): Abschnitt 4.1 und 4.3 (Assist ist nicht Teil des MVP), 6.10 (Abnahme nach dem MVP), 14.2 (G11), 16 (Punkt 15 entfällt für das MVP); Kopfzeile: Dokumentversion und Stand. |
| 0.4.21 | 24. Dezember 2026 | Entscheidung zum Dateimanager F3 (D-C144, ADR 0017 A3 und ADR 0020 angenommen): Abschnitt 4.1 und 4.3 (Files ändert mit Papierkorb, bearbeitet Textdateien, packt und ändert Rechte; Netzwerkfreigaben gehören zum MVP; `chown` und frei gewählte Wurzeln bleiben außen), 6.13 (ORB-FIL-006 erweitert, neu ORB-FIL-007 bis -010), 12.3 (AT-029 erweitert, neu AT-031), 16 (Punkt 23). |
| 0.4.22 | 24. Dezember 2026 | Entscheidung zu Backup (D-C146): Abschnitt 4.1 bis 4.3 (Backup Plugin im MVP, Cloud-Ziele, Zeitplan und App-Daten außen), 6.14 neu (ORB-BAK-001 bis -009), 13.2 (Kopierweg entfällt), 14.2 (BK1), 16 (Punkt 24). |
| 0.4.23 | 24. Dezember 2026 | Entscheidung zu Apps und eigenen Containern (D-C147, ADR 0023): Abschnitt 4.1 und 4.3, 6.9 (neu ORB-CNT-012 bis -017), 12.3 (neu AT-032 und AT-033), 14.2 (G10); Kopfzeile: Dokumentversion. Die Version 0.4.22 gehört zur Entscheidung D-C146. Nichts davon ist umgesetzt. |
| 0.4.24 | 24. Dezember 2026 | Entscheidung zum zweiten Faktor (D-C148, ADR 0024 vorgeschlagen): Abschnitt 4.1, 6.11 (neu ORB-AUTH-004 und -005), 12.3 (AT-034), 16 (Punkt 25); Kopfzeile: Dokumentversion. |
| 0.4.25 | 24. Dezember 2026 | Entscheidung zum Benutzer der Hardware (D-C149, ADR 0021 angenommen): Abschnitt 4.1; 6.1, neu ORB-ONB-007; 6.11, neu ORB-AUTH-006; Kopfzeile: Dokumentversion. Die Versionen 0.4.23 und 0.4.24 gehören zu anderen offenen Änderungen. Nichts davon ist auf einem Gerät verifiziert. |
| 0.4.26 | 24. Dezember 2026 | Abschnitt 7.3: Bestätigungsdialog kurz, Einzelheiten unter „Details“; Hinweis auf der Seite des Plugins (D-C154). Nichts davon ist auf einem Gerät verifiziert. |
| 0.4.27 | 25. Dezember 2026 | ORB-SEC-012: Dauer des Administrationsmodus einstellbar, 5 bis 60 Minuten oder bis zum Abmelden, Standard 15 Minuten (D-C155); Kopfzeile: Dokumentversion und Stand. Nichts davon ist auf einem Gerät verifiziert. |
| 0.4.28 | 25. Dezember 2026 | Files ist ein Plugin und standardmäßig ausgeschaltet (D-C158, ADR 0015 A10, ADR 0017 A4, ADR 0020 A2, ADR 0022 A3): 6.13 Einleitung, neu ORB-FIL-011; 7.2 (Menüeintrag Dateien nur bei aktivem Plugin); Kopfzeile: Dokumentversion. Nichts davon ist auf einem Gerät verifiziert. |
| 0.4.29 | 26. Dezember 2026 | Releases bis zum MVP (D-C162): Abschnitt 4.3 (Docker-Installation und Web-Terminal nach dem MVP), 14.2 (Reihenfolge: G11 nach dem MVP, Zuordnung der Releases), 16 (Punkt 19 ohne AI, weil Assist nach D-C143 nicht zum MVP gehört); Kopfzeile: Dokumentversion und Stand. |
| 0.4.30 | 27. Dezember 2026 | Entscheidung zum vertrauten Browser (D-C165): 6.11 (neu ORB-AUTH-007), 12.3 (AT-035); Kopfzeile: Dokumentversion. |
| 0.4.31 | 27. Dezember 2026 | Journal- und Prozessansicht gehören zum MVP, nicht mehr Reserve (D-C164): 4.1, ORB-LOG-001, 7.2, 14.2 (G7). ORB-SEC-012: Das Lesen der Journal-Ansicht braucht nur die Sitzung (D-C166, ADR 0027). |
| 0.4.32 | 27. Dezember 2026 | Weiterleitung von HTTP auf HTTPS (D-C167, ADR 0012 A11): ORB-SEC-011 (über HTTP nur die Weiterleitung und das öffentliche Zertifikat der eigenen Zertifizierungsstelle); Kopfzeile: Dokumentversion und Stand. |
| 0.4.33 | 27. Dezember 2026 | Ubuntu 26.04 wird in `v0.1.0-alpha.35` qualifiziert (D-C168): 14.2 (G12); Kopfzeile: Dokumentversion. |
| 0.4.34 | 27. Dezember 2026 | Ablage der Konfiguration (D-C169): In Abschnitt 8.2 entfällt `/etc/oarfish/config.json`; die validierte Hauptkonfiguration ist `/var/lib/oarfish/settings.json`, weil der Dienst unter `/etc` nicht schreiben kann; Kopfzeile. |
| 0.4.35 | 27. Dezember 2026 | Netzwerk-Einstellungen mit Rückfall im MVP, ab `v0.1.0-beta.1` (D-C171, ADR 0028 als Vorschlag): 4.1, 4.3, ORB-NET-003 geändert, neu ORB-NET-006 bis ORB-NET-011, AT-036 und AT-037 (mit SSH-Zugang); Kopfzeile: Dokumentversion. |
| 0.4.36 | 27. Dezember 2026 | Eigene Freigaben nach dem MVP, Stufe 1 ab `v0.2.0` (D-C172, ADR 0029 als Vorschlag): 4.3 und 4.4 geändert, neu ORB-FIL-012 bis ORB-FIL-016 und AT-038. |
| 0.4.37 | 27. Dezember 2026 | Kernel und Firmware über die GUI ab `v0.1.0-beta.1` (D-C173): ORB-OSU-003 mit Ausnahme für die Referenz-Hardware mit Raspberry Pi OS ohne Rückweg; Kopfzeile: Dokumentversion. Nicht auf Hardware geprüft. |
| 0.4.38 | 27. Dezember 2026 | Updatekanäle in der GUI (D-C175): neu ORB-UPD-009, Abschnitt 9.6; Kopfzeile: Dokumentversion. |
| 0.4.39 | 29. Dezember 2026 | LibreChat-Ersteinrichtung (D-C182, ADR 0019 A28): 6.9 (neu ORB-CNT-018), 12.3 (neu AT-039); Kopfzeile: Dokumentversion und Stand. Unit- und Dialogtests sowie fokussierte Linux/arm64-Tests mit gefaktem Engine-Aufruf; echter Ablauf und Release offen. |
| 0.4.40 | 31. Dezember 2026 | Plugin Überwachung (D-C190 bis D-C192, ADR 0031 als Vorschlag): Abschnitt 4.2 (neue Zeile), ORB-DASH-006, ORB-UPD-001 und ORB-CNT-013 geändert, neuer Abschnitt 6.15 mit ORB-MON-001 bis ORB-MON-016; Kopfzeile: Dokumentversion und Stand. Nichts davon ist umgesetzt oder auf einem Gerät verifiziert. |
| 0.4.41 | 31. Dezember 2026 | Korrekturen zu Überwachung nach der Owner-Prüfung (ADR 0031 ergänzt, D-C191/D-C192 in place geändert): ORB-MON-004 (überfällige Jobs laufen genau einmal nach, nacheinander mit Jitter, nie mehr als ein Lauf je Job), ORB-MON-005 (automatisches Update als eigener Job), ORB-MON-008 (Seite als kompilierte Core-Seite in Vertragstabelle C-8, Owner-Entscheidung 2026-12-31), ORB-MON-009 und ORB-MON-013 (Broker lehnt bei ausgeschaltetem Plugin ab, Not-Schalter eingeschlossen), ORB-MON-013 und ORB-MON-015 (root-eigener Eintrag der abgelehnten Version je App); Kopfzeile: Dokumentversion. Nichts davon ist umgesetzt oder auf einem Gerät verifiziert. |
| 0.4.42 | 1. Januar 2027 | Korrekturen zu Überwachung M1 nach der Owner-Prüfung (ADR 0031 M1/M3/M4 ergänzt): ORB-MON-003 (Schreibpolitik: wesentliche Änderungen sofort, reine Zeitänderungen kurzer Intervalle höchstens stündlich; Neustart löscht keine Befunde), ORB-MON-007 (Live-Messung gewinnt über gespeicherte Befunde; nur was der Sampler nicht wissen kann, erreicht die Hinweise aus dem Speicher; Laufwerkswarnung als Befund gespeichert; installierte Version verwirft ihre Meldung); Kopfzeile: Dokumentversion und Stand. Umsetzung im Pull Request der Stufe M1, nicht auf einem Gerät verifiziert. |
| 0.4.43 | 1. Januar 2027 | Verlauf und Seitenaufbau der Überwachung (D-C198, ADR 0031 M10 und M11): ORB-DASH-006 und ORB-MON-008 geändert, Abschnitt 4.1 ergänzt, neu ORB-MON-017 bis ORB-MON-019; Verbrauch je Plugin (D-C199, ADR 0031 M12): ORB-MON-020; Kopfzeile: Dokumentversion und Stand. Nichts davon ist umgesetzt. |
| 0.4.44 | 1. Januar 2027 | Überwachung M2: ORB-MON-003 geändert (ein anstehender Befund mit neuem Messwert löst kein sofortiges Schreiben mehr aus); Kopfzeile: Dokumentversion. Umsetzung im Pull Request der Stufe M2, nicht auf einem Gerät verifiziert. |
| 0.4.45 | 1. Januar 2027 | Überwachung heißt Monitoring und ist ein Bereich der Seite Aktivität (D-C202): ORB-MON-008 und ORB-MON-019 geändert; Kopfzeile: Dokumentversion. Nicht auf einem Gerät verifiziert. |
| 0.4.46 | 1. Januar 2027 | Einstellbare Warnschwellen (D-C203): neu ORB-MON-021; Kopfzeile: Dokumentversion. Nicht auf einem Gerät verifiziert. |
| 0.4.47 | 1. Januar 2027 | Speicherort des Verlaufs wählbar (D-C204): neu ORB-MON-022; Kopfzeile: Dokumentversion. Nicht auf einem Gerät verifiziert. |
| 0.4.48 | 1. Januar 2027 | Einstellungen je App (D-C205, ADR 0019 A30): neu ORB-CNT-019 und AT-040; Kopfzeile: Dokumentversion. Nicht auf einem Gerät verifiziert. |
| 0.4.49 | 1. Januar 2027 | Die Sicherung enthält die Einstellungen je App und von Monitoring (D-C206): ORB-BAK-001 ergänzt; Kopfzeile: Dokumentversion. Nicht auf einem Gerät verifiziert. |
| 0.4.50 | 2. Januar 2027 | Vorhandene Ordner für Apps der Liste (D-C208, ADR 0019 A32): ORB-CNT-019 ergänzt; Kopfzeile: Dokumentversion. Nicht auf einem Gerät verifiziert. |
